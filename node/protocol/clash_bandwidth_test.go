package protocol

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestProxyBandwidthYAMLUnmarshal(t *testing.T) {
	tests := []struct {
		name     string
		yamlDoc  string
		wantUp   int
		wantDown int
		wantErr  string
	}{
		{name: "integer", yamlDoc: "up: 30\n", wantUp: 30},
		{name: "bare string", yamlDoc: "up: \"30\"\n", wantUp: 30},
		{name: "provider bare string pair", yamlDoc: "up: \"500\"\ndown: \"1000\"\n", wantUp: 500, wantDown: 1000},
		{name: "mbps string", yamlDoc: "up: \"30 Mbps\"\n", wantUp: 30},
		{name: "MBps byte rate", yamlDoc: "up: \"10 MBps\"\n", wantUp: 80},
		{name: "gbps string", yamlDoc: "up: \"2 Gbps\"\n", wantUp: 2000},
		{name: "exact kbps to mbps", yamlDoc: "up: \"2000 Kbps\"\n", wantUp: 2},
		{name: "lossy kbps rejected", yamlDoc: "up: \"500 Kbps\"\n", wantErr: "Kbps"},
		{name: "lossy bps rejected", yamlDoc: "up: \"500 bps\"\n", wantErr: "bps"},
		{name: "invalid suffix", yamlDoc: "up: \"30 bananas\"\n", wantErr: "无法解析带宽值"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var proxy Proxy
			err := yaml.Unmarshal([]byte(tt.yamlDoc), &proxy)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("yaml.Unmarshal error = %v, want contains %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("yaml.Unmarshal failed: %v", err)
			}
			if got := int(proxy.Up); got != tt.wantUp {
				t.Fatalf("proxy.Up = %d, want %d", got, tt.wantUp)
			}
			if tt.wantDown != 0 {
				if got := int(proxy.Down); got != tt.wantDown {
					t.Fatalf("proxy.Down = %d, want %d", got, tt.wantDown)
				}
			}
		})
	}
}
