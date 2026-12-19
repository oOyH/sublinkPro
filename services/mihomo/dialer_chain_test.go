package mihomo

import (
	"testing"

	"sublink/node/protocol"
)

func TestGetMihomoAdapterWithDialerChainBuildsAndClosesCleanly(t *testing.T) {
	entryLink := protocol.EncodeSSURL(protocol.Ss{
		Name:   "entry",
		Server: "127.0.0.1",
		Port:   18388,
		Param:  protocol.Param{Cipher: "aes-128-gcm", Password: "secret"},
	})
	midLink := protocol.EncodeSocks5URL(protocol.Socks5{
		Name:   "mid",
		Server: "127.0.0.1",
		Port:   11080,
	})
	targetLink := protocol.EncodeSocks5URL(protocol.Socks5{
		Name:   "landing",
		Server: "127.0.0.1",
		Port:   11081,
	})

	proxyAdapter, err := GetMihomoAdapterWithDialerChain(targetLink, []string{entryLink, midLink})
	if err != nil {
		t.Fatalf("GetMihomoAdapterWithDialerChain failed: %v", err)
	}
	chained, ok := proxyAdapter.(*ownedChainedProxy)
	if !ok {
		t.Fatalf("expected *ownedChainedProxy, got %T", proxyAdapter)
	}
	if len(chained.dialers) != 2 {
		t.Fatalf("dialers len = %d, want 2", len(chained.dialers))
	}
	if err := proxyAdapter.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	// Close 应幂等
	if err := proxyAdapter.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}
