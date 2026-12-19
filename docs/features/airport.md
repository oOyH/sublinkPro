# 机场订阅管理

SublinkPro 提供了完善的机场订阅管理功能，不仅能将订阅转换为节点，还能全方位监控和管理您的机场服务。

---

## 💡 核心功能

| 功能 | 说明 |
|:---|:---|
| **📥 多格式导入** | 支持 Clash、V2Ray订阅格式的自动解析与导入 |
| **⏱️ 智能定时更新** | 内置 Crontab 级调度器，支持按时间间隔或 Cron 表达式自动更新订阅，确保节点时刻在线 |
| **📊 流量用量监控** | 自动解析订阅返回的 `Subscription-Userinfo` 头，直观展示**已用上传**、**已用下载**、**总流量**及**过期时间** |
| **🚀 立即更新机制** | 支持一键「立即拉取」，配合实时回调机制，无需刷新页面即可看到最新的流量数据和节点列表 |
| **🤖 Bot 集成管理** | 通过 Telegram Bot 可随时查询各订阅的剩余流量、到期时间，并支持远程触发更新任务 |

### VLESS XHTTP 兼容说明

- 机场订阅导入现已支持 `vless://` 链接中的 `type=xhttp`。
- 当上游订阅是 Clash / mihomo YAML 且节点为 `type: vless`、`network: xhttp` 时，系统会识别 `xhttp-opts` 并回写为 VLESS URL。
- 当前已支持的 URL 顶层字段包括：`type`、`path`、`host`、`mode`、`extra`；`extra` 中的已映射字段会与 mihomo `xhttp-opts` 双向转换。
- `extra` 已支持映射的字段包括：`headers`、`noGRPCHeader`、`xPadding*`、`uplink*`、`sessionID*/session*`、`seq*`、`sc*`、`xmux`（兼容 `reuseSettings`，对应 Clash 侧 `reuse-settings`）及其子字段，以及 `downloadSettings` 及其常用嵌套字段（包括 `reuse-settings`、`realityOpts`、`echOpts`）。
- `downloadSettings.realityOpts` 中的 `publicKey`、`shortId`、`spiderX`、`supportX25519MLKEM768`、`mldsa65Verify` 会与 Clash 的 `reality-opts` 字段双向映射，未识别的扩展字段原样保留。
- 未在映射表中的 XHTTP 扩展字段当前不会写入 Clash 输出，也不会被静默降级成 `http`、`h2` 或 `grpc`。

### Clash / mihomo 布尔值兼容

- 已识别的节点布尔字段（`udp`、`tls`、`skip-cert-verify`、`tfo`、`disable-sni`）和策略组字段（`include-all`、`include-all-providers`）支持原生 YAML 布尔值，也兼容带引号的小写字符串 `"true"` / `"false"`。
- 此规则适用于内联节点、策略组和 HTTP provider 导入，同样支持 YAML 别名及合并键。
- 节点名称、密码和未知扩展值保持原有字符串类型；其他无效布尔值仍会报告解析错误，不会被静默转换。

---

## 📱 界面展示

系统在订阅列表中清晰展示了每个机场的详细状态，包括：
- 上次更新时间
- 下次计划更新时间
- 可视化的流量进度条

让您对机场使用情况一目了然。

---

## 使用流程

### 添加机场订阅

1. 进入「机场管理」页面
2. 点击「添加机场」
3. 填写订阅链接和名称
4. 配置更新策略（可选）
5. 保存并拉取节点

### 配置定时更新

支持两种定时更新方式：

| 方式 | 说明 |
|:---|:---|
| **按间隔更新** | 设置固定时间间隔，如每 6 小时更新一次 |
| **Cron 表达式** | 灵活的 Cron 表达式配置，如 `0 */6 * * *` |

### 流量监控

系统自动解析订阅响应头中的 `Subscription-Userinfo`，提取以下信息：
- `upload`：已用上传流量
- `download`：已用下载流量
- `total`：总流量额度
- `expire`：到期时间戳

---

## Telegram Bot 集成

通过 Telegram Bot 可以：
- 查询各机场剩余流量
- 查看到期时间
- 远程触发订阅更新

详见 [Telegram 机器人文档](telegram-bot.md)

## 订阅解析不完整保护

- 当订阅的子链接仅部分解析成功（例如个别行格式错误或注释行之外的非法链接）时，系统会保留本次未匹配到的旧节点，避免机场临时返回残缺列表导致节点被误删。
- 订阅请求返回非 2xx HTTP 状态码时按失败处理，不会更新或清理现有节点。
- 明文链接订阅会忽略以 `#` 开头的注释行。
- 新增、更新和删除节点在单个数据库事务中提交；任一写入失败会整体回滚并保留旧节点，节点缓存仅在提交成功后刷新。

### Clash / mihomo `proxy-providers` 兼容说明

- 机场订阅导入支持 Clash / mihomo YAML 中的 `proxy-providers`：当顶层没有 `proxies` 但 provider 中包含节点时，会展开并导入为普通节点。
- 当前支持远程拉取 `type: http` 的 provider，复用机场订阅本身的代理下载、忽略 TLS 证书验证等行为；provider 请求会携带与订阅一致的 `User-Agent`。
- 优先展开 `proxy-groups[].use` 引用到的 provider；当分组启用 `include-all` / `include-all-providers`，或配置中没有任何分组引用时，会按配置声明顺序展开所有 HTTP provider。
- Provider 响应支持标准 YAML 顶层 `proxies`，包括节点中的带宽字段（例如 `"11 Mbps"`、`"500"` 或整数 Mbps）；如果 provider 返回的是 base64 或明文 URI 行列表，也会按普通订阅链接兼容解析。
- 支持 provider 内联 `proxies`；同一 URL 的 provider 只拉取一次，单次展开的 provider 数量上限为 64、单个响应体上限为 16 MiB。
- 只要任一 provider 获取或解析失败，本次订阅会标记为不完整，保留未匹配到的旧节点；若最终未解析出任何节点则按失败处理。
- 当前不会实现本地 `file` provider、provider 缓存、定时健康检查、完整 mihomo override 语义或 provider 自身的 `proxy` 路由；这些运行时能力仍应由 Clash / mihomo 客户端处理。
