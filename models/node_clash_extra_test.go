package models

import (
	"strings"
	"testing"

	"sublink/node/protocol"
)

func TestNormalizeStoredNodeLinkKeepsClashExtraInContentHash(t *testing.T) {
	link := protocol.EncodeSSURL(protocol.Ss{
		Name:   "extra-node",
		Server: "edge.example.com",
		Port:   443,
		Param:  protocol.Param{Cipher: "aes-128-gcm", Password: "fixture"},
	})
	extra := "smux:\n    enabled: true\n"
	expectedProxy, err := protocol.LinkToProxy(protocol.Urls{Url: link, ClashExtra: extra}, protocol.OutputConfig{})
	if err != nil {
		t.Fatalf("build expected proxy: %v", err)
	}
	expectedHash := protocol.GenerateProxyContentHash(expectedProxy)
	withoutExtra, err := protocol.LinkToProxy(protocol.Urls{Url: link}, protocol.OutputConfig{})
	if err != nil {
		t.Fatalf("build plain proxy: %v", err)
	}
	if expectedHash == "" || expectedHash == protocol.GenerateProxyContentHash(withoutExtra) {
		t.Fatal("test fixture must produce a different hash when ClashExtra is preserved")
	}

	node := Node{Link: link, ClashExtra: extra}
	NormalizeNodeForImport(&node)

	if node.ContentHash != expectedHash {
		t.Fatalf("ContentHash = %q, want %q (hash must include persisted ClashExtra)", node.ContentHash, expectedHash)
	}
	if node.ClashExtra != extra {
		t.Fatalf("ClashExtra changed during normalization: %q", node.ClashExtra)
	}
}

func TestNormalizeStoredNodeLinkPreservesDNSStyleECHForXHTTP(t *testing.T) {
	link := protocol.EncodeVLESSURL(protocol.VLESS{
		Name:   "xhttp-ech",
		Uuid:   "12345678-1234-1234-1234-123456789abc",
		Server: "example.com",
		Port:   443,
		Query: protocol.VLESSQuery{
			Security: "tls",
			Type:     "xhttp",
			Sni:      "example.com",
			Ech:      "encryptedsni.com+https://dns.alidns.com/dns-query",
		},
	})
	if !strings.Contains(link, "ech=") {
		t.Fatalf("test fixture link missing ECH: %s", link)
	}

	node := Node{Link: link}
	NormalizeNodeForImport(&node)

	decoded, err := protocol.DecodeVLESSURL(node.Link)
	if err != nil {
		t.Fatalf("decode normalized xhttp link: %v", err)
	}
	if decoded.Query.Ech != "encryptedsni.com+https://dns.alidns.com/dns-query" {
		t.Fatalf("normalized link lost ECH: %q", decoded.Query.Ech)
	}
	if node.ContentHash == "" || node.LinkHash == "" {
		t.Fatalf("derived fields not refreshed: contentHash=%q linkHash=%q", node.ContentHash, node.LinkHash)
	}
}
