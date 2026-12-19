package protocol

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sublink/utils"
)

func init() {
	base := newProtocolSpec("vless", []string{"vless://"}, "VLESS", "#7b1fa2", "V", VLESS{}, "Name", DecodeVLESSURL, EncodeVLESSURL, func(v VLESS) LinkIdentity {
		return buildIdentity("vless", v.Name, v.Server, utils.GetPortString(v.Port))
	},
		FieldMeta{Name: "Name", Label: "节点名称", Type: "string", Group: "basic", Placeholder: "例如：日本-01"},
		FieldMeta{Name: "Server", Label: "服务器地址", Type: "string", Group: "basic", Placeholder: "example.com"},
		FieldMeta{Name: "Port", Label: "端口", Type: "int", Group: "basic", Placeholder: "443"},
		FieldMeta{Name: "Uuid", Label: "UUID", Type: "string", Group: "auth", Placeholder: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"},
		FieldMeta{Name: "Query.Flow", Label: "Flow", Type: "string", Group: "auth", Advanced: true},
		FieldMeta{Name: "Query.Security", Label: "安全类型", Type: "string", Group: "tls", Options: []string{"none", "tls", "reality"}},
		FieldMeta{Name: "Query.Sni", Label: "SNI", Type: "string", Group: "tls", Placeholder: "server.example.com"},
		FieldMeta{Name: "Query.Ech", Label: "ECH", Type: "string", Group: "tls", Advanced: true, Placeholder: "example.com+https://1.1.1.1/dns-query"},
		FieldMeta{Name: "Query.Alpn", Label: "ALPN", Type: "string", Group: "tls", Multiline: true, Advanced: true},
		FieldMeta{Name: "Query.Fp", Label: "指纹", Type: "string", Group: "tls", Advanced: true},
		FieldMeta{Name: "Query.Fingerprint", Label: "证书指纹", Type: "string", Group: "tls", Advanced: true},
		FieldMeta{Name: "Query.Sid", Label: "Short ID", Type: "string", Group: "tls", Advanced: true},
		FieldMeta{Name: "Query.SupportX25519MLKEM768", Label: "Support X25519MLKEM768", Type: "string", Group: "tls", Advanced: true, Options: []string{"true", "false"}},
		FieldMeta{Name: "Query.Pbk", Label: "Public Key", Type: "string", Group: "tls", Advanced: true},
		FieldMeta{Name: "Query.SpiderX", Label: "SpiderX", Type: "string", Group: "tls", Advanced: true},
		FieldMeta{Name: "Query.Mldsa65Verify", Label: "ML-DSA-65 Verify", Type: "string", Group: "tls", Advanced: true, Multiline: true},
		FieldMeta{Name: "Query.AllowInsecure", Label: "跳过证书校验", Type: "int", Group: "tls", Advanced: true, Options: []string{"0", "1"}},
		FieldMeta{Name: "Query.Type", Label: "Network", Type: "string", Group: "transport", Options: []string{"tcp", "ws", "grpc", "http", "h2", "xhttp", "quic"}},
		FieldMeta{Name: "Query.Path", Label: "路径", Type: "string", Group: "transport", Placeholder: "/ws"},
		FieldMeta{Name: "Query.Host", Label: "Host", Type: "string", Group: "transport", Placeholder: "cdn.example.com"},
		FieldMeta{Name: "Query.Headers", Label: "WS Headers", Type: "string", Group: "transport", Multiline: true, Advanced: true},
		FieldMeta{Name: "Query.HeaderType", Label: "Header Type", Type: "string", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.ServiceName", Label: "gRPC Service Name", Type: "string", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.Mode", Label: "gRPC Mode", Type: "string", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.Extra", Label: "XHTTP Extra", Type: "string", Group: "transport", Multiline: true, Advanced: true},
		FieldMeta{Name: "Query.Encryption", Label: "Encryption", Type: "string", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.PacketEncoding", Label: "Packet Encoding", Type: "string", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.MaxEarlyData", Label: "Early Data", Type: "int", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.EarlyDataHeader", Label: "Early Data Header", Type: "string", Group: "transport", Advanced: true},
		FieldMeta{Name: "Query.HttpUpgrade", Label: "HTTP Upgrade", Type: "int", Group: "transport", Advanced: true, Options: []string{"0", "1"}},
		FieldMeta{Name: "Query.HttpUpgradeFastOpen", Label: "HTTP Upgrade Fast Open", Type: "int", Group: "transport", Advanced: true, Options: []string{"0", "1"}},
		FieldMeta{Name: "Query.Method", Label: "HTTP Method", Type: "string", Group: "transport", Advanced: true},
	)
	MustRegisterProtocol(newProxySurgeProtocolSpec(base, buildVLESSProxy, func(proxy Proxy) bool {
		return proxyTypeMatches(proxy, "vless")
	}, ConvertProxyToVless, EncodeVLESSURL, buildVLESSSurgeLine))
}

var vlessXHTTPRealityOptsPreservedEmptyStringPaths = map[string]struct{}{
	"public-key": {},
	"short-id":   {},
	"spider-x":   {},
}

var vlessXHTTPRealityFieldMappings = []vlessXHTTPFieldMapping{
	{Normalized: "public-key", ExtraKeys: []string{"publicKey", "public-key"}, BuildKey: "publicKey"},
	{Normalized: "short-id", ExtraKeys: []string{"shortId", "short-id"}, BuildKey: "shortId"},
	{Normalized: "spider-x", ExtraKeys: []string{"spiderX", "spider-x"}, BuildKey: "spiderX"},
	{Normalized: "support-x25519mlkem768", ExtraKeys: []string{"supportX25519MLKEM768", "support-x25519mlkem768"}, BuildKey: "supportX25519MLKEM768"},
	{Normalized: "mldsa65-verify", ExtraKeys: []string{"mldsa65Verify", "mldsa65-verify"}, BuildKey: "mldsa65Verify"},
}

type vlessXHTTPFieldMapping struct {
	Normalized string
	ExtraKeys  []string
	BuildKey   string
}

// A single mapping keeps YAML imports and VLESS URL exports symmetric.
type vlessXHTTPField struct {
	extra    string
	alias    string
	children map[string]vlessXHTTPField
	reality  bool
}

var vlessXHTTPReuseFields = map[string]vlessXHTTPField{
	"max-concurrency":     {extra: "maxConcurrency"},
	"max-connections":     {extra: "maxConnections"},
	"c-max-reuse-times":   {extra: "cMaxReuseTimes"},
	"h-max-request-times": {extra: "hMaxRequestTimes"},
	"h-max-reusable-secs": {extra: "hMaxReusableSecs"},
	"h-keep-alive-period": {extra: "hKeepAlivePeriod"},
}

var vlessXHTTPFields = map[string]vlessXHTTPField{
	"headers":                  {},
	"no-grpc-header":           {extra: "noGRPCHeader"},
	"x-padding-bytes":          {extra: "xPaddingBytes"},
	"x-padding-obfs-mode":      {extra: "xPaddingObfsMode"},
	"x-padding-key":            {extra: "xPaddingKey"},
	"x-padding-header":         {extra: "xPaddingHeader"},
	"x-padding-placement":      {extra: "xPaddingPlacement"},
	"x-padding-method":         {extra: "xPaddingMethod"},
	"uplink-http-method":       {extra: "uplinkHTTPMethod"},
	"session-placement":        {extra: "sessionIDPlacement", alias: "sessionPlacement"},
	"session-key":              {extra: "sessionIDKey", alias: "sessionKey"},
	"session-table":            {extra: "sessionIDTable"},
	"session-length":           {extra: "sessionIDLength"},
	"seq-placement":            {extra: "seqPlacement"},
	"seq-key":                  {extra: "seqKey"},
	"uplink-data-placement":    {extra: "uplinkDataPlacement"},
	"uplink-data-key":          {extra: "uplinkDataKey"},
	"uplink-chunk-size":        {extra: "uplinkChunkSize"},
	"sc-max-each-post-bytes":   {extra: "scMaxEachPostBytes"},
	"sc-min-posts-interval-ms": {extra: "scMinPostsIntervalMs"},
	"reuse-settings":           {extra: "xmux", alias: "reuseSettings", children: vlessXHTTPReuseFields},
	"download-settings": {extra: "downloadSettings", children: map[string]vlessXHTTPField{
		"path":               {},
		"host":               {},
		"headers":            {},
		"reuse-settings":     {extra: "xmux", alias: "reuseSettings", children: vlessXHTTPReuseFields},
		"server":             {},
		"port":               {},
		"tls":                {},
		"alpn":               {},
		"shadow-tls-opts":    {extra: "shadowTLSOpts"},
		"restls-opts":        {extra: "restlsOpts"},
		"jls-opts":           {extra: "jlsOpts"},
		"reality-opts":       {extra: "realityOpts", reality: true},
		"skip-cert-verify":   {extra: "skipCertVerify"},
		"name-cert-verify":   {extra: "nameCertVerify"},
		"fingerprint":        {},
		"certificate":        {},
		"private-key":        {extra: "privateKey"},
		"servername":         {alias: "serverName"},
		"client-fingerprint": {extra: "clientFingerprint"},
		// Retain these options in links generated by earlier SublinkPro versions.
		"no-grpc-header":           {extra: "noGRPCHeader"},
		"x-padding-bytes":          {extra: "xPaddingBytes"},
		"x-padding-obfs-mode":      {extra: "xPaddingObfsMode"},
		"x-padding-key":            {extra: "xPaddingKey"},
		"x-padding-header":         {extra: "xPaddingHeader"},
		"x-padding-placement":      {extra: "xPaddingPlacement"},
		"x-padding-method":         {extra: "xPaddingMethod"},
		"uplink-http-method":       {extra: "uplinkHTTPMethod"},
		"session-placement":        {extra: "sessionIDPlacement", alias: "sessionPlacement"},
		"session-key":              {extra: "sessionIDKey", alias: "sessionKey"},
		"session-table":            {extra: "sessionIDTable"},
		"session-length":           {extra: "sessionIDLength"},
		"seq-placement":            {extra: "seqPlacement"},
		"seq-key":                  {extra: "seqKey"},
		"uplink-data-placement":    {extra: "uplinkDataPlacement"},
		"uplink-data-key":          {extra: "uplinkDataKey"},
		"uplink-chunk-size":        {extra: "uplinkChunkSize"},
		"sc-max-each-post-bytes":   {extra: "scMaxEachPostBytes"},
		"sc-min-posts-interval-ms": {extra: "scMinPostsIntervalMs"},
		"ech-opts": {extra: "echOpts", children: map[string]vlessXHTTPField{
			"enable":            {},
			"config":            {},
			"query-server-name": {extra: "queryServerName", alias: "query-server-name"},
		}},
	}},
}

type VLESS struct {
	Name   string      `json:"name"`
	Uuid   string      `json:"uuid"`
	Server string      `json:"server"`
	Port   interface{} `json:"port"`
	Query  VLESSQuery  `json:"query"`
}
type VLESSQuery struct {
	// nil 表示沿用客户端默认行为；false 表示显式关闭该 REALITY 能力。
	SupportX25519MLKEM768 *bool    `json:"supportX25519MLKEM768,omitempty"`
	Security              string   `json:"security"`
	Alpn                  []string `json:"alpn"`
	Sni                   string   `json:"sni"`
	Ech                   string   `json:"ech,omitempty"`
	Fp                    string   `json:"fp"`
	Fingerprint           string   `json:"fingerprint,omitempty"`
	Sid                   string   `json:"sid"`
	Pbk                   string   `json:"pbk"`
	SpiderX               string   `json:"spiderX,omitempty"`
	Mldsa65Verify         string   `json:"mldsa65Verify,omitempty"`
	Flow                  string   `json:"flow"`
	Encryption            string   `json:"encryption"`
	Type                  string   `json:"type"`
	HeaderType            string   `json:"headerType"`
	Path                  string   `json:"path"`
	Host                  string   `json:"host"`
	Headers               string   `json:"headers,omitempty"` // Host 以外的 WebSocket 请求头（JSON 字符串），如 User-Agent
	ServiceName           string   `json:"serviceName,omitempty"`
	Mode                  string   `json:"mode,omitempty"`
	Extra                 string   `json:"extra,omitempty"`
	AllowInsecure         int      `json:"allowInsecure,omitempty"` // 跳过证书验证
	// 新增：packet-encoding参数（xudp/packetaddr）
	PacketEncoding string `json:"packetEncoding,omitempty"`
	// 新增：ws传输层参数
	MaxEarlyData        int    `json:"maxEarlyData,omitempty"`        // Early Data首包长度阈值
	EarlyDataHeader     string `json:"earlyDataHeader,omitempty"`     // Early Data头名称
	HttpUpgrade         int    `json:"httpUpgrade,omitempty"`         // v2ray-http-upgrade (0/1)
	HttpUpgradeFastOpen int    `json:"httpUpgradeFastOpen,omitempty"` // v2ray-http-upgrade-fast-open (0/1)
	// 新增：http传输层参数
	Method string `json:"method,omitempty"` // HTTP请求方法
}

// buildVLESSProxy 将 VLESS 链接转换为 Clash Proxy，并根据传输层选择唯一一组传输配置输出。
// 输出阶段的证书校验、UDP 与前置代理配置会覆盖或补充链接中的原始字段。
func buildVLESSProxy(link Urls, config OutputConfig) (Proxy, error) {
	vless, err := DecodeVLESSURL(link.Url)
	if err != nil {
		return Proxy{}, err
	}
	if vless.Name == "" {
		vless.Name = fmt.Sprintf("%s:%s", vless.Server, utils.GetPortString(vless.Port))
	}
	wsOpts := map[string]interface{}{"path": vless.Query.Path, "headers": vlessWSHeaders(vless.Query.Headers, vless.Query.Host)}
	if vless.Query.MaxEarlyData > 0 {
		wsOpts["max-early-data"] = vless.Query.MaxEarlyData
	}
	if vless.Query.EarlyDataHeader != "" {
		wsOpts["early-data-header-name"] = vless.Query.EarlyDataHeader
	}
	if vless.Query.HttpUpgrade == 1 {
		wsOpts["v2ray-http-upgrade"] = true
	}
	if vless.Query.HttpUpgradeFastOpen == 1 {
		wsOpts["v2ray-http-upgrade-fast-open"] = true
	}
	h2Opts := map[string]interface{}{}
	if vless.Query.Host != "" {
		h2Opts["host"] = []string{vless.Query.Host}
	}
	if vless.Query.Path != "" {
		h2Opts["path"] = vless.Query.Path
	}
	httpOpts := map[string]interface{}{}
	if vless.Query.Method != "" {
		httpOpts["method"] = vless.Query.Method
	}
	if vless.Query.Path != "" {
		httpOpts["path"] = []string{vless.Query.Path}
	}
	if vless.Query.Host != "" {
		httpOpts["headers"] = map[string]interface{}{"Host": []string{vless.Query.Host}}
	}
	grpcOpts := map[string]interface{}{"grpc-service-name": vless.Query.ServiceName}
	if vless.Query.Mode != "" {
		grpcOpts["grpc-mode"] = vless.Query.Mode
	} else if vless.Query.ServiceName != "" {
		grpcOpts["grpc-mode"] = "gun"
	}
	xhttpOpts := buildVLESSXHTTPOpts(vless.Query)
	applyVLESSXHTTPSkipCertOverride(xhttpOpts, config.Cert)
	realityOpts := map[string]interface{}{"public-key": vless.Query.Pbk, "short-id": vless.Query.Sid}
	if vless.Query.Security == "reality" {
		realityOpts["spider-x"] = vless.Query.SpiderX
		realityOpts["mldsa65-verify"] = vless.Query.Mldsa65Verify
	}
	DeleteOpts(wsOpts)
	DeleteOpts(h2Opts)
	DeleteOpts(httpOpts)
	DeleteOpts(grpcOpts)
	DeleteOpts(realityOpts)
	if vless.Query.Security == "reality" && vless.Query.SupportX25519MLKEM768 != nil {
		realityOpts["support-x25519mlkem768"] = *vless.Query.SupportX25519MLKEM768
	}
	tls := vless.Query.Security != "" && vless.Query.Security != "none"
	skipCert := config.Cert || vless.Query.AllowInsecure == 1
	var finalWsOpts, finalH2Opts, finalHttpOpts, finalGrpcOpts, finalXHTTPOpts map[string]interface{}
	switch vless.Query.Type {
	case "ws":
		finalWsOpts = wsOpts
	case "h2":
		finalH2Opts = h2Opts
	case "http":
		finalHttpOpts = httpOpts
	case "grpc":
		finalGrpcOpts = grpcOpts
	case "xhttp":
		finalXHTTPOpts = xhttpOpts
	}
	echoOpts := buildVLESSECHOpts(vless.Query.Ech)
	return Proxy{Name: vless.Name, Type: "vless", Server: vless.Server, Port: FlexPort(utils.GetPortInt(vless.Port)), Servername: vless.Query.Sni, Uuid: vless.Uuid, Client_fingerprint: vless.Query.Fp, Fingerprint: vless.Query.Fingerprint, Network: vless.Query.Type, Flow: vless.Query.Flow, Alpn: vless.Query.Alpn, Encryption: vless.Query.Encryption, Packet_encoding: vless.Query.PacketEncoding, Ws_opts: finalWsOpts, H2_opts: finalH2Opts, Http_opts: finalHttpOpts, Grpc_opts: finalGrpcOpts, XHTTP_opts: finalXHTTPOpts, ECH_opts: echoOpts, Reality_opts: realityOpts, Udp: config.Udp, Skip_cert_verify: skipCert, Tls: tls, Dialer_proxy: link.DialerProxyName}, nil
}

// EncodeVLESSURL 将 VLESS 结构编码为 v2ray 常见的明文 URL 形式。
// 编码时会按当前字段状态选择性输出扩展参数，并在名称缺失时回退为 server:port。
func EncodeVLESSURL(v VLESS) string {
	u := url.URL{
		Scheme: "vless",
		User:   url.User(v.Uuid),
		Host:   formatURLHostPort(v.Server, utils.GetPortString(v.Port)),
	}
	q := u.Query()

	// 基本参数
	q.Set("encryption", v.Query.Encryption)
	q.Set("security", v.Query.Security)
	q.Set("type", v.Query.Type)

	// TLS相关参数
	q.Set("sni", v.Query.Sni)
	q.Set("ech", v.Query.Ech)
	q.Set("fp", v.Query.Fp)
	q.Set("pcs", v.Query.Fingerprint)
	if len(v.Query.Alpn) > 0 {
		q.Set("alpn", strings.Join(v.Query.Alpn, ","))
	}

	// Reality参数
	q.Set("pbk", v.Query.Pbk)
	q.Set("sid", v.Query.Sid)
	q.Set("spx", v.Query.SpiderX)
	q.Set("pqv", v.Query.Mldsa65Verify)
	if v.Query.SupportX25519MLKEM768 != nil {
		q.Set("support-x25519mlkem768", strconv.FormatBool(*v.Query.SupportX25519MLKEM768))
	}

	// VLESS特有参数
	q.Set("flow", v.Query.Flow)
	q.Set("headerType", v.Query.HeaderType)
	if v.Query.PacketEncoding != "" {
		q.Set("packetEncoding", v.Query.PacketEncoding)
	}

	// 传输层通用参数
	q.Set("path", v.Query.Path)
	q.Set("host", v.Query.Host)
	q.Set("headers", v.Query.Headers)

	// gRPC参数
	if v.Query.ServiceName != "" {
		q.Set("serviceName", v.Query.ServiceName)
	}
	if v.Query.Mode != "" {
		q.Set("mode", v.Query.Mode)
	}
	if v.Query.Extra != "" {
		q.Set("extra", v.Query.Extra)
	}

	// ws传输层参数
	if v.Query.MaxEarlyData > 0 {
		q.Set("ed", strconv.Itoa(v.Query.MaxEarlyData))
	}
	if v.Query.EarlyDataHeader != "" {
		q.Set("eh", v.Query.EarlyDataHeader)
	}
	// 保留 HTTP Upgrade 扩展，避免 Mihomo 配置经 VLESS URI 往返转换后退化为普通 WebSocket。
	if v.Query.HttpUpgrade == 1 {
		q.Set("httpUpgrade", "1")
	}
	if v.Query.HttpUpgradeFastOpen == 1 {
		q.Set("httpUpgradeFastOpen", "1")
	}

	// http传输层参数
	if v.Query.Method != "" {
		q.Set("method", v.Query.Method)
	}

	// 跳过证书验证
	if v.Query.AllowInsecure == 1 {
		q.Set("allowInsecure", "1")
	}

	// 检查query是否有空值，有的话删除
	for k, val := range q {
		if val[0] == "" {
			delete(q, k)
		}
	}
	u.RawQuery = q.Encode()

	// 如果没有name则用服务器加端口
	if v.Name == "" {
		u.Fragment = v.Server + ":" + utils.GetPortString(v.Port)
	} else {
		u.Fragment = v.Name
	}
	return u.String()
}

// DecodeVLESSURL 解析明文 VLESS URL，并兼容当前仓库支持的多类传输层扩展参数。
// 端口默认值会随 security 语义变化，且 packetEncoding 与 packet_encoding 两种写法都会被接受。
func DecodeVLESSURL(s string) (VLESS, error) {
	if !strings.HasPrefix(s, "vless://") {
		return VLESS{}, fmt.Errorf("非vless协议: %s", s)
	}

	// 直接解析URL（v2ray格式是明文URL，不需要base64解码）
	u, err := url.Parse(s)
	if err != nil {
		return VLESS{}, fmt.Errorf("url parse error: %v", err)
	}

	uuid := u.User.Username()
	if !utils.IsUUID(uuid) {
		utils.Error("❌节点解析错误：%v  【节点：%s】", "UUID格式错误", s)
		return VLESS{}, fmt.Errorf("uuid格式错误:%s", uuid)
	}

	// 处理服务器地址（支持IPv6格式[::1]）
	hostname := utils.UnwrapIPv6Host(u.Hostname())

	// 处理端口
	rawPort := u.Port()
	if rawPort == "" {
		security := u.Query().Get("security")
		if security == "none" || security == "" {
			rawPort = "80"
		} else {
			rawPort = "443"
		}
	}
	port, _ := strconv.Atoi(rawPort)

	// 解析基本参数
	encryption := u.Query().Get("encryption")
	security := u.Query().Get("security")
	types := u.Query().Get("type")
	flow := u.Query().Get("flow")
	headerType := u.Query().Get("headerType")
	pbk := u.Query().Get("pbk")
	sid := u.Query().Get("sid")
	spiderX := u.Query().Get("spx")
	mldsa65Verify := u.Query().Get("pqv")
	var supportX25519MLKEM768 *bool
	if value, err := strconv.ParseBool(u.Query().Get("support-x25519mlkem768")); err == nil {
		supportX25519MLKEM768 = &value
	}
	fp := u.Query().Get("fp")
	fingerprint := sanitizeCertificateFingerprint(u.Query().Get("pcs"))
	if fingerprint == "" {
		fingerprint = sanitizeCertificateFingerprint(u.Query().Get("hpkp"))
	}
	sni := u.Query().Get("sni")
	ech := u.Query().Get("ech")
	path := u.Query().Get("path")
	host := u.Query().Get("host")
	headers := u.Query().Get("headers")
	serviceName := u.Query().Get("serviceName")
	mode := u.Query().Get("mode")
	extra := u.Query().Get("extra")

	// 解析 alpn 参数（逗号分隔）
	alpns := u.Query().Get("alpn")
	var alpn []string
	if alpns != "" {
		alpn = strings.Split(alpns, ",")
	}

	// 解析 allowInsecure 参数
	allowInsecure := 0
	insecureStr := u.Query().Get("allowInsecure")
	if insecureStr == "1" || insecureStr == "true" {
		allowInsecure = 1
	}

	// 解析 packet-encoding 参数（packetEncoding 或 packet_encoding）
	packetEncoding := u.Query().Get("packetEncoding")
	if packetEncoding == "" {
		packetEncoding = u.Query().Get("packet_encoding")
	}

	// 解析 ws 传输层参数
	maxEarlyData := 0
	if ed := u.Query().Get("ed"); ed != "" {
		maxEarlyData, _ = strconv.Atoi(ed)
	}
	earlyDataHeader := u.Query().Get("eh")

	// 解析 v2ray-http-upgrade 参数
	httpUpgrade := 0
	if hup := u.Query().Get("httpUpgrade"); hup == "1" || hup == "true" {
		httpUpgrade = 1
	}
	httpUpgradeFastOpen := 0
	if hupfo := u.Query().Get("httpUpgradeFastOpen"); hupfo == "1" || hupfo == "true" {
		httpUpgradeFastOpen = 1
	}

	// 解析 http 传输层参数
	method := u.Query().Get("method")

	// 解析名称（URL fragment）
	name := u.Fragment
	if name == "" {
		name = hostname + ":" + rawPort
	}

	if utils.CheckEnvironment() {
		fmt.Println("uuid:", uuid)
		fmt.Println("hostname:", hostname)
		fmt.Println("port:", port)
		fmt.Println("encryption:", encryption)
		fmt.Println("security:", security)
		fmt.Println("type:", types)
		fmt.Println("flow:", flow)
		fmt.Println("headerType:", headerType)
		fmt.Println("pbk:", pbk)
		fmt.Println("sid:", sid)
		fmt.Println("fp:", fp)
		fmt.Println("fingerprint:", fingerprint)
		fmt.Println("alpn:", alpn)
		fmt.Println("sni:", sni)
		fmt.Println("ech:", ech)
		fmt.Println("path:", path)
		fmt.Println("host:", host)
		fmt.Println("serviceName:", serviceName)
		fmt.Println("mode:", mode)
		fmt.Println("packetEncoding:", packetEncoding)
		fmt.Println("maxEarlyData:", maxEarlyData)
		fmt.Println("earlyDataHeader:", earlyDataHeader)
		fmt.Println("httpUpgrade:", httpUpgrade)
		fmt.Println("method:", method)
		fmt.Println("name:", name)
	}

	return VLESS{
		Name:   name,
		Uuid:   uuid,
		Server: hostname,
		Port:   port,
		Query: VLESSQuery{
			SupportX25519MLKEM768: supportX25519MLKEM768,
			Security:              security,
			Alpn:                  alpn,
			Sni:                   sni,
			Ech:                   ech,
			Fp:                    fp,
			Fingerprint:           fingerprint,
			Sid:                   sid,
			Pbk:                   pbk,
			SpiderX:               spiderX,
			Mldsa65Verify:         mldsa65Verify,
			Flow:                  flow,
			Encryption:            encryption,
			Type:                  types,
			HeaderType:            headerType,
			Path:                  path,
			Host:                  host,
			Headers:               headers,
			ServiceName:           serviceName,
			Mode:                  mode,
			Extra:                 extra,
			AllowInsecure:         allowInsecure,
			PacketEncoding:        packetEncoding,
			MaxEarlyData:          maxEarlyData,
			EarlyDataHeader:       earlyDataHeader,
			HttpUpgrade:           httpUpgrade,
			HttpUpgradeFastOpen:   httpUpgradeFastOpen,
			Method:                method,
		},
	}, nil
}

// ConvertProxyToVless 将 Clash Proxy 还原为 VLESS 结构，用于重新生成分享链接。
// 该转换会按当前实现折叠多种 transport 配置来源，因此在部分字段上属于有损回写。
func ConvertProxyToVless(proxy Proxy) VLESS {
	vless := VLESS{
		Name:   proxy.Name,
		Uuid:   proxy.Uuid,
		Server: proxy.Server,
		Port:   int(proxy.Port),
		Query: VLESSQuery{
			Sni:            proxy.Servername,
			Ech:            buildVLESSECHQuery(proxy.ECH_opts),
			Fp:             proxy.Client_fingerprint,
			Fingerprint:    sanitizeCertificateFingerprint(proxy.Fingerprint),
			Flow:           proxy.Flow,
			Alpn:           proxy.Alpn,
			Type:           proxy.Network,
			Encryption:     proxy.Encryption,
			PacketEncoding: proxy.Packet_encoding,
		},
	}
	if vless.Query.Encryption == "" {
		vless.Query.Encryption = "none"
	}

	// 处理跳过证书验证
	if proxy.Skip_cert_verify {
		vless.Query.AllowInsecure = 1
	}

	// 处理 security 参数（TLS/Reality/none）
	if len(proxy.Reality_opts) > 0 {
		vless.Query.Security = "reality"
		if pbk, ok := proxy.Reality_opts["public-key"].(string); ok {
			vless.Query.Pbk = pbk
		}
		if sid, ok := proxy.Reality_opts["short-id"].(string); ok {
			vless.Query.Sid = sid
		}
		if spiderX, ok := proxy.Reality_opts["spider-x"].(string); ok {
			vless.Query.SpiderX = spiderX
		}
		if verify, ok := proxy.Reality_opts["mldsa65-verify"].(string); ok {
			vless.Query.Mldsa65Verify = verify
		}
		if value, exists := proxy.Reality_opts["support-x25519mlkem768"]; exists {
			vless.Query.SupportX25519MLKEM768 = parseOptionalBool(value)
		}
	} else if proxy.Tls {
		vless.Query.Security = "tls"
	} else {
		vless.Query.Security = "none"
	}

	// 处理 ws_opts
	if len(proxy.Ws_opts) > 0 {
		if path, ok := proxy.Ws_opts["path"].(string); ok {
			vless.Query.Path = path
		}
		headers := vlessHeadersFromValue(proxy.Ws_opts["headers"])
		vless.Query.Host, headers = vlessHostAndExtraHeaders(headers)
		if len(headers) > 0 {
			if encoded, err := json.Marshal(headers); err == nil {
				vless.Query.Headers = string(encoded)
			}
		}
		if ed, ok := proxy.Ws_opts["max-early-data"].(int); ok {
			vless.Query.MaxEarlyData = ed
		}
		if edh, ok := proxy.Ws_opts["early-data-header-name"].(string); ok {
			vless.Query.EarlyDataHeader = edh
		}
		if hup, ok := proxy.Ws_opts["v2ray-http-upgrade"].(bool); ok && hup {
			vless.Query.HttpUpgrade = 1
		}
		if hupfo, ok := proxy.Ws_opts["v2ray-http-upgrade-fast-open"].(bool); ok && hupfo {
			vless.Query.HttpUpgradeFastOpen = 1
		}
	}

	// 处理 h2_opts
	if len(proxy.H2_opts) > 0 {
		if path, ok := proxy.H2_opts["path"].(string); ok {
			vless.Query.Path = path
		}
		if hosts, ok := proxy.H2_opts["host"].([]string); ok && len(hosts) > 0 {
			vless.Query.Host = hosts[0]
		}
		if host, ok := proxy.H2_opts["host"].([]interface{}); ok && len(host) > 0 {
			if h, ok := host[0].(string); ok {
				vless.Query.Host = h
			}
		}
	}

	// 处理 http_opts
	if len(proxy.Http_opts) > 0 {
		if method, ok := proxy.Http_opts["method"].(string); ok {
			vless.Query.Method = method
		}
		if paths, ok := proxy.Http_opts["path"].([]string); ok && len(paths) > 0 {
			vless.Query.Path = paths[0]
		}
		if paths, ok := proxy.Http_opts["path"].([]interface{}); ok && len(paths) > 0 {
			if p, ok := paths[0].(string); ok {
				vless.Query.Path = p
			}
		}
		if headers, ok := proxy.Http_opts["headers"].(map[string]interface{}); ok {
			if hosts, ok := headers["Host"].([]interface{}); ok && len(hosts) > 0 {
				if h, ok := hosts[0].(string); ok {
					vless.Query.Host = h
				}
			}
		}
	}

	// 处理 grpc_opts
	if len(proxy.Grpc_opts) > 0 {
		if sn, ok := proxy.Grpc_opts["grpc-service-name"].(string); ok {
			vless.Query.ServiceName = sn
		}
		if mode, ok := proxy.Grpc_opts["grpc-mode"].(string); ok && mode == "multi" {
			vless.Query.Mode = "multi"
		}
	}

	if proxy.Network == "xhttp" {
		populateVLESSQueryFromXHTTPOpts(&vless.Query, proxy.XHTTP_opts)
	}

	return vless
}

func buildVLESSXHTTPOpts(query VLESSQuery) map[string]interface{} {
	xhttpOpts := map[string]interface{}{}
	if query.Path != "" {
		xhttpOpts["path"] = query.Path
	}
	if query.Host != "" {
		xhttpOpts["host"] = query.Host
	}
	if query.Mode != "" {
		xhttpOpts["mode"] = query.Mode
	}
	maps.Copy(xhttpOpts, parseVLESSXHTTPExtra(query.Extra))
	return xhttpOpts
}

func populateVLESSQueryFromXHTTPOpts(query *VLESSQuery, xhttpOpts map[string]interface{}) {
	if query == nil || len(xhttpOpts) == 0 {
		return
	}
	if path, ok := xhttpOpts["path"].(string); ok {
		query.Path = path
	}
	if host, ok := xhttpOpts["host"].(string); ok {
		query.Host = host
	}
	if mode, ok := xhttpOpts["mode"].(string); ok {
		query.Mode = mode
	}
	extra := buildVLESSXHTTPExtra(xhttpOpts)
	if extra != "" {
		query.Extra = extra
	}
}

func parseVLESSXHTTPExtra(extra string) map[string]interface{} {
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return nil
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(extra), &parsed); err != nil {
		return nil
	}
	return mapVLESSXHTTPFields(parsed, vlessXHTTPFields, true)
}

func buildVLESSECHOpts(ech string) map[string]interface{} {
	ech = strings.TrimSpace(ech)
	if ech == "" {
		return nil
	}
	opts := map[string]interface{}{"enable": true}
	if strings.Contains(ech, "://") {
		parts := strings.SplitN(ech, "+", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) != "" && !strings.Contains(parts[0], "://") {
			opts["query-server-name"] = strings.TrimSpace(parts[0])
		}
		DeleteOpts(opts)
		if len(opts) == 1 {
			return opts
		}
		return opts
	}
	opts["config"] = ech
	DeleteOpts(opts)
	if len(opts) == 0 {
		return nil
	}
	return opts
}

const defaultImportedECHResolver = "https://dns.alidns.com/dns-query"

func buildVLESSECHQuery(echOpts map[string]interface{}) string {
	if len(echOpts) == 0 {
		return ""
	}
	if config, ok := echOpts["config"].(string); ok {
		if trimmed := strings.TrimSpace(config); trimmed != "" {
			return trimmed
		}
	}
	enabled := true
	if rawEnabled, ok := echOpts["enable"].(bool); ok {
		enabled = rawEnabled
	}
	if !enabled {
		return ""
	}
	queryServerName, _ := echOpts["query-server-name"].(string)
	queryServerName = strings.TrimSpace(queryServerName)
	if queryServerName == "" {
		return ""
	}
	return queryServerName + "+" + defaultImportedECHResolver
}

func normalizeVLESSXHTTPMappedFields(source map[string]interface{}, mappings []vlessXHTTPFieldMapping) map[string]interface{} {
	if len(source) == 0 || len(mappings) == 0 {
		return nil
	}
	normalized := map[string]interface{}{}
	for _, mapping := range mappings {
		for _, key := range mapping.ExtraKeys {
			if value, ok := source[key]; ok {
				normalized[mapping.Normalized] = value
				break
			}
		}
	}
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

func buildVLESSXHTTPMappedFields(source map[string]interface{}, mappings []vlessXHTTPFieldMapping) map[string]interface{} {
	if len(source) == 0 || len(mappings) == 0 {
		return nil
	}
	extra := map[string]interface{}{}
	for _, mapping := range mappings {
		if value, ok := source[mapping.Normalized]; ok {
			extra[mapping.BuildKey] = value
		}
	}
	if len(extra) == 0 {
		return nil
	}
	return extra
}

func mapVLESSXHTTPFields(source map[string]interface{}, fields map[string]vlessXHTTPField, toClash bool) map[string]interface{} {
	mapped := make(map[string]interface{})
	for clash, field := range fields {
		extra := field.extra
		if extra == "" {
			extra = clash
		}
		input, output := clash, extra
		if toClash {
			input, output = extra, clash
		}
		value, exists := source[input]
		if !exists && toClash && field.alias != "" {
			value, exists = source[field.alias]
		}
		if !exists && toClash && clash != input {
			value, exists = source[clash]
		}
		if !exists || value == nil {
			continue
		}
		if clash == "headers" {
			headersMap, ok := value.(map[string]interface{})
			if !ok || len(headersMap) == 0 {
				continue
			}
		}
		if field.reality {
			children, ok := value.(map[string]interface{})
			if !ok {
				continue
			}
			var mappedChildren map[string]interface{}
			if toClash {
				mappedChildren = normalizeVLESSXHTTPRealityOpts(children)
			} else {
				mappedChildren = buildVLESSXHTTPExtraRealityOpts(children)
			}
			if len(mappedChildren) == 0 {
				continue
			}
			value = mappedChildren
		} else if field.children != nil {
			children, ok := value.(map[string]interface{})
			if !ok {
				continue
			}
			mappedChildren := mapVLESSXHTTPFields(children, field.children, toClash)
			if len(mappedChildren) == 0 {
				continue
			}
			value = mappedChildren
		} else if strVal, ok := value.(string); ok && strVal == "" {
			continue
		}
		// Explicit zero values (e.g. false / 0) can override inherited download options.
		mapped[output] = value
	}
	return mapped
}

func normalizeVLESSXHTTPRealityOpts(settings map[string]interface{}) map[string]interface{} {
	if len(settings) == 0 {
		return nil
	}
	normalized := normalizeVLESSXHTTPMappedFields(settings, vlessXHTTPRealityFieldMappings)
	if normalized == nil {
		normalized = map[string]interface{}{}
	}
	for key, value := range settings {
		if isVLESSXHTTPRealityKnownKey(key) {
			continue
		}
		normalized[key] = value
	}
	DeleteOptsWithPreservedEmptyStrings(normalized, vlessXHTTPRealityOptsPreservedEmptyStringPaths)
	if len(normalized) == 0 {
		return nil
	}
	return normalized
}

func isVLESSXHTTPRealityKnownKey(key string) bool {
	for _, mapping := range vlessXHTTPRealityFieldMappings {
		if key == mapping.Normalized {
			return true
		}
		for _, alias := range mapping.ExtraKeys {
			if key == alias {
				return true
			}
		}
	}
	return false
}

func buildVLESSXHTTPExtra(xhttpOpts map[string]interface{}) string {
	if len(xhttpOpts) == 0 {
		return ""
	}
	extra := mapVLESSXHTTPFields(xhttpOpts, vlessXHTTPFields, false)
	if len(extra) == 0 {
		return ""
	}
	encoded, err := json.Marshal(extra)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func buildVLESSXHTTPExtraRealityOpts(settings map[string]interface{}) map[string]interface{} {
	if len(settings) == 0 {
		return nil
	}
	extraSettings := buildVLESSXHTTPMappedFields(settings, vlessXHTTPRealityFieldMappings)
	if extraSettings == nil {
		extraSettings = map[string]interface{}{}
	}
	for key, value := range settings {
		if isVLESSXHTTPRealityKnownKey(key) {
			continue
		}
		extraSettings[key] = value
	}
	if len(extraSettings) == 0 {
		return nil
	}
	return extraSettings
}

func applyVLESSXHTTPSkipCertOverride(xhttpOpts map[string]interface{}, forceSkipCert bool) {
	if !forceSkipCert || len(xhttpOpts) == 0 {
		return
	}
	downloadSettings, ok := xhttpOpts["download-settings"].(map[string]interface{})
	if !ok {
		return
	}
	downloadSettings["skip-cert-verify"] = true
}

// parseOptionalBool 解析 REALITY 可选布尔值，兼容 YAML 布尔、带引号字符串以及 1/0 写法。
func parseOptionalBool(value interface{}) *bool {
	switch v := value.(type) {
	case bool:
		b := v
		return &b
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		parsed, err := strconv.ParseBool(trimmed)
		if err != nil {
			return nil
		}
		return &parsed
	case int:
		return optionalBoolFromInt(int64(v))
	case int64:
		return optionalBoolFromInt(v)
	case float64:
		if v == 1 {
			return optionalBoolFromInt(1)
		}
		if v == 0 {
			return optionalBoolFromInt(0)
		}
		return nil
	default:
		return nil
	}
}

func optionalBoolFromInt(value int64) *bool {
	if value != 0 && value != 1 {
		return nil
	}
	parsed := value == 1
	return &parsed
}

// vlessWSHeaders 将 JSON 字符串保存的额外请求头与 Host 合并为 Clash ws-opts.headers
func vlessWSHeaders(encoded, host string) map[string]interface{} {
	headers := map[string]interface{}{}
	if encoded != "" {
		if err := json.Unmarshal([]byte(encoded), &headers); err != nil || headers == nil {
			headers = map[string]interface{}{}
		}
	}
	if host != "" {
		for key := range headers {
			if strings.EqualFold(key, "host") {
				delete(headers, key)
			}
		}
		headers["Host"] = host
	}
	return headers
}

// vlessHeadersFromValue 将 Clash ws-opts.headers 统一转换为 map[string]interface{}
func vlessHeadersFromValue(value interface{}) map[string]interface{} {
	switch headers := value.(type) {
	case map[string]interface{}:
		return headers
	case map[string]string:
		converted := make(map[string]interface{}, len(headers))
		for key, header := range headers {
			converted[key] = header
		}
		return converted
	default:
		return nil
	}
}

// vlessHostAndExtraHeaders 拆分出 Host（大小写不敏感）与其余请求头
func vlessHostAndExtraHeaders(headers map[string]interface{}) (string, map[string]interface{}) {
	if len(headers) == 0 {
		return "", nil
	}
	host := ""
	extra := make(map[string]interface{}, len(headers))
	for key, value := range headers {
		if strings.EqualFold(key, "host") {
			if header, ok := value.(string); ok && header != "" && host == "" {
				host = header
				continue
			}
		}
		extra[key] = value
	}
	return host, extra
}

// buildVLESSSurgeLine targets Surge iOS 6 / Mac 6.12 and rejects settings
// that cannot be represented instead of silently changing the transport.
func buildVLESSSurgeLine(link string, config OutputConfig) (string, string, error) {
	v, err := DecodeVLESSURL(link)
	if err != nil {
		return "", "", err
	}
	q := v.Query
	u, err := url.Parse(link)
	if err != nil {
		return "", "", err
	}
	network := strings.ToLower(q.Type)
	security := strings.ToLower(q.Security)
	if security != "" && security != "none" && security != "tls" && security != "reality" {
		return "", "", fmt.Errorf("surge vless: unsupported security %q", security)
	}
	if q.Ech != "" || (q.HeaderType != "" && q.HeaderType != "none") {
		return "", "", fmt.Errorf("surge vless: ECH and TCP header obfuscation are unsupported")
	}
	switch network {
	case "", "tcp", "raw", "ws", "httpupgrade", "grpc", "xhttp", "splithttp":
	default:
		return "", "", fmt.Errorf("surge vless: unsupported transport %q", network)
	}
	ws := network == "ws" || network == "httpupgrade"
	if security == "reality" && (q.Pbk == "" || ws) {
		return "", "", fmt.Errorf("surge vless: REALITY requires a public key and RAW, gRPC or XHTTP")
	}
	if network == "grpc" && security != "tls" && security != "reality" {
		return "", "", fmt.Errorf("surge vless: gRPC requires TLS or REALITY")
	}
	if q.Flow != "" {
		if q.Flow != "xtls-rprx-vision" && q.Flow != "xtls-rprx-vision-udp443" {
			return "", "", fmt.Errorf("surge vless: unsupported flow %q", q.Flow)
		}
		encrypted := q.Encryption != "" && q.Encryption != "none"
		if network == "grpc" || (!encrypted && (ws || network == "xhttp" || network == "splithttp" || (security != "tls" && security != "reality"))) {
			return "", "", fmt.Errorf("surge vless: incompatible Vision transport or security")
		}
	}
	parts := []string{fmt.Sprintf("%s = vless, %s, %s", v.Name, replaceSurgeHost(v.Server, config), utils.GetPortString(v.Port))}
	add := func(key, value string) {
		if value != "" {
			parts = append(parts, key+"="+surgeVLESSValue(value))
		}
	}
	add("username", v.Uuid)
	add("flow", q.Flow)
	add("encryption", q.Encryption)
	add("sni", q.Sni)
	add("alpn", strings.Join(q.Alpn, ","))
	switch security {
	case "reality":
		add("reality-public-key", q.Pbk)
		add("reality-short-id", q.Sid)
	case "tls":
		add("tls", "true")
		add("skip-cert-verify", strconv.FormatBool(config.Cert || q.AllowInsecure == 1))
		add("server-cert-fingerprint-sha256", q.Fingerprint)
		add("server-cert-verify-name", u.Query().Get("vcn"))
	}
	if ws {
		add("ws", "true")
		add("ws-path", q.Path)
		if network == "httpupgrade" || q.HttpUpgrade == 1 {
			add("ws-http-upgrade", "true")
		}
		headers := map[string]any{}
		if q.Headers != "" {
			if err := json.Unmarshal([]byte(q.Headers), &headers); err != nil {
				return "", "", fmt.Errorf("surge vless: invalid WS headers: %w", err)
			}
		}
		add("ws-headers", surgeVLESSHeaders(vlessWSHeaders(q.Headers, q.Host)))
	}
	if network == "grpc" {
		add("grpc", "true")
		add("grpc-service-name", q.ServiceName)
		add("grpc-authority", u.Query().Get("authority"))
		if q.Mode != "" && q.Mode != "gun" && q.Mode != "multi" {
			return "", "", fmt.Errorf("surge vless: unsupported gRPC mode %q", q.Mode)
		}
		add("grpc-mode", q.Mode)
	}
	if network == "xhttp" || network == "splithttp" {
		if err := appendSurgeVLESSXHTTP(q, add); err != nil {
			return "", "", err
		}
	}
	// VLESS always uses XUDP in Surge; udp-relay is not a VLESS parameter.
	line := strings.Join(parts, ", ")
	if strings.ContainsAny(line, "\r\n") {
		return "", "", fmt.Errorf("surge vless: newline in proxy definition")
	}
	return line, v.Name, nil
}

func surgeVLESSValue(value string) string {
	if strings.ContainsAny(value, ",\"\\") || strings.TrimSpace(value) != value {
		return strconv.Quote(value)
	}
	return value
}

func surgeVLESSHeaders(headers map[string]any) string {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+":"+fmt.Sprint(headers[key]))
	}
	return strings.Join(values, "|")
}

func appendSurgeVLESSXHTTP(q VLESSQuery, add func(string, string)) error {
	if q.Mode != "" && q.Mode != "auto" && q.Mode != "stream-one" && q.Mode != "stream-up" && q.Mode != "packet-up" {
		return fmt.Errorf("surge vless: unsupported XHTTP mode %q", q.Mode)
	}
	add("xhttp", "true")
	add("xhttp-path", q.Path)
	add("xhttp-host", q.Host)
	add("xhttp-mode", q.Mode)
	if strings.TrimSpace(q.Extra) == "" {
		return nil
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(q.Extra), &extra); err != nil {
		return fmt.Errorf("surge vless: invalid XHTTP extra: %w", err)
	}
	if extra["downloadSettings"] != nil {
		return fmt.Errorf("surge vless: XHTTP downloadSettings is unsupported")
	}
	if headers, ok := extra["headers"].(map[string]any); ok {
		add("xhttp-headers", surgeVLESSHeaders(headers))
	}
	mapping := map[string]string{
		"xPaddingBytes": "padding-bytes", "xPaddingObfsMode": "padding-obfs",
		"xPaddingKey": "padding-key", "xPaddingHeader": "padding-header",
		"xPaddingPlacement": "padding-placement", "xPaddingMethod": "padding-method",
		"uplinkHTTPMethod": "uplink-method", "sessionIDPlacement": "session-placement",
		"sessionIDKey": "session-key", "sessionIDTable": "session-table", "sessionIDLength": "session-length",
		"seqPlacement": "seq-placement", "seqKey": "seq-key", "uplinkDataPlacement": "uplink-data-placement",
		"uplinkDataKey": "uplink-data-key", "uplinkChunkSize": "uplink-chunk-size",
		"noGRPCHeader": "no-grpc-header", "scMaxEachPostBytes": "max-each-post-bytes",
		"scMinPostsIntervalMs": "min-posts-interval",
	}
	keys := make([]string, 0, len(mapping))
	for key := range mapping {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if value, ok := extra[key]; ok {
			add("xhttp-"+mapping[key], fmt.Sprint(value))
		}
	}
	if xmux, ok := extra["xmux"].(map[string]any); ok {
		for _, pair := range [][2]string{{"maxConcurrency", "max-concurrency"}, {"maxConnections", "max-connections"}, {"cMaxReuseTimes", "max-reuse-times"}, {"hMaxRequestTimes", "max-request-times"}, {"hMaxReusableSecs", "max-reusable-secs"}, {"hKeepAlivePeriod", "keep-alive"}} {
			if value, ok := xmux[pair[0]]; ok {
				add("xhttp-xmux-"+pair[1], fmt.Sprint(value))
			}
		}
	}
	return nil
}
