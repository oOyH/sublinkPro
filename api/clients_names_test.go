package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"sublink/models"
	"sublink/node/protocol"
	"sublink/utils"

	"gopkg.in/yaml.v3"
)

func TestResolveClashDialerProxyNormalizesStoredNameWithSubscriptionRule(t *testing.T) {
	frontNode := models.Node{
		ID:          1,
		Name:        "【亚洲】 日本02 | Vless",
		LinkName:    "【亚洲】 日本02 | Vless",
		Link:        "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls#%E3%80%90%E4%BA%9A%E6%B4%B2%E3%80%91%20%E6%97%A5%E6%9C%AC02%20%7C%20Vless",
		LinkCountry: "JP",
		Speed:       1.5,
	}
	targetNode := models.Node{
		ID:              2,
		Name:            "德国03[HY2]",
		LinkName:        "德国03[HY2]",
		Link:            "hysteria2://password@example.net:443#%E5%BE%B7%E5%9B%BD03%5BHY2%5D",
		DialerProxyName: "【亚洲】 日本02 | Vless",
	}
	sub := models.Subcription{
		NodeNameRule: "$Flag $LinkCountry - $LinkName - $Speed",
		Nodes:        []models.Node{frontNode, targetNode},
	}

	nodeNameMap := buildClashNodeNameMap(sub)
	dialerProxyNameMap := buildDialerProxyNameMap(sub.Nodes, nodeNameMap)
	got := resolveClashDialerProxy(targetNode, nodeNameMap[targetNode.ID], nil, nil, dialerProxyNameMap)
	want := "🇯🇵 JP - 【亚洲】 日本02 | Vless - 1.50MB/s"

	if got != want {
		t.Fatalf("expected stored dialer-proxy to normalize to subscription final name, got %q want %q", got, want)
	}
}

func TestResolveClashDialerProxyPrefersChainTargetOverStoredName(t *testing.T) {
	targetNode := models.Node{
		ID:              2,
		Name:            "target-node",
		LinkName:        "target-node",
		DialerProxyName: "stale-front-name",
	}
	targetNodeDialerMap := map[int]string{targetNode.ID: "renamed-front-name"}

	got := resolveClashDialerProxy(targetNode, "target-node", nil, targetNodeDialerMap, nil)

	if got != "renamed-front-name" {
		t.Fatalf("expected chain target dialer to override stored dialer-proxy, got %q", got)
	}
}

func TestBuildDialerProxyNameMapIgnoresAmbiguousAliases(t *testing.T) {
	nodes := []models.Node{
		{ID: 1, Name: "same-old-name", LinkName: "same-old-name"},
		{ID: 2, Name: "same-old-name", LinkName: "same-old-name"},
	}
	nodeNameMap := map[int]string{1: "final-a", 2: "final-b"}

	dialerProxyNameMap := buildDialerProxyNameMap(nodes, nodeNameMap)
	got := normalizeDialerProxyName("same-old-name", dialerProxyNameMap)

	if got != "same-old-name" {
		t.Fatalf("expected ambiguous alias to remain unchanged, got %q", got)
	}
}

func TestBuildClashNodeNameMapMakesDuplicateNamesUnique(t *testing.T) {
	sub := models.Subcription{
		NodeNameRule: "$Source",
		Nodes: []models.Node{
			{ID: 1, Name: "first", LinkName: "first", Source: "source-a"},
			{ID: 2, Name: "second", LinkName: "second", Source: "source-a"},
			{ID: 3, Name: "third", LinkName: "third", Source: "source-a"},
		},
	}

	nodeNameMap := buildClashNodeNameMap(sub)

	if got := nodeNameMap[1]; got != "source-a" {
		t.Fatalf("first name = %q, want source-a", got)
	}
	if got := nodeNameMap[2]; got != "source-a-2" {
		t.Fatalf("second name = %q, want source-a-2", got)
	}
	if got := nodeNameMap[3]; got != "source-a-3" {
		t.Fatalf("third name = %q, want source-a-3", got)
	}
}

func TestBuildClashNodeNameMapKeepsDialerProxyAliasesAligned(t *testing.T) {
	nodes := []models.Node{
		{ID: 1, Name: "front-a", LinkName: "front-a", Source: "source-a"},
		{ID: 2, Name: "front-b", LinkName: "front-b", Source: "source-a"},
		{ID: 3, Name: "target", LinkName: "target", DialerProxyName: "front-b"},
	}
	sub := models.Subcription{
		NodeNameRule: "$Source",
		Nodes:        nodes,
	}

	nodeNameMap := buildClashNodeNameMap(sub)
	dialerProxyNameMap := buildDialerProxyNameMap(nodes, nodeNameMap)
	got := resolveClashDialerProxy(nodes[2], nodeNameMap[nodes[2].ID], nil, nil, dialerProxyNameMap)

	if got != "source-a-2" {
		t.Fatalf("expected dialer-proxy alias to resolve to unique final name, got %q", got)
	}
}

func clashProxyNamesFromBody(t *testing.T, body []byte) []string {
	t.Helper()

	var config struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(body, &config); err != nil {
		t.Fatalf("parse clash output: %v\n%s", err, string(body))
	}

	names := make([]string, 0, len(config.Proxies))
	for _, proxy := range config.Proxies {
		names = append(names, proxy.Name)
	}
	return names
}

func surgeProxyNamesFromBody(body string) []string {
	lines := strings.Split(body, "\n")
	inProxySection := false
	names := []string{}

	for _, line := range lines {
		trimmedLine := strings.TrimSpace(line)
		if strings.HasPrefix(trimmedLine, "[") && strings.HasSuffix(trimmedLine, "]") {
			inProxySection = trimmedLine == "[Proxy]"
			continue
		}
		if !inProxySection || trimmedLine == "" || strings.HasPrefix(trimmedLine, "#") {
			continue
		}

		parts := strings.SplitN(trimmedLine, "=", 2)
		if len(parts) != 2 {
			continue
		}
		names = append(names, strings.TrimSpace(parts[0]))
	}

	return names
}

func testClientProxyNameNodes(splitFirst bool) []models.Node {
	firstLink := "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLmNvbTo0NDM=#first"
	if splitFirst {
		firstLink = strings.Join([]string{
			"ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLmNvbTo0NDM=#first-a",
			"ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLm9yZzo0NDM=#first-b",
		}, ",")
	}

	return []models.Node{
		{ID: 1, Name: "first", LinkName: "first", Link: firstLink, Protocol: "ss", Source: "source-a"},
		{
			ID:       2,
			Name:     "second",
			LinkName: "second",
			Link:     "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLm5ldDo0NDM=#second",
			Protocol: "ss",
			Source:   "source-a",
		},
	}
}

func renderClientProxyNames(t *testing.T, clientType string, nodes []models.Node) []string {
	t.Helper()
	setupClientsAPITestDB(t)
	utils.SetProtocolLinkFuncs(protocol.GetProtocolLabelFromLink, protocol.RenameNodeLink)
	t.Cleanup(func() {
		utils.SetProtocolLinkFuncs(nil, nil)
	})

	clashTemplatePath := writeTestClashTemplate(t)
	surgeTemplatePath := writeTestSurgeTemplate(t)
	configBytes, err := json.Marshal(map[string]string{
		"clash": clashTemplatePath,
		"surge": surgeTemplatePath,
	})
	if err != nil {
		t.Fatalf("marshal subscription config: %v", err)
	}

	sub := models.Subcription{
		Name:                  "duplicate-name-sub",
		Config:                string(configBytes),
		RefreshUsageOnRequest: false,
		NodeNameRule:          "$Source",
	}
	if err := sub.Add(); err != nil {
		t.Fatalf("add subscription: %v", err)
	}
	for i := range nodes {
		if err := nodes[i].Add(); err != nil {
			t.Fatalf("add node %d: %v", nodes[i].ID, err)
		}
	}
	sub.Nodes = nodes
	if err := sub.AddNode(); err != nil {
		t.Fatalf("add subscription nodes: %v", err)
	}
	share := models.SubscriptionShare{
		SubscriptionID: sub.ID,
		Token:          "duplicate-name-token",
		Name:           "duplicate-name share",
		ExpireType:     models.ExpireTypeNever,
		Enabled:        true,
	}
	if err := share.Add(); err != nil {
		t.Fatalf("add share: %v", err)
	}

	recorder := performClientRequest(t, http.MethodGet, "/c/?token=duplicate-name-token&client="+clientType)
	if recorder.Code != http.StatusOK {
		body, _ := io.ReadAll(recorder.Result().Body)
		t.Fatalf("client request status = %d, body=%s", recorder.Code, string(body))
	}
	if clientType == "surge" {
		return surgeProxyNamesFromBody(recorder.Body.String())
	}
	return clashProxyNamesFromBody(t, recorder.Body.Bytes())
}

func TestClientExportMakesDuplicateProxyNamesUnique(t *testing.T) {
	tests := []struct {
		name       string
		clientType string
		splitFirst bool
		wantNames  []string
	}{
		{name: "clash duplicate", clientType: "clash", wantNames: []string{"source-a", "source-a-2"}},
		{name: "clash split", clientType: "clash", splitFirst: true, wantNames: []string{"source-a", "source-a-3", "source-a-2"}},
		{name: "surge duplicate", clientType: "surge", wantNames: []string{"source-a", "source-a-2"}},
		{name: "surge split", clientType: "surge", splitFirst: true, wantNames: []string{"source-a", "source-a-3", "source-a-2"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			names := renderClientProxyNames(t, tt.clientType, testClientProxyNameNodes(tt.splitFirst))
			if strings.Join(names, ",") != strings.Join(tt.wantNames, ",") {
				t.Fatalf("proxy names = %v, want %v", names, tt.wantNames)
			}
		})
	}
}

func TestSplitMultiNodeLinksKeepsSingleLinkCommaParamsIntact(t *testing.T) {
	single := "hy2://pass@example.com:443?mport=20000-30000,40000&alpn=h2,http/1.1#HK-HY2"
	gotSingle := splitMultiNodeLinks(single)
	if len(gotSingle) != 1 || gotSingle[0] != single {
		t.Fatalf("single link with comma params was split: %#v", gotSingle)
	}

	multi := single + ",vless://12345678-1234-1234-1234-123456789abc@example.org:443?alpn=h2,http/1.1#US-VLESS"
	gotMulti := splitMultiNodeLinks(multi)
	if len(gotMulti) != 2 || gotMulti[0] != single || !strings.HasPrefix(gotMulti[1], "vless://") {
		t.Fatalf("multi link split mismatch: %#v", gotMulti)
	}
}

func TestPreviewSubUniquifiesDuplicateNamesLikeClientExport(t *testing.T) {
	sub := &models.Subcription{
		NodeNameRule: "$Source",
		Nodes: []models.Node{
			{ID: 1, Name: "first", LinkName: "first", Source: "airport-a", Link: "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLmNvbTo0NDM=#first"},
			{ID: 2, Name: "second", LinkName: "second", Source: "airport-a", Link: "ss://YWVzLTEyOC1nY206cGFzc0BleGFtcGxlLm9yZzo0NDM=#second"},
		},
	}
	res, err := sub.PreviewSub()
	if err != nil {
		t.Fatalf("PreviewSub failed: %v", err)
	}
	if len(res.Nodes) != 2 || res.Nodes[0].PreviewName != "airport-a" || res.Nodes[1].PreviewName != "airport-a-2" {
		t.Fatalf("preview names = %+v", res.Nodes)
	}
}
