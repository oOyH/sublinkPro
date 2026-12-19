package node

import (
	"testing"

	"sublink/node/protocol"
)

func TestPlainSubscriptionLinksReportPartialParse(t *testing.T) {
	valid := protocol.EncodeSSURL(protocol.Ss{
		Name:   "valid-node",
		Server: "edge.example.com",
		Port:   443,
		Param:  protocol.Param{Cipher: "aes-128-gcm", Password: "fixture"},
	})
	proxies, incomplete := parsePlainSubscriptionLinkProxies([]byte("# comment line\n" + valid + "\nnot-a-valid-link\n"))
	if incomplete != true {
		t.Fatal("expected incomplete parse to be reported")
	}
	if len(proxies) != 1 || proxies[0].Name != "valid-node" {
		t.Fatalf("parsed proxies = %#v", proxies)
	}
	proxies, incomplete = parsePlainSubscriptionLinkProxies([]byte("# comment\n" + valid + "\n"))
	if incomplete {
		t.Fatal("comments and valid links should not mark parse incomplete")
	}
	if len(proxies) != 1 {
		t.Fatalf("parsed proxies = %#v", proxies)
	}
}
