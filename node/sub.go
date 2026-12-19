package node

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sublink/internal/yamlutil"
	"sublink/models"
	"sublink/node/protocol"
	"sublink/services/mihomo"
	"sublink/services/notifications"
	"sublink/utils"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// TaskReporter 任务报告接口，用于解耦任务管理
// 由 scheduler 传入实现，避免 node 包导入 services 包导致的循环依赖
type TaskReporter interface {
	// UpdateTotal 更新任务总数（在解析完订阅后调用）
	UpdateTotal(total int)
	// ReportProgress 报告任务进度
	ReportProgress(current int, currentItem string, result interface{})
	// ReportComplete 报告任务完成
	ReportComplete(message string, result interface{})
	// ReportFail 报告任务失败
	ReportFail(errMsg string)
}

// NoOpTaskReporter 空实现，当没有传入reporter时使用
type NoOpTaskReporter struct{}

func (n *NoOpTaskReporter) UpdateTotal(total int)                                              {}
func (n *NoOpTaskReporter) ReportProgress(current int, currentItem string, result interface{}) {}
func (n *NoOpTaskReporter) ReportComplete(message string, result interface{})                  {}
func (n *NoOpTaskReporter) ReportFail(errMsg string)                                           {}

const (
	// providerResponseSizeLimit 限制单个 provider 响应体大小，兼顾大型机场节点列表与内存上界。
	providerResponseSizeLimit int64 = 16 << 20
	// selectedProviderCountLimit 限制单次订阅展开的 provider 数量，避免异常配置触发无界外部请求。
	selectedProviderCountLimit = 64
)

// UsageInfo 订阅用量信息（从 subscription-userinfo header 解析）
type UsageInfo struct {
	Upload   int64 // 已上传流量（字节）
	Download int64 // 已下载流量（字节）
	Total    int64 // 总流量配额（字节）
	Expire   int64 // 订阅过期时间（Unix时间戳）
}

// ParseSubscriptionUserInfo 解析 subscription-userinfo header
// 格式: upload=189594657; download=39476274625; total=108447924224; expire=1768890123
func ParseSubscriptionUserInfo(headerValue string) *UsageInfo {
	if headerValue == "" {
		return nil
	}

	info := &UsageInfo{}
	// 按分号分割各个字段
	parts := strings.Split(headerValue, ";")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// 按等号分割键值对
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		value := strings.TrimSpace(kv[1])

		switch key {
		case "upload":
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				info.Upload = v
			}
		case "download":
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				info.Download = v
			}
		case "total":
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				info.Total = v
			}
		case "expire":
			if v, err := strconv.ParseInt(value, 10, 64); err == nil {
				info.Expire = v
			}
		}
	}

	// 如果所有字段都为0，则认为解析失败
	if info.Upload == 0 && info.Download == 0 && info.Total == 0 && info.Expire == 0 {
		return nil
	}

	return info
}

// FailedUsageInfo 返回表示用量信息获取失败的特殊值
// 使用 -1 作为 Total 字段的标记，表示开启了获取但机场不支持
func FailedUsageInfo() *UsageInfo {
	return &UsageInfo{
		Upload:   0,
		Download: 0,
		Total:    -1, // -1 表示获取失败
		Expire:   0,
	}
}

type ClashConfig struct {
	Proxies            []protocol.Proxy              `yaml:"proxies"`
	ProxyProviders     map[string]ClashProxyProvider `yaml:"proxy-providers"`
	ProxyProviderOrder []string                      `yaml:"-"`
	ProxyGroups        []ClashProxyGroup             `yaml:"proxy-groups"`
	incompleteLinks    bool
}

type ClashProxyProvider struct {
	Type    string           `yaml:"type"`
	URL     string           `yaml:"url"`
	Proxies []protocol.Proxy `yaml:"proxies"`
}

type ClashProxyGroup struct {
	Use                 []string `yaml:"use"`
	IncludeAll          bool     `yaml:"include-all"`
	IncludeAllProviders bool     `yaml:"include-all-providers"`
}

func (g *ClashProxyGroup) UnmarshalYAML(value *yaml.Node) error {
	type groupAlias ClashProxyGroup
	var decoded groupAlias
	if err := yamlutil.DecodeWithStringBools(value, &decoded); err != nil {
		return err
	}
	*g = ClashProxyGroup(decoded)
	return nil
}

type namedClashProxyProvider struct {
	Name     string
	Provider ClashProxyProvider
}

func (c *ClashConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawClashConfig struct {
		Proxies        []protocol.Proxy              `yaml:"proxies"`
		ProxyProviders map[string]ClashProxyProvider `yaml:"proxy-providers"`
		ProxyGroups    []ClashProxyGroup             `yaml:"proxy-groups"`
	}

	var raw rawClashConfig
	if err := value.Decode(&raw); err != nil {
		return err
	}

	c.Proxies = raw.Proxies
	c.ProxyProviders = raw.ProxyProviders
	c.ProxyGroups = raw.ProxyGroups
	c.ProxyProviderOrder = orderedClashProxyProviderNames(value)
	return nil
}

func orderedClashProxyProviderNames(value *yaml.Node) []string {
	if value.Kind == yaml.DocumentNode && len(value.Content) > 0 {
		value = value.Content[0]
	}
	if value.Kind != yaml.MappingNode {
		return nil
	}

	for i := 0; i+1 < len(value.Content); i += 2 {
		if value.Content[i].Value != "proxy-providers" {
			continue
		}
		providersNode := value.Content[i+1]
		if providersNode.Kind != yaml.MappingNode {
			return nil
		}

		providerNames := make([]string, 0, len(providersNode.Content)/2)
		for j := 0; j+1 < len(providersNode.Content); j += 2 {
			providerNames = append(providerNames, strings.TrimSpace(providersNode.Content[j].Value))
		}
		return providerNames
	}

	return nil
}

// parseSubscriptionLinkProxies 解析 Base64 或明文链接订阅；返回已解析节点以及是否存在无法解析的行。
func parseSubscriptionLinkProxies(data []byte) ([]protocol.Proxy, bool) {
	decodedBytes, errB64 := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if errB64 != nil {
		decodedBytes, errB64 = base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(data)))
	}
	if errB64 == nil {
		if proxies, incomplete := parsePlainSubscriptionLinkProxies(decodedBytes); len(proxies) > 0 {
			return proxies, incomplete
		}
	}
	return parsePlainSubscriptionLinkProxies(data)
}

func parsePlainSubscriptionLinkProxies(data []byte) ([]protocol.Proxy, bool) {
	proxies := make([]protocol.Proxy, 0)
	incomplete := false
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		proxy, errP := protocol.LinkToProxy(protocol.Urls{Url: line}, protocol.OutputConfig{})
		if errP == nil {
			proxies = append(proxies, proxy)
		} else {
			incomplete = true
		}
	}
	return proxies, incomplete
}

func expandClashProxyProviders(ctx context.Context, client *http.Client, rootSubscriptionURL string, config *ClashConfig, userAgent string) error {
	providers := selectClashProxyProviders(config)
	if len(providers) == 0 {
		return nil
	}
	if len(providers) > selectedProviderCountLimit {
		return fmt.Errorf("proxy-providers 数量过多: %d，最多允许 %d 个", len(providers), selectedProviderCountLimit)
	}

	providerErrors := make([]string, 0)
	for _, item := range providers {
		if len(item.Provider.Proxies) > 0 {
			config.Proxies = append(config.Proxies, item.Provider.Proxies...)
			continue
		}

		// 机场订阅导入只展开远端 http provider，不实现本地 file、缓存或 health-check 等 mihomo 运行时语义。
		if !strings.EqualFold(strings.TrimSpace(item.Provider.Type), "http") {
			continue
		}

		providerURL := strings.TrimSpace(item.Provider.URL)
		if providerURL == "" {
			providerErrors = append(providerErrors, fmt.Sprintf("%s: 缺少 URL", item.Name))
			continue
		}

		providerProxies, err := fetchClashProxyProvider(ctx, client, item.Name, providerURL, userAgent)
		config.Proxies = append(config.Proxies, providerProxies...)
		if err != nil {
			utils.Warn("proxy-provider【%s】获取或解析失败: %v", item.Name, err)
			providerErrors = append(providerErrors, fmt.Sprintf("%s: %v", item.Name, err))
		}
	}

	if len(providerErrors) > 0 {
		return fmt.Errorf("proxy-providers 解析失败: %s", strings.Join(providerErrors, "; "))
	}
	return nil
}

func selectClashProxyProviders(config *ClashConfig) []namedClashProxyProvider {
	if config == nil || len(config.ProxyProviders) == 0 {
		return nil
	}

	includeAllProviders := false
	referencedNames := make([]string, 0)
	for _, group := range config.ProxyGroups {
		if group.IncludeAll || group.IncludeAllProviders {
			includeAllProviders = true
		}
		for _, providerName := range group.Use {
			providerName = strings.TrimSpace(providerName)
			if providerName != "" {
				referencedNames = append(referencedNames, providerName)
			}
		}
	}

	if includeAllProviders || len(referencedNames) == 0 {
		referencedNames = orderedClashProviderNames(config)
	}

	providers := make([]namedClashProxyProvider, 0, len(referencedNames))
	seenNames := make(map[string]bool, len(referencedNames))
	seenURLs := make(map[string]bool, len(referencedNames))
	for _, providerName := range referencedNames {
		provider, ok := config.ProxyProviders[providerName]
		if !ok {
			continue
		}

		providerURL := strings.TrimSpace(provider.URL)
		// 同一 URL 的 provider 只拉取一次，保留首次声明，避免重复外呼和重复节点。
		if seenNames[providerName] || (providerURL != "" && seenURLs[providerURL]) {
			continue
		}
		seenNames[providerName] = true
		if providerURL != "" {
			seenURLs[providerURL] = true
		}

		providers = append(providers, namedClashProxyProvider{Name: providerName, Provider: provider})
	}

	return providers
}

func orderedClashProviderNames(config *ClashConfig) []string {
	providerNames := make([]string, 0, len(config.ProxyProviders))
	seen := make(map[string]bool, len(config.ProxyProviders))
	for _, providerName := range config.ProxyProviderOrder {
		if _, ok := config.ProxyProviders[providerName]; ok && !seen[providerName] {
			providerNames = append(providerNames, providerName)
			seen[providerName] = true
		}
	}

	remainingNames := make([]string, 0)
	for providerName := range config.ProxyProviders {
		if !seen[providerName] {
			remainingNames = append(remainingNames, providerName)
		}
	}
	sort.Strings(remainingNames)
	providerNames = append(providerNames, remainingNames...)
	return providerNames
}

func fetchClashProxyProvider(ctx context.Context, client *http.Client, providerName string, providerURL string, userAgent string) ([]protocol.Proxy, error) {
	if _, err := validateClashProviderURL(providerURL); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, providerURL, nil)
	if err != nil {
		return nil, err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}

	providerClient := newClashProviderHTTPClient(client, userAgent)
	resp, err := providerClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("HTTP 状态码 %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, providerResponseSizeLimit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > providerResponseSizeLimit {
		return nil, fmt.Errorf("provider 响应超过大小限制 %d bytes", providerResponseSizeLimit)
	}

	proxies, err := parseClashProviderPayload(data)
	if len(proxies) > 0 {
		utils.Info("proxy-provider【%s】导入节点数量：%d", providerName, len(proxies))
	}
	return proxies, err
}

func validateClashProviderURL(providerURL string) (*url.URL, error) {
	parsedProviderURL, err := url.Parse(providerURL)
	if err != nil {
		return nil, err
	}
	if parsedProviderURL.Host == "" {
		return nil, fmt.Errorf("provider URL 缺少 host")
	}
	if parsedProviderURL.Scheme != "http" && parsedProviderURL.Scheme != "https" {
		return nil, fmt.Errorf("provider URL scheme %q 不受支持", parsedProviderURL.Scheme)
	}
	return parsedProviderURL, nil
}

func newClashProviderHTTPClient(client *http.Client, userAgent string) *http.Client {
	providerClient := *client
	baseCheckRedirect := client.CheckRedirect
	providerClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("provider URL scheme %q 不受支持", req.URL.Scheme)
		}
		if baseCheckRedirect != nil {
			if err := baseCheckRedirect(req, via); err != nil {
				return err
			}
		}
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}
		return nil
	}
	return &providerClient
}

func parseClashProviderPayload(data []byte) ([]protocol.Proxy, error) {
	var config ClashConfig
	errYaml := yaml.Unmarshal(data, &config)
	if errYaml == nil && len(config.Proxies) > 0 {
		return config.Proxies, nil
	}

	proxies, incomplete := parseSubscriptionLinkProxies(data)
	if len(proxies) > 0 {
		if incomplete {
			return proxies, fmt.Errorf("部分节点链接无法解析")
		}
		return proxies, nil
	}

	if errYaml != nil {
		return nil, fmt.Errorf("YAML 解析失败且链接 fallback 未找到节点: %w", errYaml)
	}
	return nil, fmt.Errorf("未找到节点")
}

func parseClashConfigData(ctx context.Context, client *http.Client, rootSubscriptionURL string, data []byte, userAgent string) (ClashConfig, error, error) {
	var config ClashConfig
	// 尝试解析 YAML
	errYaml := yaml.Unmarshal(data, &config)
	var providerErr error
	// 兼容“顶层仅有少量信息/直连节点 + 主力节点位于 proxy-providers”的混合订阅，
	// 只要声明了 proxy-providers 就一并展开合并。
	if errYaml == nil && len(config.ProxyProviders) > 0 {
		providerErr = expandClashProxyProviders(ctx, client, rootSubscriptionURL, &config, userAgent)
	}

	// 如果 YAML 解析失败或没有代理节点，尝试 Base64/明文链接解析，兼容 V2Ray 订阅。
	if errYaml != nil || len(config.Proxies) == 0 {
		proxies, incomplete := parseSubscriptionLinkProxies(data)
		config.Proxies = append(config.Proxies, proxies...)
		config.incompleteLinks = incomplete
	}

	return config, errYaml, providerErr
}

// isTLSError 检测是否为 TLS 证书相关错误
func isTLSError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return strings.Contains(errStr, "x509:") ||
		strings.Contains(errStr, "certificate") ||
		strings.Contains(errStr, "tls:") ||
		strings.Contains(errStr, "TLS")
}

// LoadClashConfigFromURL 从指定 URL 加载 Clash 配置
// 支持 YAML 格式和 Base64 编码的订阅链接
// id: 订阅ID
// url: 订阅链接
// subName: 订阅名称
// downloadWithProxy: 是否使用代理下载
// proxyLink: 代理链接 (可选)
// userAgent: 请求的 User-Agent (可选，默认 Clash)
func LoadClashConfigFromURL(id int, urlStr string, subName string, downloadWithProxy bool, proxyLink string, userAgent string) (*UsageInfo, error) {
	return LoadClashConfigFromURLWithReporter(context.Background(), id, urlStr, subName, downloadWithProxy, proxyLink, userAgent, nil, false, true)
}

// LoadClashConfigFromURLWithReporter 从指定 URL 加载 Clash 配置（带任务报告器）
// reporter: 任务进度报告器，用于TaskManager集成
// fetchUsageInfo: 是否获取用量信息
// skipTLSVerify: 是否跳过TLS证书验证
func LoadClashConfigFromURLWithReporter(ctx context.Context, id int, urlStr string, subName string, downloadWithProxy bool, proxyLink string, userAgent string, reporter TaskReporter, fetchUsageInfo bool, skipTLSVerify bool) (*UsageInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	// 按需创建 HTTP 客户端，配置 TLS
	var client *http.Client

	if downloadWithProxy {
		var proxyNodeLink string

		if proxyLink != "" {
			// 使用指定的代理链接
			proxyNodeLink = proxyLink
			utils.Info("使用指定代理下载订阅")
		} else {
			// 如果没有指定代理，尝试自动选择最佳代理
			// 获取最近测速成功的节点（延迟最低且速度大于0）
			if bestNode, err := models.GetBestProxyNode(); err == nil && bestNode != nil {
				utils.Info("自动选择最佳代理节点: %s 节点延迟：%dms  节点速度：%2fMB/s", bestNode.Name, bestNode.DelayTime, bestNode.Speed)
				proxyNodeLink = bestNode.Link
			}
		}

		if proxyNodeLink != "" {
			// 使用 mihomo 内核创建代理适配器
			proxyAdapter, err := mihomo.GetMihomoAdapter(proxyNodeLink)
			if err != nil {
				utils.Error("创建 mihomo 代理适配器失败: %v，将直接下载", err)
			} else {
				utils.Info("使用 mihomo 内核代理下载订阅")
				defer func() { _ = proxyAdapter.Close() }()
				client = utils.NewHTTPClientWithAdapter(proxyAdapter, 30*time.Second, &tls.Config{InsecureSkipVerify: skipTLSVerify})
			}
		} else {
			utils.Warn("未找到可用代理，将直接下载")
		}
	}
	if client == nil {
		client = utils.NewHTTPClientWithAdapter(nil, 30*time.Second, &tls.Config{InsecureSkipVerify: skipTLSVerify})
	}

	defer utils.CloseHTTPClient(client)

	// 创建请求并设置 User-Agent
	req, err := http.NewRequestWithContext(ctx, "GET", urlStr, nil)
	if err != nil {
		utils.Error("URL %s，创建请求失败:  %v", urlStr, err)
		return nil, err
	}

	// 设置 User-Agent
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		utils.Error("URL %s，获取Clash配置失败:  %v", urlStr, err)
		// 检测是否为 TLS 证书相关错误，给出更明确的提示
		var title, message string
		if isTLSError(err) {
			title = "订阅更新失败 - TLS证书验证错误"
			if skipTLSVerify {
				message = fmt.Sprintf("❌订阅【%s】TLS错误: %v", subName, err)
			} else {
				message = fmt.Sprintf("❌订阅【%s】证书验证失败: %v\n\n💡 提示：请在机场设置中开启\"忽略证书验证\"选项后重试", subName, err)
			}
		} else {
			title = "订阅更新失败"
			message = fmt.Sprintf("❌订阅【%s】请求失败: %v", subName, err)
		}
		// 发送请求失败通知
		notifications.Publish("subscription.sync_failed", notifications.Payload{
			Title:   title,
			Message: message,
			Data: map[string]interface{}{
				"id":       id,
				"name":     subName,
				"status":   "error",
				"error":    err.Error(),
				"tlsError": isTLSError(err),
			},
		})
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("订阅请求返回 HTTP %d", resp.StatusCode)
	}

	// 解析用量信息（仅当开启获取用量信息时）
	var usageInfo *UsageInfo
	if fetchUsageInfo {
		subUserInfo := resp.Header.Get("subscription-userinfo")
		if subUserInfo != "" {
			usageInfo = ParseSubscriptionUserInfo(subUserInfo)
			if usageInfo != nil {
				utils.Info("订阅【%s】获取用量信息成功: 上传=%d, 下载=%d, 总量=%d, 过期=%d",
					subName, usageInfo.Upload, usageInfo.Download, usageInfo.Total, usageInfo.Expire)
			} else {
				// header 存在但解析失败
				utils.Warn("订阅【%s】用量信息 header 解析失败", subName)
				usageInfo = FailedUsageInfo()
			}
		} else {
			// 开启了获取但机场未返回 header
			utils.Warn("订阅【%s】未返回用量信息 header，机场可能不支持", subName)
			usageInfo = FailedUsageInfo()
		}
	}

	const maxMainSubResponseBytes = 32 * 1024 * 1024 // 32MB
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMainSubResponseBytes+1))
	if err == nil && len(data) > maxMainSubResponseBytes {
		err = fmt.Errorf("订阅响应体超过最大限制 (%d MB)", maxMainSubResponseBytes/(1024*1024))
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		utils.Error("URL %s，读取Clash配置失败:  %v", urlStr, err)
		// 发送读取失败通知
		notifications.Publish("subscription.sync_failed", notifications.Payload{
			Title:   "订阅更新失败",
			Message: fmt.Sprintf("❌订阅【%s】读取响应失败: %v", subName, err),
			Data: map[string]interface{}{
				"id":     id,
				"name":   subName,
				"status": "error",
				"error":  err.Error(),
			},
		})
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	config, errYaml, providerErr := parseClashConfigData(ctx, client, urlStr, data, userAgent)
	config.incompleteLinks = config.incompleteLinks || providerErr != nil

	if len(config.Proxies) == 0 {
		errorMessage := "解析失败或未找到节点"
		parseErr := fmt.Errorf("解析失败 or 未找到节点")
		if providerErr != nil {
			errorMessage = providerErr.Error()
			parseErr = providerErr
		}
		utils.Error("URL %s，解析失败或未找到节点 (YAML error: %v, provider error: %v)", urlStr, errYaml, providerErr)
		// 发送解析失败通知
		notifications.Publish("subscription.sync_failed", notifications.Payload{
			Title:   "订阅更新失败",
			Message: fmt.Sprintf("❌订阅【%s】%s", subName, errorMessage),
			Data: map[string]interface{}{
				"id":     id,
				"name":   subName,
				"status": "error",
				"error":  errorMessage,
			},
		})
		return nil, parseErr
	}

	err = scheduleClashToNodeLinks(ctx, id, config.Proxies, subName, reporter, usageInfo, config.incompleteLinks)
	return usageInfo, err
}

// Serialize reconciliation so concurrent subscription updates rely on the latest
// committed node identities, including for cross-airport deduplication.
var airportNodeSyncMu sync.Mutex

// scheduleClashToNodeLinks 将 Clash 代理配置转换为节点链接并保存到数据库
// id: 订阅ID
// proxys: 代理节点列表
// subName: 订阅名称
// usageInfo: 订阅用量信息 (可选)
func scheduleClashToNodeLinks(ctx context.Context, id int, proxys []protocol.Proxy, subName string, reporter TaskReporter, usageInfo *UsageInfo, incomplete ...bool) error {
	if reporter == nil {
		reporter = &NoOpTaskReporter{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	airportNodeSyncMu.Lock()
	defer airportNodeSyncMu.Unlock()

	addSuccessCount := 0
	updateCount := 0 // 名称/链接已更新的节点数量
	skipCount := 0   // 已存在的节点数量（跳过）
	processedCount := 0
	startTime := time.Now() // 记录开始时间用于计算耗时

	// 确保任务结束时处理异常
	defer func() {
		if r := recover(); r != nil {
			utils.Error("订阅更新任务执行过程中发生严重错误: %v", r)
			reporter.ReportFail(fmt.Sprintf("任务异常: %v", r))
		}
	}()

	// 获取机场的Group信息
	airport, err := models.GetAirportByID(id)
	if err != nil {
		utils.Error("获取机场 %s 的Group失败:  %v", subName, err)
	}

	// 应用机场节点过滤和重命名规则
	if airport != nil {
		originalCount := len(proxys)
		proxys = applyAirportNodeFilter(airport, proxys)
		if len(proxys) < originalCount {
			utils.Info("📦订阅【%s】过滤后节点数量：%d（原始：%d，过滤掉：%d）", subName, len(proxys), originalCount, originalCount-len(proxys))
		}
		// 应用高级去重规则
		beforeDedup := len(proxys)
		proxys = applyAirportDeduplication(airport, proxys)
		if len(proxys) < beforeDedup {
			utils.Info("🔄订阅【%s】去重后节点数量：%d（去重前：%d，去重掉：%d）", subName, len(proxys), beforeDedup, beforeDedup-len(proxys))
		}
		//节点重命名
		proxys = applyAirportNodeRename(airport, proxys)
		// 节点名称唯一化（添加机场标识前缀，防止多机场节点重名）
		proxys = applyAirportNodeUniquify(airport, proxys)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// 1. 获取该订阅当前在数据库中的所有节点
	existingNodes, err := models.ListBySourceID(id)
	if err != nil {
		utils.Info("获取订阅【%s】现有节点失败: %v", subName, err)
		existingNodes = []models.Node{} // 确保后续逻辑不会panic
	}

	// 创建现有节点的映射表（以 ID 为键，用于删除判断时遍历）
	existingNodeByID := make(map[int]models.Node)
	for _, node := range existingNodes {
		existingNodeByID[node.ID] = node
	}

	// 预扫描：统计本次拉取中每个 ContentHash 对应的名称集合（trim 后）
	// 以及不含 ClashExtra 的基础连接哈希出现次数，用于在仅 ClashExtra 变化时执行原地更新而非删旧建新。
	currentNamesByHash := make(map[string]map[string]bool)
	currentBaseHashCounts := make(map[string]int, len(proxys))
	for _, p := range proxys {
		name := strings.TrimSpace(p.Name)
		p.Server = utils.WrapIPv6Host(p.Server)
		ch := protocol.GenerateProxyContentHash(p)
		if ch == "" {
			continue
		}
		if currentNamesByHash[ch] == nil {
			currentNamesByHash[ch] = make(map[string]bool)
		}
		currentNamesByHash[ch][name] = true

		baseProxy := p
		baseProxy.ClashExtra = yaml.Node{}
		if baseHash := protocol.GenerateProxyContentHash(baseProxy); baseHash != "" {
			currentBaseHashCounts[baseHash]++
		}
	}

	// 统计数据库中本机场已有节点的 hash→名称集合
	// 解决“历史上是信息节点，但本次拉取只剩一个名称”时无法识别的问题（否则会导致残留无法清理/误更新）。
	existingNodeSyncName := func(node models.Node) string {
		if name := strings.TrimSpace(node.LinkName); name != "" {
			return name
		}
		return strings.TrimSpace(node.Name)
	}

	existingNamesByHash := make(map[string]map[string]bool)
	for _, node := range existingNodes {
		if node.ContentHash == "" {
			continue
		}
		name := existingNodeSyncName(node)
		if existingNamesByHash[node.ContentHash] == nil {
			existingNamesByHash[node.ContentHash] = make(map[string]bool)
		}
		existingNamesByHash[node.ContentHash][name] = true
	}

	// 信息节点 hash 集合：本次拉取或数据库历史中，同一 hash 对应多个不同名称
	infoNodeHashes := make(map[string]bool)
	for ch, names := range currentNamesByHash {
		if len(names) > 1 {
			infoNodeHashes[ch] = true
		}
	}
	for ch, names := range existingNamesByHash {
		if len(names) > 1 {
			infoNodeHashes[ch] = true
		}
	}

	// 创建现有节点的映射表（以 ContentHash 为键，用于同机场去重判断与更新）
	existingNodeByContentHash := make(map[string]models.Node)
	// 对信息节点 hash，记录本机场已有的所有名称（用于重新拉取时精确匹配）
	existingInfoNodeNames := make(map[string]map[string]models.Node)
	// 记录本机场现有非信息节点的不含 ClashExtra 基础哈希（仅当本机场内唯一时可用于原地更新）
	existingNodeByBaseHash := make(map[string]models.Node)
	existingBaseHashAmbiguous := make(map[string]bool)
	for _, node := range existingNodes {
		if node.ContentHash != "" {
			existingNodeByContentHash[node.ContentHash] = node
			// 如果该 hash 是信息节点，按名称建立索引
			if infoNodeHashes[node.ContentHash] {
				if existingInfoNodeNames[node.ContentHash] == nil {
					existingInfoNodeNames[node.ContentHash] = make(map[string]models.Node)
				}
				existingInfoNodeNames[node.ContentHash][existingNodeSyncName(node)] = node
			} else if baseProxy, err := protocol.LinkToProxy(protocol.Urls{Url: node.Link}, protocol.OutputConfig{}); err == nil {
				if baseHash := protocol.GenerateProxyContentHash(baseProxy); baseHash != "" {
					if _, exists := existingNodeByBaseHash[baseHash]; exists {
						existingBaseHashAmbiguous[baseHash] = true
						delete(existingNodeByBaseHash, baseHash)
					} else if !existingBaseHashAmbiguous[baseHash] {
						existingNodeByBaseHash[baseHash] = node
					}
				}
			}
		}
	}

	// 读取全局配置：是否启用跨机场去重（默认启用）
	crossAirportDedupVal, _ := models.GetSetting("cross_airport_dedup_enabled")
	enableCrossDedup := crossAirportDedupVal != "false"

	var allNodeHashes map[string]bool
	if enableCrossDedup {
		allNodeHashes = models.GetAllNodeContentHashes()
	} else {
		allNodeHashes = models.GetNodeContentHashesBySourceID(id)
	}

	utils.Info("📄订阅【%s】获取到订阅数量【%d】，现有节点数量【%d】，哈希数量【%d】，跨机场去重【%v】", subName, len(proxys), len(existingNodes), len(allNodeHashes), enableCrossDedup)

	// 更新任务总数（此时已知道需要处理的节点数量）
	reporter.UpdateTotal(len(proxys))

	// 记录本次获取到的节点 ContentHash（用于判断需要删除的节点）
	currentHashes := make(map[string]bool)
	// 记录已通过原地更新复用 ID 的旧节点（例如仅 ClashExtra 变更），禁止进入删除列表
	preservedNodeIDs := make(map[int]bool)

	// 批量收集：新增节点列表（稍后批量写入）
	nodesToAdd := make([]models.Node, 0)

	// 批量收集：需要更新名称/链接的节点列表
	nodesToUpdate := make([]models.NodeInfoUpdate, 0)

	hasIncompleteData := len(incomplete) > 0 && incomplete[0]

	// 2. 遍历新获取的节点，插入或更新
	for proxyIndex, proxy := range proxys {
		if err := ctx.Err(); err != nil {
			return err
		}
		utils.Info("💾准备存储节点【%s】", proxy.Name)
		var Node models.Node

		// 预处理：去除名称空格，处理 IPv6 地址
		proxy.Name = strings.TrimSpace(proxy.Name)
		proxy.Server = utils.WrapIPv6Host(proxy.Server)

		// 计算节点内容哈希（用于全库去重）
		contentHash := protocol.GenerateProxyContentHash(proxy)
		if contentHash == "" {
			utils.Warn("节点【%s】生成内容哈希失败，跳过", proxy.Name)
			hasIncompleteData = true
			continue
		}

		// 使用公共函数生成节点链接
		link := GenerateProxyLink(proxy)
		if link == "" {
			utils.Warn("节点【%s】生成链接失败，跳过", proxy.Name)
			hasIncompleteData = true
			continue
		}
		clashExtra, extraErr := protocol.EncodeClashExtra(proxy)
		if extraErr != nil {
			utils.Warn("节点【%s】未知 Clash 属性序列化失败，跳过: %v", proxy.Name, extraErr)
			hasIncompleteData = true
			continue
		}

		Node.Link = link
		Node.ClashExtra = clashExtra
		Node.Name = proxy.Name
		Node.LinkName = proxy.Name
		Node.LinkAddress = proxy.Server + ":" + strconv.Itoa(int(proxy.Port))
		Node.LinkHost = proxy.Server
		Node.LinkPort = strconv.Itoa(int(proxy.Port))
		Node.Source = subName
		Node.SourceID = id
		Node.SourceSort = proxyIndex + 1
		if airport != nil {
			Node.Group = airport.Group
		}
		Node.Protocol = proxy.Type
		Node.ContentHash = contentHash

		// 记录本次获取到的节点 ContentHash
		currentHashes[contentHash] = true

		// 判断节点是否已存在（全库去重：使用 ContentHash 判断）
		var nodeStatus string
		if allNodeHashes[contentHash] {
			skipCount++
			nodeStatus = "skipped"
			// 节点内容已存在 - 优先判断是否为本机场已存在节点
			if _, ok := existingNodeByContentHash[contentHash]; ok {
				// 属于本机场
				if infoNodeHashes[contentHash] {
					// 信息节点：用名称精确匹配（同 hash 对应多个已有节点）
					if existingByName, nameExists := existingInfoNodeNames[contentHash][proxy.Name]; nameExists {
						// 该名称的信息节点已存在，检查链接或顺序是否变化
						if existingByName.Link != link || existingByName.ClashExtra != Node.ClashExtra || existingByName.SourceSort != Node.SourceSort {
							nodesToUpdate = append(nodesToUpdate, models.NodeInfoUpdate{
								ID:         existingByName.ID,
								Name:       proxy.Name,
								LinkName:   proxy.Name,
								Link:       link,
								ClashExtra: Node.ClashExtra,
								SourceSort: Node.SourceSort,
							})
							updateCount++
							nodeStatus = "updated"
							utils.Info("✏️ 信息节点【%s】链接/顺序已变更，将更新", proxy.Name)
						} else {
							utils.Debug("⏭️ 信息节点【%s】在本机场已存在，跳过", proxy.Name)
						}
					} else {
						// 该名称的信息节点不存在（上游新增了一个信息节点），入库
						nodesToAdd = append(nodesToAdd, Node)
						skipCount--
						addSuccessCount++
						nodeStatus = "added"
						utils.Info("📌 信息节点【%s】为新名称，允许入库", proxy.Name)
					}
				} else {
					// 普通节点：用 hash 匹配，检查名称或链接是否变化
					existingNode := existingNodeByContentHash[contentHash]
					if existingNode.Name != proxy.Name || existingNode.Link != link || existingNode.ClashExtra != Node.ClashExtra || existingNode.SourceSort != Node.SourceSort {
						nodesToUpdate = append(nodesToUpdate, models.NodeInfoUpdate{
							ID:         existingNode.ID,
							Name:       proxy.Name,
							LinkName:   proxy.Name,
							Link:       link,
							ClashExtra: Node.ClashExtra,
							SourceSort: Node.SourceSort,
						})
						updateCount++
						nodeStatus = "updated"
						utils.Info("✏️ 节点【%s】名称/链接/顺序已变更，将更新 [旧名称: %s]", proxy.Name, existingNode.Name)
					} else {
						utils.Debug("⏭️ 节点【%s】在本机场已存在，跳过", proxy.Name)
					}
				}
			} else if enableCrossDedup {
				// 跨机场去重开启：若全库已存在该内容，则跳过
				if existingNode, exists := models.GetNodeByContentHash(contentHash); exists {
					// 检查是否为同 hash 不同名的信息节点（预扫描已确定）
					if infoNodeHashes[contentHash] {
						nodesToAdd = append(nodesToAdd, Node)
						skipCount--
						addSuccessCount++
						nodeStatus = "added"
						utils.Info("📌 节点【%s】与已有节点配置相同但名称不同（信息节点），允许入库 [已有: %s]", proxy.Name, existingNode.Name)
					} else {
						utils.Warn("⚠️ 节点【%s】与其他机场重复，跳过 [现有节点: %s] [来源: %s] [分组: %s] [SourceID: %d]", proxy.Name, existingNode.Name, existingNode.Source, existingNode.Group, existingNode.SourceID)
					}
				} else {
					// hash存在于allNodeHashes但缓存中找不到，说明是本次拉取中的内部重复
					if infoNodeHashes[contentHash] {
						nodesToAdd = append(nodesToAdd, Node)
						skipCount--
						addSuccessCount++
						nodeStatus = "added"
						allNodeHashes[contentHash] = true
						utils.Info("📌 节点【%s】与本次拉取中其他节点配置相同但名称不同（信息节点），允许入库", proxy.Name)
					} else {
						hashData := protocol.NormalizeProxyForHash(proxy)
						jsonBytes, _ := json.Marshal(hashData)
						utils.Warn("🔄 节点【%s】与本次拉取中的其他节点重复（相同配置），跳过\n    HashData: %s", proxy.Name, string(jsonBytes))
					}
				}
			} else {
				// 跨机场去重关闭时 allNodeHashes 只包含本机场哈希；若此处找不到现有节点，说明是本次拉取内重复
				if infoNodeHashes[contentHash] {
					nodesToAdd = append(nodesToAdd, Node)
					skipCount--
					addSuccessCount++
					nodeStatus = "added"
					allNodeHashes[contentHash] = true
					utils.Info("📌 节点【%s】与本次拉取中其他节点配置相同但名称不同（信息节点），允许入库", proxy.Name)
				} else {
					hashData := protocol.NormalizeProxyForHash(proxy)
					jsonBytes, _ := json.Marshal(hashData)
					utils.Warn("🔄 节点【%s】与本次拉取中的其他节点重复（相同配置），跳过\n    HashData: %s", proxy.Name, string(jsonBytes))
				}
			}
		} else {
			// 若仅未建模的 ClashExtra 变更导致 ContentHash 不同，但基础连接参数在本机场和本次拉取中均唯一匹配，
			// 则原地更新旧节点（保留节点 ID、订阅关联与历史测速记录），而非删旧建新。
			matchedInPlace := false
			baseProxy := proxy
			baseProxy.ClashExtra = yaml.Node{}
			if baseHash := protocol.GenerateProxyContentHash(baseProxy); baseHash != "" && currentBaseHashCounts[baseHash] == 1 {
				if existingNode, ok := existingNodeByBaseHash[baseHash]; ok && !preservedNodeIDs[existingNode.ID] && len(currentNamesByHash[existingNode.ContentHash]) == 0 {
					nodesToUpdate = append(nodesToUpdate, models.NodeInfoUpdate{
						ID:          existingNode.ID,
						Name:        proxy.Name,
						LinkName:    proxy.Name,
						Link:        link,
						ClashExtra:  Node.ClashExtra,
						ContentHash: contentHash,
						SourceSort:  Node.SourceSort,
					})
					preservedNodeIDs[existingNode.ID] = true
					skipCount++
					updateCount++
					nodeStatus = "updated"
					allNodeHashes[contentHash] = true
					matchedInPlace = true
					utils.Info("✏️ 节点【%s】扩展属性已变更，执行原地更新以保留关联 ID=%d", proxy.Name, existingNode.ID)
				}
			}
			if !matchedInPlace {
				// 节点不存在，收集到待添加列表
				nodesToAdd = append(nodesToAdd, Node)
				addSuccessCount++
				nodeStatus = "added"
				// 将新节点的 hash 加入全库集合，避免本次拉取内的重复
				allNodeHashes[contentHash] = true
			}
		}

		// 更新进度（通过 reporter 报告）
		processedCount++
		reporter.ReportProgress(processedCount, proxy.Name, map[string]interface{}{
			"status":  nodeStatus,
			"added":   addSuccessCount,
			"skipped": skipCount,
		})
	}

	// 3. 收集需要删除的节点ID（本次订阅没有获取到但数据库中存在的节点）
	if hasIncompleteData && addSuccessCount+skipCount == 0 {
		err := fmt.Errorf("订阅获取或转换不完整，未找到可导入的节点")
		utils.Warn("⚠️订阅【%s】%v", subName, err)
		reporter.ReportFail(err.Error())
		return err
	}
	nodeIDsToDelete := make([]int, 0)
	if hasIncompleteData {
		utils.Warn("⚠️订阅【%s】本次解析不完整，保留未匹配的旧节点，暂不执行删除", subName)
	} else {
		for nodeID, node := range existingNodeByID {
			if preservedNodeIDs[nodeID] {
				continue
			}
			// 使用 ContentHash 判断节点是否在本次拉取中
			if !currentHashes[node.ContentHash] {
				nodeIDsToDelete = append(nodeIDsToDelete, nodeID)
				continue
			}

			// 信息节点：hash 仍在，但需要按名称精细判断，避免名称变化/部分移除导致垃圾节点残留（数据膨胀）
			if infoNodeHashes[node.ContentHash] {
				currentNames := currentNamesByHash[node.ContentHash]
				if len(currentNames) == 0 || !currentNames[existingNodeSyncName(node)] {
					nodeIDsToDelete = append(nodeIDsToDelete, nodeID)
				}
			}
		}
	}

	// 4. 在单个事务中写入数据库（一次性操作，失败则整体回滚保留旧数据）
	if err := ctx.Err(); err != nil {
		return err
	}

	if len(nodesToAdd) > 0 || len(nodesToUpdate) > 0 || len(nodeIDsToDelete) > 0 {
		if err := models.ApplyNodeSync(ctx, models.NodeSyncChanges{
			Add:    nodesToAdd,
			Update: nodesToUpdate,
			Delete: nodeIDsToDelete,
		}); err != nil {
			utils.Error("❌订阅【%s】节点同步写入失败，已回滚：%v", subName, err)
			return err
		}
	}

	actualUpdateCount := 0
	if len(nodesToAdd) > 0 {
		utils.Info("✅批量添加 %d 个节点成功", len(nodesToAdd))
	}
	if len(nodesToUpdate) > 0 {
		actualUpdateCount = len(nodesToUpdate)
		utils.Info("✏️批量更新 %d 个节点的名称/链接", actualUpdateCount)
	}
	deleteCount := len(nodeIDsToDelete)
	if deleteCount > 0 {
		utils.Info("🗑️批量删除 %d 个失效节点", deleteCount)
	}

	utils.Info("✅订阅【%s】节点同步完成，总节点【%d】个，成功处理【%d】个，新增节点【%d】个，更新节点【%d】个，已存在节点【%d】个，删除失效【%d】个", subName, len(proxys), addSuccessCount+skipCount, addSuccessCount, actualUpdateCount, skipCount, deleteCount)
	// 重新查找机场以获取最新信息并更新成功次数
	airport, err = models.GetAirportByID(id)
	if err != nil {
		utils.Error("获取机场 %s 失败:  %v", subName, err)
		return err
	}
	airport.SuccessCount = addSuccessCount + skipCount
	// 当前时间
	now := time.Now()
	airport.LastRunTime = &now
	err1 := airport.Update()
	if err1 != nil {
		return err1
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	// 通过 reporter 报告任务完成
	reporter.ReportComplete(fmt.Sprintf("订阅更新完成 (新增: %d, 更新: %d, 已存在: %d, 删除: %d)", addSuccessCount, actualUpdateCount, skipCount, deleteCount), map[string]interface{}{
		"added":   addSuccessCount,
		"updated": actualUpdateCount,
		"skipped": skipCount,
		"deleted": deleteCount,
	})

	// 触发webhook的完成事件
	duration := time.Since(startTime)
	durationStr := formatDurationSub(duration)

	// 构建用量信息文本
	var usageText string
	usageData := make(map[string]interface{})
	if usageInfo != nil {
		if usageInfo.Total != -1 {
			usageText = fmt.Sprintf("\n📊 用量信息\n⬆️ 上传: %s\n⬇️ 下载: %s\n📦 总量: %s\n⏳ 过期: %s",
				utils.FormatBytes(usageInfo.Upload),
				utils.FormatBytes(usageInfo.Download),
				utils.FormatBytes(usageInfo.Total),
				time.Unix(usageInfo.Expire, 0).Format("2006-01-02 15:04:05"))
			usageData["upload"] = usageInfo.Upload
			usageData["download"] = usageInfo.Download
			usageData["total"] = usageInfo.Total
			usageData["expire"] = usageInfo.Expire
		}
	}

	nData := map[string]interface{}{
		"id":       id,
		"name":     subName,
		"status":   "success",
		"success":  addSuccessCount + skipCount,
		"duration": duration.Milliseconds(),
	}
	if len(usageData) > 0 {
		nData["usage"] = usageData
	}

	notifications.Publish("subscription.sync_succeeded", notifications.Payload{
		Title:   "订阅更新完成",
		Message: fmt.Sprintf("✅订阅【%s】节点同步完成，耗时 %s，总节点【%d】个，成功处理【%d】个，新增节点【%d】个，更新节点【%d】个，已存在节点【%d】个，删除失效【%d】个%s", subName, durationStr, len(proxys), addSuccessCount+skipCount, addSuccessCount, actualUpdateCount, skipCount, deleteCount, usageText),
		Data:    nData,
	})
	return nil

}

// formatDurationSub 格式化时长为人类可读字符串
func formatDurationSub(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.0f秒", d.Seconds())
	}
	if d < time.Hour {
		return fmt.Sprintf("%.0f分%.0f秒", d.Minutes(), math.Mod(d.Seconds(), 60))
	}
	return fmt.Sprintf("%.0f时%.0f分", d.Hours(), math.Mod(d.Minutes(), 60))
}

// applyAirportNodeFilter 应用机场节点过滤规则
// 根据机场配置的白名单/黑名单规则过滤代理节点
func applyAirportNodeFilter(airport *models.Airport, proxys []protocol.Proxy) []protocol.Proxy {
	if airport == nil {
		return proxys
	}

	nameWhitelist, hasNameWhitelist := utils.CompileNodeNameFilter(airport.NodeNameWhitelist)
	nameBlacklist, hasNameBlacklist := utils.CompileNodeNameFilter(airport.NodeNameBlacklist)
	hasProtocolWhitelist := airport.ProtocolWhitelist != ""
	hasProtocolBlacklist := airport.ProtocolBlacklist != ""

	// 如果没有任何过滤规则，直接返回
	if !hasNameWhitelist && !hasNameBlacklist && !hasProtocolWhitelist && !hasProtocolBlacklist {
		return proxys
	}

	// 解析协议白名单和黑名单
	protocolWhitelistMap := make(map[string]bool)
	protocolBlacklistMap := make(map[string]bool)

	if hasProtocolWhitelist {
		for _, p := range strings.Split(airport.ProtocolWhitelist, ",") {
			p = strings.TrimSpace(strings.ToLower(p))
			if p != "" {
				protocolWhitelistMap[p] = true
			}
		}
	}

	if hasProtocolBlacklist {
		for _, p := range strings.Split(airport.ProtocolBlacklist, ",") {
			p = strings.TrimSpace(strings.ToLower(p))
			if p != "" {
				protocolBlacklistMap[p] = true
			}
		}
	}

	// 过滤节点
	result := make([]protocol.Proxy, 0, len(proxys))
	for _, proxy := range proxys {
		nodeName := strings.TrimSpace(proxy.Name)
		nodeProto := strings.ToLower(proxy.Type)

		// 1. 名称黑名单检查（优先级最高）
		if hasNameBlacklist && utils.MatchesNodeNameFilter(nameBlacklist, nodeName) {
			continue
		}

		// 2. 名称白名单检查
		if hasNameWhitelist && !utils.MatchesNodeNameFilter(nameWhitelist, nodeName) {
			continue
		}

		// 3. 协议黑名单检查
		if len(protocolBlacklistMap) > 0 && protocolBlacklistMap[nodeProto] {
			continue
		}

		// 4. 协议白名单检查
		if len(protocolWhitelistMap) > 0 && !protocolWhitelistMap[nodeProto] {
			continue
		}

		result = append(result, proxy)
	}

	return result
}

// applyAirportNodeRename 应用机场节点重命名规则
// 根据机场配置的预处理规则对节点名称进行替换
func applyAirportNodeRename(airport *models.Airport, proxys []protocol.Proxy) []protocol.Proxy {
	if airport == nil || airport.NodeNamePreprocess == "" {
		return proxys
	}

	// 应用预处理规则到每个节点
	for i := range proxys {
		originalName := proxys[i].Name
		processedName := utils.PreprocessNodeName(airport.NodeNamePreprocess, originalName)
		if processedName != originalName {
			proxys[i].Name = processedName
		}
	}

	return proxys
}

// applyAirportDeduplication 应用机场高级去重规则
// 根据机场配置的去重规则对代理节点进行去重
func applyAirportDeduplication(airport *models.Airport, proxys []protocol.Proxy) []protocol.Proxy {
	if airport == nil || airport.DeduplicationRule == "" {
		return proxys
	}

	// 解析去重配置
	var config models.DeduplicationConfig
	if err := json.Unmarshal([]byte(airport.DeduplicationRule), &config); err != nil {
		utils.Warn("解析机场去重规则失败: %v", err)
		return proxys
	}

	// 只有 protocol 模式才进行高级去重
	if config.Mode != "protocol" || len(config.ProtocolRules) == 0 {
		return proxys
	}

	// 按协议字段去重
	seen := make(map[string]bool)
	var result []protocol.Proxy

	for _, proxy := range proxys {
		protoType := strings.ToLower(proxy.Type)
		fields, exists := config.ProtocolRules[protoType]
		if !exists || len(fields) == 0 {
			// 该协议未配置去重规则，保留节点
			result = append(result, proxy)
			continue
		}

		// 生成去重Key（需传入协议类型用于解析）
		key := generateProxyDeduplicationKey(proxy, protoType, fields)
		if key == "" {
			result = append(result, proxy)
			continue
		}

		// 加上协议类型前缀，避免不同协议间Key冲突
		fullKey := protoType + ":" + key
		if !seen[fullKey] {
			seen[fullKey] = true
			result = append(result, proxy)
		}
	}

	return result
}

// generateProxyDeduplicationKey 根据指定字段生成代理的去重Key
// 需要先生成节点链接，再解析获取完整协议结构体，才能正确提取嵌套字段
func generateProxyDeduplicationKey(proxy protocol.Proxy, protoType string, fields []string) string {
	// 生成节点链接
	link := GenerateProxyLink(proxy)
	if link == "" {
		return ""
	}

	// 解析链接获取完整协议结构体
	protoObj, err := parseProtoFromLink(link, protoType)
	if err != nil || protoObj == nil {
		return ""
	}

	// 使用反射获取嵌套字段值
	var parts []string
	for _, field := range fields {
		value := protocol.GetProtocolFieldValue(protoObj, field)
		parts = append(parts, field+":"+value)
	}
	return strings.Join(parts, "|")
}

// GenerateProxyLink 从 Proxy 结构体生成节点链接
func GenerateProxyLink(proxy protocol.Proxy) string {
	proxy.Name = strings.TrimSpace(proxy.Name)
	proxy.Server = utils.WrapIPv6Host(proxy.Server)
	link, err := protocol.EncodeProxyLink(proxy)
	if err != nil {
		return ""
	}
	return link
}

// applyAirportNodeUniquify 应用机场节点名称唯一化
// 在节点名称前添加机场标识前缀，防止多机场间节点名称重复
// 同一机场同一节点每次生成的名字保持一致（使用机场ID生成稳定前缀）
func applyAirportNodeUniquify(airport *models.Airport, proxys []protocol.Proxy) []protocol.Proxy {
	if airport == nil || !airport.NodeNameUniquify {
		return proxys
	}

	// 生成前缀: 使用用户自定义前缀 或 默认的 [A{id}] 格式
	var prefix string
	if airport.NodeNamePrefix != "" {
		prefix = airport.NodeNamePrefix
	} else {
		prefix = fmt.Sprintf("[A%d]", airport.ID)
	}

	// 为每个节点名称添加前缀
	for i := range proxys {
		proxys[i].Name = prefix + proxys[i].Name
	}

	return proxys
}

// parseProtoFromLink 根据协议类型解析链接获取结构体
func parseProtoFromLink(link string, protoType string) (interface{}, error) {
	protoObj, detectedProto, err := protocol.DecodeProtocolObject(link)
	if err != nil {
		return nil, err
	}
	if detectedProto != protoType {
		return nil, fmt.Errorf("unsupported protocol: %s", protoType)
	}
	return protoObj, nil
}
