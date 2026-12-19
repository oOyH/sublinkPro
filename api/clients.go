package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sublink/models"
	"sublink/node"
	"sublink/node/protocol"
	"sublink/utils"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

const subscriptionNameContextKey = "resolvedSubscriptionName"

var testGetClientAfterResolveSubscriptionNameHook func(*gin.Context)

func setResolvedSubscriptionName(c *gin.Context, subName string) {
	c.Set(subscriptionNameContextKey, subName)
}

func getResolvedSubscriptionName(c *gin.Context) (string, bool) {
	value, ok := c.Get(subscriptionNameContextKey)
	if !ok {
		return "", false
	}

	subName, ok := value.(string)
	if !ok || subName == "" {
		return "", false
	}

	return subName, true
}

func resolvedSubscriptionNameOrWriteError(c *gin.Context) (string, bool) {
	subName, ok := getResolvedSubscriptionName(c)
	if !ok {
		c.Writer.WriteString("订阅名为空")
		return "", false
	}

	return subName, true
}

func GetClient(c *gin.Context) {
	// 获取协议头
	token := c.Query("token")
	ClientIndex := c.Query("client") // 客户端标识
	if token == "" {
		utils.Warn("token为空")
		c.Writer.WriteString("Not Found")
		return
	}

	// 从分享表查找 token
	share, err := models.GetSubscriptionShareByToken(strings.ToLower(token))
	if err != nil {
		utils.Warn("无效的分享token: %s", token)
		c.Writer.WriteString("无效的分享链接")
		return
	}

	// 检查是否过期
	if share.IsExpired() {
		utils.Warn("分享链接已过期: %s", token)
		c.Writer.WriteString("分享链接已过期")
		return
	}

	// 检查最大访问次数限制
	if share.IsAccessLimitReached() {
		utils.Warn("分享链接已达到最大访问次数限制: %s (%d/%d)", token, share.AccessCount, share.MaxAccessCount)
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"msg": "分享链接已达到最大访问次数限制",
		})
		return
	}

	// 检查 User-Agent 白名单
	if !share.IsUserAgentAllowed(c.GetHeader("User-Agent")) {
		utils.Warn("分享链接 User-Agent 受限: %s (ua=%s)", token, c.GetHeader("User-Agent"))
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"msg": "当前客户端 User-Agent 不在允许访问列表",
		})
		return
	}

	// 获取关联订阅
	var sub models.Subcription
	sub.ID = share.SubscriptionID
	if err := sub.Find(); err != nil {
		utils.Warn("订阅不存在: %d", share.SubscriptionID)
		c.Writer.WriteString("订阅不存在")
		return
	}
	setResolvedSubscriptionName(c, sub.Name)
	if testGetClientAfterResolveSubscriptionNameHook != nil {
		testGetClientAfterResolveSubscriptionNameHook(c)
	}

	// IP 黑白名单检查
	if sub.IPBlacklist != "" && utils.IsIpInCidr(c.ClientIP(), sub.IPBlacklist) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"msg": "IP受限(IP已被加入黑名单)",
		})
		return
	}
	if sub.IPWhitelist != "" && !utils.IsIpInCidr(c.ClientIP(), sub.IPWhitelist) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"msg": "IP受限(您的IP不在允许访问列表)",
		})
		return
	}

	// 原子更新访问统计并校验最大访问次数上限（防止并发绕过）
	allowed, err := share.ConsumeAccess()
	if err != nil {
		utils.Warn("记录分享访问失败: %s, err=%v", token, err)
	} else if !allowed {
		utils.Warn("分享链接已达到最大访问次数限制: %s", token)
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"msg": "分享链接已达到最大访问次数限制",
		})
		return
	}

	// 保存 ShareID 到上下文，供IP日志记录使用
	c.Set("shareID", share.ID)

	// 判断是否带客户端参数（大小写不敏感，支持 mihomo 别名与内置纯文本 uri）
	switch strings.ToLower(strings.TrimSpace(ClientIndex)) {
	case "clash", "mihomo":
		GetClash(c)
		return
	case "surge":
		GetSurge(c)
		return
	case "v2ray":
		GetV2ray(c)
		return
	case "uri", "plain":
		GetURI(c)
		return
	}

	// 自动识别客户端
	ua := strings.ToLower(c.GetHeader("User-Agent"))
	if strings.Contains(ua, "clash") || strings.Contains(ua, "mihomo") {
		GetClash(c)
		return
	}
	if strings.Contains(ua, "surge") {
		GetSurge(c)
		return
	}
	GetV2ray(c)
}

var subscriptionURIPrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

// GetURI 输出纯文本逐行节点 URI 订阅（不进行 Base64 编码）。
func GetURI(c *gin.Context) {
	renderLinkSubscription(c, true)
}

func GetV2ray(c *gin.Context) {
	renderLinkSubscription(c, false)
}

func renderLinkSubscription(c *gin.Context, plainURI bool) {
	var sub models.Subcription
	subName, ok := resolvedSubscriptionNameOrWriteError(c)
	if !ok {
		return
	}
	sub.Name = subName
	err := sub.Find()
	if err != nil {
		c.Writer.WriteString("找不到这个订阅:" + subName)
		return
	}
	clientType := "v2ray"
	if plainURI {
		clientType = "uri"
	}
	err = sub.GetSub(clientType)
	if err != nil {
		c.Writer.WriteString("读取错误")
		return
	}

	// 根据配置决定是否实时刷新用量信息
	if sub.RefreshUsageOnRequest {
		node.RefreshUsageForSubscriptionNodes(sub.Nodes)
	}
	c.Writer.Header().Set("subscription-userinfo", getSubscriptionUsage(sub.Nodes))
	if plainURI {
		c.Writer.Header().Set("profile-title", url.QueryEscape(subName))
	}
	c.Set("subname", subName)
	filename := fmt.Sprintf("%s.txt", subName)
	encodedFilename := url.QueryEscape(filename)
	c.Writer.Header().Set("Content-Disposition", "inline; filename*=utf-8''"+encodedFilename)
	if plainURI {
		c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		c.Writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	// 如果是HEAD请求将不进行订阅内容相关输出
	if c.Request.Method == "HEAD" {
		return
	}

	var linksBuf strings.Builder
	appendLink := func(link string) {
		trimmed := strings.TrimSpace(link)
		if plainURI {
			prefix := subscriptionURIPrefix.FindStringIndex(trimmed)
			if prefix == nil || prefix[1] == len(trimmed) {
				return
			}
			linksBuf.WriteString(trimmed)
			linksBuf.WriteByte('\n')
			return
		}
		linksBuf.WriteString(link)
		linksBuf.WriteByte('\n')
	}

	for idx, v := range sub.Nodes {
		// 应用预处理规则到 LinkName
		processedLinkName := utils.PreprocessNodeName(sub.NodeNamePreprocess, v.LinkName)
		nodeLink := v.Link
		if sub.NodeNameRule != "" {
			nodeLink = buildRenamedNodeLink(v, processedLinkName, sub.NodeNameRule, v.Link, idx+1)
		}
		multiLinks := splitMultiNodeLinks(v.Link)
		switch {
		// 如果包含多条节点
		case len(multiLinks) > 1:
			// 对每个链接应用重命名
			if sub.NodeNameRule != "" {
				for i, link := range multiLinks {
					multiLinks[i] = buildRenamedNodeLink(v, processedLinkName, sub.NodeNameRule, link, idx+1)
				}
			}
			for _, link := range multiLinks {
				appendLink(link)
			}
			continue
		//如果是订阅转换（以 http:// 或 https:// 开头，但不是HTTP/HTTPS代理节点）
		case (strings.HasPrefix(v.Link, "http://") || strings.HasPrefix(v.Link, "https://")) && !protocol.IsHTTPLink(v.Link):
			resp, err := http.Get(v.Link)
			if err != nil {
				utils.Error("Error getting link: %v", err)
				if plainURI {
					continue
				}
				return
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			rawText := string(body)
			if !plainURI || !strings.Contains(rawText, "://") {
				rawText = utils.Base64Decode(rawText)
			}
			if plainURI {
				for _, line := range strings.Split(rawText, "\n") {
					appendLink(line)
				}
			} else {
				linksBuf.WriteString(rawText)
				linksBuf.WriteByte('\n')
			}
		// 默认
		default:
			appendLink(nodeLink)
		}
	}

	output := linksBuf.String()
	// 执行脚本
	for _, script := range sub.ScriptsWithSort {
		res, err := utils.RunScript(script.Content, output, clientType)
		if err != nil {
			utils.Error("Script execution failed: %v", err)
			continue
		}
		output = res
	}
	if !plainURI {
		output = utils.Base64Encode(output)
	}
	c.Writer.WriteString(output)
}
func buildNodeExportName(node models.Node, processedLinkName, nodeNameRule, link string, index int) string {
	if nodeNameRule == "" {
		return node.LinkName
	}
	return utils.RenameNode(nodeNameRule, models.BuildNodeRenameInfo(node, processedLinkName, protocol.GetProtocolFromLink(link), index))
}

func buildRenamedNodeLink(node models.Node, processedLinkName, nodeNameRule, link string, index int) string {
	newName := buildNodeExportName(node, processedLinkName, nodeNameRule, link, index)
	return utils.RenameNodeLink(link, newName)
}

// splitMultiNodeLinks 仅在逗号后紧跟已知协议前缀时才按多链接拆分，
// 避免把单条链接中未编码的逗号参数（如 mport=20000-30000,40000、alpn=h2,http/1.1）误拆碎。
func splitMultiNodeLinks(raw string) []string {
	if !strings.Contains(raw, ",") {
		return []string{raw}
	}
	parts := strings.Split(raw, ",")
	merged := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if len(merged) == 0 {
			merged = append(merged, trimmed)
			continue
		}
		if hasProxyLinkSchemePrefix(trimmed) {
			merged = append(merged, trimmed)
		} else {
			merged[len(merged)-1] += "," + part
		}
	}
	return merged
}

func hasProxyLinkSchemePrefix(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	idx := strings.Index(lower, "://")
	if idx <= 0 {
		return false
	}
	scheme := lower[:idx]
	switch scheme {
	case "ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hy", "hysteria2", "hy2", "tuic", "anytls", "socks", "socks5", "socks5h", "http", "https", "wireguard", "wg":
		return true
	default:
		return false
	}
}

// uniqueClientProxyName 为客户端导出的代理名称做最终去重。
// Clash 和 Surge 都使用代理名称做组引用，重名会导致后续引用落到错误节点。
func uniqueClientProxyName(baseName string, usedNames map[string]int) string {
	return utils.UniqueClientProxyName(baseName, usedNames)
}

// buildClashNodeNameMap 预先计算每个节点最终可引用的唯一代理名称。
// 后续节点链接重命名、代理组和 dialer-proxy 都复用这张表，保证引用名称一致。
func buildClashNodeNameMap(sub models.Subcription) map[int]string {
	nodeNameMap := make(map[int]string)
	usedNames := make(map[string]int)
	for idx, v := range sub.Nodes {
		processedLinkName := utils.PreprocessNodeName(sub.NodeNamePreprocess, v.LinkName)
		finalName := buildNodeExportName(v, processedLinkName, sub.NodeNameRule, v.Link, idx+1)
		nodeNameMap[v.ID] = uniqueClientProxyName(finalName, usedNames)
	}
	return nodeNameMap
}

// buildUsedClientProxyNames 将已分配的客户端代理名称转为占用表。
// 多 URL 节点拆分后还会追加多条代理，需要基于已有名称继续分配后缀。
func buildUsedClientProxyNames(nodeNameMap map[int]string) map[string]int {
	usedNames := make(map[string]int, len(nodeNameMap))
	for _, name := range nodeNameMap {
		trimmedName := strings.TrimSpace(name)
		if trimmedName == "" {
			continue
		}
		usedNames[trimmedName] = 1
	}
	return usedNames
}

func addDialerProxyNameAlias(aliasToFinal map[string]string, conflicts map[string]bool, alias, finalName string) {
	alias = strings.TrimSpace(alias)
	finalName = strings.TrimSpace(finalName)
	if alias == "" || finalName == "" || conflicts[alias] {
		return
	}
	if existing, exists := aliasToFinal[alias]; exists && existing != finalName {
		delete(aliasToFinal, alias)
		conflicts[alias] = true
		return
	}
	aliasToFinal[alias] = finalName
}

func buildDialerProxyNameMap(nodes []models.Node, nodeNameMap map[int]string) map[string]string {
	aliasToFinal := make(map[string]string)
	conflicts := make(map[string]bool)
	for _, node := range nodes {
		finalName := nodeNameMap[node.ID]
		addDialerProxyNameAlias(aliasToFinal, conflicts, finalName, finalName)
		addDialerProxyNameAlias(aliasToFinal, conflicts, node.LinkName, finalName)
		addDialerProxyNameAlias(aliasToFinal, conflicts, node.Name, finalName)
	}
	return aliasToFinal
}

func normalizeDialerProxyName(name string, dialerProxyNameMap map[string]string) string {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return ""
	}
	if finalName, ok := dialerProxyNameMap[trimmedName]; ok {
		return finalName
	}
	return trimmedName
}

func resolveClashDialerProxy(node models.Node, finalNodeName string, chainNodeDialerMap map[string]string, targetNodeDialerMap map[int]string, dialerProxyNameMap map[string]string) string {
	dialerProxy := strings.TrimSpace(node.DialerProxyName)
	if chainDialer, exists := chainNodeDialerMap[finalNodeName]; exists {
		dialerProxy = chainDialer
	} else if targetDialer, exists := targetNodeDialerMap[node.ID]; exists {
		dialerProxy = targetDialer
	}
	return normalizeDialerProxyName(dialerProxy, dialerProxyNameMap)
}

func GetClash(c *gin.Context) {
	var sub models.Subcription
	subName, ok := resolvedSubscriptionNameOrWriteError(c)
	if !ok {
		return
	}
	sub.Name = subName
	err := sub.Find()
	if err != nil {
		c.Writer.WriteString("找不到这个订阅:" + subName)
		return
	}
	err = sub.GetSub("clash")
	if err != nil {
		c.Writer.WriteString("读取错误")
		return
	}
	var urls []protocol.Urls

	// 根据配置决定是否实时刷新用量信息
	if sub.RefreshUsageOnRequest {
		node.RefreshUsageForSubscriptionNodes(sub.Nodes)
	}
	c.Writer.Header().Set("subscription-userinfo", getSubscriptionUsage(sub.Nodes))
	c.Set("subname", subName)
	// 如果是HEAD请求将不进行订阅内容相关输出
	if c.Request.Method == "HEAD" {
		return
	}

	// 获取链式代理规则
	chainRules := models.GetEnabledChainRulesBySubscriptionID(sub.ID)

	// 构建节点ID到最终名称的映射（用于链式代理规则解析）
	nodeNameMap := buildClashNodeNameMap(sub)
	dialerProxyNameMap := buildDialerProxyNameMap(sub.Nodes, nodeNameMap)

	// 收集自定义代理组
	customGroups := models.CollectCustomProxyGroups(chainRules, sub.Nodes, nodeNameMap)

	// ========== 第一阶段：预先收集所有链路的中间节点 dialer-proxy 映射 ==========
	// key: 节点名称, value: 该节点应设置的 dialer-proxy
	chainNodeDialerMap := make(map[string]string)
	// 同时记录每个目标节点应使用的 FinalDialer
	targetNodeDialerMap := make(map[int]string)

	if len(chainRules) > 0 {
		for _, v := range sub.Nodes {
			// 检查该节点是否匹配任何链式规则
			chainResult := models.ApplyChainRulesToNodeV2(v, chainRules, sub.Nodes, nodeNameMap)
			if chainResult != nil && chainResult.FinalDialer != "" {
				// 记录目标节点的 dialer-proxy
				targetNodeDialerMap[v.ID] = chainResult.FinalDialer
				// 收集链路中间节点的 dialer-proxy 映射
				for _, link := range chainResult.Links {
					// 只处理非代理组类型的中间节点（代理组类型的 dialer-proxy 由组本身处理）
					if !link.IsGroup && link.DialerProxy != "" {
						// 如果同一节点在多个规则中作为中间节点，使用最先匹配的
						if _, exists := chainNodeDialerMap[link.ProxyName]; !exists {
							chainNodeDialerMap[link.ProxyName] = link.DialerProxy
						}
					}
				}
				// 收集中间节点自定义代理组内节点的 dialer-proxy 映射
				for memberName, dialerProxy := range chainResult.GroupMemberDialerMap {
					if _, exists := chainNodeDialerMap[memberName]; !exists {
						chainNodeDialerMap[memberName] = dialerProxy
					}
				}
			}
		}
		utils.Debug("[ChainProxy] 收集完成: 目标节点=%d, 中间节点=%d", len(targetNodeDialerMap), len(chainNodeDialerMap))
	}

	// Clash 多 URL 节点会展开成多条 proxy，展开后的名称也必须参与全局去重。
	clashURLNameCounters := make(map[int]int)
	clashURLUsedNames := buildUsedClientProxyNames(nodeNameMap)

	// ========== 第二阶段：遍历节点生成配置 ==========
	for _, v := range sub.Nodes {
		// 计算 dialer-proxy（链式代理规则）
		// 优先级：中间节点映射 > 目标节点映射 > 节点自身设置
		finalNodeName := nodeNameMap[v.ID]
		// 使用已唯一化的名称重写链接，确保 proxy.name 与代理组、dialer-proxy 引用一致。
		nodeLink := utils.RenameNodeLink(v.Link, finalNodeName)
		dialerProxy := resolveClashDialerProxy(v, finalNodeName, chainNodeDialerMap, targetNodeDialerMap, dialerProxyNameMap)

		multiLinks := splitMultiNodeLinks(v.Link)
		switch {
		// 如果包含多条节点
		case len(multiLinks) > 1:
			for _, link := range multiLinks {
				clashURLNameCounters[v.ID]++
				linkName := finalNodeName
				if clashURLNameCounters[v.ID] > 1 {
					// 第一条使用节点主名称，后续拆分链接在完整名称末尾追加 -2、-3 等后缀。
					linkName = uniqueClientProxyName(finalNodeName, clashURLUsedNames)
				}
				renamedLink := utils.RenameNodeLink(link, linkName)
				urls = append(urls, protocol.Urls{
					Url:             renamedLink,
					DialerProxyName: dialerProxy,
				})
			}
			continue
		//如果是订阅转换（以 http:// 或 https:// 开头，但不是HTTP/HTTPS代理节点）
		case (strings.HasPrefix(v.Link, "http://") || strings.HasPrefix(v.Link, "https://")) && !protocol.IsHTTPLink(v.Link):
			resp, err := http.Get(v.Link)
			if err != nil {
				utils.Error("获取包含链接失败: %v", err)
				continue
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			nodes := utils.Base64Decode(string(body))
			links := strings.Split(nodes, "\n")
			for _, link := range links {
				urls = append(urls, protocol.Urls{
					Url:             link,
					DialerProxyName: dialerProxy,
				})
			}
		// 默认
		default:
			urls = append(urls, protocol.Urls{
				Url:             nodeLink,
				DialerProxyName: dialerProxy,
				ClashExtra:      v.ClashExtra,
			})
		}
	}

	var configs protocol.OutputConfig
	err = json.Unmarshal([]byte(sub.Config), &configs)
	if err != nil {
		c.Writer.WriteString("配置读取错误")
		return
	}

	// 如果启用 Host 替换，填充 HostMap
	if configs.ReplaceServerWithHost {
		configs.HostMap = models.GetHostMap()
	}

	// 添加自定义代理组到配置
	if len(customGroups) > 0 {
		configs.CustomProxyGroups = make([]protocol.CustomProxyGroup, 0, len(customGroups))
		for _, g := range customGroups {
			cpg := protocol.CustomProxyGroup{
				Name:    g.Name,
				Type:    g.Type,
				Proxies: g.Proxies,
			}
			if g.URLTestConfig != nil {
				cpg.URL = g.URLTestConfig.URL
				cpg.Interval = g.URLTestConfig.Interval
				cpg.Tolerance = g.URLTestConfig.Tolerance
				cpg.Strategy = g.URLTestConfig.Strategy
			}
			configs.CustomProxyGroups = append(configs.CustomProxyGroups, cpg)
		}
	}

	DecodeClash, err := protocol.EncodeClash(urls, configs)
	if err != nil {
		c.Writer.WriteString(err.Error())
		return
	}
	filename := fmt.Sprintf("%s.yaml", subName)
	encodedFilename := url.QueryEscape(filename)
	c.Writer.Header().Set("Content-Disposition", "inline; filename*=utf-8''"+encodedFilename)
	c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")

	// 执行脚本
	for _, script := range sub.ScriptsWithSort {
		res, err := utils.RunScript(script.Content, string(DecodeClash), "clash")
		if err != nil {
			utils.Error("Script execution failed: %v", err)
			continue
		}
		DecodeClash = []byte(res)
	}
	// 还原 yaml.v3 转义的国旗与 Emoji（如 \U0001F1ED\U0001F1F0），让 Clash/Mihomo 订阅直出可读字符。
	c.Writer.WriteString(readableClashYAML(DecodeClash))
}

// 匹配双引号标量前的 YAML 属性；分隔处可有换行和行注释。
const yamlBreaks = `\r\n\x{85}\x{2028}\x{2029}`

var clashQuotedProperties = regexp.MustCompile(`^(?:[!&][^ \t` + yamlBreaks + `]*(?:[ \t` + yamlBreaks + `]+|#[^` + yamlBreaks + `]*[` + yamlBreaks + `])+)+"`)

// yaml.v3 会把国旗等字符写成 \UXXXXXXXX。只还原双引号标量里的可打印字符，
// 保留引号和其他转义，避免改写正则、注释或块文本中的字面反斜杠。
func readableClashYAML(data []byte) string {
	if !bytes.Contains(data, []byte(`\U`)) {
		return string(data)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return string(data)
	}

	// yaml.Node 的列按字符计数。按节点顺序推进游标，直接在编码结果上取字节区间。
	pos, line, column := len(data)-len(bytes.TrimPrefix(data, []byte("\uFEFF"))), 1, 1
	offset := func(n *yaml.Node) int {
		for pos < len(data) && (line < n.Line || column < n.Column) {
			r, size := utf8.DecodeRune(data[pos:])
			pos += size
			switch r {
			case '\r':
				if pos < len(data) && data[pos] == '\n' {
					pos++
				}
				fallthrough
			case '\n', '\u0085', '\u2028', '\u2029':
				line, column = line+1, 1
			default:
				column++
			}
		}
		return pos
	}
	var out strings.Builder
	last := 0
	var visit func(*yaml.Node)
	visit = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode && n.Style&yaml.DoubleQuotedStyle != 0 {
			i := offset(n)
			if i >= len(data) {
				return
			}
			if data[i] != '"' {
				// 节点可能从锚点或显式标签起始，不要误把脚本注释里的引号当成值。
				prefix := clashQuotedProperties.Find(data[i:])
				if prefix == nil {
					return
				}
				i += len(prefix) - 1
			}
			for i++; i < len(data) && data[i] != '"'; i++ {
				if data[i] != '\\' {
					continue
				}
				i++ // 已转义的反斜杠不会开始新的 Unicode 转义。
				if i+9 > len(data) || data[i] != 'U' {
					continue
				}
				value, err := strconv.ParseUint(string(data[i+1:i+9]), 16, 32)
				if r := rune(value); err == nil && r > 0xffff && unicode.IsPrint(r) {
					if last == 0 {
						out.Grow(len(data))
					}
					out.Write(data[last : i-1])
					out.WriteRune(r)
					last = i + 9
				}
				i += 8
			}
		}
		for _, child := range n.Content {
			visit(child)
		}
	}
	visit(&doc)
	if last == 0 {
		return string(data)
	}
	out.Write(data[last:])
	return out.String()
}

func GetSurge(c *gin.Context) {
	var sub models.Subcription
	subName, ok := resolvedSubscriptionNameOrWriteError(c)
	if !ok {
		return
	}
	sub.Name = subName
	err := sub.Find()
	if err != nil {
		c.Writer.WriteString("找不到这个订阅:" + subName)
		return
	}
	err = sub.GetSub("surge")
	if err != nil {
		c.Writer.WriteString("读取错误")
		return
	}
	urls := []string{}

	// 根据配置决定是否实时刷新用量信息
	if sub.RefreshUsageOnRequest {
		node.RefreshUsageForSubscriptionNodes(sub.Nodes)
	}
	c.Writer.Header().Set("subscription-userinfo", getSubscriptionUsage(sub.Nodes))
	c.Set("subname", subName)
	// 如果是HEAD请求将不进行订阅内容相关输出
	if c.Request.Method == "HEAD" {
		return
	}
	// Surge 的 [Proxy] 名称同样需要全局唯一，否则代理组引用会出现歧义。
	nodeNameMap := buildClashNodeNameMap(sub)
	surgeURLNameCounters := make(map[int]int)
	surgeURLUsedNames := buildUsedClientProxyNames(nodeNameMap)

	for _, v := range sub.Nodes {
		finalNodeName := nodeNameMap[v.ID]
		// Surge 的 [Proxy] 左侧名称来自链接名称，也要复用已唯一化结果。
		nodeLink := utils.RenameNodeLink(v.Link, finalNodeName)
		multiLinks := splitMultiNodeLinks(v.Link)
		switch {
		// 如果包含多条节点
		case len(multiLinks) > 1:
			for i, link := range multiLinks {
				surgeURLNameCounters[v.ID]++
				linkName := finalNodeName
				if surgeURLNameCounters[v.ID] > 1 {
					// 第一条使用节点主名称，后续拆分链接在完整名称末尾追加 -2、-3 等后缀。
					linkName = uniqueClientProxyName(finalNodeName, surgeURLUsedNames)
				}
				multiLinks[i] = utils.RenameNodeLink(link, linkName)
			}
			urls = append(urls, multiLinks...)
			continue
		//如果是订阅转换（以 http:// 或 https:// 开头，但不是HTTP/HTTPS代理节点）
		case (strings.HasPrefix(v.Link, "http://") || strings.HasPrefix(v.Link, "https://")) && !protocol.IsHTTPLink(v.Link):
			resp, err := http.Get(v.Link)
			if err != nil {
				utils.Error("Error getting link: %v", err)
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			nodes := utils.Base64Decode(string(body))
			links := strings.Split(nodes, "\n")
			urls = append(urls, links...)
		// 默认
		default:
			urls = append(urls, nodeLink)
		}
	}

	var configs protocol.OutputConfig
	err = json.Unmarshal([]byte(sub.Config), &configs)
	if err != nil {
		c.Writer.WriteString("配置读取错误")
		return
	}

	// 如果启用 Host 替换，填充 HostMap
	if configs.ReplaceServerWithHost {
		configs.HostMap = models.GetHostMap()
	}

	// log.Println("surge路径:", configs)
	DecodeClash, err := protocol.EncodeSurge(urls, configs)
	if err != nil {
		c.Writer.WriteString(err.Error())
		return
	}
	filename := fmt.Sprintf("%s.conf", subName)
	encodedFilename := url.QueryEscape(filename)
	c.Writer.Header().Set("Content-Disposition", "inline; filename*=utf-8''"+encodedFilename)
	c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")

	host := c.Request.Host
	url := c.Request.URL.String()
	// 如果包含头部更新信息
	if strings.Contains(DecodeClash, "#!MANAGED-CONFIG") {
		c.Writer.WriteString(DecodeClash)
		return
	}
	var domain string
	if c.Request.TLS != nil {
		domain = "https://" + host
	} else {
		domain = "http://" + host
	}
	proto := c.Request.Header.Get("X-Forwarded-Proto")
	if proto != "" {
		domain = proto + "://" + host
	}

	systemDomain, _ := models.GetSetting("system_domain")
	if systemDomain != "" {
		domain = systemDomain
	}
	// 否则就插入头部更新信息
	interval := fmt.Sprintf("#!MANAGED-CONFIG %s interval=86400 strict=false", domain+url)
	// 执行脚本
	for _, script := range sub.ScriptsWithSort {
		res, err := utils.RunScript(script.Content, DecodeClash, "surge")
		if err != nil {
			utils.Error("Script execution failed: %v", err)
			continue
		}
		DecodeClash = res
	}
	c.Writer.WriteString(string(interval + "\n" + DecodeClash))
}

// getSubscriptionUsage 计算订阅的流量使用情况
func getSubscriptionUsage(nodes []models.Node) string {
	airportIDs := make(map[int]bool)
	for _, node := range nodes {
		if node.Source != "manual" && node.SourceID > 0 {
			airportIDs[node.SourceID] = true
		}
	}

	var upload, download, total int64
	var expire int64 = 0
	now := time.Now().Unix()

	utils.Debug("找到机场订阅数量: %d", len(airportIDs))

	for id := range airportIDs {
		airport, err := models.GetAirportByID(id)
		if err != nil {
			utils.Warn("获取机场信息失败 %d: %v", id, err)
			continue
		}
		if airport == nil {
			utils.Warn("机场 %d 数据为空", id)
			continue
		}
		if !airport.FetchUsageInfo {
			utils.Debug("机场 %d 未开启获取流量信息", id)
			continue
		}
		// 跳过已过期的机场
		if airport.UsageExpire > 0 && airport.UsageExpire < now {
			utils.Debug("机场 %d 已过期，跳过统计", id)
			continue
		}

		utils.Debug("机场数据 %d usage: U=%d, D=%d, T=%d, E=%d", id, airport.UsageUpload, airport.UsageDownload, airport.UsageTotal, airport.UsageExpire)

		// 累加流量（忽略负数）
		if airport.UsageUpload > 0 {
			upload += airport.UsageUpload
		}
		if airport.UsageDownload > 0 {
			download += airport.UsageDownload
		}
		if airport.UsageTotal > 0 {
			total += airport.UsageTotal
		}

		// 获取最近的过期时间
		if airport.UsageExpire > 0 {
			if expire == 0 || airport.UsageExpire < expire {
				expire = airport.UsageExpire
			}
		}
	}

	result := fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", upload, download, total, expire)
	utils.Debug("完成机场用量信息 subscription-userinfo构造: %s", result)
	return result
}
