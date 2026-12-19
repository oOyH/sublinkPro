package protocol

import (
	"net/url"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func stage1bMustMap(t *testing.T, field string, value interface{}) map[string]interface{} {
	t.Helper()
	m, ok := value.(map[string]interface{})
	if !ok {
		t.Fatalf("%s 应为 map，实际: %#v", field, value)
	}
	return m
}

func stage1bMustString(t *testing.T, field string, value interface{}) string {
	t.Helper()
	s, ok := value.(string)
	if !ok {
		t.Fatalf("%s 应为 string，实际: %#v", field, value)
	}
	return s
}

func TestStage1bVLESSTopLevelECH(t *testing.T) {
	original := VLESS{
		Name:   "ECH节点",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "example.com",
		Port:   443,
		Query: VLESSQuery{
			Security: "tls",
			Type:     "ws",
			Sni:      "example.com",
			Ech:      "encryptedsni.com+https://dns.alidns.com/dns-query",
		},
	}
	encoded := EncodeVLESSURL(original)
	assertContains(t, "EncodedECH", encoded, "ech=encryptedsni.com%2Bhttps%3A%2F%2Fdns.alidns.com%2Fdns-query")
	decoded, err := DecodeVLESSURL(encoded)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	assertEqualString(t, "ECH", original.Query.Ech, decoded.Query.Ech)

	proxy, err := LinkToProxy(Urls{Url: encoded}, OutputConfig{})
	if err != nil {
		t.Fatalf("LinkToProxy 失败: %v", err)
	}
	assertEqualBool(t, "ECHEnable", true, proxy.ECH_opts["enable"].(bool))
	assertEqualString(t, "ECHQueryServerName", "encryptedsni.com", proxy.ECH_opts["query-server-name"].(string))
	if _, exists := proxy.ECH_opts["config"]; exists {
		t.Fatalf("DNS 风格 ech 不应写入 config: %#v", proxy.ECH_opts)
	}

	configProxy := proxy
	configProxy.ECH_opts = map[string]interface{}{"enable": true, "config": "BASE64_ECH_CONFIG"}
	restored := ConvertProxyToVless(configProxy)
	assertEqualString(t, "RestoredECH", "BASE64_ECH_CONFIG", restored.Query.Ech)
	assertContains(t, "RestoredEncodedECH", EncodeVLESSURL(restored), "ech=BASE64_ECH_CONFIG")

	data, err := yaml.Marshal(configProxy)
	if err != nil {
		t.Fatalf("YAML 编码失败: %v", err)
	}
	assertContains(t, "YAMLRootECH", string(data), "config: BASE64_ECH_CONFIG")
}

func TestStage1bVLESSTopLevelECHPreservesXHTTPNestedECH(t *testing.T) {
	original := VLESS{
		Name:   "ECH双路径节点",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "example.com",
		Port:   443,
		Query: VLESSQuery{
			Security: "tls",
			Type:     "xhttp",
			Path:     "/xhttp",
			Sni:      "example.com",
			Ech:      "BASE64_ECH_CONFIG",
			Extra:    `{"downloadSettings":{"echOpts":{"config":"base64-ech","queryServerName":"dns.example.com"}}}`,
		},
	}
	proxy, err := buildVLESSProxy(Urls{Url: EncodeVLESSURL(original)}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildVLESSProxy 失败: %v", err)
	}
	assertEqualString(t, "TopLevelECHConfig", "BASE64_ECH_CONFIG", proxy.ECH_opts["config"].(string))
	downloadSettings := stage1bMustMap(t, "download-settings", proxy.XHTTP_opts["download-settings"])
	nestedECH := stage1bMustMap(t, "nested ech-opts", downloadSettings["ech-opts"])
	assertEqualString(t, "NestedECHConfig", "base64-ech", nestedECH["config"].(string))
	assertEqualString(t, "NestedECHQueryServerName", "dns.example.com", nestedECH["query-server-name"].(string))

	restored := ConvertProxyToVless(proxy)
	assertEqualString(t, "RestoredECH", "BASE64_ECH_CONFIG", restored.Query.Ech)
	assertContains(t, "RestoredExtra", restored.Query.Extra, "echOpts")
}

func TestStage1bVLESSCertificateFingerprintAliases(t *testing.T) {
	const pcs = "16dac3717024eb319093d1c95290c14adc850e2814b2208d11c7b7a436923859"
	const hpkp = "78443c6c21bd739a9d3d07ecdba487aa1fe75aed671e484151a61f24d114b39d"
	const mixed = "16DA:C371-7024EB319093D1C95290C14ADC850E2814B2208D11C7B7A436923859"
	assertEqualString(t, "SanitizeFingerprint", pcs, sanitizeCertificateFingerprint(mixed))

	link := "vless://12345678-1234-1234-1234-123456789abc@example.com:443?encryption=none&security=tls&type=tcp&fp=random&hpkp=" + hpkp + "#证书指纹节点"
	decoded, err := DecodeVLESSURL(link)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	assertEqualString(t, "FallbackHPKP", hpkp, decoded.Query.Fingerprint)
	assertContains(t, "EncodedPCS", EncodeVLESSURL(decoded), "pcs="+hpkp)

	prefer := "vless://12345678-1234-1234-1234-123456789abc@example.com:443?encryption=none&security=tls&type=tcp&pcs=" + pcs + "&hpkp=" + hpkp + "#优先级"
	preferDecoded, err := DecodeVLESSURL(prefer)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	assertEqualString(t, "PreferPCS", pcs, preferDecoded.Query.Fingerprint)

	invalid := "trojan://test-password@example.com:443?security=tls&pcs=abc%2Cskip-cert-verify%3Dtrue#bad-fingerprint"
	trojan, err := DecodeTrojanURL(invalid)
	if err != nil {
		t.Fatalf("Trojan 解码失败: %v", err)
	}
	assertEqualString(t, "TrojanInvalidFingerprint", "", trojan.Query.Fingerprint)
	trojanProxy, err := buildTrojanProxy(Urls{Url: invalid}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildTrojanProxy 失败: %v", err)
	}
	assertEqualString(t, "TrojanProxyInvalidFingerprint", "", trojanProxy.Fingerprint)

	hy2Link := "hy2://test-password@example.com:443/?sni=example.com&pinSHA256=abc%2Cskip-cert-verify%3Dtrue#bad-fingerprint"
	hy2, err := DecodeHY2URL(hy2Link)
	if err != nil {
		t.Fatalf("HY2 解码失败: %v", err)
	}
	assertEqualString(t, "HY2InvalidFingerprint", "", hy2.Fingerprint)
	hy2Proxy, err := buildHY2Proxy(Urls{Url: hy2Link}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildHY2Proxy 失败: %v", err)
	}
	assertEqualString(t, "HY2ProxyInvalidFingerprint", "", hy2Proxy.Fingerprint)
}

func TestStage1bVlessClashWSHeadersRoundTrip(t *testing.T) {
	proxy := Proxy{
		Name:    "vless-ws-ua",
		Type:    "vless",
		Server:  "example.com",
		Port:    443,
		Uuid:    "12345678-1234-1234-1234-123456789abc",
		Network: "ws",
		Tls:     true,
		Ws_opts: map[string]interface{}{
			"path": "/1234",
			"headers": map[string]interface{}{
				"Host":       "abc.com",
				"User-Agent": "Mozilla/5.0 SublinkPro",
			},
		},
	}
	link := EncodeVLESSURL(ConvertProxyToVless(proxy))
	decoded, err := DecodeVLESSURL(link)
	if err != nil {
		t.Fatalf("DecodeVLESSURL failed: %v", err)
	}
	assertEqualString(t, "Host", "abc.com", decoded.Query.Host)

	out, err := LinkToProxy(Urls{Url: link}, OutputConfig{})
	if err != nil {
		t.Fatalf("LinkToProxy failed: %v", err)
	}
	headers := stage1bMustMap(t, "Ws_opts headers", out.Ws_opts["headers"])
	assertEqualString(t, "Host", "abc.com", stage1bMustString(t, "Host", headers["Host"]))
	assertEqualString(t, "User-Agent", "Mozilla/5.0 SublinkPro", stage1bMustString(t, "User-Agent", headers["User-Agent"]))
}

func TestStage1bVmessClashWSHeadersAndGRPC(t *testing.T) {
	const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	const doc = `
name: vmess-ws-ua
type: vmess
server: example.com
port: 443
uuid: 12345678-1234-1234-1234-123456789abc
alterId: 0
cipher: auto
network: ws
ws-opts:
  path: /1234
  headers:
    Host: abc.com
    User-Agent: ` + ua + `
`
	var proxy Proxy
	if err := yaml.Unmarshal([]byte(doc), &proxy); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	link := EncodeVmessURL(ConvertProxyToVmess(proxy))
	decoded, err := DecodeVMESSURL(link)
	if err != nil {
		t.Fatalf("DecodeVMESSURL failed: %v", err)
	}
	assertEqualString(t, "Host", "abc.com", decoded.Host)
	out, err := LinkToProxy(Urls{Url: link}, OutputConfig{})
	if err != nil {
		t.Fatalf("LinkToProxy failed: %v", err)
	}
	assertEqualString(t, "Path", "/1234", stage1bMustString(t, "Path", out.Ws_opts["path"]))
	headers := stage1bMustMap(t, "Ws_opts headers", out.Ws_opts["headers"])
	assertEqualString(t, "Host", "abc.com", stage1bMustString(t, "Host", headers["Host"]))
	assertEqualString(t, "User-Agent", ua, stage1bMustString(t, "User-Agent", headers["User-Agent"]))

	const grpcDoc = `
name: vmess-grpc-test
type: vmess
server: example.com
port: 8443
uuid: 12345678-1234-1234-1234-123456789abc
alterId: 0
cipher: aes-128-gcm
network: grpc
tls: true
servername: example.com
grpc-opts:
  grpc-service-name: test-service
`
	var grpcProxy Proxy
	if err := yaml.Unmarshal([]byte(grpcDoc), &grpcProxy); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	vmess := ConvertProxyToVmess(grpcProxy)
	assertEqualString(t, "Vmess.Path", "test-service", vmess.Path)
	assertEqualString(t, "Vmess.Net", "grpc", vmess.Net)

	grpcOut, err := LinkToProxy(Urls{Url: EncodeVmessURL(vmess)}, OutputConfig{})
	if err != nil {
		t.Fatalf("LinkToProxy failed: %v", err)
	}
	assertEqualString(t, "Network", "grpc", grpcOut.Network)
	if grpcOut.Ws_opts != nil {
		t.Fatalf("Ws_opts should be nil for grpc, got: %#v", grpcOut.Ws_opts)
	}
	assertEqualString(t, "grpc-service-name", "test-service", stage1bMustString(t, "grpc-service-name", grpcOut.Grpc_opts["grpc-service-name"]))
}

func TestStage1bTuicAllowInsecureParam(t *testing.T) {
	encoded := EncodeTuicURL(Tuic{
		Name:     "自签证书节点",
		Host:     "example.com",
		Port:     443,
		Uuid:     "12345678-1234-1234-1234-123456789abc",
		Password: "test-tuic-password",
		Insecure: 1,
	})
	parsed, err := url.Parse(encoded)
	if err != nil {
		t.Fatalf("解析编码结果失败: %v, 链接: %s", err, encoded)
	}
	if got := parsed.Query().Get("allow_insecure"); got != "1" {
		t.Fatalf("allow_insecure = %q, want \"1\" (链接: %s)", got, encoded)
	}
	if got := parsed.Query().Get("insecure"); got != "" {
		t.Fatalf("不应输出非标准 insecure 参数，实际: %q (链接: %s)", got, encoded)
	}

	allowLink := "tuic://12345678-1234-1234-1234-123456789abc:test-pass@example.com:443?allow_insecure=1&sni=sni.example.com#allow_insecure节点"
	decoded, err := DecodeTuicURL(allowLink)
	if err != nil {
		t.Fatalf("解码 allow_insecure 链接失败: %v", err)
	}
	assertEqualInt(t, "Insecure", 1, decoded.Insecure)
	legacy, err := DecodeTuicURL("tuic://12345678-1234-1234-1234-123456789abc:test-pass@example.com:443?insecure=1#历史节点")
	if err != nil {
		t.Fatalf("解码历史 insecure 链接失败: %v", err)
	}
	assertEqualInt(t, "LegacyInsecure", 1, legacy.Insecure)
}

func TestStage1bHY2UserpassRoundTrip(t *testing.T) {
	cases := []struct {
		suffix       string
		wantPassword string
		wantAuth     string
	}{
		{suffix: "test-password@example.invalid:443", wantPassword: "test-password", wantAuth: "test-password"},
		{suffix: "user:pass@example.invalid:443", wantPassword: "user:pass", wantAuth: "user:pass"},
		{suffix: "user%3Apass@example.invalid:443", wantPassword: "user:pass", wantAuth: "user:pass"},
		{suffix: "user:pass@example.invalid:443?auth=query-auth", wantPassword: "user:pass", wantAuth: "query-auth"},
		{suffix: "user:@example.invalid:443?auth=", wantPassword: "user:", wantAuth: "user:"},
		{suffix: "example.invalid:443", wantPassword: "", wantAuth: ""},
	}
	for _, scheme := range []string{"hy2", "hysteria2"} {
		for _, tc := range cases {
			t.Run(scheme+"/"+tc.suffix, func(t *testing.T) {
				decoded, err := DecodeHY2URL(scheme + "://" + tc.suffix)
				if err != nil {
					t.Fatalf("DecodeHY2URL error: %v", err)
				}
				if decoded.Password != tc.wantPassword || decoded.Auth != tc.wantAuth {
					t.Fatalf("decoded Password/Auth = %q / %q, want %q / %q", decoded.Password, decoded.Auth, tc.wantPassword, tc.wantAuth)
				}
				roundTrip, err := DecodeHY2URL(EncodeHY2URL(decoded))
				if err != nil {
					t.Fatalf("round-trip DecodeHY2URL error: %v", err)
				}
				if roundTrip.Password != tc.wantPassword || roundTrip.Auth != tc.wantAuth {
					t.Fatalf("round-trip Password/Auth = %q / %q, want %q / %q", roundTrip.Password, roundTrip.Auth, tc.wantPassword, tc.wantAuth)
				}
			})
		}
	}
}

func TestStage1bVlessHTTPUpgradeRoundTrip(t *testing.T) {
	original := VLESS{
		Name:   "HTTP升级节点",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "example.com",
		Port:   443,
		Query: VLESSQuery{
			Security:            "tls",
			Type:                "ws",
			Path:                "/upgrade",
			Host:                "cdn.example.com",
			HttpUpgrade:         1,
			HttpUpgradeFastOpen: 1,
		},
	}
	encoded := EncodeVLESSURL(original)
	assertContains(t, "EncodedHttpUpgrade", encoded, "httpUpgrade=1")
	assertContains(t, "EncodedHttpUpgradeFastOpen", encoded, "httpUpgradeFastOpen=1")
	decoded, err := DecodeVLESSURL(encoded)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	assertEqualInt(t, "HttpUpgrade", 1, decoded.Query.HttpUpgrade)
	assertEqualInt(t, "HttpUpgradeFastOpen", 1, decoded.Query.HttpUpgradeFastOpen)

	proxy, err := buildVLESSProxy(Urls{Url: encoded}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildVLESSProxy 失败: %v", err)
	}
	assertEqualBool(t, "v2ray-http-upgrade", true, proxy.Ws_opts["v2ray-http-upgrade"].(bool))
	assertEqualBool(t, "v2ray-http-upgrade-fast-open", true, proxy.Ws_opts["v2ray-http-upgrade-fast-open"].(bool))
}

func TestStage1bIPv6AuthorityRoundTrip(t *testing.T) {
	const host = "2001:db8::3"
	vless := EncodeVLESSURL(VLESS{Name: "v6", Uuid: "12345678-1234-1234-1234-123456789abc", Server: host, Port: 443, Query: VLESSQuery{Security: "tls", Type: "ws"}})
	hy2 := EncodeHY2URL(HY2{Name: "v6", Host: host, Port: 22000, Password: "test-pass"})
	tuic := EncodeTuicURL(Tuic{Name: "v6", Host: host, Port: 443, Uuid: "12345678-1234-1234-1234-123456789abc", Password: "test-pass"})
	vmess := EncodeVmessURL(Vmess{Ps: "v6", Add: host, Port: 443, Id: "12345678-1234-1234-1234-123456789abc", V: "2"})
	for name, link := range map[string]string{"vless": vless, "hy2": hy2, "tuic": tuic} {
		if !strings.Contains(link, "2001:db8::3") {
			t.Fatalf("%s IPv6 链接丢失地址: %s", name, link)
		}
	}
	decodedVMess, err := DecodeVMESSURL(vmess)
	if err != nil {
		t.Fatalf("VMess IPv6 解码失败: %v", err)
	}
	assertEqualString(t, "VMessIPv6Address", host, decodedVMess.Add)

	updated, err := UpdateNodeLinkFields("hy2://test-pass@[2001:db8::3]:22000?insecure=1&sni=example.com#ipv6", `{"Host":"2001:db8::3","Sni":"example.com"}`)
	if err != nil {
		t.Fatalf("更新 HY2 IPv6 字段失败: %v", err)
	}
	assertContains(t, "HY2Authority", updated, "@[2001:db8::3]:22000")
	identity, err := ExtractLinkIdentity(updated)
	if err != nil {
		t.Fatalf("提取 HY2 IPv6 身份失败: %v", err)
	}
	assertEqualString(t, "Address", "[2001:db8::3]:22000", identity.Address)
}

func TestStage1bConvertVLESSPreservesDNSStyleECH(t *testing.T) {
	proxy := Proxy{
		Name:    "ECH DNS",
		Type:    "vless",
		Server:  "example.com",
		Port:    443,
		Uuid:    "12345678-1234-1234-1234-123456789abc",
		Network: "xhttp",
		Tls:     true,
		ECH_opts: map[string]interface{}{
			"enable":            true,
			"query-server-name": "encryptedsni.com",
		},
	}
	restored := ConvertProxyToVless(proxy)
	assertEqualString(t, "RestoredDNSStyleECH", "encryptedsni.com+https://dns.alidns.com/dns-query", restored.Query.Ech)
	encoded := EncodeVLESSURL(restored)
	assertContains(t, "EncodedDNSStyleECH", encoded, "ech=encryptedsni.com%2Bhttps%3A%2F%2Fdns.alidns.com%2Fdns-query")

	disabled := proxy
	disabled.ECH_opts = map[string]interface{}{
		"enable":            false,
		"query-server-name": "encryptedsni.com",
	}
	assertEqualString(t, "DisabledDNSStyleECH", "", ConvertProxyToVless(disabled).Query.Ech)

	configWithDisabled := proxy
	configWithDisabled.ECH_opts = map[string]interface{}{
		"enable": false,
		"config": "BASE64_ECH_CONFIG",
	}
	assertEqualString(t, "ConfigECHStillPreserved", "BASE64_ECH_CONFIG", ConvertProxyToVless(configWithDisabled).Query.Ech)
}
