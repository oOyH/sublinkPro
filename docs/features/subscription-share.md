# 订阅分享管理

全新的订阅分享管理功能，取代了原有的单一 Token 模式，提供更安全、更灵活的分享链接管理能力。

---

## 核心特点

| 特点 | 说明 |
|:---|:---|
| **多链接管理** | 每个订阅可创建多个独立的分享链接，方便分发给不同用户或场景 |
| **安全 Token** | 采用随机生成的安全 Token，也支持自定义 Token 便于记忆 |
| **过期策略** | 支持永不过期、按天数过期、指定时间过期三种策略 |
| **独立统计** | 每个分享链接独立记录访问次数和 IP 日志 |
| **启用/禁用** | 可随时启用或禁用单个分享链接，无需删除 |
| **Token 刷新** | 一键刷新 Token，旧链接立即失效，安全便捷 |
| **二维码生成** | 支持为每个分享链接生成二维码，方便移动端扫码导入 |

---

## ⏰ 过期策略

| 策略 | 说明 |
|:---|:---|
| **永不过期** | 链接长期有效，除非手动禁用或删除 |
| **按天数过期** | 从创建时起指定天数后自动失效，如 7 天、30 天 |
| **指定时间过期** | 设置具体的过期日期和时间，到期后自动失效 |

---

## 📋 使用场景

```
场景一：分用户管理
├── 为朋友 A 创建分享链接（永不过期）
├── 为朋友 B 创建分享链接（30天后过期）
└── 各自链接独立统计，互不影响

场景二：安全分享
├── 创建临时分享链接（24小时或指定时间过期）
├── 使用完毕后可立即禁用
└── 若链接泄露，可刷新Token使旧链接失效

场景三：访问追踪
├── 不同分享链接对应不同来源
├── 通过访问日志了解各链接的使用情况
└── IP 地理位置自动识别，了解用户分布
```

---

## 升级说明

> [!TIP]
> **默认分享**：系统升级后会自动为每个订阅创建一个「默认」分享链接，保持原有链接可用，确保平滑升级。

> [!NOTE]
> **客户端兼容**：分享链接支持自动识别客户端类型，也可通过 `client` 参数手动指定 `clash`/`mihomo`、`surge`、`v2ray`（Base64）或 `uri`/`plain`（纯文本 URI）格式；未携带 `User-Agent` 时默认输出纯文本 URI。

## VLESS XHTTP 输出说明

- 当订阅中的节点为 VLESS 且传输层为 `xhttp` 时，`/c?client=clash` 会输出 `network: xhttp` 与 `xhttp-opts`。
- `/c?client=v2ray`（Base64）与 `/c?client=uri`（纯文本）会继续输出 VLESS URL，并保留 `type=xhttp`、`path`、`host`、`mode` 与 `extra`。
- 为避免生成表面可用但实际失真的配置，系统不会把 `xhttp` 静默转换成 `http`、`h2` 或 `grpc`。
- Surge（iOS 6 / Mac 6.12+）已支持 VLESS 导出，覆盖 RAW/TCP、WebSocket、HTTPUpgrade、gRPC 与 XHTTP 传输层，支持 TLS / REALITY、Vision Flow 与 `alpn` / `sni` / `skip-cert-verify` / `tfo` / `udp-relay` / `underlying-proxy`；Surge 暂不支持的 ECH 参数与 XHTTP 上下行分离（`downloadSettings`）会被主动跳过。

## REALITY 兼容参数

- VLESS / Trojan 节点支持保留 `spider-x`（URI `spx`）、`mldsa65-verify`（URI `pqv`）等 REALITY 扩展字段。
- VLESS 支持可选参数 `support-x25519mlkem768`：Clash/mihomo 输出到顶层 `reality-opts.support-x25519mlkem768`；XHTTP 上下行分离节点可通过 `extra` 中的 `downloadSettings.realityOpts.supportX25519MLKEM768` 输出到 `download-settings.reality-opts.support-x25519mlkem768`。
- 未设置该字段时不输出，保持客户端默认行为；显式设置为 `false` 时会保留 `false`，用于主动关闭该能力。
- 普通 TLS 节点不会因为带有这些参数而生成 REALITY 配置；Surge 不导出 Trojan REALITY 配置。

## Clash 模板保真与保存说明

- Clash/mihomo 订阅生成会尽量保留模板中的 YAML 注释、字段顺序、引号、行内列表与换行，并将双引号标量中非 ASCII 国旗/Emoji 转义（如 `\U0001F1ED\U0001F1F0`）还原为可读字符；被过滤节点及非法 SNI 节点会同时从代理组与 `dialer-proxy` 引用中移除，代理组因此为空时使用 `REJECT` 兜底。
- 模板新增/更新接口（`POST /api/v1/template/add`、`/api/v1/template/update`）接收 JSON，避免浏览器上传时将 LF 转为 CRLF；旧客户端仍可使用 multipart/form 提交。JSON 中 `useProxy` 与 `enableIncludeAll` 为布尔值。

## 协议字段与导出名称说明

- VLESS：支持 `ech` 顶层 ECH 参数（DNS 风格 `query-server-name+https://...` 映射为 `ech-opts.query-server-name`，Base64 配置映射为 `ech-opts.config`），从 Clash 导入生成链接时可恢复；支持 `encryption`、`pcs`/`hpkp` 证书指纹（统一清理为 64 位小写十六进制，优先 `pcs`）与 `httpUpgrade`/`httpUpgradeFastOpen`；XHTTP 的 `extra` 与 `xhttp-opts` 双向映射，保留 `download-settings` 下的嵌套字段。
- VLESS / VMess：Clash `ws-opts.headers` 中 `Host` 以外的请求头（如 `User-Agent`）在链接往返中保留；VMess 支持 `grpc-opts.grpc-service-name` 与链接 `path` 的双向映射。
- Hysteria2：保留 `user:pass` 形式的认证信息（包括 URL 编码、`auth` 查询参数与空密码分隔符），支持 `hop-interval` 与 `pinSHA256` 证书指纹（非法值丢弃）。
- TUIC：跳过证书校验统一输出 `allow_insecure=1`，解码同时兼容历史 `insecure=1`。
- SSR：保留 `protocol-param` / `obfs-param`；AnyTLS、Trojan、VLESS、Hysteria2 的证书指纹非法值不会写入 Clash 配置。
- Clash / Surge 导出会对重复节点名追加 `-2`、`-3` 等后缀，保证同一订阅内代理名唯一，并同步标准化 `dialer-proxy`/链式代理引用；多链接节点拆分时保持与导出名称一致。
- Surge 导出额外增强：Hysteria2 支持 `port-hopping`（及缺失主端口时自动从端口范围取首个端口）；Shadowsocks 自动标准化加密方式别名（如 `chacha20-poly1305` → `chacha20-ietf-poly1305`）并跳过不支持的加密方式；Surge `policy-regex-filter` 保留捕获组括号并在多分支合并时自动重算反向引用编号。
- 测速、延迟检测、落地 IP、IP 质量与流媒体解锁均支持节点级 `dialer-proxy` 多跳链式代理透传（含环路保护与最大 5 跳限制；若前置引用为策略组则平滑回退直连探测）。
