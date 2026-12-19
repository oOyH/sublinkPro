package protocol

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestEncodeClashSkipsInvalidSNIAndCleansReferences(t *testing.T) {
	tempDir := t.TempDir()
	templatePath := filepath.Join(tempDir, "template.yaml")
	template := `mode: rule
proxies: []
proxy-groups:
  - name: Proxy
    type: select
    proxies:
      - Auto
      - __ALL_PROXIES__
  - name: Auto
    type: url-test
    url: http://www.gstatic.com/generate_204
    interval: 300
    proxies:
      - __ALL_PROXIES__
  - name: Fixed-Mixed
    type: select
    proxies:
      - Bad-HY2
      - Good-HY2
  - name: Fixed-Only-Bad
    type: select
    proxies:
      - Bad-HY2
  - name: Fixed-Only-Dependent
    type: select
    proxies:
      - Via-Bad
      - Via-Via-Bad
  - name: Empty
    type: select
    proxies: []
rules:
  - MATCH,Proxy
`
	if err := os.WriteFile(templatePath, []byte(template), 0o600); err != nil {
		t.Fatalf("write template: %v", err)
	}
	hy2 := func(name, host, sni string) string {
		return EncodeHY2URL(HY2{Name: name, Host: host, Port: 443, Password: "secret", Sni: sni})
	}
	badSNI := "https://t.me/wangcai2\xc3\xb0\x9f\x87\xc3\xb0\x9f\x87"
	urls := []Urls{
		{Url: hy2("Good-HY2", "good.example.com", "example.com")},
		{Url: hy2("Bad-HY2", "bad.example.com", badSNI)},
		{Url: hy2("Via-Bad", "via.example.com", "example.com"), DialerProxyName: "Bad-HY2"},
		{Url: hy2("Via-Via-Bad", "via2.example.com", "example.com"), DialerProxyName: "Via-Bad"},
		{Url: hy2("Via-Good", "via3.example.com", "example.com"), DialerProxyName: "Good-HY2"},
	}
	data, err := EncodeClash(urls, OutputConfig{
		Clash: templatePath,
		Udp:   true,
		CustomProxyGroups: []CustomProxyGroup{
			{Name: "Chain-Mixed", Type: "select", Proxies: []string{"Bad-HY2", "Good-HY2"}},
			{Name: "Chain-Only-Bad", Type: "url-test", Proxies: []string{"Bad-HY2", "Via-Bad"}},
		},
	})
	if err != nil {
		t.Fatalf("EncodeClash failed: %v", err)
	}
	var out struct {
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(data, &out); err != nil {
		t.Fatalf("parse output: %v\n%s", err, data)
	}
	var names []string
	for _, p := range out.Proxies {
		names = append(names, p["name"].(string))
	}
	if strings.Join(names, ",") != "Good-HY2,Via-Good" {
		t.Fatalf("exported proxies = %v, want [Good-HY2 Via-Good]", names)
	}
	groups := map[string]string{}
	for _, g := range out.Groups {
		groups[g.Name] = strings.Join(g.Proxies, ",")
	}
	want := map[string]string{
		"Proxy":                "Auto,Good-HY2,Via-Good",
		"Auto":                 "Good-HY2,Via-Good",
		"Fixed-Mixed":          "Good-HY2",
		"Fixed-Only-Bad":       "REJECT",
		"Fixed-Only-Dependent": "REJECT",
		"Empty":                "Good-HY2,Via-Good",
		"Chain-Mixed":          "Good-HY2",
		"Chain-Only-Bad":       "REJECT",
	}
	for name, members := range want {
		if groups[name] != members {
			t.Fatalf("group %s = %q, want %q", name, groups[name], members)
		}
	}
}
