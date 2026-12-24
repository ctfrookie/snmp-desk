# SNMP Desk

SNMP Desk 是一款面向**明确授权设备清单**的 Go + Vue 3 SNMP 测试工具。当前提供单目标/多目标批量查询、多个 OID、CIDR 小范围展开、GET / GETNEXT / WALK / SET、任务进度与取消、SQLite 历史和 CSV 导入导出。

> 当前仍有未完成功能：MIB 解析和 Web 用户/角色登录尚未实现。Trap/Inform 仅接收 v1/v2c；SNMPv3 Trap 接收尚未开放。SNMPv3 查询和 SET 需结合目标设备完成互操作验证。

## 当前能力

- SNMP v1、v2c、v3 USM 配置；v3 支持 noAuthNoPriv、authNoPriv、authPriv 级别，以及 MD5/SHA 系列认证和 DES/AES 隐私算法。
- GET、GETNEXT、WALK；多 OID GET/GETNEXT 按每个 PDU 最多 20 个 OID 分组，Walk 对 v1 使用 GETNEXT，对 v2c/v3 使用 GETBULK。
- OID 以可勾选列表维护：每项可单独启用/停用并附加备注与分组标签，只发送已勾选的 OID（单任务仍最多 30 个）；列表按分组折叠展示，点击“选择 OID”可在弹窗中按分组筛选、按 OID / 备注搜索、分页勾选后统一应用。支持 CSV/TSV/TXT/XLSX 导入导出（列为 OID、备注、启用、分组），以及多文件 MIB 导入（解析 `OBJECT-TYPE` 的数字 OID 与描述作为备注，可指定导入分组）。OID 备注和分组仅保存在本地页面，不随请求发送。
- 只接受手动填写或导入的单个 IP/主机名，以及用户明确写出的 IPv4/IPv6 CIDR；CIDR 会先预览并二次确认，展开后每任务最多 10,000 个目标。IPv4 `/0`–`/30` 排除网络地址和广播地址，`/31`、`/32` 和 IPv6 使用前缀内地址。不会做网段自动发现。
- 每任务最多 10,000 个目标、单任务最多 32 并发、同时最多 4 个活动任务；默认 8 并发、2 秒超时、1 次重试。
- 可配置超时、重试次数和 Walk 单 OID 结果条数上限；每个任务最多收集 20,000 条结果。
- 任务状态轮询、取消、结果过滤与分页（每页 10 / 50 / 100 或自定义条数），以及 UTF-8 BOM CSV 导出。
- 执行概览按目标设备汇总：网络可达性只由 ICMP Echo（Ping）判定，显示 ICMP 可达 / ICMP 不通 / 未 Ping 与往返时延；SNMP 结果数、成功数、异常数单独列出，SNMP 错误不会改变可达性结论。
- 页面提供独立的“ICMP Ping 检测”按钮（`POST /api/ping`），对当前目标执行有界并发的 ICMP Echo：单次最多 1024 台、超时 250–5000 ms（默认取页面超时设置），支持 IPv4 与 IPv6，Windows 使用系统 ICMP API，Linux/macOS 使用非特权 UDP ICMP 或原始套接字。Ping 结果仅保存在当前页面，不进入任务历史。
- GET/GETNEXT CSV 按“目标 + 版本 + 操作”分组，同一主机多个 OID 放在同一行、OID 各占一列；WALK 保留逐 varbind 明细，避免汇总丢失数据。
- CSV/XLSX 中目标 IP 和端口分别占列；GET/GETNEXT 的 OID 单元格只写返回值，不附加 `OctetString:` 等 ASN.1 类型前缀。
- 支持浏览器本地 CSV/TXT/XLSX 目标导入，以及 CSV/XLSX 结果导出；导入文件限制 10 MB，XLSX 使用首个工作表第一列地址。导入按钮使用内存中的文件选择控件，取消选择不会重置或刷新页面；Windows 桌面端通过 Wails 原生文件对话框选择文件。
- Community 默认以密码形式遮蔽，可按需切换显示；不会保存到历史或导出。
- SQLite 持久化任务摘要和逐条结果，默认保留最近 30 天，页面可查看最近 100 个任务并删除历史。
- SET 仅能对单个明确目标和单个 OID 执行，限制 ASN.1 类型和值长度，执行前弹窗确认，不自动重试；并且还要求服务端单独设置 `SNMPTEST_ALLOW_SET=true`，默认关闭。
- Windows Wails 桌面入口与 HTTP Web 服务共用任务、SNMP、历史和前端；桌面端使用嵌入式资源，不另开本地 HTTP 端口。
- 可按需启动 v1/v2c Trap/Inform 接收器；要求显式绑定 IP 与 1024–65535 高位 UDP 端口，并匹配 community。事件仅保存在内存最近 1000 条，队列满时淘汰最旧事件；不记录 community。
- 本机默认绑定 `127.0.0.1:8080`；非本机监听必须设置至少 24 个字符的 Bearer token。服务不自动开放防火墙端口。
- API 请求、任务结果及日志不会包含 SNMP community 或 SNMPv3 口令；凭据仅在当前请求进程内存中使用。Web token 仅保存在当前浏览器标签页会话存储中。

## 本机开发

需要 Go 1.23+、Node.js 22+ 和 npm。

1. 在项目根目录执行 `go mod tidy`。
2. 在 `frontend` 目录执行 `npm install`。
3. 在 `frontend` 目录执行 `npm run build`，生成 Go 嵌入式静态资源。
4. 在项目根目录运行 `go run .`，然后在本机浏览器访问 `http://127.0.0.1:8080`。

前端热更新开发时，先在一个终端于项目根目录运行 `go run .`；再在另一个终端进入 `frontend` 执行 `npm run dev`。Vite 会将 `/api` 请求代理到本机 Go API。

Windows 桌面端：开发调试可执行 `go run ./cmd/desktop`。正式打包使用 `go build -tags production -ldflags "-H=windowsgui" -o SNMPDesk.exe ./cmd/desktop`；`windowsgui` 子系统让程序直接显示 Wails 窗口、不额外弹出 CMD 控制台。不要省略 `production` 标签，否则会触发 Wails 的构建保护提示。桌面窗口为无边框模式：隐藏 Windows 默认标题栏，由应用顶部的品牌栏提供拖动、双击最大化，以及最小化/最大化/关闭按钮；浏览器版本不显示这些按钮。Wails WebView2 环境需在目标 Windows 设备上验证。

桌面程序图标来自 `build/icon.ico`（由 `build/make-icon.ps1` 用 GDI+ 绘制，与 `frontend/public/snmpdesk-icon.svg` 同一设计），并通过 `cmd/desktop/rsrc_windows_amd64.syso` 资源文件嵌入 EXE，任务栏和资源管理器都会显示。本地如修改了图标，可用 rsrc 重新生成：`go install github.com/akavel/rsrc@v0.10.2` 后执行 `rsrc -ico build/icon.ico -o cmd/desktop/rsrc_windows_amd64.syso`；CI 发版时会自动重新生成以保证一致。

## 自动发版

推送 `v*` 格式的标签（如 `git tag v0.1.0 && git push origin v0.1.0`）会触发 `.github/workflows/release.yml`：自动运行前端测试与构建、Go 测试、重新生成图标资源，然后产出 Windows 桌面端（`SNMPDesk-<版本>-windows-amd64.exe`，带图标）与 Linux Web 服务器二进制（`snmpdesk-<版本>-linux-amd64`，内嵌前端），附 SHA256 校验和，并创建对应的 GitHub Release。

## Docker Web 部署

1. 复制 `.env.example` 为 `.env`，替换为随机生成的长 token（至少 24 个字符；建议 32 字节以上随机值）。不要提交 `.env`。
2. 项目根目录运行 `docker compose -f compose.yaml up --build -d`。
3. 默认只映射到 Docker 主机的 `127.0.0.1:8080`。如需局域网客户端访问，应在可信网络/VPN 中调整 Compose 端口绑定，并通过 HTTPS 反向代理保护访问；不要直接暴露到公网。
4. 浏览器访问 `http://127.0.0.1:8080`，在页面底部配置区设置与 `.env` 中相同的 API token。

容器执行 SNMP 查询时需要能够路由到目标设备的 UDP 161（出站），请结合部署主机的网络/VPN 路由验证。Trap 接收器默认监听容器 UDP 1162，Compose 只将其发布到主机 loopback；若设备要远程发 Trap，需由管理员在可信网络中显式调整 UDP 映射，并将设备目标端口 162 或自定义端口转发至容器 1162。不要直接公开到公网。历史 SQLite 存在 Docker named volume 中。

## API

- `GET /api/health`：健康状态。
- `POST /api/jobs`：创建任务，返回任务 ID。
- `POST /api/ping`：执行 ICMP Ping，JSON 包含 `hosts`（单个 IP/主机名或显式 CIDR）与可选 `timeoutMs`（250–5000）。返回每台设备的 `reachable`、`rttMs` 或 `error`。
- `GET /api/jobs/{id}?summary=1`：轮询任务摘要，不返回完整结果列表。
- `GET /api/jobs/{id}`：获取任务与结果。
- `POST /api/jobs/{id}/cancel`：请求取消任务。
- `GET /api/history`：列出最近 100 个历史任务摘要。
- `DELETE /api/history/{id}`：删除任务历史及其结果（运行中任务不能删除）。
- `GET /api/history/{id}/audit`：读取 SET 操作审计摘要，不包含明文写入值或 SNMP 凭据。
- `GET /api/traps`：读取接收器状态和最近事件。
- `POST /api/traps/start`：启动接收器，JSON 包含显式 `bind` 和 `community`。
- `POST /api/traps/stop`：停止接收器。
- `DELETE /api/traps/events`：清空内存中的 Trap 事件队列。

非本机监听时 API 使用 `Authorization: Bearer <token>`。请求体示例：

```json
{
  "targets": [
    { "host": "192.0.2.10", "port": 161, "version": "2c", "community": "public" }
  ],
  "oids": [".1.3.6.1.2.1.1.1.0", ".1.3.6.1.2.1.1.5.0"],
  "operation": "get",
  "concurrency": 8,
  "timeoutMs": 2000,
  "retries": 1,
  "walkLimit": 100
}
```

## 安全说明

- 仅对你有权限管理或测试的设备运行任务。不要导入未经授权的目标清单。
- v1/v2c 的 community 不加密；优先使用设备支持的 SNMPv3 authPriv。
- v1/v2c Trap community 同样是明文协议字段。仅在可信网络启用接收器，并将绑定地址限制到需要的网卡；社区值仅用于内存匹配，不记录或回显。
- SNMPv3 算法支持与各厂商实现可能存在差异，正式使用前应在隔离测试设备上验证。
- SET 是有副作用的设备写操作。默认关闭；仅在可信受控环境设置 `SNMPTEST_ALLOW_SET=true` 才开放。每次还需界面二次确认，且限制单目标/单 OID、无自动重试。社区串、口令和写入值均不会写入审计历史；历史保存操作目标、OID、类型、时间和执行状态。
- SNMPv3 Trap/Inform 解码、Web 用户/角色管理和 MIB 解析尚未实现。
- 使用 Docker 提供 Web 访问时，需要自行提供 TLS、访问控制和可信网络边界；Bearer token 不替代 HTTPS。

## 验证

- Go：`go test ./...`
- 前端：在 `frontend` 执行 `npm test` 和 `npm run build`
- Windows 本机可执行文件：`go build -o snmpdesk.exe .`
- Windows 桌面可执行文件：`go build -tags production -ldflags "-H=windowsgui" -o SNMPDesk.exe ./cmd/desktop`
