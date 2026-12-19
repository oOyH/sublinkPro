package utils

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/metacubex/mihomo/constant"
)

type panickingDialProxy struct {
	constant.Proxy
}

func (p panickingDialProxy) DialContext(context.Context, *constant.Metadata) (constant.Conn, error) {
	panic("simulated mihomo dial panic")
}

func (p panickingDialProxy) Close() error {
	return nil
}

func TestNewHTTPClientWithAdapterRecoversDialPanic(t *testing.T) {
	client := NewHTTPClientWithAdapter(panickingDialProxy{}, 2*time.Second, nil)
	defer CloseHTTPClient(client)

	_, err := client.Get("http://example.invalid/ping")
	if err == nil {
		t.Fatal("expected dial panic to be converted into error")
	}
	if !strings.Contains(err.Error(), "panic in proxy DialContext") {
		t.Fatalf("unexpected error: %v", err)
	}
}
