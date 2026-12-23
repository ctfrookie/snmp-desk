# SNMP Desk 开发说明

## 项目

- Go 服务端 + Vue 3 / TypeScript 前端；根目录 `main.go` 提供 Web/Docker HTTP 服务。
- SNMP 查询实现位于 `internal/snmp`，任务并发及取消位于 `internal/jobs`，HTTP API 位于 `internal/httpapi`。
- 当前支持 v1/v2c/v3 的 GET、GETNEXT、WALK 和受限 SET；支持 v1/v2c Trap/Inform 接收，不宣称 v3 Trap 可靠。MIB 与 Web 用户/角色管理尚未实现。README 是当前范围准确信息来源。

## 安全与协议约定

- 仅对用户显式填写或导入的单个目标地址执行请求；不实现无边界扫描或网段自动发现。
- 保持目标数、并发数、超时、重试、Walk 结果数和任务总结果的硬上限；任何默认值调整应有测试和说明。
- 不记录或返回 SNMP community、认证口令、隐私口令或 Web token；凭据不得进入任务结果或 CSV。
- 非本机监听必须配置足够强的 `SNMPTEST_TOKEN`；Web 远程部署需 HTTPS 和可信网络边界。
- SET 必须由显式启用、执行确认和审计保护；Trap 监听需明确 UDP 端口与部署影响。
- SET 当前由 `SNMPTEST_ALLOW_SET=true` 显式启用，UI 需二次确认，执行时不得自动重试；不把凭据写入 SQLite 历史或导出。
- 所有协议能力声明都应经过依赖版本和设备/模拟器实测；不要将未验证的 SNMPv3 或 Trap 能力表述为已验证。

## 验证命令

- 后端：`go test ./...`、`go vet ./...`、`go build .`
- 前端：在 `frontend` 目录运行 `npm run build`
- 服务默认只监听 `127.0.0.1:8080`；非本机监听前必须设置 token。

## 修改原则

- 更新功能后同步维护根目录 README 的功能范围、启动步骤和安全限制。
- 前端避免依赖外部 CDN/字体；保持可离线构建，并遵循后端安全响应头/CSP。
- Docker 默认仅发布到主机 loopback，不自动开放防火墙，不以 root 用户运行。
- GoSNMP 当前固定为 v1.42.1 以兼容 Go 1.23；升级需重新验证 Windows 构建和 SNMPv3 行为。
