package protocol

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const retainedClashProxyYAML = `name: HK-CMHK-CF-02
type: vless
server: edge.example.com
port: 443
udp: true
uuid: 12345678-1234-1234-1234-123456789abc
packet-encoding: xudp
tls: true
servername: cdn.example.com
client-fingerprint: chrome
skip-cert-verify: false
network: ws
ws-opts:
  path: /websocket
  headers:
    Host: cdn.example.com
  v2ray-http-upgrade: true
smux:
  enabled: true
  protocol: h2mux
  max-connections: 4
future-mihomo-option:
  enabled: false
  retries: 3
  labels: [alpha, beta]
`

func TestClashExtraRetainsUnknownFieldsRoundTrip(t *testing.T) {
	var proxy Proxy
	if err := yaml.Unmarshal([]byte(retainedClashProxyYAML), &proxy); err != nil {
		t.Fatalf("parse proxy: %v", err)
	}
	extra, err := EncodeClashExtra(proxy)
	if err != nil {
		t.Fatalf("encode extra: %v", err)
	}
	if extra == "" {
		t.Fatal("unknown Clash fields were not retained")
	}
	if strings.Contains(extra, "uuid") || strings.Contains(extra, "ws-opts") {
		t.Fatalf("modeled fields leaked into retained extra: %s", extra)
	}

	templatePath := filepath.Join(t.TempDir(), "clash-extra-template.yaml")
	if err := os.WriteFile(templatePath, []byte("proxies: []\nproxy-groups: []\n"), 0o600); err != nil {
		t.Fatalf("write template: %v", err)
	}
	link := EncodeSSURL(Ss{
		Name:   "HK-CMHK-CF-02",
		Server: "edge.example.com",
		Port:   443,
		Param:  Param{Cipher: "aes-128-gcm", Password: "fixture"},
	})
	output, err := EncodeClash([]Urls{{Url: link, ClashExtra: extra}}, OutputConfig{Clash: templatePath})
	if err != nil {
		t.Fatalf("encode clash: %v", err)
	}
	var exported map[string]any
	if err := yaml.Unmarshal(output, &exported); err != nil {
		t.Fatalf("parse exported YAML: %v", err)
	}
	proxies, ok := exported["proxies"].([]any)
	if !ok || len(proxies) != 1 {
		t.Fatalf("exported proxies = %#v", exported["proxies"])
	}
	exportedProxy, ok := proxies[0].(map[string]any)
	if !ok {
		t.Fatalf("exported proxy type = %T", proxies[0])
	}
	var original map[string]any
	if err := yaml.Unmarshal([]byte(retainedClashProxyYAML), &original); err != nil {
		t.Fatalf("parse original: %v", err)
	}
	for _, key := range []string{"smux", "future-mihomo-option"} {
		if !reflect.DeepEqual(exportedProxy[key], original[key]) {
			t.Fatalf("exported %s = %#v, want %#v", key, exportedProxy[key], original[key])
		}
	}
}

func TestClashExtraSupportsQuotedBooleansAndApplyClashExtra(t *testing.T) {
	const source = "name: quoted\ntype: hy2\nserver: edge.example.com\nport: 443\ntls: 'true'\nskip-cert-verify: \"false\"\nhop-interval: 45\nports: 20000-30000\n"
	var proxy Proxy
	if err := yaml.Unmarshal([]byte(source), &proxy); err != nil {
		t.Fatalf("parse proxy: %v", err)
	}
	if !proxy.Tls || proxy.Skip_cert_verify {
		t.Fatalf("quoted booleans decoded incorrectly: tls=%v skip=%v", proxy.Tls, proxy.Skip_cert_verify)
	}
	if proxy.HopInterval != 45 || proxy.Ports != "20000-30000" {
		t.Fatalf("modeled HY2 fields decoded incorrectly: hop=%d ports=%q", proxy.HopInterval, proxy.Ports)
	}
	extra, err := EncodeClashExtra(proxy)
	if err != nil || extra != "" {
		t.Fatalf("modeled fields should not be retained: extra=%q err=%v", extra, err)
	}

	restored := Proxy{Name: "restored", Type: "hy2", Server: "edge.example.com", Port: 443}
	if err := ApplyClashExtra(&restored, "hop-interval: 60\nports: 30000-40000\n"); err != nil {
		t.Fatalf("apply extra: %v", err)
	}
	if restored.HopInterval != 60 || restored.Ports != "30000-40000" {
		t.Fatalf("ApplyClashExtra did not restore HY2 fields: hop=%d ports=%q", restored.HopInterval, restored.Ports)
	}
}

func TestGenerateProxyContentHashIgnoresClashExtraPositionsButKeepsValues(t *testing.T) {
	const fields = "name: same\ntype: ss\nserver: edge.example.com\nport: 443\ncipher: aes-128-gcm\npassword: fixture\n"
	parse := func(source string) Proxy {
		var proxy Proxy
		if err := yaml.Unmarshal([]byte(source), &proxy); err != nil {
			t.Fatalf("parse proxy: %v", err)
		}
		return proxy
	}
	plain := parse(fields)
	first := parse(fields + "extra-option: {alpha: 1, beta: [first, second]}\n")
	formatted := parse("\n# moved\n" + fields + "extra-option:\n  beta: ['first', 'second']\n  alpha: 1 # same\n")
	changed := parse(fields + "extra-option: {alpha: 2, beta: [first, second]}\n")
	if GenerateProxyContentHash(plain) == GenerateProxyContentHash(first) {
		t.Fatal("retained Clash fields did not affect content hash")
	}
	if GenerateProxyContentHash(first) != GenerateProxyContentHash(formatted) {
		t.Fatal("YAML layout affected content hash")
	}
	if GenerateProxyContentHash(first) == GenerateProxyContentHash(changed) {
		t.Fatal("changed retained value did not affect content hash")
	}
}

func TestClashExtraExpandsYAMLAnchorsAndMergesSafely(t *testing.T) {
	const doc = `
x-smux: &common_smux
  enabled: true
  protocol: h2mux
x-base: &common_base
  smux: *common_smux
  custom-flag: from-base
  udp: true
proxies:
  - <<: *common_base
    name: Anchor-Node
    type: ss
    server: edge.example.com
    port: 443
    cipher: aes-128-gcm
    password: secret
    custom-flag: overridden
`
	var parsed struct {
		Proxies []Proxy `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	if len(parsed.Proxies) != 1 {
		t.Fatalf("proxies len = %d, want 1", len(parsed.Proxies))
	}
	proxy := parsed.Proxies[0]
	extra, err := EncodeClashExtra(proxy)
	if err != nil {
		t.Fatalf("EncodeClashExtra failed: %v", err)
	}
	if strings.Contains(extra, "<<") || strings.Contains(extra, "*common") {
		t.Fatalf("detached ClashExtra must not contain merge key or dangling alias:\n%s", extra)
	}
	if !strings.Contains(extra, "custom-flag: overridden") || !strings.Contains(extra, "protocol: h2mux") {
		t.Fatalf("expected merged/overridden extra fields, got:\n%s", extra)
	}
	// ApplyClashExtra 不应覆写已建模且非零的字段
	restored := Proxy{Name: "restored", Type: "hy2", Server: "edge.example.com", Port: 443, HopInterval: 45, Ports: "10000-20000"}
	if err := ApplyClashExtra(&restored, "hop-interval: 60\nports: 30000-40000\n"); err != nil {
		t.Fatalf("ApplyClashExtra failed: %v", err)
	}
	if restored.HopInterval != 45 || restored.Ports != "10000-20000" {
		t.Fatalf("ApplyClashExtra overwrote modeled values: hop=%d ports=%q", restored.HopInterval, restored.Ports)
	}
}
