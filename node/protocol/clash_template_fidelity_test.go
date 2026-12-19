package protocol

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestEncodeClashPreservesCommentsOrderAndFlowStyle(t *testing.T) {
	tempDir := t.TempDir()
	templatePath := filepath.Join(tempDir, "clash-fidelity-comments-template.yaml")
	template := `# Clash template
mixed-port: 7890
dns:
  nameserver-policy:
    "+.z.example": ["system",  "223.5.5.5"] # DNS list
    "+.a.example": ['system']
    "+.linux.do": "https://example.com/query-dns"
proxies: null # generated proxies
proxy-groups:
  - type: select
    name: Select
    proxies:
      - "DIRECT" # built-in choice
      - __ALL_PROXIES__ # subscription nodes
      - 'Node 1' # same name, original member
      # - 'REJECT'
    hidden: false
rules:
  # - DOMAIN,a.example,DIRECT
  - MATCH,Select  # default
`
	if err := os.WriteFile(templatePath, []byte(template), 0o600); err != nil {
		t.Fatalf("write template: %v", err)
	}
	var urls []Urls
	for _, name := range []string{"Node 1", "Node 2"} {
		urls = append(urls, Urls{Url: EncodeSSURL(Ss{
			Name:   name,
			Server: "example.com",
			Port:   8388,
			Param:  Param{Cipher: "aes-256-gcm", Password: "secret"},
		})})
	}
	data, err := EncodeClash(urls, OutputConfig{Clash: templatePath})
	if err != nil {
		t.Fatalf("EncodeClash: %v", err)
	}
	output := string(data)
	for _, part := range []string{
		"# Clash template", "mixed-port:", "dns:", "nameserver-policy:",
		"\"+.z.example\": [\"system\", \"223.5.5.5\"] # DNS list",
		"\"+.a.example\": ['system']", "\"+.linux.do\":", "proxies: # generated proxies",
		"name: Node 1", "name: Node 2", "proxy-groups:", "type: select", "name: Select",
		"\"DIRECT\" # built-in choice", "Node 1 # subscription nodes", "Node 2",
		"'Node 1' # same name, original member", "# - 'REJECT'", "hidden: false", "rules:",
		"# - DOMAIN,a.example,DIRECT", "MATCH,Select # default",
	} {
		assertContains(t, "Clash template fidelity", output, part)
		index := strings.Index(output, part)
		if index < 0 {
			return
		}
		output = output[index+len(part):]
	}

	flowPath := filepath.Join(tempDir, "clash-fidelity-flow-template.yaml")
	flowTemplate := `proxies: [] # generated proxies
proxy-groups: [{name: Client, type: select, proxies: ["DIRECT", __ALL_PROXIES__, 'REJECT']}] # inline
# original rule
rules: ['MATCH,Client']
`
	if err := os.WriteFile(flowPath, []byte(flowTemplate), 0o600); err != nil {
		t.Fatalf("write flow template: %v", err)
	}
	flowData, err := EncodeClash([]Urls{{Url: EncodeSSURL(Ss{
		Name:   "Node 1",
		Server: "example.com",
		Port:   8388,
		Param:  Param{Cipher: "aes-256-gcm", Password: "secret"},
	})}}, OutputConfig{
		Clash:             flowPath,
		CustomProxyGroups: []CustomProxyGroup{{Name: "Chain", Type: "select", Proxies: []string{"Node 1"}}},
	})
	if err != nil {
		t.Fatalf("EncodeClash flow: %v", err)
	}
	flowOutput := string(flowData)
	assertContains(t, "empty proxies comment", flowOutput, "proxies: # generated proxies\n  - name: Node 1")
	assertContains(t, "inline group list", flowOutput, "proxies: [\"DIRECT\", Node 1, 'REJECT']")
	assertContains(t, "inline rule comment", flowOutput, "# original rule\nrules: ['MATCH,Client']")
	assertContains(t, "custom group", flowOutput, "name: Chain")
	var config map[string]interface{}
	if err := yaml.Unmarshal(flowData, &config); err != nil {
		t.Fatalf("parse flow output: %v", err)
	}
	rawGroups, ok := config["proxy-groups"].([]interface{})
	if !ok || len(rawGroups) != 2 {
		t.Fatalf("proxy-groups = %#v", config["proxy-groups"])
	}
	customGroup, ok := rawGroups[1].(map[string]interface{})
	if !ok || customGroup["name"] != "Chain" {
		t.Fatalf("custom group = %#v", rawGroups[1])
	}
}

func TestDecodeClashPreservesCommentsLineEndingsAndEmptyTemplate(t *testing.T) {
	template := "# template\n# second line\nmode: rule\ndns:\n  # optional DNS\n  # fallback:\n  #   - 223.5.5.5\n  enable: false # disabled\nproxies: []\nproxy-groups:\n  - name: manual\n    type: select\n    proxies:\n      - __ALL_PROXIES__ # local nodes\nrules: [MATCH,DIRECT]\n"
	var outputs []string
	for _, ending := range []struct{ name, text string }{
		{"lf", template},
		{"crlf", strings.ReplaceAll(template, "\n", "\r\n")},
	} {
		path := filepath.Join(t.TempDir(), "clash-fidelity-"+ending.name+".yaml")
		if err := os.WriteFile(path, []byte(ending.text), 0o600); err != nil {
			t.Fatalf("write template: %v", err)
		}
		data, err := DecodeClash(nil, path)
		if err != nil {
			t.Fatalf("DecodeClash %s: %v", ending.name, err)
		}
		output := string(data)
		assertContains(t, "consecutive comments", output, "# template\n# second line\nmode: rule")
		assertContains(t, "comment lines in block", output, "  # optional DNS\n  # fallback:\n  #   - 223.5.5.5\n  enable: false # disabled")
		assertContains(t, "placeholder comment", output, "# local nodes")
		assertContains(t, "placeholder fallback", output, "- REJECT")
		outputs = append(outputs, output)
	}
	assertEqualString(t, "LF/CRLF output", outputs[0], outputs[1])

	emptyPath := filepath.Join(t.TempDir(), "clash-fidelity-empty.yaml")
	if err := os.WriteFile(emptyPath, []byte(""), 0o600); err != nil {
		t.Fatalf("write empty template: %v", err)
	}
	emptyData, err := DecodeClash(nil, emptyPath)
	if err != nil {
		t.Fatalf("DecodeClash empty: %v", err)
	}
	assertContains(t, "empty proxies", string(emptyData), "proxies: []")
	assertContains(t, "empty groups", string(emptyData), "proxy-groups: []")
}

func TestDecodeClashPreservesFilteredMemberComments(t *testing.T) {
	templatePath := filepath.Join(t.TempDir(), "clash-fidelity-filtered-template.yaml")
	template := `proxy-groups:
  - name: Partial
    type: select
    proxies:
      - Bad Node # filtered partial
      - "DIRECT" # built-in choice
  - name: Empty
    type: select
    proxies:
      - Bad Node # filtered all
`
	if err := os.WriteFile(templatePath, []byte(template), 0o600); err != nil {
		t.Fatalf("write template: %v", err)
	}
	data, err := decodeClash([]Proxy{{Name: "Good Node", Type: "ss", Server: "good.example.com", Port: 443}}, templatePath, map[string]bool{"Bad Node": true})
	if err != nil {
		t.Fatalf("decodeClash: %v", err)
	}
	output := string(data)
	assertContains(t, "valid member comment", output, `- "DIRECT" # built-in choice`)
	assertContains(t, "partial filtered comment", output, "# filtered partial")
	assertContains(t, "empty group fallback", output, "- REJECT")
	assertContains(t, "all filtered comment", output, "# filtered all")
	if strings.Contains(output, "Bad Node") {
		t.Fatalf("filtered node remains in group: %s", output)
	}
}
