package protocol

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// 基线回归：VLESS REALITY 的 support-x25519mlkem768 必须能经由 URI 往返保留。
func TestVLESSRealitySupportX25519MLKEM768URLRoundTrip(t *testing.T) {
	link := "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=reality&pbk=test-key&sid=01234567&support-x25519mlkem768=true#reality"
	decoded, err := DecodeVLESSURL(link)
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	encoded := EncodeVLESSURL(decoded)
	if !strings.Contains(encoded, "support-x25519mlkem768=true") {
		t.Fatalf("编码结果丢失 support-x25519mlkem768: %s", encoded)
	}
}

func TestVLESSRealityOptionalFieldsYAMLRoundTrip(t *testing.T) {
	for _, state := range []string{"true", "false", `"true"`, `"false"`, "1", "0"} {
		want := state == "true" || state == "1" || state == `"true"`
		name := fmt.Sprintf("state_%v", want)
		if strings.HasPrefix(state, `"`) {
			name += "_quoted"
		}
		t.Run(name, func(t *testing.T) {
			source := "name: reality\ntype: vless\nserver: example.com\nport: 443\nuuid: 12345678-1234-1234-1234-123456789abc\n" +
				"tls: true\nservername: example.com\nclient-fingerprint: chrome\nreality-opts:\n" +
				"  public-key: test-key\n  short-id: '01234567'\n  spider-x: /spider\n  mldsa65-verify: verify-key\n" +
				"  support-x25519mlkem768: " + state + "\n"
			var original Proxy
			if err := yaml.Unmarshal([]byte(source), &original); err != nil {
				t.Fatalf("YAML 解析失败: %v", err)
			}

			vless := ConvertProxyToVless(original)
			if vless.Query.SupportX25519MLKEM768 == nil {
				t.Fatal("SupportX25519MLKEM768 不应为空")
			}
			if *vless.Query.SupportX25519MLKEM768 != want {
				t.Fatalf("SupportX25519MLKEM768 = %v, want %v", *vless.Query.SupportX25519MLKEM768, want)
			}
			assertEqualString(t, "SpiderX", "/spider", vless.Query.SpiderX)
			assertEqualString(t, "Mldsa65Verify", "verify-key", vless.Query.Mldsa65Verify)

			encoded := EncodeVLESSURL(vless)
			parsedURL, err := url.Parse(encoded)
			if err != nil {
				t.Fatalf("解析编码结果失败: %v", err)
			}
			wantString := "false"
			if want {
				wantString = "true"
			}
			assertEqualString(t, "URI support-x25519mlkem768", wantString, parsedURL.Query().Get("support-x25519mlkem768"))
			assertEqualString(t, "URI spx", "/spider", parsedURL.Query().Get("spx"))
			assertEqualString(t, "URI pqv", "verify-key", parsedURL.Query().Get("pqv"))

			rebuilt, err := buildVLESSProxy(Urls{Url: encoded}, OutputConfig{})
			if err != nil {
				t.Fatalf("buildVLESSProxy 失败: %v", err)
			}
			if got, ok := rebuilt.Reality_opts["support-x25519mlkem768"].(bool); !ok || got != want {
				t.Fatalf("rebuilt support-x25519mlkem768 = %#v, want %v", rebuilt.Reality_opts["support-x25519mlkem768"], want)
			}
			assertEqualString(t, "rebuilt spider-x", "/spider", rebuilt.Reality_opts["spider-x"].(string))
			assertEqualString(t, "rebuilt mldsa65-verify", "verify-key", rebuilt.Reality_opts["mldsa65-verify"].(string))

			output, err := yaml.Marshal(rebuilt)
			if err != nil {
				t.Fatalf("YAML 输出失败: %v", err)
			}
			if !strings.Contains(string(output), "support-x25519mlkem768: "+wantString) {
				t.Fatalf("YAML 输出缺失 support-x25519mlkem768: %s", output)
			}
		})
	}
}

func TestVLESSRealityMLKEMURLValues(t *testing.T) {
	for _, state := range []string{"true", "false", "1", "0", "", "invalid"} {
		t.Run("value_"+state, func(t *testing.T) {
			link := "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=reality&support-x25519mlkem768=" + state
			decoded, err := DecodeVLESSURL(link)
			if err != nil {
				t.Fatalf("解码失败: %v", err)
			}
			wantPresent := state != "" && state != "invalid"
			if (decoded.Query.SupportX25519MLKEM768 != nil) != wantPresent {
				t.Fatalf("optional bool = %v, wantPresent=%v", decoded.Query.SupportX25519MLKEM768, wantPresent)
			}
			if wantPresent {
				want := state == "true" || state == "1"
				if *decoded.Query.SupportX25519MLKEM768 != want {
					t.Fatalf("optional bool = %v, want %v", *decoded.Query.SupportX25519MLKEM768, want)
				}
			}

			for _, security := range []string{"tls", "none"} {
				proxy, err := buildVLESSProxy(Urls{Url: strings.Replace(link, "security=reality", "security="+security, 1)}, OutputConfig{})
				if err != nil {
					t.Fatalf("buildVLESSProxy 失败: %v", err)
				}
				if len(proxy.Reality_opts) != 0 {
					t.Fatalf("%s 不应生成 reality-opts: %#v", security, proxy.Reality_opts)
				}
			}
		})
	}
}

func TestVLESSRealityMLKEMRawEditing(t *testing.T) {
	const field = "Query.SupportX25519MLKEM768"
	link := "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=reality"
	for _, state := range []string{`true`, `false`, `"true"`, `"false"`, `""`, `null`} {
		t.Run("state_"+state, func(t *testing.T) {
			updated, err := UpdateNodeLinkFields(link, `{"`+field+`":`+state+`}`)
			if err != nil {
				t.Fatalf("UpdateNodeLinkFields 失败: %v", err)
			}
			parsed, err := ParseNodeLink(updated)
			if err != nil {
				t.Fatalf("ParseNodeLink 失败: %v", err)
			}
			want := strings.Trim(state, `"`)
			if state == "null" {
				want = ""
			}
			got, ok := parsed.Fields[field]
			gotString, isString := got.(string)
			if !ok || !isString || gotString != want {
				t.Fatalf("raw %s = %#v, exists=%v, want string %q", field, got, ok, want)
			}

			decoded, err := DecodeVLESSURL(updated)
			if err != nil {
				t.Fatalf("DecodeVLESSURL 失败: %v", err)
			}
			if want == "" {
				if decoded.Query.SupportX25519MLKEM768 != nil {
					t.Fatalf("空值应解析为 nil，实际 %v", *decoded.Query.SupportX25519MLKEM768)
				}
				if got := GetProtocolFieldValue(decoded, field); got != "" {
					t.Fatalf("空值 GetProtocolFieldValue = %q", got)
				}
			} else if decoded.Query.SupportX25519MLKEM768 == nil || fmt.Sprintf("%v", *decoded.Query.SupportX25519MLKEM768) != want {
				t.Fatalf("SupportX25519MLKEM768 = %v, want %s", decoded.Query.SupportX25519MLKEM768, want)
			} else if got := GetProtocolFieldValue(decoded, field); got != want {
				t.Fatalf("GetProtocolFieldValue = %q, want %q", got, want)
			}

			rawMeta := GetProtocolMeta("vless")
			if rawMeta == nil {
				t.Fatal("VLESS 协议元数据缺失")
			}
			found := false
			for _, meta := range rawMeta.Fields {
				if meta.Name != field {
					continue
				}
				found = true
				assertEqualString(t, "FieldMeta.Type", "string", meta.Type)
				assertEqualString(t, "FieldMeta.Group", "tls", meta.Group)
				if len(meta.Options) != 2 || meta.Options[0] != "true" || meta.Options[1] != "false" {
					t.Fatalf("FieldMeta.Options = %#v, want [true false]", meta.Options)
				}
				break
			}
			if !found {
				t.Fatalf("协议元数据缺少字段 %s", field)
			}
		})
	}
}

func TestTrojanRealityOptionalFieldsRoundTrip(t *testing.T) {
	original := Trojan{
		Name:     "trojan-reality",
		Password: "secret",
		Hostname: "example.com",
		Port:     443,
		Query: TrojanQuery{
			Security:      "reality",
			Sni:           "example.com",
			Fp:            "chrome",
			Pbk:           "public-key",
			Sid:           "01234567",
			SpiderX:       "/spider",
			Mldsa65Verify: "verify-key",
		},
	}
	encoded := EncodeTrojanURL(original)
	decoded, err := DecodeTrojanURL(encoded)
	if err != nil {
		t.Fatalf("DecodeTrojanURL 失败: %v", err)
	}
	assertEqualString(t, "Security", "reality", decoded.Query.Security)
	assertEqualString(t, "Pbk", "public-key", decoded.Query.Pbk)
	assertEqualString(t, "Sid", "01234567", decoded.Query.Sid)
	assertEqualString(t, "SpiderX", "/spider", decoded.Query.SpiderX)
	assertEqualString(t, "Mldsa65Verify", "verify-key", decoded.Query.Mldsa65Verify)

	proxy, err := buildTrojanProxy(Urls{Url: encoded}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildTrojanProxy 失败: %v", err)
	}
	assertEqualString(t, "Proxy public-key", "public-key", proxy.Reality_opts["public-key"].(string))
	assertEqualString(t, "Proxy short-id", "01234567", proxy.Reality_opts["short-id"].(string))
	assertEqualString(t, "Proxy spider-x", "/spider", proxy.Reality_opts["spider-x"].(string))
	assertEqualString(t, "Proxy mldsa65-verify", "verify-key", proxy.Reality_opts["mldsa65-verify"].(string))

	converted := ConvertProxyToTrojan(proxy)
	assertEqualString(t, "Converted Security", "reality", converted.Query.Security)
	assertEqualString(t, "Converted SpiderX", "/spider", converted.Query.SpiderX)
	assertEqualString(t, "Converted Mldsa65Verify", "verify-key", converted.Query.Mldsa65Verify)

	tlsProxy, err := buildTrojanProxy(Urls{Url: "trojan://secret@example.com:443?security=tls&sni=example.com#tls"}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildTrojanProxy tls 失败: %v", err)
	}
	if len(tlsProxy.Reality_opts) != 0 {
		t.Fatalf("普通 TLS Trojan 不应生成 reality-opts: %#v", tlsProxy.Reality_opts)
	}

	if _, _, err := buildTrojanSurgeLine(encoded, OutputConfig{}); err == nil {
		t.Fatal("Surge 不应静默导出 Trojan REALITY")
	}
}

// 基线回归：XHTTP 上下行分离的 download-settings.reality-opts.support-x25519mlkem768 必须双向保留。
func TestVLESSXHTTPDownloadRealitySupportX25519MLKEM768RoundTrip(t *testing.T) {
	const extra = `{"downloadSettings":{"realityOpts":{"publicKey":"dl-key","shortId":"0123","supportX25519MLKEM768":true,"custom-extension":"keep"}}}`
	link := "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=reality&pbk=outer-key&sid=abcd&type=xhttp&extra=" + urlQueryEscape(extra) + "#xhttp"
	proxy, err := buildVLESSProxy(Urls{Url: link}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildVLESSProxy 失败: %v", err)
	}
	downloadSettings, ok := proxy.XHTTP_opts["download-settings"].(map[string]interface{})
	if !ok {
		t.Fatalf("download-settings 缺失: %#v", proxy.XHTTP_opts)
	}
	realityOpts, ok := downloadSettings["reality-opts"].(map[string]interface{})
	if !ok {
		t.Fatalf("download-settings.reality-opts 缺失: %#v", downloadSettings)
	}
	if value, exists := realityOpts["support-x25519mlkem768"]; !exists || value != true {
		t.Fatalf("download-settings.reality-opts.support-x25519mlkem768 = %#v, exists=%v", value, exists)
	}
	if value, exists := realityOpts["custom-extension"]; !exists || value != "keep" {
		t.Fatalf("未知的 reality-opts 扩展字段被丢失: %#v", realityOpts)
	}

	out, err := yaml.Marshal(proxy)
	if err != nil {
		t.Fatalf("YAML 序列化失败: %v", err)
	}
	if !strings.Contains(string(out), "support-x25519mlkem768: true") {
		t.Fatalf("YAML 输出缺失 support-x25519mlkem768: %s", out)
	}

	vless := ConvertProxyToVless(proxy)
	var rawExtra map[string]interface{}
	if err := json.Unmarshal([]byte(vless.Query.Extra), &rawExtra); err != nil {
		t.Fatalf("extra 解析失败: %v", err)
	}
	rawDownload, ok := rawExtra["downloadSettings"].(map[string]interface{})
	if !ok {
		t.Fatalf("extra.downloadSettings 缺失: %#v", rawExtra)
	}
	rawReality, ok := rawDownload["realityOpts"].(map[string]interface{})
	if !ok {
		t.Fatalf("extra.downloadSettings.realityOpts 缺失: %#v", rawDownload)
	}
	if value, exists := rawReality["supportX25519MLKEM768"]; !exists || value != true {
		t.Fatalf("extra.downloadSettings.realityOpts.supportX25519MLKEM768 = %#v, exists=%v", value, exists)
	}
}

func TestVLESSXHTTPDownloadRealityOptionalFieldsFromClashMap(t *testing.T) {
	proxy := Proxy{
		Name:    "xhttp-reality-download",
		Type:    "vless",
		Server:  "example.com",
		Port:    443,
		Uuid:    "12345678-1234-1234-1234-123456789abc",
		Network: "xhttp",
		Tls:     true,
		Reality_opts: map[string]interface{}{
			"public-key":             "outer-key",
			"short-id":               "abcd",
			"support-x25519mlkem768": true,
		},
		XHTTP_opts: map[string]interface{}{
			"path": "/upload",
			"host": "cdn.example.com",
			"download-settings": map[string]interface{}{
				"path": "/download",
				"reality-opts": map[string]interface{}{
					"public-key":             "dl-key",
					"short-id":               "0123",
					"support-x25519mlkem768": true,
					"mldsa65-verify":         "dl-verify",
					"custom-extension":       "keep",
				},
			},
		},
	}

	vless := ConvertProxyToVless(proxy)
	if vless.Query.SupportX25519MLKEM768 == nil || !*vless.Query.SupportX25519MLKEM768 {
		t.Fatalf("顶层 support-x25519mlkem768 未保留: %v", vless.Query.SupportX25519MLKEM768)
	}
	var rawExtra map[string]interface{}
	if err := json.Unmarshal([]byte(vless.Query.Extra), &rawExtra); err != nil {
		t.Fatalf("extra 解析失败: %v", err)
	}
	download := rawExtra["downloadSettings"].(map[string]interface{})
	reality := download["realityOpts"].(map[string]interface{})
	if value, ok := reality["supportX25519MLKEM768"].(bool); !ok || !value {
		t.Fatalf("extra supportX25519MLKEM768 未保留: %#v", reality)
	}
	assertEqualString(t, "extra mldsa65Verify", "dl-verify", reality["mldsa65Verify"].(string))
	assertEqualString(t, "extra custom-extension", "keep", reality["custom-extension"].(string))

	rebuilt, err := buildVLESSProxy(Urls{Url: EncodeVLESSURL(vless)}, OutputConfig{})
	if err != nil {
		t.Fatalf("buildVLESSProxy 失败: %v", err)
	}
	nested := rebuilt.XHTTP_opts["download-settings"].(map[string]interface{})["reality-opts"].(map[string]interface{})
	if value, ok := nested["support-x25519mlkem768"].(bool); !ok || !value {
		t.Fatalf("重建后嵌套 support-x25519mlkem768 缺失: %#v", nested)
	}
	assertEqualString(t, "rebuild mldsa65-verify", "dl-verify", nested["mldsa65-verify"].(string))
	assertEqualString(t, "rebuild custom-extension", "keep", nested["custom-extension"].(string))
}

func urlQueryEscape(value string) string {
	var b strings.Builder
	const isUnreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.~"
	for i := 0; i < len(value); i++ {
		c := value[i]
		if strings.IndexByte(isUnreserved, c) >= 0 {
			b.WriteByte(c)
		} else {
			const hex = "0123456789ABCDEF"
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}
