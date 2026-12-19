package protocol

import (
	"strings"
	"testing"
)

func TestBuildSSSurgeLineNormalizesAliasesAndRejectsUnsupportedCipher(t *testing.T) {
	aliasLink := EncodeSSURL(Ss{
		Name:   "SS-Alias",
		Server: "edge.example.com",
		Port:   443,
		Param:  Param{Cipher: "aead_aes_256_gcm", Password: "secret"},
	})
	line, name, err := buildSSSurgeLine(aliasLink, OutputConfig{Udp: true})
	if err != nil {
		t.Fatalf("expected alias cipher to succeed, got %v", err)
	}
	if name != "SS-Alias" || !strings.Contains(line, "encrypt-method=aes-256-gcm") {
		t.Fatalf("unexpected Surge SS line: %s", line)
	}

	unsupportedLink := EncodeSSURL(Ss{
		Name:   "SS-Bad",
		Server: "edge.example.com",
		Port:   443,
		Param:  Param{Cipher: "2022-blake3-chacha20-poly1305", Password: "secret"},
	})
	if _, _, err := buildSSSurgeLine(unsupportedLink, OutputConfig{}); err == nil {
		t.Fatal("expected unsupported Surge SS cipher to return error")
	}
}

func TestBuildHY2SurgeLineExportsPortHoppingAndValidatesMainPort(t *testing.T) {
	link := EncodeHY2URL(HY2{
		Name:     "HY2-Hop",
		Host:     "edge.example.com",
		Port:     0,
		Password: "secret",
		Sni:      "example.com",
		MPort:    "20000-20010,30000/40000-40005",
	})
	line, _, err := buildHY2SurgeLine(link, OutputConfig{})
	if err != nil {
		t.Fatalf("buildHY2SurgeLine failed: %v", err)
	}
	if !strings.Contains(line, "edge.example.com, 20000,") {
		t.Fatalf("invalid main port 0 should fallback to first mport bound 20000, got: %s", line)
	}
	if !strings.Contains(line, "port-hopping=20000-20010;30000;40000-40005") {
		t.Fatalf("expected normalized Surge port-hopping, got: %s", line)
	}

	badHopLink := EncodeHY2URL(HY2{
		Name:     "HY2-BadHop",
		Host:     "edge.example.com",
		Port:     443,
		Password: "secret",
		MPort:    "50000-40000",
	})
	badLine, _, err := buildHY2SurgeLine(badHopLink, OutputConfig{})
	if err != nil {
		t.Fatalf("buildHY2SurgeLine failed: %v", err)
	}
	if strings.Contains(badLine, "port-hopping=") {
		t.Fatalf("descending mport range must not emit invalid port-hopping: %s", badLine)
	}
}

func TestBuildVLESSSurgeLineSupportsRealityWSXHTTPAndRejectsUnsupported(t *testing.T) {
	realityLink := EncodeVLESSURL(VLESS{
		Name:   "VLESS-Reality",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "edge.example.com",
		Port:   443,
		Query: VLESSQuery{
			Security: "reality",
			Type:     "tcp",
			Flow:     "xtls-rprx-vision",
			Sni:      "www.apple.com",
			Pbk:      "public-key-value",
			Sid:      "abcd",
		},
	})
	line, name, err := buildVLESSSurgeLine(realityLink, OutputConfig{})
	if err != nil {
		t.Fatalf("Surge VLESS reality failed: %v", err)
	}
	if name != "VLESS-Reality" || !strings.Contains(line, "vless, edge.example.com, 443") ||
		!strings.Contains(line, "reality-public-key=public-key-value") || !strings.Contains(line, "flow=xtls-rprx-vision") {
		t.Fatalf("unexpected Surge VLESS line: %s", line)
	}

	xhttpLink := EncodeVLESSURL(VLESS{
		Name:   "VLESS-XHTTP",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "edge.example.com",
		Port:   443,
		Query: VLESSQuery{
			Security: "tls",
			Type:     "xhttp",
			Path:     "/xhttp",
			Host:     "cdn.example.com",
			Mode:     "auto",
			Extra:    `{"xPaddingBytes":"100-200","xmux":{"maxConcurrency":"4"}}`,
		},
	})
	xhttpLine, _, err := buildVLESSSurgeLine(xhttpLink, OutputConfig{})
	if err != nil {
		t.Fatalf("Surge VLESS xhttp failed: %v", err)
	}
	if !strings.Contains(xhttpLine, "xhttp=true") || !strings.Contains(xhttpLine, "xhttp-padding-bytes=100-200") || !strings.Contains(xhttpLine, "xhttp-xmux-max-concurrency=4") {
		t.Fatalf("unexpected Surge VLESS XHTTP line: %s", xhttpLine)
	}

	// ECH 在 Surge 中不支持，应明确拒绝而不是静默忽略
	echLink := EncodeVLESSURL(VLESS{
		Name:   "VLESS-ECH",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "edge.example.com",
		Port:   443,
		Query:  VLESSQuery{Security: "tls", Type: "ws", Ech: "BASE64_ECH"},
	})
	if _, _, err := buildVLESSSurgeLine(echLink, OutputConfig{}); err == nil {
		t.Fatal("expected Surge VLESS with ECH to return error")
	}
}
