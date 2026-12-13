# Universal-Code Desktop Plan

状态：Desktop D0-A、D0-B、D1-R1 至 D1-G13/V12 与 D1-UX11 自动化核心已完成，数据库 schema 为 v143。Wails v2.13.0 Windows 壳、嵌入式 React bundle、进程内 Go API、同库恢复、高水位事件续传、WebView2 失败关闭、内存令牌、原生 `.zip` 对话框、路径隔离 Skill、受控 Run/Session/Plan/审批、安全恢复的 Monaco FileEdit、只读 Repository/脱敏 Diff/本地历史/精确提交预览/可导航精确文件历史/精确提交比较与键盘可访问的成对 base/head 预览、多文件独立审阅、不可变操作者验证、snapshot-keyset 逐检查项下钻/快照下载/record-only 回执历史/不授权复核、可恢复 Code Handoff、Code Journey、generation-safe Windows Credential Manager Provider reload、默认关闭的有界 wake worker、用户所有的可选 ConPTY/xterm、五档 Run 权限、属于 Full Access 并由 Debug 继承的 Full-CDP 子开关、独立权限设置页和固定命令提案审批面板已经落地。R10 仍只在内部 `NonProductOnly` 测试边界固定接受信封的 bytes/SHA；P11-C5-C7 的通用浏览器产品入口仍关闭，schema v119 只开放来源绑定、literal-loopback、restricted-CDP 的 UI-evidence exact subset。Full-CDP 授权/会话核心已存在，但 Desktop、HTTP、CLI 与 Supervisor 还没有生产启动调用方。Windows 10 实机矩阵、Agent-owned Debug 终端、可操作通用内置浏览器、安装包、签名正式发行、注册表、自启动和更新仍未实现。

Issue #102 增加独立“真实浏览器 UI 证据”页签。只读 manifest/step/artifact 历史始终可见；执行必须额外开启 `--enable-ui-evidence`，并同时满足 Run execution、permission control、danger-full-access 与 restricted browser-CDP gates。面板要求操作者审阅完整 JSON，异步启动/取消走同一 Go Application service；只将 `passed` 显示为成功，`not_run` 保持中性。浏览器使用固定 executable/version/hash、attempt-private Profile、Safe Web 网络 guard 与创建时 Job Object，不接管用户浏览器、cookie 或已存在服务；关闭 Desktop 会取消并等待 exact-owned application/browser/Profile/network/port 清理。字段、矩阵与收据见 `docs/ui-evidence.md` 和 ADR 0120。

D1-UX1 至 D1-UX10 已把用户可见名称统一为 Universal-Code，并落地艺术字、无边框标题栏、透明热区的有界可调工作台/设置侧栏、复用既有 Go 边界的 Agent 输入区、可组合工具面板、独立权限中心，以及 Windows 原生 Acrylic 和浅/深色玻璃令牌。D1-UX10 明确取代早期整页工作台/设置背景和笔刷式选中视觉；选中态现在由 CSS 绘制为高对比圆角白色表面。设置页只调用 Go-owned 运行时与控制服务；内置浏览器仍未启动，用户终端只有显式开关后才可用且默认属于用户。ADR 0114 追加了可撤销的限时 Agent 输入授权，bearer 仍只在 Go 内存中。TypeScript 没有获得凭证、Policy、Docker、任意路径或通用进程权限；模型与权限切换仍走既有 Go mutation。操作员可在原生确认后用固定外部应用打开精确已登记 Workspace，但 renderer 不接收路径、命令、环境或任意参数，该能力不属于 Agent/Runner/Shell。CLI、module、数据目录和协议标识继续兼容既有 Universal-Code 名称。

## 目标

在保留 `universal-code` CLI 为一等入口的同时，提供面向日常使用的 Universal-Code Windows 桌面端。桌面端参考成熟 Coding Agent 的项目/任务线程、活动流、Diff 审查、审批队列和多 Agent 观察体验，但使用Universal-Code自己的 Code/Cyber、Plan/Deliver、Run、Policy、Skill 和 Sandbox 模型。当前视觉资产来自仓库内经项目方批准的代码原生素材，不包含第三方闭源代码或私有实现。

## 架构决定

- Go 仍是唯一控制平面；Policy、Scope、预算、SQLite、模型、工具、文件、Docker、Shell 和密钥均由 Go 管理。
- React/Vite 复用现有 `web/` 控制台；桌面外壳已固定 Wails v2.13.0 稳定版。v3 仍处于 Alpha，不进入当前主线。
- TypeScript 业务操作继续使用 Go 拥有的 HTTP/OpenAPI 契约；普通 Web 保留 SSE，Windows Desktop 因 Wails v2 AssetServer 不支持流式响应而使用同一事件表、同一 Run-bound 高水位 cursor 的 `run-event-poll.v1`。桌面绑定只处理内存启动材料、受控文件选择和一次性句柄确认安装，不建立第二套业务 API。
- Electron 不作为默认方案，避免 Node 成为并行高权限控制面。Tauri 不作为默认方案，避免 Rust 从确定性分析工具变成桌面主控。
- 桌面端不直接读取 API key，不直接控制 Docker/Shell，不实现 Scope 或文件权限判断，也不在 Local Storage、前端日志或注册表保存凭证。
- CLI、TUI、Web 和 Desktop 必须投影同一 Run/Event/Approval 状态；关闭窗口不得隐式取消后台 Run。D0-A/D0-B 只读取已有状态，D1-R1 创建关闭的 Run 图，D1-S1/S2 控制现有 v45-v46 队列，D1-L1 控制生命周期，D1-X1 才能通过 Go RunSupervisor 短暂持有私有 execution lease。TypeScript 和 native bridge 永远不持有 lease。

## 目标布局

- 左栏：Project、Workspace、Run、Session 与任务状态。
- 中栏：对话、执行进度、事件流、排队输入和交付结果。
- 右栏：Plan、WorkItems、Diff、Agents、Tools、Approvals、Findings 与 Artifacts。
- 底部：输入区、Code/Cyber 工作面、Plan/Deliver 阶段、Provider/Model 和预算摘要。
- 独立页面：Skills、Providers、Policy、Workspace、审计记录和桌面设置。

所有高风险操作必须显示 Go 返回的结构化候选、Scope、风险代码和审批要求；前端文案不能自行推导授权结果。

## 已完成的前置边界

- `skills.ReadPackageFile` 已成为 CLI 与未来 Desktop 共用的有界普通文件读取器；它拒绝 symlink、目录、空/超限包和首尾空白改写路径，并在读取前后复核身份且不回显路径。
- `desktop.NewSkillPackagePreviewBoundary` 把未来原生选择器和渲染桥拆成两个值：只有 Go selector 接收路径，renderer bridge 只接收 256-bit 不透明句柄。
- Go 在发放句柄前完成严格包校验并立即丢弃路径/正文；内存最多保留 16 份投影，五分钟过期且单次消费。
- `desktop_skill_package_preview.v1` 只返回有界风险元数据，排除路径、文件名、正文、Manifest description/content path/content digest，并固定安装、命令、网络、Provider、工具和能力授权为 false。
- D0-A 已把该边界接入 Wails 原生对话框和 React 只读预览；D1-B1 再允许渲染层提交一次性确认句柄，由 Go 重新消费同一已验证包并写入惰性 Registry。渲染层仍不能提交路径或文件字节，安装不会执行包内容、选择 Run 或授予能力；ADR 0033、ADR 0034 与 ADR 0041 记录这些边界。

## D0-A 至 D1-G13/V12 当前实现

- `cmd/universal-code-desktop` 只在 Windows `desktop,wv2runtime.error` build tags 下编译，production 构建再增加 `production`；默认 read-only。独立 Go gate 包含 `--enable-file-edit-proposals`、`--enable-provider-credentials`、`--enable-wake-worker`、`--enable-verification-evidence` 和 `--enable-command-proposals`；单项启用不能访问 sibling route。模型可用性、Workspace search、receipt history、operator actions、evidence inventory 和凭证配置状态只使用 read token；`Ctrl+K` 只在客户端导航或刷新这些读取。
- `web/dist` 以 compile-time embed 进入二进制；Go 在启动前验证 index、内容哈希资源、类型、数量、单项/总大小并复制为不可变内存快照。
- Wails AssetServer 直接调用现有 `httpapi.API` Handler，不监听 TCP 端口；同一 Go 层继续负责 Bearer、Host、CSP、Policy、SQLite 和 DTO。
- Renderer 绑定面只有 `Bootstrap`、`SelectSkillPackage`、`PreviewSkillPackage`、`InstallSkillPackage` 四个方法。最后一项只消费 Go 发放的短期确认句柄；renderer path/bytes、进程、Shell、Docker、安装时执行和能力授予全部不可达。
- read/control token 每次进程启动随机生成，只驻留内存，不写 Local Storage、SQLite、日志、命令输出或注册表；两者不得相同。只有至少一个显式 control capability 开启时才生成 control token。
- 单实例、窗口恢复、禁用 WebView 文件拖放/默认右键菜单、renderer code integrity、路径隔离错误和 bounded startup dialog 已接入。
- `desktop.ControlPlane` 与 `desktop.Lifecycle` 固定同库 API 所有权、幂等关闭、崩溃重开、第二实例让位和停止后永久静默；第二实例参数与工作目录不会进入主实例。
- Desktop 通过 `GET /api/v1/runs/{run_id}/events/poll` 消费与 SSE 相同的真实事件 frame/cursor；React 最多在内存保留 16 个 Run、每个 500 帧，不写浏览器存储。
- Run Files 页通过 read bearer 调用 Go-owned `workspace_explorer.v1`；renderer 只使用 Go 返回的 canonical 相对子路径，不能提交 host root，内容经过有界 UTF-8/secret redaction 并标记为 non-authorizing evidence。
- Repository 页通过 read bearer 调用纯 Go `repository_state.v1`；只检查 exact Workspace 根目录，拒绝父仓库、重定向 `.git` 与内部 metadata 链接，不返回 host root/body/remote，也不启动 Git、网络或 hook。
- Files 页的 `workspace_search.v1` 只扫描 Explorer 脱敏投影；独立 evidence capability 启用后，renderer 也只能提交 Go 返回的相对引用与 SHA-256。Go 重新投影并以 `instruction_authorized=false` 原子附加到既有 Session，不调用模型/工具。
- FileEdit apply、foreground wake consume 与 inert Skill install 使用同一 `operation_receipt.v1`；React 交叉校验父响应，回执不含 operation key/digest、路径/正文或 private lease。
- Receipts 页通过 `operation_receipt_history.v1` 显式刷新终态历史；只返回最多 100 条 metadata，FileEdit staging 只读检查且不执行清理。
- Actions 页通过 `operator_action_center.v1` 聚合最多 100 条闭集 pending steering/approval/FileEdit/due-wake metadata；Go 重检 exact Run/Mission/Session/Workspace，不返回正文、命令、路径、Diff、私有 operation/lease，也不自动处理。
- Evidence 页通过 `session_evidence_inventory.v1` 列出 exact Run/Session 已附加来源/hash/time 与固定 false authority；source navigation 只复用 Go-issued canonical reference 和既有 Explorer。
- `Ctrl+K` 命令面板只有静态导航/刷新命令，不提交路径、正文、审批、operation、capability、进程或密钥。SSE 客户端与 Go/OpenAPI 共用 literal `v1`，失败重连会先 cancel response reader，避免耗尽 WebView2 连接。
- Files 页可在独立 capability 下把 Go 返回的完整、未截断、未替换且通过 secret 检查的文本装入本地 lazy Monaco/Diff worker；renderer 只提交五分钟 source handle 与新文本。过期 handle 仅在旧 hash 仍匹配时换发，durable pending proposal 只能恢复为无句柄只读 Diff，proposal/review/apply 仍分离。
- Diffs 页同时读取 `file_edit_change_set.v1` 的最多 100 项 metadata 汇总；不存在 Apply All，partial 状态可见且每个文件继续走独立 review/apply。Code-only Journey 只导航 Repository/Overview/Actions/Diffs/Findings，不持有 API client 或复合 mutation。
- Provider 对话框可在独立 capability 下向 Windows Credential Manager 设置或删除 exact Provider key；响应固定 `plaintext_returned=false` 并只含配置/存储/reload/generation 状态。Go 完整构建候选 Registry 后原子切换，失败保留旧 generation；密码输入和 request buffer 尽快清空，SQLite/事件/日志/浏览器存储不保存密钥。
- `--enable-wake-worker` 只在进程启动时开启一个串行 worker，每轮最多一条到期 intent 和一个 Supervisor step。关闭 ControlPlane 会进入 `draining`、等待并最终 `stopped`，关闭后不能重启；只读 health 不含 token/owner/lease/Run/private error，它没有 Tool Runner、Shell、LocalRunner、Docker、服务或自启动入口。
- WebView2 `94.0.992.31` 以上只读预检发生在 bundle/数据库之前；失败时不下载、不安装、不打开 URL。进程内适配器严格识别真实 Wails server-form 请求：无端口 `Host: wails.localhost`、完整 `wails.io` User-Agent token、空 URL authority；外部链接、表单和 popup 在 Desktop renderer 中被阻止。
- secure production-tag 二进制已经在隔离数据目录通过 Windows 11 强制结束/重开与第二实例实机烟测；主工作台、Skill modal 与原生 `.zip` 对话框也已通过视觉复核。D1-R1 至 D1-A1 的 route、能力分离、重放和 React 交互由自动化覆盖，正式发布前仍需随最终二进制复跑完整 Windows 10/11 人工矩阵。
- ADR 0068 再增加真实默认配置验收：已知 v30 Windows 预览校验和只在 exact migration name/version 下兼容，未知校验和继续失败；升级前自动化演练使用数据库副本，实机升级前另保留用户可见备份。发布证据必须包含真实窗口截图、设置页交互、优雅退出和退出后 `PRAGMA integrity_check`，不能只引用构建或 mock Handler 测试。

本地构建：

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1
# 发布候选诊断会连续构建两次并比较 SHA-256。
powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1 -VerifyReproducible
go run ./cmd/universal-code doctor portable --json
```

输出位于 `build/desktop/Universal-Code.exe`，默认不开放 control token。构建目录必须留在仓库且不能穿过 child reparse point；双构建会输出忽略的 release/compatibility JSON。该文件是未签名开发/便携测试产物，不是正式发行包。机器需要 Windows 10/11 和 WebView2 Evergreen Runtime `94.0.992.31` 或更新版本；缺失时应用只给出本机指导，不会隐式安装。测试其他数据目录时，可在启动前设置 `UNIVERSAL_CODE_HOME`；桌面渲染层无法读取或更改这个路径。自动检查通过后 `release_ready` 仍为 false，直到 Windows 10/WebView2 人工矩阵完成。

显式启用受控 Run 创建：

```powershell
.\build\desktop\Universal-Code.exe --enable-run-creation

# 可与非授权档位选择共同启用。
.\build\desktop\Universal-Code.exe --enable-run-creation --enable-profile-control
```

创建只接受已注册 Workspace，并固定默认预算、禁用网络/目标和 `preview/noop` 执行档位；它不会自动发送 Session 消息、调用模型、取得 execution lease 或启动进程。

显式启用 Session 消息排队：

```powershell
.\build\desktop\Universal-Code.exe --enable-session-messages

# 三项 capability 可组合，但仍不授予执行权。
.\build\desktop\Universal-Code.exe --enable-run-creation --enable-profile-control --enable-session-messages
```

消息提交只接受精确绑定到 running/paused Run 的现有 Session，按既有 v45-v46 规则脱敏、持久化和幂等重放。它不会启动 created Run、恢复 paused Run、drain 队列、调用模型/工具或取得 lease。

显式启用队列取消、Run 生命周期和有界执行：

```powershell
.\build\desktop\Universal-Code.exe --enable-session-steering-control
.\build\desktop\Universal-Code.exe --enable-run-lifecycle
.\build\desktop\Universal-Code.exe --enable-run-execution
```

取消只适用于未 prepared 的 pending 项。生命周期只执行严格 start/pause/resume。执行入口冻结最多八条 pending 身份，并通过现有 RunSupervisor、Policy、预算、模型/工具账本和私有 lease 消费；它不是 Desktop-native worker，也不能启动 Shell、Local 或 Docker 进程。

显式启用 Plan/Deliver 与审批决策：

```powershell
.\build\desktop\Universal-Code.exe --enable-plan-delivery
.\build\desktop\Universal-Code.exe --enable-approvals
```

Plan 选择只消费已持久化的三方向提案并创建既有 WorkItem/Note 事实，进入 Deliver 必须第二次显式操作。审批队列不返回命令、路径、文件内容、指纹或原因；approve-once 会重检 Policy，且只能得到 dry-run Shell 或 process-disabled ScriptProcess 结果。文件替换不能通过该入口批准，永久拒绝不能覆盖，所有进程/文件写入/Grant 权限仍为 false。

显式启用 Agent 固定命令提案审阅：

```powershell
.\build\desktop\Universal-Code.exe --enable-command-proposals
```

该开关只让 Approvals 页读取、批准或拒绝 schema-v89 提案。Agent 只能申请四种
Go 固定模板；点击批准还会显示一次原生浏览器确认，并由 Go 重新核对当前 Run
绑定和进程权限闸门。结果以最多 16 KiB 的脱敏不可信证据显示并写入 Session，
raw stdout/stderr 不落库。它不开放任意 Shell、argv、环境、网络或持久终端。
若 Run 选择 `approval|full_access|debug`，Desktop 进程还必须同时用对应的
permission startup flags 启动。

普通模式 Run-owned 命令运行时需要长生命周期 Desktop 同时开启 Run execution、
permission control 与 danger-full-access：

```powershell
.\build\desktop\Universal-Code.exe `
  --enable-run-execution `
  --enable-permission-control `
  --enable-danger-full-access
```

Settings 只投影独立的“命令运行时 / Command runtime” capability；renderer 没有
Shell/argv/stdin/Job API。只有 Code/Local/Deliver/root、当前 `full_access` 或 `debug` 的 Supervisor
能经 Tool Gateway 使用真实 PowerShell/Bash/原生进程。Job 属于 Run/Go manager，不与
用户终端或 Debug terminal 共用 session；schema v116 的 owner heartbeat 允许下一 turn
续读，应用退出或权限/root 漂移会整树清理。`--operator-preview` 不隐式开启该高权限能力。

显式启用 Run 权限与独立 CDP 权限选择：

```powershell
# 受限 CDP：只开放策略选择，不启动浏览器或 transport。
.\build\desktop\Universal-Code.exe `
  --enable-browser-cdp-control

# Full Access 的完整 CDP 子开关：高度敏感，但不要求 Debug 或用户终端。
.\build\desktop\Universal-Code.exe `
  --enable-permission-control --enable-danger-full-access `
  --enable-browser-cdp-control --enable-full-cdp-debug

# 只有需要选择 Debug 时才另加其启动闸门；用户终端仍是另一开关。
.\build\desktop\Universal-Code.exe `
  --enable-permission-control --enable-danger-full-access `
  --enable-debug-maximum-access `
  --enable-browser-cdp-control --enable-full-cdp-debug
```

权限页把 `restricted|full_debug` 快照投影为 Full Access 的子开关，Debug 严格继承该开关。
进入 Full Access 或 Debug 时默认开启，两档内都可即时关闭，再开需二次高风险确认；
低于 Full Access 时强制关闭。完整档固定显示“高度敏感权限”。Full Access 按当前任务动态生效、
不要求重启；Debug 为了持久终端/后台/有界终端输入仍要求启动闸门。上述参数只安装
进程内选择能力；schema v91 快照仍固定 browser start、CDP transport、runtime authority 和
capability grant 为 false。开关只作用于 Universal-Code 管理的隔离内置浏览器，不是 Wails WebView
或系统 Chrome，也不会自动启动浏览器。当前 Full-CDP 核心没有 Desktop/HTTP/CLI/Supervisor
的生产启动调用方。

显式启用 Diff apply、一次前台 wake 消费或惰性 Skill 安装：

```powershell
.\build\desktop\Universal-Code.exe --enable-file-edit-apply
.\build\desktop\Universal-Code.exe --enable-run-wake-execution
.\build\desktop\Universal-Code.exe --enable-skill-installation
```

三项能力彼此独立，也独立于 Diff review、wake intent 和 Skill preview。Apply 只写已精确批准且当前 hash/Policy 仍匹配的 Workspace 文件；wake 只在点击后通过既有 RunSupervisor 消费一条到期 intent；Skill 安装只把已预览包登记为 `operator_installed_untrusted`，不执行或自动选择它。任何一项都不会启动后台 worker 或通用宿主/容器进程。

显式启用非授权 Workspace evidence 附加：

```powershell
.\build\desktop\Universal-Code.exe --enable-evidence-attachments
```

该 flag 只开放一个精确 Run/Session/Workspace/hash 绑定的附件 route。Workspace 搜索和回执历史仍是 read token 能力；附件文本以 tool-role 持久化，但投影给模型时固定为 untrusted user evidence，不能授权工具、进程、网络或文件写入。

显式启用 FileEdit 提案、系统凭证或有界 wake worker：

```powershell
.\build\desktop\Universal-Code.exe --enable-file-edit-proposals
.\build\desktop\Universal-Code.exe --enable-provider-credentials
.\build\desktop\Universal-Code.exe --enable-wake-worker
```

三项能力彼此独立。编辑器只创建待审 proposal；系统凭证只在 Windows Credential Manager 保存且不回读；worker 只消费已存在的到期 intent，固定 concurrency 1、`max_steps=1`。它们均不能启动真实宿主/容器进程。

## 分阶段交付

### D0：桌面基础验证（自动化核心完成，Windows 10 实机待补）

- [x] 固定 Wails v2.13.0 和 `cmd/universal-code-desktop` Windows build-tag 边界。
- [x] 嵌入现有 React read-first 控制台，以进程内 Handler 复用 Go API/OpenAPI；v64 档位选择仍只调用 Go control route。
- [x] 建立随机内存令牌、单实例、窗口恢复、生产 bundle、CSP 与原生 `.zip` 对话框；渲染层只消费一次性句柄。
- [x] 输出未签名开发/便携测试二进制，不创建安装器、注册表、自启动、更新、协议关联或后台服务。
- [x] D0-B 完成 CLI/Desktop 同库并发、关闭/崩溃重开、单实例恢复、poll/SSE cursor 互续与 WebView2 缺失/过旧/探测失败诊断。
- [x] D0-B 增加精确 renderer origin、规范 `RequestURI`、外部 navigation/form/popup 阻断、secure build-tag 门禁、Windows CI 和 Windows 11 实机恢复记录；仍不增加业务 mutation。
- [ ] 在正式便携或签名发行前补齐 Windows 10 x64 实机启动、第二实例、强制结束/重开和 WebView2 缺失路径矩阵。

### D1：日常工作台（产品可用度约 95-97%）

- [x] D1-R1 / schema v72：Go API 受控创建 Mission/Run/Session，严格注册 Workspace、Scope、默认预算、幂等 operation、事务事件和关闭 execution profile；React 可选择 Workspace/Profile/Surface/Phase 并在成功后刷新、选中新 Run。
- [x] D1-R1 capability 与 `--enable-profile-control` 独立；creation-only token 不能访问旧控制 route，Wails native bridge 不增加方法。
- [x] D1-R1 完整门禁通过全仓普通/race、普通/secure-Desktop 检查、45 项前端测试、确定性契约、生产构建、依赖/隐私/Markdown 扫描和隔离 CLI smoke；没有已知未解决高/中风险。
- [x] D1-S1：三个切片完成 Go/Application 与严格 HTTP message submission、独立 Desktop bootstrap capability、React composer/内存重试/metadata-only 反馈；复用既有队列而不启动执行。
- [x] D1-S1 功能门通过全仓普通 Go、Desktop-tag 聚焦、52 项前端测试、严格 TypeScript、Vite 与 Windows production build；完整六切片健壮性门排在下一批结束。
- [x] D1-S2：独立 pending-only steering cancellation control/UI 已完成；`prepared` 只读派生，不能取消 prepared/committed/cancelled 项。
- [x] D1-L1 / schema v73：幂等 operator Run start/pause/resume 已完成，独立复核状态、quiescence、lease、Agent/Supervisor 和 capability。
- [x] D1-X1 / schema v73：Go-owned bounded execution handoff 已通过既有 Supervisor/预算/Policy/lease/model/tool/event 路径消费冻结队列，不建立 native executor。
- [x] D1-X1 后累计六片完整健壮性门已通过：ordinary/race 268.2 秒/295.3 秒、vet、staticcheck、govulncheck、依赖/隐私、确定性契约、66 项前端测试、Windows/Vite build、重启与并发功能复核均为绿色。
- [x] D1-M1：CLI/API/Desktop 已统一使用 Go Provider Registry/持久化模型路由；renderer 只取得脱敏可用性，API key、Base URL 和环境变量名不进入 DTO，也不触发探测。
- [x] D1-P1：已增加独立 Plan 三选一与显式 Plan-to-Deliver control；模型不能代选，选择不能自动切换阶段或执行。
- [x] D1-A1：已增加 durable approval queue 的 metadata-only 投影和 approve-once/deny；永久拒绝、文件写入、Session Grant 与真实进程不可覆盖。
- [x] D1-M1/P1/A1 三切片普通功能门通过全仓 Go、Desktop tag、73 项前端测试、strict TypeScript、OpenAPI、Vite/Windows production build 和 npm audit；组合审计无已知高/中风险。
- [x] D1-M2：增加显式 content-free Provider 诊断和 persist-before-memory 路由选择；状态 DTO 不含模型正文、密钥、端点、环境变量名或原始错误。
- [x] D1-D1：增加 exact-bound metadata-only FileEdit 队列、脱敏 Diff 与 approve-intent/deny；文件正文不进 DTO，批准不写文件。
- [x] D1-Q1 / schema v74：增加可取消的有界 wake/retry 意图、deadline/backoff 和单 owner fencing；公开 DTO 不含 lease owner，后台 loop/执行权固定为 false。
- [x] D1-M2/D1-D1/D1-Q1 后累计六片完整健壮性门已通过：最终 ordinary/race 278.6/296.1 秒、双路径静态/漏洞检查、80 项前端测试、确定性契约、Windows/Vite production build、CLI smoke 与仓库隐私复核均为绿色。
- [x] D1-Q2 / schema v75：显式前台 wake 消费已复用既有 handoff/RunSupervisor/预算/Policy/取消/fencing；没有隐藏 worker，未知 in-flight handoff 保持 prepared。
- [x] D1-D2 / schema v76：已批准 Diff 的独立 apply 已完成新鲜 Policy、Workspace path、当前/目标 hash 与幂等写入复核；renderer 不提交路径或正文。
- [x] D1-B1：一次性句柄 Desktop 安装与 canonical-base64 HTTP 安装已复用惰性 Registry；不执行包内容、脚本/钩子、网络、Provider 或工具，也不选择到 Run。
- [x] D1-Q2/D1-D2/D1-B1 三切片普通功能门通过：最终 Go 333.1 秒、聚焦 race、Windows Desktop tag、85 项前端测试、strict TypeScript、确定性契约、Windows/Vite build、vet/module/npm/CLI smoke 与仓库卫生均为绿色；完整静态/漏洞门在下一批累计六片后执行。
- [x] D1-U1：统一 `operation_receipt.v1` 与 FileEdit 暂存恢复；回执无正文/路径/private identity，失败与 pending cleanup 不再显示为成功。
- [x] D1-E1：Go-owned bounded Workspace explorer 与 Files 页；canonical relative path、link/redirect 拒绝、400/200 entry、64/128 KiB input/projection、root/staging 隐私和 evidence-only provenance 均已固定。
- [x] D1-W1：portable doctor、reproducible linker metadata、连续双构建 SHA-256、PE/零 COFF timestamp/trimpath/module/non-installing checklist 与 PowerShell 5.1 兼容已完成；人工 Windows 10 矩阵仍待补。
- [x] D1-U1/E1/W1 后累计六片完整健壮性门已通过：ordinary/race 294.0/338.3 秒、普通/secure-Desktop test/vet、staticcheck、govulncheck、module/依赖/隐私、88 项 React、确定性契约、Vite 与真实 Windows 双构建均为绿色；双构建 SHA-256 为 `33fb9ca3064df98191ac50b2a3ef9431e1b5c81abe8c610d4be15db113cdf1ef`，无已知未解决高/中风险。
- [x] D1-E2：有界 Workspace filename/redacted-text search 已完成；硬上限、无 link/indexer、canonical relative reference 与 false-authority provenance 已固定。
- [x] D1-C1 / schema v77：操作者显式 evidence attachment 已完成；独立 default-off capability、精确 hash/binding、原子 message/event/attachment 和 SQLite false-authority trigger 已固定。
- [x] D1-U2：refreshable metadata-only receipt history 已完成；最多 100 条、exact Run filter、opaque ID、无 operation/path/private lease，staging inspection 只读。
- [x] D1-E2/C1/U2 普通功能门通过：Go 297.9 秒、Desktop tag、92 项 React、strict TypeScript、vet/module、确定性契约、Vite/Windows 可复现构建和 npm 零漏洞均为绿色；无已知未解决高/中风险。
- [x] D1-O1：bounded Go-owned operator action center 已完成；最多 100 条 closed metadata、exact binding、opaque ID，不自动审批/执行。
- [x] D1-C2：metadata-only attached-evidence inventory 已完成；正文/private identity 不出 Go，false instruction authority 不可推导扩权。
- [x] D1-K1：existing-view navigation/refresh-only `Ctrl+K` command palette 已完成；没有 renderer host path、mutation 或进程入口。
- [x] D1-O1/C2/K1 后累计六片完整健壮性门通过：ordinary/race 319.6/299.8 秒、ordinary/secure-Desktop test/vet、staticcheck、govulncheck、module/依赖/隐私、97 项 React、确定性契约、Vite/Windows 可复现构建和真实浏览器桌面/移动复核均为绿色；审计修复事件 literal `v1` 漂移与失败重连连接泄漏，无已知未解决高/中风险。
- [x] GitHub Actions run `29665187925` 已通过实现提交 `1151aaf`：TypeScript 36 秒、Windows Desktop 2 分 23 秒、Go 3 分 35 秒。
- [x] D1-I1：本地 lazy Monaco proposal/Diff editor 已使用 Go-issued 五分钟 source handle；renderer 不提交 host path，proposal 不直接写文件。
- [x] D1-M3：Windows Credential Manager Provider boundary 已完成；状态只读、明文不回传、非 Windows 无明文回退，当前变更后要求重启。
- [x] D1-J1：default-off wake worker 已完成；单 owner、单并发、单步，通过现有 Supervisor/预算/Policy/lease/取消且无 Shell/Local/Docker。
- [x] D1-I1/M3/J1 普通功能门通过：Go 327.6 秒、secure Desktop tag、102 项 React、strict TypeScript、vet、确定性 OpenAPI/TypeScript、Vite、npm 零漏洞和 Windows 可复现双构建均为绿色；SHA-256 为 `a0e6aa0a3d15ccc39712f8a0a64d7de06e4a6af426e060b6378b1011c93a1cf6`。审计同时固定不确定 FileEdit 保存后的提案 ID/单意图、审批后重试冲突和 Provider 空模型数组契约；桌面/390x844 移动 UI 冒烟通过，无已知未解决高/中风险。
- [x] D1-I2：安全 source handle 换发与 durable pending proposal 只读恢复已完成；旧 hash 不匹配时 stale conflict，恢复不授予编辑/review/apply。
- [x] D1-M4：Provider Registry generation reload 已完成；候选完整构建、route/credential 失败保留旧 generation、活跃调用与新调用安全分代。
- [x] D1-J2：普通 Web/Desktop capability discovery 与 worker health/drain 已完成；metadata-only、固定 1 x 1、无运行时 enable/service/process authority。
- [x] D1-I2/M4/J2 后累计六片完整门通过：ordinary/race 322.9/352.8 秒、vet/staticcheck/govulncheck/module、secure Desktop、108 React、strict TypeScript、确定性契约、Vite/npm、真实浏览器和 Windows 可复现双构建全部为绿色；OpenAPI 57/61/125，GUI SHA-256 `30a3d9d19e02f32f8ea976fc071bc6942ed06fba3e7cad937310a78e46e74dfc`，无已知未解决高/中风险。
- [x] D1-G1：Go-owned `repository_state.v1` 已完成；只读 exact-root Git 状态拒绝父发现、重定向/链接 metadata，不调用进程、网络、remote 或 hook。
- [x] D1-I3：`file_edit_change_set.v1` 已完成；最多 100 项 metadata-only 汇总，每个 FileEdit 保留独立 review/apply，partial 状态不伪装成 atomic。
- [x] D1-F1：Code-only Journey 已完成；五阶段只导航既有 Go 能力，不创建 renderer 复合 mutation，Cyber surface 不自动继承。
- [x] D1-G1/I3/F1 后累计六片完整门通过：ordinary/final-code race 321.7/490.4 秒、vet/staticcheck/govulncheck/module、114 React、strict TypeScript、确定性契约、Vite/npm、真实浏览器和 Windows 可复现双构建全部为绿色；OpenAPI 59/63/129，GUI SHA-256 `145757cb1a8bbafc9080fdc29f4ada69d34b850ca64f702310ea44578ca677a9`，边界见 ADR 0047。
- [x] D1-G2：`repository_diff.v1` 已完成；exact-root pure-Go、50 项/64 KiB/512 KiB、双侧脱敏、无进程/网络/remote/hook 或 host root。
- [x] D1-V1 / schema v78：不可变操作者 verification evidence 已完成；独立 capability、active Session 事务复核、闭集 outcome，command/model/approval/authority 全为 false。
- [x] D1-F2：Code-only resumable Handoff 已完成；有界 durable-source 汇总、event high-water 一致性、无 private body、resume/execute/composite mutation。
- [x] D1-G2/V1/F2 普通功能门通过：Go 308.1 秒、Desktop tag、vet/定向 staticcheck/module、120 React、strict TypeScript、确定性契约、Vite/npm、真实浏览器、隐私扫描和 Windows 可复现双构建均为绿色；OpenAPI 62/67/143，GUI SHA-256 `2ab74a47794287bac71877172136f02631b5cc9a44febd930e8ee7b1913ba93f`，边界见 ADR 0048。
- [x] 远端 CI `29682547524` 已通过实现提交 `cff7489`：TypeScript 42 秒、Windows Desktop 2 分 34 秒、含 vet/govulncheck 的 Go 3 分 33 秒。
- [x] D1-G3：Repository 增加 exact-root、first-parent、纯 Go 的有界本地提交/分支历史；无 author/email/body/remote/root、进程、网络或 hook。
- [x] D1-V2 / schema v80：Verify 增加与结果分离的不可变操作者计划/检查清单；固定 guidance-only 且不推导 pass。
- [x] D1-F3：Handoff 增加带 source event high-water、byte count 和 SHA-256 的 Markdown/JSON 下载；下载不恢复或执行。
- [x] D1-G3/V2/F3 普通功能门通过：Go 334.6 秒、post-audit 聚焦回归、vet、124 React、strict TypeScript、确定性 OpenAPI/TypeScript、Vite 与 Chrome 插件 production-bundle 检查均为绿色；OpenAPI 65/71/155，边界见 ADR 0050。
- [x] D1-G4：Repository 增加 exact-object、first-parent 的有界 changed-path/mode metadata；不读取 commit/blob 正文、身份、remote/root，不 checkout 或调用进程/网络/hook。
- [x] D1-V3 / schema v81：Verify 增加 plan-item/evidence 不可变显式关联与 per-item coverage；矛盾观察保留，不生成整体 pass。
- [x] Runtime R1：simulation-only Runner lifecycle contract 已覆盖 start/wait/cancel/timeout、wait graph、TERM/KILL、inspect/reap、partial/invalid start 与 orphan cleanup；无产品执行接线。
- [x] D1-G4/V3/R1 后累计六片完整 robustness gate 通过：final Go/race 509/341 秒、ordinary/secure-Desktop test/vet、staticcheck/govulncheck/module、127 React、strict TypeScript、确定性契约、Vite/npm、Chrome、隐私/产物和 Windows 可复现构建全部为绿色；OpenAPI 68/74/163，GUI SHA-256 `77fb4d6fede1c1e3a0c3f3e9d39581e28f7a6880e0e25b222dcf0d3c701d1213`，边界见 ADR 0051。
- [x] D1-G5：增加 exact-object/exact-path 的有界脱敏提交文件预览；仅接受 regular/executable UTF-8 blob，拒绝链接、二进制、缺失项和超过 64 KiB 的原文，renderer 不获得仓库根目录、remote、checkout、进程或网络权限。
- [x] D1-V4：Code Handoff 与 Markdown/JSON 导出增加 verification coverage metadata；逐计划/逐条目计数和摘要哈希可复核，但不暴露私有正文，也不把覆盖率推导成整体 pass。
- [x] Runtime R2：Windows Job Object 与 Unix process group 适配器仅在测试二进制内验证 cooperative terminate、forced kill 和 orphan cleanup；产品 Runner 接线仍不存在。
- [x] D1-G5/V4/R2 后累计六片完整 robustness gate 通过：uncached Go/race、ordinary/secure-Desktop test/vet、staticcheck/govulncheck/module、37 文件 127 项 React、strict TypeScript、确定性契约、Vite/npm、隐私/产物和 Windows 可复现构建全部为绿色；OpenAPI 69/75/167，GUI SHA-256 `44d54bf9d50b7cd99b89f5089833823ce0337bb0e0158ec16ef6aa9a5b415614`，边界见 ADR 0053。
- [x] D1-G6：Repository 增加 exact-root/exact-path、HEAD first-parent 的有界文件历史；最多扫描 512 commit/返回 50 change，只投影脱敏 subject/status/mode metadata，无 raw blob/patch/identity/root/rename inference/process/network/hook。
- [x] D1-V5：Verify 增加精确 plan-item coverage drilldown；最多 100 条 association metadata，保留显式 outcome，不暴露正文、操作者或 aggregate verdict。
- [x] Runtime R3：`NonProductOnly` 在确认进程树 reaped 后增加 exit code 与 bounded output prefix digest/count/truncation；无 raw output 或产品 process starter。
- [x] D1-G6/V5/R3 普通三切片门通过：uncached Go 373.3 秒、focused race、vet/affected staticcheck/module、127 React、strict TypeScript、确定性契约、Vite/npm、Desktop tag、Linux cross-compile 与 Windows 可复现构建全绿；OpenAPI 71/77/170，GUI SHA-256 `c96047d7f3ea0afbe3b2f54f1c4ded197a861b29d644cb2edb449c8b3e46b031`，边界见 ADR 0054。
- [x] D1-G7：exact-file-history 行可复用既有 exact-commit detail 和 regular/executable 脱敏 preview；deleted/symlink/submodule 不预览，renderer 不获得 raw Git 或新权限。
- [x] D1-V6：exact-item evidence 使用 route-scoped opaque cursor、100,000 offset window 与逐页 strict validation；React 每次显式加载 25 条并检测跨页 live-projection 漂移。
- [x] Runtime R4：`NonProductOnly` post-reap 增加 stdin/descriptor/resource metadata，和 exit evidence 联合验证后原子提交；无 raw input/env/descriptor identity/network telemetry/product starter。
- [x] D1-G7/V6/R4 后累计六切片完整门通过：ordinary/race 377.3/409.8 秒、ordinary/secure Desktop、vet/staticcheck/双路径 govulncheck/module、127 React、strict TypeScript、确定性契约、Vite/npm、mock-only CLI、隐私/进程入口、Linux cross-compile 与 Windows 可复现双构建全绿；OpenAPI 71/77/170，GUI SHA-256 `1d51529b1a6d7d90e121e770faa54c9f4d77b4a96d3c0d920fe091178a299da2`，边界见 ADR 0055。
- [x] D1-G8：Repository 增加两个 exact lowercase local commit tree 的有界 metadata comparison；不要求 ancestor，无 raw Git/body/content/root/mutation/process/network/hook。
- [x] D1-V7：exact-item verification pagination 改为 frozen event high-water + event/ID keyset；cursor rank 由 Store/Go 复核，后续 append 不移动已加载页，100,000 行窗口显式 truncated。
- [x] Runtime R5：`NonProductOnly` 增加 configured wall-time/grace 与 Go termination-control cause evidence；不宣称 CPU/memory/OS quota 或 signal identity，无产品 starter。
- [x] D1-G8/V7/R5 集成门通过：uncached Go 391.1 秒、focused race、全仓 vet/staticcheck、module verify、ordinary/secure Desktop、128 React、strict TypeScript、确定性契约、Vite/npm 与 Windows 可复现双构建全绿；OpenAPI 72/78/171，GUI SHA-256 `748411c3b3dfd56768c814fd06b6da7e5e81dcd636ad69b658d862afca313e01`，边界见 ADR 0056。
- [x] D1-G9：comparison 行按 available base/head regular/executable side 复用既有 exact redacted preview；选择绑定 Workspace/object/path，显示 returned hash/path，无新 Git route/authority。
- [x] D1-V8：逐检查项增加 deterministic Markdown/JSON snapshot download receipt；exact binding/high-water、最多 100 references、计数/截断、SHA-256/bytes/MIME/filename/256 KiB 上限，无 body/identity/verdict/mutation/approval/execution。
- [x] Runtime R6：`NonProductOnly` 增加 logical lifecycle timeline 与 independent Go deadline budgets；不宣称 wall-clock/backend timing/cumulative deadline/CPU-memory-OS quota，无产品 starter。
- [x] D1-G9/V8/R6 后累计六切片完整门通过：ordinary/race 387.3/395.8 秒、ordinary/secure Desktop、vet/staticcheck/双路径 govulncheck/module、129 React、strict TypeScript、确定性契约、Vite/npm、mock-only CLI、隐私/产品入口、Linux cross-compile 与 Windows 可复现构建全绿；OpenAPI 73/79/172，GUI SHA-256 `7aa5c3bf67a0af12e51e396977632e5dcc21c74dc04411d3fec7b6f09719aeef`；审计修复 exact export-format 低风险回归，边界见 ADR 0057。
- [x] D1-G10：comparison 增加 Workspace/base/head/path 精确绑定的成对脱敏预览与 explicit absent side；复用既有两次 exact preview，无新 Git/raw content/mutation/process/network/hook。
- [x] D1-V9 / schema v83：增加 deterministic snapshot export 重建、写锁后二次复核、event+metadata receipt 原子提交、immutable 100 条 record-only 历史；snapshot/result acceptance 与全部 authority/execution 语义固定 false。
- [x] Runtime R7：`NonProductOnly` 对固定六份 post-reap evidence 生成 bounded map-free canonical SHA-256 receipt，规范正文不保留且无 wall-clock/raw-output/process/OS/product claim。
- [x] D1-G10/V9/R7 三切片普通功能门通过：uncached Go 394.1 秒、vet、Desktop boundary、129 React、strict TypeScript、确定性契约、Vite 与 Windows 可复现双构建全绿；OpenAPI 74/81/176，GUI SHA-256 `d5e37e193223a41939598edceb77a92637430b0c87c52233cdafb9c2fda10bb5`；live-route 有效回执请求修复后本地全仓真实传播退出码通过，边界见 ADR 0058。
- [x] D1-G11：paired preview 增加 comparison-bounded previous/next 导航；复用 exact redacted preview，absent side 不查询，无新 route/raw Git/mutation/process/network/hook。
- [x] D1-V10 / schema v84：每个 exact snapshot receipt 增加一次 immutable `metadata_confirmed|metadata_disputed` 非授权复核；公开不含 reviewer identity，acceptance/approval/authority/execution 全 false。
- [x] Runtime R8：normal/forced-timeout 两组 Windows/Linux golden vectors 固定既有 evidence-set receipt canonical bytes/SHA-256，无 raw output/process identity/product starter。
- [x] D1-G11/V10/R8 后累计六片完整健壮性门通过：ordinary/race 357.6/383.4 秒、聚焦 race 10 轮、ordinary/secure Desktop test/vet、staticcheck、双路径 govulncheck、module、130 React、strict TypeScript、确定性契约、Vite/npm 与 Windows 可复现双构建全绿；OpenAPI 75/83/180，GUI SHA-256 `3bbf545b5ee07597d32345a8dce4f49f063475d881b164a18abf00fd5ff9bc6f`；四项低风险审计修复后无已知未解决高/中风险，边界见 ADR 0059。
- [x] D1-G12：paired preview 增加 region focus、plain ArrowLeft/ArrowRight、Escape/close 与 exact trigger focus restore；modified key、disabled bound 不导航，无新 Repository/Git authority。
- [x] D1-V11：Code Handoff/Markdown/JSON 增加 bounded receipt-review metadata 与 confirmed/disputed summary；不含 reviewer identity/body/operation，acceptance/authority/execution 全 false。
- [x] Runtime R9：内部 8 KiB strict receipt compatibility decoder 通过一个有效基线与 11 组 rejection vectors；无产品 import、Runner starter 或 side effect。
- [x] D1-G12/V11/R9 三切片功能门通过：uncached Go 403.0 秒、focused HTTP/Runner、vet、130 React、strict TypeScript、确定性 75/83/182 契约、Vite/npm 与 Windows 可复现双构建全绿；GUI SHA-256 `a02843a00fc050d9eee51426fc460a0b40eb3413a256c6fb855a838b562c9a72`；四项低风险审计修复后无已知未解决高/中风险，边界见 ADR 0060。
- [x] D1-G13：Handoff review 仅作为内存引用进入既有 Verify；review/receipt/plan/item digest 全匹配后聚焦，漂移/截断无 fallback，离开 Verify 清除，无新 API/authority。
- [x] D1-V12：Code Journey 显示最多三条 metadata-only/non-authorizing review audit facts 与 truncation，并复用同一精确 Verify 导航；无 identity/body/persistence/capability。
- [x] Runtime R10：两组 accepted receipt-envelope 固定 660 bytes/SHA-256，strict decode/typed compatibility/byte-identical re-encode 全通过；无产品 import/subprocess/network/Runner starter。
- [x] D1-G13/V12/R10 后累计六切片完整健壮性门：ordinary/race 421.0/509.5 秒、vet/staticcheck/双路径 govulncheck/module、134 React、strict TypeScript、确定性 75/83/182 契约、Vite/npm、secure Desktop 与 Windows 可复现双构建全绿；GUI SHA-256 `7ae75f36c2291fbf9e7d9e72071ae8d8534f4e27dd56c6d34bd04dc064f47a19`；五项低风险审计修复后无已知未解决高/中风险，边界见 ADR 0061。
- [x] D1-UX1：用户可见产品名统一为 Universal-Code；稳定 CLI/module/data/API/header/credential/class 标识保留兼容，未迁移数据库或协议。
- [x] D1-UX2：工作台、设置页使用不同背景；用户提供的 Universal-Code 艺术字成为正式资产，选中项固定暖黑底、CSS 橙色笔刷/图标与米黄色文字，正文固定米黄色半透明表面。
- [x] D1-UX3：设置导航、只读运行时事实、显示密度偏好与 1440x900/390x844 响应式布局完成；无 renderer 权限扩张，边界见 ADR 0064。
- [x] D1-UX4：Wails Windows 壳无边框化，React 标题栏通过现有 runtime 控制当前窗口；无安装器、注册表、自启动或更新器。
- [x] D1-UX5：侧栏默认 286 px、范围 232-420 px，透明拖拽热区支持指针/键盘/双击复位并只持久化显示宽度；选中态不再使用裁切图片。
- [x] D1-UX6：新 Run、Run 与 Session 共享 Agent 输入区；附件/目标/Plan/Skill/模型/上下文复用 Go-owned API，未支持的 reasoning 强度保持禁用，边界见 ADR 0070。
- [x] D1-UX7：四控件工作台、独立摘要/底部/右侧面板与键盘切换完成；没有截图占位。
- [x] D1-UX8：摘要、审阅、文件与侧边任务复用既有只读/有界 Go 能力；终端和浏览器明确保持未启动。
- [x] D1-UX9：pathless 原生工作区打开完成；仅操作员确认后启动固定外部应用，不授予 renderer 或 Agent 通用进程能力，边界见 ADR 0072。
- [x] D1-UX10：独立权限页集中 Run-scoped 控制维度；设置侧栏复用 232/286/420 px 调整，Windows 使用原生 Acrylic、透明 WebView 和浅/深色 CSS 玻璃令牌。无 Run 时失败关闭，选中态和主题都不授予能力，边界见 ADR 0078。
- [x] P11-C4A-C4C / schema v91：权限页新增受限与完整调试 CDP；完整档显示“高度敏感权限”，要求 Debug 权限和独立进程闸门。CLI/API/Desktop/React 只选择不可授权快照，不启动浏览器或 CDP，边界见 ADR 0082。
- [x] P11-C5-C7：Go 内部新增 creation-time Job-bound Safe Web Windows 进程、exact disposable Profile 生命周期和 literal-loopback Restricted CDP 核心；没有 Desktop binding，测试不启动真实浏览器，网络隔离阻断产品接线，边界见 ADR 0083。
- [x] P12-D1/D2/D3 / schema v89：Approvals 页增加默认关闭的固定命令提案队列；严格四选一 Tool、独立操作者 review、一次性受限执行和 16 KiB 不可信结果投影共用 Go HTTP/OpenAPI 服务，renderer 不获得 Shell/argv/env/network/terminal 权限，边界见 ADR 0079。
- [x] P10-A1/A2/A3：完成 Go-owned analyzer request/result/error 协议、无 LLM/网络/密钥/路径的 Rust metadata fixture 和 Go/Rust shared golden vectors；未增加 Desktop surface、产品 invocation 或 Artifact commit。secure Desktop 与可复现双构建通过，GUI SHA-256 `69ed40aede0cfc23e075df824fecf6c1ef7b4b0586a8f4b685b7d8aa95dde3b4`，`release_ready=false`；边界见 ADR 0062。
- [x] P10-B1/B2/B3：完成惰性 analyzer descriptor Registry、memory-only/no-extraction ZIP inventory 协议及 Rust/shared adversarial vectors；未增加 Desktop analyzer UI、产品 invocation 或 Local/Docker 执行。secure Desktop 与可复现双构建通过，GUI SHA-256 `871c6270de44f3d6aecd31064127cdbfb400c5d6e6936e44698bcc30b0c611db`，`release_ready=false`；边界见 ADR 0063。
- [x] P10-C1/C2/C3：完成无启动 invocation candidate、密封 Disabled/Fake Transport 与八类失败/重放向量；Desktop surface 与真实 analyzer process 继续关闭。累计六片门通过，GUI SHA-256 `82a5f7b4f012c0bc39da13d3b00cc98831e8002653a4a59f54d58f63e7126b50`，`release_ready=false`；边界见 ADR 0065。
- [x] P10-D1/D2/D3：完成无启动 executable identity/preflight 与仅测试 Rust subprocess/进程树一致性门；公开 Bridge、Desktop surface、Run/Event/SQLite/Artifact 和产品 process 继续关闭。三切片功能门全绿，GUI SHA-256 `649c7107fdc6e8bad3b718e705d7ce9a5003ea7891c649606695286adf61bf93`，`release_ready=false`；边界见 ADR 0066。
- [x] P10-E1/E2/E3：完成无正文结果/Artifact candidate、仅测试原子暂存恢复与 20 项产品 adapter 启动阻塞清单；Desktop 没有新增 analyzer 控件、进程、持久化或 override。累计六片门全绿，GUI SHA-256 `10effa0de5f5fc159e43f99aa97f45fc7579e4413b4ec0f3c7051dd4e217dabf`，`release_ready=false`；边界见 ADR 0067。
- [ ] 所有状态 mutation 使用独立 control capability、Origin/Host 校验、稳定 operation key 和 typed errors；显式 Provider 诊断每次只允许一次有界无正文请求。CLI/Desktop 并发、窗口重开、后台 Run、重放与断线续传不得只沿用 D0 结论。
- [ ] Code 与 Cyber 保持不同 Skill 目录和风险呈现；桌面切换不改变 Run 内不可变模式。

### D2：Windows Beta 分发（发布成熟度阶段）

- 提供便携 ZIP 和签名 MSIX；检测 WebView2 Evergreen Runtime，缺失时使用受控引导或依赖安装。
- 固定 per-user 安装、升级、降级、卸载、用户数据保留/删除和崩溃日志策略。
- 代码签名材料只进入受保护 CI secret/签名服务，不进入仓库或普通构建日志。
- 发布产物生成 SBOM、哈希、签名和可复现版本元数据；自动更新仍需独立安全审查。

### D3：按需扩展

- 企业 MSI、Microsoft Store、远程环境、`universal-code://` 协议、文件关联、开机启动和后台服务分别立项。
- 任何自动更新必须验证签名、版本通道、防降级策略、原子替换和失败回滚。

## 安装与注册表边界

- 开发和便携版不要求安装包，也不要求应用自定义注册表键。
- MSIX/MSI 可由系统/安装器登记应用身份和卸载信息；业务状态、凭证和 Policy 不存注册表。
- 文件关联、自定义协议、自启动、服务和右键菜单会扩大系统权限面，D0-D2 默认不启用。
- 安装器不得请求管理员权限，除非未来某个独立企业场景给出不可替代的理由并通过审计。

## 发布门禁

- Windows 自动化覆盖启动前置条件、关闭/恢复、同库续传和 renderer 边界；Windows 11 x64 已实机验证，Windows 10 x64 仍是正式发行前必过矩阵。
- 渲染进程无法绕过 Go API 访问 Shell、Docker、密钥或工作区外文件。
- CLI 与 Desktop 同时运行时，SQLite 不损坏、operation 重放不分叉、Run lease 不被窗口生命周期或 Run 创建偷取。
- 安装、升级和卸载不会静默删除 Workspace、数据库、凭证或用户创建文件。
- 未签名开发产物不得伪装成正式发布；正式包必须有可核验签名和哈希。

ADR 0034 至 ADR 0070 依次记录桌面壳与生命周期、受控 Run/Session/Plan/审批/Provider/FileEdit/wake/Skill/Workspace/Repository/Verification/Handoff 能力、运行时防死锁/活锁，以及 exact commit preview/file history/navigation/comparison-side/paired keyboard navigation、显式验证覆盖率/snapshot-keyset 分页/快照下载/回执复核/Handoff 精确导航与 Journey 审计事实、test-only process evidence、Universal-Code 双界面与无边框工作台、浏览器控制合同，以及 analyzer test-only subprocess、结果暂存和产品 adapter 启动阻塞边界。Wails 使用 MIT 许可证；D2 生成任何可分发 ZIP/MSIX 前必须把 Wails 及其他运行时依赖的许可证/notice、SBOM 和哈希一起打包。
