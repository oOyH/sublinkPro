package node

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"sublink/node/protocol"

	"gopkg.in/yaml.v3"
)

func TestClashProxyProviderParsingAndSelection(t *testing.T) {
	var config ClashConfig
	err := yaml.Unmarshal([]byte(`
proxy-providers:
  provider-a:
    type: http
    url: "http://example.com/a"
    up: "11 Mbps"
  provider-b:
    type: http
    url: "http://example.com/b"
proxy-groups:
  - name: auto
    type: select
    use:
      - provider-b
    include-all-providers: true
`), &config)
	if err != nil {
		t.Fatalf("yaml unmarshal failed: %v", err)
	}
	if len(config.ProxyProviderOrder) != 2 || config.ProxyProviderOrder[0] != "provider-a" {
		t.Fatalf("provider order = %v", config.ProxyProviderOrder)
	}
	providers := selectClashProxyProviders(&config)
	gotNames := make([]string, 0, len(providers))
	for _, provider := range providers {
		gotNames = append(gotNames, provider.Name)
	}
	wantNames := []string{"provider-a", "provider-b"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("selected providers = %v, want %v", gotNames, wantNames)
	}
}

func TestClashConfigProviderInlineProxyBandwidth(t *testing.T) {
	var config ClashConfig
	err := yaml.Unmarshal([]byte(`
proxy-providers:
  inline:
    type: http
    proxies:
      - name: inline-node
        type: hysteria2
        server: example.com
        port: 443
        up: "11 Mbps"
        down: "22 Mbps"
proxy-groups:
  - name: auto
    type: select
    use: [inline]
`), &config)
	if err != nil {
		t.Fatalf("yaml unmarshal failed: %v", err)
	}
	if err := expandClashProxyProviders(context.Background(), http.DefaultClient, "http://example.com/sub", &config, "SubLinkPro"); err != nil {
		t.Fatalf("expand inline provider failed: %v", err)
	}
	if len(config.Proxies) != 1 || int(config.Proxies[0].Up) != 11 || int(config.Proxies[0].Down) != 22 {
		t.Fatalf("unexpected proxies: %#v", config.Proxies)
	}
}

func TestFetchClashProxyProviderFetchesReferencedHTTPProviderWithUserAgent(t *testing.T) {
	var gotUserAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserAgent = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`proxies:
  - name: provider-node
    type: trojan
    server: provider.example.com
    port: 443
    password: secret
`))
	}))
	defer server.Close()

	proxies, err := fetchClashProxyProvider(context.Background(), server.Client(), "remote-a", server.URL+"/remote-a", "SubLinkPro-Test")
	if err != nil {
		t.Fatalf("fetchClashProxyProvider failed: %v", err)
	}
	if len(proxies) != 1 || proxies[0].Name != "provider-node" {
		t.Fatalf("proxies = %#v", proxies)
	}
	if gotUserAgent != "SubLinkPro-Test" {
		t.Fatalf("provider User-Agent = %q, want SubLinkPro-Test", gotUserAgent)
	}
}

func TestFetchClashProxyProviderFallsBackToUriSubscription(t *testing.T) {
	link := protocol.EncodeSSURL(protocol.Ss{
		Name:   "uri-node",
		Server: "edge.example.com",
		Port:   443,
		Param:  protocol.Param{Cipher: "aes-128-gcm", Password: "fixture"},
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(link + "\n"))
	}))
	defer server.Close()

	proxies, err := fetchClashProxyProvider(context.Background(), server.Client(), "fallback", server.URL+"/provider", "")
	if err != nil {
		t.Fatalf("fetchClashProxyProvider fallback failed: %v", err)
	}
	if len(proxies) != 1 || proxies[0].Name != "uri-node" {
		t.Fatalf("proxies = %#v", proxies)
	}
}

func TestFetchClashProxyProviderRejectsInvalidURLScheme(t *testing.T) {
	_, err := fetchClashProxyProvider(context.Background(), http.DefaultClient, "bad-scheme", "ftp://example.com/provider.yaml", "")
	if err == nil {
		t.Fatal("expected invalid scheme error, got nil")
	}
	if !strings.Contains(err.Error(), "不受支持") {
		t.Fatalf("invalid scheme error = %q, want unsupported scheme message", err.Error())
	}
}

func TestFetchClashProxyProviderRejectsInvalidRedirectScheme(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "ftp://example.com/provider.yaml", http.StatusFound)
	}))
	defer server.Close()

	_, err := fetchClashProxyProvider(context.Background(), server.Client(), "bad-redirect-scheme", server.URL+"/provider", "")
	if err == nil {
		t.Fatal("expected invalid redirect scheme error, got nil")
	}
	if !strings.Contains(err.Error(), "ftp") || !strings.Contains(err.Error(), "不受支持") {
		t.Fatalf("invalid redirect scheme error = %q, want unsupported ftp scheme message", err.Error())
	}
}

func TestExpandClashProxyProvidersKeepsPartialResultsAndReportsError(t *testing.T) {
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`proxies:
  - name: good-provider-node
    type: trojan
    server: provider.example.com
    port: 443
    password: secret
`))
	}))
	defer okServer.Close()
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream failure", http.StatusBadGateway)
	}))
	defer badServer.Close()

	var config ClashConfig
	err := yaml.Unmarshal([]byte(`
proxy-providers:
  good:
    type: http
    url: "`+okServer.URL+`/provider"
  bad:
    type: http
    url: "`+badServer.URL+`/provider"
proxy-groups:
  - name: auto
    type: select
    include-all-providers: true
`), &config)
	if err != nil {
		t.Fatalf("yaml unmarshal failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	providers := selectClashProxyProviders(&config)
	if len(providers) != 2 {
		t.Fatalf("selected providers = %d, want 2", len(providers))
	}

	err = expandClashProxyProviders(ctx, okServer.Client(), okServer.URL+"/root", &config, "")
	if err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("expand error = %v, want bad provider reported", err)
	}
	if len(config.Proxies) != 1 || config.Proxies[0].Name != "good-provider-node" {
		t.Fatalf("partial proxies = %#v", config.Proxies)
	}
}

func TestParseClashConfigDataExpandsProvidersOnly(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`proxies:
  - name: only-provider-node
    type: trojan
    server: provider.example.com
    port: 443
    password: secret
`))
	}))
	defer providerServer.Close()

	data := []byte(`proxy-providers:
  remote:
    type: http
    url: "` + providerServer.URL + `/provider"
proxy-groups:
  - name: auto
    type: select
    use: [remote]
`)
	config, errYaml, providerErr := parseClashConfigData(context.Background(), providerServer.Client(), "http://subscription.example.com/root", data, "")
	if errYaml != nil {
		t.Fatalf("unexpected yaml error: %v", errYaml)
	}
	if providerErr != nil {
		t.Fatalf("unexpected provider error: %v", providerErr)
	}
	if len(config.Proxies) != 1 || config.Proxies[0].Name != "only-provider-node" {
		t.Fatalf("proxies = %#v", config.Proxies)
	}
}

func TestParseClashConfigDataMergesTopLevelProxiesAndProviders(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`proxies:
  - name: provider-real-node
    type: trojan
    server: provider.example.com
    port: 443
    password: secret
`))
	}))
	defer providerServer.Close()

	data := []byte(`proxies:
  - name: 剩余流量提示
    type: ss
    server: info.example.com
    port: 443
    cipher: aes-128-gcm
    password: info
proxy-providers:
  remote:
    type: http
    url: "` + providerServer.URL + `/provider"
proxy-groups:
  - name: auto
    type: select
    use: [remote]
`)
	config, errYaml, providerErr := parseClashConfigData(context.Background(), providerServer.Client(), "http://subscription.example.com/root", data, "")
	if errYaml != nil || providerErr != nil {
		t.Fatalf("unexpected errors: yaml=%v provider=%v", errYaml, providerErr)
	}
	if len(config.Proxies) != 2 || config.Proxies[0].Name != "剩余流量提示" || config.Proxies[1].Name != "provider-real-node" {
		t.Fatalf("mixed proxies = %#v", config.Proxies)
	}
}

func TestFetchClashProxyProviderStopsExcessiveRedirects(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+"/loop", http.StatusFound)
	}))
	defer server.Close()

	_, err := fetchClashProxyProvider(context.Background(), server.Client(), "loop", server.URL+"/loop", "SubLinkPro")
	if err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("expected 10 redirects error, got %v", err)
	}
}
