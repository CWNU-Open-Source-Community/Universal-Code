# Project Status

> Terminology updated for Universal-Code. [Original record](https://github.com/CWNU-Open-Source-Community/Universal-Code/blob/44fbd9e7b84b60441a668ec360b7c4e260dead55/docs/PROJECT_STATUS.md)

> 2026-12-13 · [ADR 0213](adr/0213-retire-macos-preview.md) retires the macOS preview.
> Earlier checkpoints below describe the platform coverage at those revisions.

> 2026-10-17 #368 Markdown 输入：共享输入框使用 Tiptap/ProseMirror 显示格式，
> 可切换纯文本原文，继续使用既有 Markdown 草稿与提交接口。用户消息与模型回复
> 共用 Markdown 展示和文本/代码块复制。浏览器已验证粘贴、模式切换、提交及复制，
> 并查看浅色、深色、雾透与 390px 窄屏；Windows 原生中文输入法尚未人工验收。
> 固定任务要求的提问已改为输入框上方卡片，沿用选择、自定义答复、显式固定与重试流程。
> 已实测回答后继续执行、深浅色与窄窗口；修复输入框高度变化后的最新内容跟随，同时保留历史阅读位置。
> 提问卡片已缩减重复说明和留白，空消息编辑器在提问期间收为单行，暂停提示统一对齐。
> 操作方式见 [Markdown 输入与复制](usage.md#markdown-输入与复制)。

> 2026-10-15 Batch validation: fixed Go/npm checks now select the task's existing
> Command Runtime adapter and bind the stored child/integration workspace.
> Receipts record the actual backend; historical or mismatched specialist
> receipts require revalidation. Real Local LPAC and Docker Engine runs passed,
> including Docker cancellation immediately after container start. SBX live
> verification was skipped for this session; advanced Git remains tracked in
> [#335](https://github.com/CWNU-Open-Source-Community/Universal-Code/issues/335).
> See [ADR 0185](adr/0185-batch-validation-selected-runtime.md).

> 2026-10-15 #348 按任务选择 Skill：任务配置同时列出合格的旧 Registry 包、
> 新导入 Plugin 的版本化 Skill 和原生 SKILL.md 组件。候选按工作区、surface、phase
> 与 Profile 核验，发送前通过 `external-skills/select` 绑定精确安装和组件；无须修改
> `.universal-code/config.yaml`。原生引用沿用 `skill_read` 的精确 pin，保留真实名称和可空版本。
> SQLite v197 支持同 Plugin 多组件，迁移测试确认旧行、rowid、指纹与重放保持不变。
> 自动发现、模式限制、不可信上下文确认和现有预算继续生效。见 [ADR 0189](adr/0189-installed-skill-selection-control.md)。
> 真实浏览器已完成新 ZIP 导入/审查/启用/选择，以及原生组件手动选择；两次任务均将
> 精确正文送达隔离的离线 Provider，并通过实际 `skill_read` 和工作区读取验证。
> 应用测试另覆盖重启恢复、同包多组件、停用与代次变化后的拒绝。详见
> [扩展选择验收](acceptance/2026-10-15-extension-selection.md)。

> 2026-10-15 插件发布者信任控制面：新增 `POST /api/v1/extensions/plugins/{installation_id}/publisher-trust`
> 与桌面/Web 的“信任该发布者”入口，解除“撤销后 GUI 无法重新信任”的死锁。Go 侧新增有界核心
> `TrustInstallationPublisher`，必须匹配签名有效安装的期望公钥指纹与信任代次（首次为 0），
> 沿用 `SetPluginPublisherTrust` 的 CAS；CLI `plugin trust-publisher` 改为委派同一核心，行为不变。
> 信任只标识发布者，不授予能力，逐包 approve/enable 仍是独立审查。无 SQLite 迁移。见 ADR 0188。
> 验证：`internal/store` 新增有界授予与被撤销发布者解除阻塞的实测用例，`internal/httpapi`
> OpenAPI 守卫与新增用例通过，`internal/plugins`、`internal/application` 通过，前端
> `typecheck` 与 plugin lifecycle 相关测试通过。失败响应可通过重新读取当前状态并重新
> 确认恢复。真实浏览器已验证签名包的信任、撤销、重新信任，以及同发布者新版本的
> 审查与启用；被撤销的旧安装保持撤销。Skill Catalog 发布者信任 GUI 仍由 #334 跟踪。

> 2026-10-15 Skill Registry 操作者入口：历史登记的列出与移除从 CLI-only 提升为
> HTTP 读端点、控制写端点与桌面桥方法，复用既有 `SkillPackageRegistryService` 与
> `skill_package_remove_operation.v1` 意图/tombstone，无 SQLite 迁移。清单逐项给出
> 包对象的真实回读结果，单个不可读对象不再让整张清单失败。新增
> `skill_package_remove` 收据类型与 ADR 0187。GUI 安装的新包仍走 Plugin 生命周期，
> 本项只覆盖历史 legacy 登记；URL/Git 导入尚未接入，见 #334。
> 验证：`internal/httpapi`、`internal/desktop`（含 desktop tag）、`internal/application`、
> `internal/skills`、`internal/operationreceipt` 定向与整包测试通过，
> `protocolregistry -check`、`surfacecheck` 通过，前端 214 文件 2094 项测试与
> `typecheck` 通过。本次在非空历史 Registry 上通过浏览器确认移除登记、隐藏已移除项、
> 勾选后查看 tombstone 与保留对象说明；浏览器控制台无 error/warn。签名包可由现有
> 签名 API 构建后通过实际上传流程验收，无须在 GUI 内签名。URL/Git GUI 导入仍由 #334 跟踪。

> 2026-10-14 MCP content slice: approved resources, URI templates and prompts are available through the shared model gateway, operation approval and durable receipt path. See [ADR 0177](adr/0177-mcp-resources-prompts.md).

> 2026-10-14 manual MCP connections: `mcp-client.v3` adds stdio cwd, explicit non-sensitive environment, OS-store environment credential references, fixed non-sensitive HTTP headers, and loopback HTTP. Web/Desktop settings and CLI staging use the existing Go launch and review contracts; historical v1/native v2 descriptors retain their fingerprints. Focused race checks and real subprocess/browser registration, error and narrow-screen checks passed. See [ADR 0178](adr/0178-mcp-manual-connection-config.md).

> 2026-10-14 web access: explicit 禁止搜索、规则搜索、完全访问 settings are persisted independently from command and sandbox scope. Current quiescent Runs can replace or revoke webpage rules; successor and explicit Fork/Resume preferences are retained. See [ADR 0175](adr/0175-explicit-web-access-modes.md).

> 2026-10-11 sandbox integration: Local, Docker Engine and Windows sbx 0.47.0
> selection is wired through production execution. Real SBX success, failure,
> cancellation, VM cleanup, checkpoint and replay checks passed. See the
> [current sandbox record](acceptance/2026-10-10-sandbox-selection.md) and
> [frontend rebuild ledger](FRONTEND_REBUILD_STATUS.md) for this slice and the
> remaining broader acceptance work. The dated records below remain historical.

> 2026-09-16 public review: the dated records below are historical. See [current scope and verification limits](UX_PUBLIC_REVIEW_STATUS.md); this review branch is not a fully accepted release.

Last updated: 2026-09-10 (Phase M/N/O/P local UX convergence)

Phase P simplifies small-task plans to one to three meaningful directions and
makes manual acceptance an explicit operator choice. New Web selections default
to on-demand notes; old selections and omitted API fields retain required manual
acceptance. One adopt action uses the existing select/Deliver APIs and preserves
both request keys through partial success. Work-item content, dependencies,
permissions, actual checks and current delivery-report gates remain enforced.

The real local P2 journey completed a one-module plan without manual form fields,
reviewed and applied one exact edit, ran the original PowerShell 7 check with exit
0 and readable Chinese output, and verified its current delivery report. Ordinary
continuation after an explicitly completed Run retained the same physical files
and exact completed-item source, without inheriting an automatic pass. Final UI
checks also corrected narrow-window overflow in the completion-source details.
Schema is now v156. See [Phase P validation](UX_FIXES_PHASE_P_VALIDATION.md) for
the exact versions, checks, historical-data audit and remaining limitations.
The final scoped audit passed; two shared blob reference counters grew by eight
new checkpoint references each, while their historical content stayed unchanged.
The initial strict all-column comparison remains recorded as a failed observation.
P2 services are closed, and these local changes are uncommitted.

Phase O now lets paused or historical applied edits request an exact reviewed
inverse through the ordinary conversation. A successor receives its own pending
edit and approval in the retained physical workspace. Real browser acceptance
also found and fixed a creator-only file-queue filter that hid successor edits;
later user content is protected by the existing exact-hash refusal. Interactive
Finish closes a Turn; the truly completed-Run case used existing CLI Finish and
then ordinary Web continuation, without a required recovery entry point.

The scoped O journey, targeted checks and 106-check persistence audit passed.
Old approvals, Jobs, reports and user files remain unchanged; a cold original-key
replay creates no new execution. Its final services are closed. See
[Phase O validation](UX_FIXES_PHASE_O_VALIDATION.md). Its
[follow-up Plan review](UX_PLAN_SIMPLIFICATION_REVIEW.md) is the implementation
rationale for Phase P above; it no longer describes an unimplemented next step.

The local branch now preserves one conversation and working directory across
independent completed, failed and interrupted turns. Phase M validates natural
continuation and necessary execution-epoch changes without losing applied work
or treating old approvals and successful checks as new authority. Phase N moves
new Local runtime HOME/TEMP/cache state outside the project and makes saved
command output readable from the delivery report.

The real Phase N Windows LPAC/PowerShell 7 journey now includes a second explicit
user-requested check: the new Job finishes with exit 0, and its report is
passed, verified and current. Long saved stdout/stderr load on demand and can be
retried; a short inline preview no longer implies that the complete saved output
was lost. Source files, same-name user files and historical Job/report records
remain intact. Phase N retained v155; Phase P advances to v156. These are scoped local results,
not a release or completion claim for every UX item or native platform. The phase
history below retains the earlier failures that led to this result.

Local branch `codex/ux-journey-convergence` now contains the first-turn/control
repairs, approval/task review, project-file references, and paged history with
stable task addresses, opt-in Web import of existing directories, local keyless
model onboarding, and narrow-window navigation repairs. Phase E adds first-message
and successor-turn project files with durable intent and atomic enqueue, conclusive
file-rejection recovery, retained unknown-request identities, and full-endpoint
model listing fixes. Phase F adds reviewed inverse file edits, retained restore/
proposal/apply retry identities, exact delete-content review, and an existing-lease
interlock between same-Run checkpoint restore and execution. It adds no database
migration. Phase G separates recorded delivery evidence from current observation,
retains exact report retries, preserves failed verification Job references, and
uses real configuration facts and accurate output/recovery destinations. It fixes
the Local adapter naming mismatch without changing sealed reports. Its real Web
fixture validates not-run/stale report recovery. Phase H fixes the observed
preset-to-Thread-turn conflict with atomic preference synchronization and exact
intent CAS, rejects unavailable pending models before cancelling the current Run,
and connects existing coding/Plan controls in V2 with exact request recovery.
Real Web tests now retain the configured Run and select/enter Deliver; malformed
empty arrays, legal paused adapter identity parsing, and misleading reconfiguration
in Deliver are repaired. Phase I now resolves file reads, proposals, approvals,
application and checkpoints to the exact Run-owned Drydock while preserving source
control identities and historical edits. It fixes checkpoint cursor recovery,
persisted Supervisor attempt attribution and premature edit timeline labels.
The v153 Apply guard and existing lifecycle journals preserve source work without
adding a second snapshot store. Real Web application modifies only the owned
worktree; the actual LPAC command targets that same directory but Windows
PowerShell 5 fails in PSEtwLog initialization before the check script executes.
The real Phase I delivery report correctly remains failed/unverified. At the end
of that phase, successful command delivery was still unvalidated on this host.
The product E2E collector now checks source
control identity plus the exact physical Drydock digest. Its fixture tests do not
prove live command success. The separate manual DeliveryCheckpoint write path
was CLI-only before Phase K. Phase J diagnoses the garbled PowerShell startup stderr
as unmarked UTF-16LE and decodes it before existing output sanitization/redaction.
Raw byte counts, output bounds, UTF-8 cursors/digests and failed Job state remain
intact. A real LPAC process through the production Manager now yields readable
Chinese; at that phase the PSEtwLog startup failure itself was still unresolved. Historical
replacement characters receive an honest UI notice, and command/file checkpoint
transactions no longer masquerade as restore operations. No old Job was rewritten.
Phase K connects manual Plan item start, acceptance notes, handoff review and
explicit completion through existing storage and gates. It fixes inconsistent
acceptance/dependency ordering and exact replay after state changes, and validates
real saved-response-loss recovery without duplicate records. A separate manual
UI task completes; the copied failed Shell task remains unfinished and its sealed
Job/report are unchanged. Read-only execution polling now follows actual endpoint
availability; unavailable report endpoints no longer imply that no report exists.
LPAC diagnostics identify ETW registration denial and the UI explains the known
startup failure. At the end of K, PS5 still could not complete startup, and the
isolated PS7/capability experiment was not yet a production runtime change.
Successful coding delivery was still incomplete. No K schema was added.
Phase L makes PowerShell 7 the supported Local PowerShell runtime, with an
explicit trusted host path and narrowly bound instrumentation capability. A
session PSDrive fixes workspace navigation without widening ancestor ACLs;
top-level command execution preserves exits and UTF-8 output. Real product
verification returns exit 0 and UX_L_CHECK_PASSED. Process-local Git long-path
support fixes the resulting delivery snapshot error, without hiding the runtime
cache. The completion projection now satisfies the Finish contract, and a
recovered message can be confirmed with its original Thread key while retaining
the historical failed handoff. Generic recovery errors no longer guess that
permissions or model settings changed. The controlled API recovery and Web
confirmation are separate evidence, not a claim of a new Web recovery button.
No L database schema was added; system PS5 remains a host-path option, not a
supported Local runtime. Runtime caches from those L executions remain historical
project state; Phase N separates runtime state for new commands. Broader
UI/platform coverage and the other outstanding UX work remain tracked in the
mandatory brief.
Phase M makes failed-turn outcomes durable, preserves accepted instructions and
exact unknown-request identities, and keeps the Thread's physical working
directory stable across necessary model, permission or budget transitions.
Plan progress retains precise historical provenance; current permissions and
automatic verification are checked again. Schema v154 adds the bounded directory
binding and cleanup reservation, and v155 adds the precise continuation rules.
Phase N adds no database migration. Its owner v3 journal retains v1/v2 recovery,
binds disposable scratch cleanup to the actual directory identity, and measures
scratch together with project writes. Reports reuse the existing scoped saved
output reader without eagerly loading bodies or rewriting sealed receipts.
Complete saved output is distinguished from its inline preview, and a new
explicit user message can request a fresh verification while automatic retry
limits remain enforced. The actual second Job completes in 998 ms; the final
report is passed/verified/current, including the deliberately changed user file
under `.universal-code/home`. The original source and earlier reports remain
unchanged. Historical resume checkpoints below do not describe the current
schema or replace these scoped validation records.
These are uncommitted local changes, not a mainline release or completion claim.
See [公开审阅说明](UX_PUBLIC_REVIEW_STATUS.md),
[Phase A validation](UX_FIXES_PHASE_A_VALIDATION.md),
[Phase B validation](UX_FIXES_PHASE_B_VALIDATION.md),
[Phase C validation](UX_FIXES_PHASE_C_VALIDATION.md),
[Phase D validation](UX_FIXES_PHASE_D_VALIDATION.md),
[Phase E validation](UX_FIXES_PHASE_E_VALIDATION.md),
[Phase F validation](UX_FIXES_PHASE_F_VALIDATION.md),
[Phase G validation](UX_FIXES_PHASE_G_VALIDATION.md),
[Phase H validation](UX_FIXES_PHASE_H_VALIDATION.md),
[Phase I validation](UX_FIXES_PHASE_I_VALIDATION.md),
[Phase J validation](UX_FIXES_PHASE_J_VALIDATION.md),
[Phase K validation](UX_FIXES_PHASE_K_VALIDATION.md),
[Phase L validation](UX_FIXES_PHASE_L_VALIDATION.md),
[Phase M validation](UX_FIXES_PHASE_M_VALIDATION.md),
[Phase N validation](UX_FIXES_PHASE_N_VALIDATION.md),
[ADR 0156](adr/0156-thread-continuity-and-independent-turn-outcomes.md),
[ADR 0157](adr/0157-runtime-scratch-and-saved-delivery-output.md), and ADRs 0147–0155 for
scope, actual checks and remaining UX/platform work. Historical checkpoints
below retain their original context.

> **Scope authority:** active mainline work targets the general-purpose Agent Harness and Code workflow. CTF-specific solving and offensive automation are optional add-ons and have no active implementation schedule. Historical references and percentages below remain audit history, not queued work. See [Product Scope](PRODUCT_SCOPE.md).

## Resume Context

当前数据库检查点是 SQLite schema v138。一个正式 v136 固化前的 Windows Desktop
预览版写入了精确 checksum
`5cccad921f47d44ac37f2206e91b355d55ce221d6c9c61e25e7fc08f1cbb6dbd`；其余 v136
结构与正式定义一致，但缺少 `trg_risk_escalation_supervisor_authority_insert` 和
`trg_host_command_supervisor_envelope_immutable`。迁移校验只为 version 136、正式 migration
名称和这一个 checksum 开放窄兼容路径；任意其他 checksum、错误名称、版本断层或未知历史仍
失败关闭。v138 在同一事务内重建两枚正式 trigger，不改写既有 v136 ledger，不删除、重置或
替换业务数据。受影响数据库可原地前向升级，正式 v136/v137 数据库也收敛到同一最终定义；
决策与回滚边界见 ADR 0146。

上一功能检查点是 issue #139 / SQLite schema v137。`standard_code_delivery.v1` 将最终
Checkpoint、base/head、真实 committed/index/worktree/untracked/conflict Diff、Command Runtime
终态/exit/tree-reaped、输出摘要与 Artifact、重试次数、permission/backend generation 及未覆盖项
收敛为同一不可变 receipt。只有全部验证对应当前 Drydock Workspace revision 且证据完整时才为
`passed/verified`；失败、截断、取消、超时、审批拒绝、无测试和用户跳过分别投影为封闭状态。

读取时重新核对 Workspace、Drydock generation、权限/能力/后端绑定和 Supervisor mutation epoch；
漂移把旧 receipt 动态显示为 `stale`，不改写历史。Standard Code finish 和 Run complete 都要求当前
passed receipt。Desktop Delivery、CLI/HTTP、Code Handoff/export、GitHub Review 与最终回复复用同一
Go 投影，并可进入相对文件、Artifact 与 Checkpoint/Undo/Rewind/Fork。公共内容不含控制字符、
secret-like 值、绝对宿主路径、raw environment/output 或 private reasoning。记录不自动 commit、
push、merge、覆盖来源或删除无法证明归属的文件；Checkpoint 不承诺回滚 Workspace 外副作用。
操作与边界见 `docs/standard-code-delivery.md` 与 ADR 0142。

当前检查点是 issue #138 / SQLite schema v136。`risk_escalation.v1` 把
`workspace_access` Standard Code 的网络目标/用途、凭据种类、宿主路径、Policy 拒绝、
非白名单工具和其他高风险需求收敛为精确、不可变的宿主命令提案。提案绑定完整
executable/argv/cwd、资源上限、Run/Session/Workspace、Supervisor turn/call/invocation、
四类执行快照与 revision、Workspace root fingerprint、capability generation 及规范化
risk-scope fingerprint；模型、Skill、MCP、仓库内容和其他 Run 不能审批或持有 grant bearer。

操作者可以拒绝、批准一次，或向当前 Run 授予 1-900 秒、1-8 次的精确 scope；每次授权
有不可变 consumption，失效/过期/撤销有独立事件，决策继续复用唯一 `tool_approvals`
账本。Supervisor 持久等待同一未执行 call 并释放 lease；拒绝作为普通工具结果返回。
write-ahead intent 后无终态结果永久标记 `execution_uncertain`，不自动重试。重启只恢复
proposal/Approval/Grant/intent/result/receipt/invalidation 事实，不恢复进程 authority；权限、
Profile、Workspace、root、executable 或 capability 漂移失败关闭。操作和重建顺序见
`docs/risk-escalation.md` 与 ADR 0140。

当前检查点是 issue #136，SQLite schema 保持 v133。正式 Desktop 零参数启动现在安装
安全控制面与已证明的 Workspace Sandbox adapter；`--safe-view` 是显式且互斥的只读入口，
高风险宿主、Debug、Full CDP、Cyber、自定义 startup gate 与后台 worker 均不随默认启动开启。
零 Run 数据库进入语言、Provider、Harness、Workspace、Go readiness、Trust 与 Standard Code
的一次性向导；路径只经原生 picker 进入 Go，Trust 使用精确 digest，renderer 不持久化 token
或凭据。已有 Run 用户直接进入工作台，不会被重新向导、自动 Trust 或改写权限。

权限设置完整消费 `run_capability_readiness.v1` 的全部 blocker/remediation，并区分当前选择、
临时锁定、startup/backend 不可用、组合不兼容与高级风险。“暂停并配置”明确等待 Run 静止和
lease 释放。rc.3 数据重开只保留旧选择、审批、lease 和 process 记录作为审计事实，不恢复
process-local authority。Windows 直接启动、同库恢复、Safe View、高对比度、200% DPI、中文
IME 与窄窗口矩阵见 `DESKTOP_TEST_MATRIX.md`；决策边界见 ADR 0137。

当前检查点是 issue #135 / schema v133。`standard_code_preset.v1` 以一个 Go-owned 幂等操作
创建或配置 Standard Code Run：Code/Plan、已就绪 Local 或操作者显式选择的 Docker、
controlled、`workspace_access`、restricted CDP、可信且 ready 的精确 Drydock、禁网与无凭证
作为完整元组提交。自动选择只接受 Local；Local 不可用时只返回显式 Docker/Approval 选项，
绝不回退宿主执行或 `full_access`。

现有 Run 只在 created/paused 且无 active lease 时配置；running 使用独立持久
pause-and-configure 意图，在 lease 与 Supervisor 真正静止后把 pause 和完整元组放入同一事务。
Surface 不兼容创建新 Code/Plan Run。commit fault 会回滚全部新快照、事件和暂停变化；相同 key
精确恢复，异意图冲突。CLI、control-token HTTP/OpenAPI、Desktop bridge 与 React 共用同一
Application；响应无 bearer、路径、凭据或进程 identity，模型/Skill/MCP/仓库配置无调用入口。
Drydock/worktree 仍只承担归属与恢复，隔离来自 Local OS 或固定 Docker。边界见 ADR 0136 与
`docs/standard-code-preset.md`。

上一检查点是 issue #153；SQLite 当时为 schema v130。`thread_transcript.v1` 以
`(Thread Run ordinal, durable event sequence, projected item position)` 将用户消息、公开模型文本、
Harness 事实、schema-v130 工具 item 阶段、审批、验证、检查点、交付和 successor 边界投影到
稳定 Thread 主页面。route-scoped opaque keyset cursor 在追加事件、创建后继 Run 和重启后不漂移；
provisional model/tool 卡片由相同稳定身份的 durable 事件确定性替换，React 不重建 Supervisor 状态。

Thread 页面同屏保留 Composer、Run 暂停/恢复、审批和交付查看；Events/Artifacts/Run/Session
仍是专业审计面。可变高度虚拟列表覆盖 10,000 项有界 fixture，长细节使用原生 disclosure；
Composer 是 transcript scroller 的独立 sticky sibling，并通过窄屏、200% 等效高度、IME、
虚拟键盘与 reduced-motion 合同。投影无工具参数、raw output、provider bytes、凭据和 private
reasoning。边界见 ADR 0134。

上一检查点是 issue #152 / schema v130。`llm.item_stream.v1` 以稳定 sequence 和
Application-owned response/item/call ID 统一 OpenAI interleaved tool delta、Anthropic content
block、Ollama/Mock complete-item 与 legacy `ChatChunk`。参数 delta 只在有界内存中拼接并与最终
JSON call 对照；Provider 无权发出 execution event。Go 在完整校验和 durable call 建立后记录
`tool_execution_started/completed`，并以 schema v130 的不可变 ID 绑定支持重启重放与 exactly-once
逻辑效果。

`model_public_stream.v3` 让 Desktop/Web 在参数流动时显示“准备调用”，但只含稳定 ID、状态、
脱敏工具名与 byte count。`model.delta` 只保存 content-free boundary；两者都不含参数、raw wire、
凭据或私有推理。取消、EOF、usage/model/终态错误会写失败/取消边界，不伪造成功完成；旧 Session
history 无需迁移即可投影 durable completed item。边界见 ADR 0133。

上一检查点是 issue #151 / schema v129。`thread.v1` 提供稳定、面向用户的 Thread
身份与 Run succession；终态 Run 后继续输入会创建新 Run/Session，保留历史但不继承
审批、lease、进程、网络或凭据 authority。生命周期、导出与旧 Run 回填边界见 ADR 0132。

再上一检查点是 issue #133 / schema v128。v128 只扩展既有 immutable Docker admission 的
permission CHECK 以接受 `workspace_access`，并保留历史记录与全部绑定/不可变触发器。Standard Code
新增显式、固定镜像、固定本地 endpoint 的 Docker `network=none` 备用后端。

统一 `standard-code-command.v1` 只含工具链、argv、
Drydock 相对 cwd、超时和目的；Local/Docker 共用 Checkpoint/Artifact 结果 schema。Go 固定唯一
Drydock mount、非 root 用户、只读 rootfs/toolchains、资源/取消上限与空凭证输入，并在 start 前重验
Drydock generation/Checkpoint/binding、Docker profile、workspace_access revision、per-call approval、
Policy、budget、进程 gate、固定镜像与 readiness。daemon/镜像失败不拉取、不回退宿主。

启动、取消、超时、daemon 断开、应用退出和重启继续复用 v97-v99 生命周期 WAL、lease fencing、
exact labels/config 与 absence confirmation；文件结果由幂等 Drydock Checkpoint 表示，日志复用有界
脱敏 receipt。Drydock/Worktree 不是安全沙箱；容器才是进程/网络/rootfs 隔离边界。未知或无法证明
归属的宿主文件、目录与容器保持不动。边界见 ADR 0131 和 `docs/standard-code-docker.md`。

上一检查点是 issue #132 的 Windows-first Local Sandbox（schema 仍为 v127）。Windows x64 以
显式 `--enable-workspace-sandbox` 启动真实 LPAC/AppContainer、WFP、creation-time Job、严格
handle/environment、临时最小 ACL 与无 PID authority 的 owner journal 探针；失败或不支持时返回
稳定 unavailable 原因，绝不回退宿主执行。每次运行只获得随机文件系统 capability 与非网络
`registryRead` capability，并明确退出 `ALL APPLICATION PACKAGES`；Drydock 可写，显式工具链只读，
网络、凭证、用户主目录、设备/UNC/reparse/hardlink 和其他盘符保持拒绝。CLI、认证 API 与 Desktop
只消费同一 `local_sandbox_readiness.v1`。共享 sandboxed Command Runtime adapter 仍由 #134 负责，
所以 readiness/权限选择本身不向模型发布命令工具。边界见 ADR 0130。

再上一检查点是 issue #131 / schema v127 的 `drydock-workspace.v1`。一个 Code Run 只能持有一个
精确绑定 source Workspace/root/repository/common-dir/branch/base 的产品管理 worktree；首次使用
需要 pin 完整 Workspace Trust digest，且 Trust 固定不授予执行 authority。source dirty 内容不
复制；symlink/submodule/reparse source 在 v1 显式拒绝。

生命周期使用 create WAL、ownership generation、managed registry 和 current binding fencing。
Checkpoint/Rewind/Undo 精确保留 tracked/untracked/raw index；Fork 建立独立且不继承 authority 的
Run；Delivery 仅输出 review patch。崩溃、漂移和用户文件都保留为 recovery；Cleanup/GC 只删除
exact clean product owner，不 force、不覆盖 source、不删除未知目录。边界见 ADR 0129。

更早的 issue #130 提供 Go-owned `run_capability_readiness.v1`；SQLite 保持 schema v126，
实现已由 PR #144 合并。PR #143 先行合并并关闭 #129，所以 Epic #128 声明的唯一前置依赖已解除。
Application 服务把当前 Run/mode/Profile/Permission/Interaction/CDP/lease 与进程 startup/backend
facts 合成为 Permission、Profile、Interaction、browser-CDP 和 Standard Code 的 selected/
selectable/runtime-available、稳定阻塞码、修复动作与重启要求。CLI、认证 HTTP/OpenAPI、Desktop
in-process Handler 和 React 共用该事实；TypeScript 对未知版本、字段、顺序、原因/修复配对、
Run 绑定和 authority 扩展失败关闭。

该投影始终 `capability_grant=false`，不返回 Workspace/Docker/browser 私有路径或 endpoint、凭证、
lease/owner/operation/process identity，也不能替代 control bearer、确认、Policy、lease 或具体
执行时再验证。Local/Docker 可以只记录意图而保持 runtime unavailable；Standard Code 在 #130
仍以 `capability_not_implemented` 明确关闭。边界见 ADR 0128。

本地验证通过低并发无缓存全仓 Go（Application 628.645s、HTTP 184.223s、Store 885.493s、
Desktop 35.269s）、readiness 聚焦 race、Go vet/module、Windows Desktop secure tags、66 文件
299 项 Web、strict TypeScript、production build 与 OpenAPI/TypeScript 双重确定性生成。生成物
SHA-256 为 `fde7d8af96ad0fcd719eab5d2b7b7701d1519996310253c777f174ed0267694e` /
`84c1cb48fa14466c2308f8a3d909eacd08466b2eaf7b8a95cd7a221c8d94d7d2`。

更早的 issue #129 / schema v126 冻结了 `workspace_access · 工作区执行` 权限合同。
该档位位于 `conservative` 与 `approval` 之间，只允许已注册 Workspace 内读写，以及经独立
Workspace Sandbox readiness 证明后的有界命令；宿主无沙箱进程、网络、凭证、用户主目录、
持久终端、Agent 输入和完整 CDP 全部拒绝。#129 不安装 adapter、不提供 enable 参数，当前产品
必须显示 unavailable 且禁止回退宿主执行。切档会原子释放旧 execution lease，并以
snapshot/revision/generation fencing 撤销旧 Job owner 与工具 authority。边界见 ADR 0127。

本地验证已通过串行无缓存全仓 Go、受影响五包聚焦 race、Go vet/module、Windows Desktop secure
tags、OpenAPI/TypeScript 确定性生成、290 项 Web 测试、production build 与 npm audit。Store 全量
重放用时 843.955 秒；CI 另增加同一 Workspace permission/migration/Job/tool race 门。

上一检查点是 `v0.1.0-rc.2` 的旧数据库升级兼容修复（ADR 0126 / schema v125）。

一枚
正式固化前的 Windows 预览数据库记录了精确 v97 checksum `844427...83b`，而正式 v97 为
`e279b3...59d`；数据库 integrity 正常，24 个 v97 SQLite 对象中只有 cleanup receipt trigger
多出两项更严格的 final-transition lease 绑定。rc.2 因不可变 migration 校验而正确失败关闭，
但缺少面向该已知历史的前向兼容路径。

修复只接受 version/name/checksum 全部精确匹配的旧 v97，保留其原始 migration row，并由 v125
在同一事务中 drop/recreate 正式 trigger；其他未知 checksum、错名、缺口或更高版本继续拒绝。
定向测试固定正式/旧 checksum、重建真实 trigger 差异、验证 Workspace 保留、schema v125、
trigger canonicalization 与 `PRAGMA integrity_check`。已发布 rc.2 资产保持不可变；修复需要新的
prerelease。便携 ZIP 仅免安装，默认仍复用 `%USERPROFILE%\.universal-code`。

本地验证已通过专项升级测试、完整 `internal/store`、前端 289 项测试、Desktop Go/Wails 测试及
生产标签 EXE 构建。该 EXE 对真实旧 v97 数据库副本完成启动与 v125 升级；原数据库 hash 保持
不变，测试副本已删除。此结果不替代新 prerelease 的 CI、签名/发布或 Windows 手工兼容矩阵。

上一检查点是 issue #118 / schema v124 的 GitHub Review Provider。默认关闭的
`github-review-provider.v1` 使用 GitHub App Device Flow、OS credential reference、固定
`X-GitHub-Api-Version: 2026-03-10` 与 exact installation/repository permission qualification。
远端 PR/CI 内容经字节、分页、日志压缩包、Markdown/链接和 secret-shaped 清洗后形成不可变快照，
再与 #116 LSP 及 #117 merge-base/diff/hunk/worktree/conflict 证据组成 Run/Workspace 隔离的
`verified|partial|stale|unavailable|not_run` graph。模型仅有本地只读 list/read 工具。

远端 reply、thread state、review 和 reviewer request 使用独立 preview、一次性 Approval、
Code/Deliver 网络权限、capability generation 与 base/head/merge-base CAS；operation 在网络 I/O
前持久化 running，恢复只观察 idempotency marker 或 exact target state，不重放。CLI、OpenAPI、
Desktop 与 startup reconciliation 共用 Go Application；typed push/PR create/update 保留既有
Repository authority。文档见 `docs/github-review.md` 与 ADR 0123。

本切片最终拆分验证通过：Store、Application、HTTP API 与 CLI App 全量测试分别为
`994.677s`、`565.790s`、`188.155s` 与 `128.640s`；GitHub Review 定向包、Store ledger/
migration/race、Desktop-tag、`go vet` 与 module verify 通过。Web 为 66 files/289 tests，strict
TypeScript、production build 与 0-vulnerability production npm audit 通过。OpenAPI 与 TypeScript
连续生成字节稳定，当前为 155 paths / 172 operations / 469 schemas，SHA-256 分别为
`d876d249996d3f296a12fd768eb9ed5fb9c253a781131455c9eed82f0545cf20` 与
`313de1b90dd4c586d8b3711442f9dc1b3cf5be6047911b417d310c2374b83ca2`。尚未在一次性测试仓库以
专用 GitHub App 做真实外部 smoke，发布准入仍要求把最终提交、installation/repository、权限、
PR/CI 快照、一次写操作及恢复收据固定在同一验证记录中；本地测试不冒充该外部证据。

上一检查点为 issue #117 / schema v123 的审批式高级 Git、冲突恢复与受管 worktree。

`git-advanced.v1` 已定义严格 operation union、capability/preview/typed error/conflict/receipt，
并将 hunk stage/unstage/revert、stash create/list/show/apply/pop/drop、rebase/cherry-pick
start/continue/skip/abort、有界 bisect 与 worktree create/lock/unlock/remove/prune 接到同一
Go-owned executor。hunk identity 固定 base/index blob、整文件 worktree hash、上下文和 patch；
所有 caller path 使用 literal pathspec，二进制/combined、symlink、submodule、歧义 index stage
与漂移 preview 均失败关闭。stash 以 exact OID 和父提交角色投影，冲突 pop 保留原 stash。

Application 在 review/execute 时固定 repository/common-dir、HEAD/branch、index/worktree/status、
stash/sequencer/upstream、permission revision、process capability generation 与 private Workspace
lease；每项 mutation 都建立一次性 `git.advanced` Approval 与 schema v117 Checkpoint。SQLite
v123 以 immutable operation、generation-CAS sequence、never-reused managed-worktree registry
和 append-only events 持久化；并发执行只有 `proposed -> running` CAS 胜者能调用 Git。
重启观察但不重放 running 命令，rebase/cherry 冲突序列可继续恢复；精确创建但登记前崩溃的
clean worktree 只在 path/common-dir/branch/commit 全匹配时保守登记，旧收据仍为
`failed/interrupted`。终态 receipt 现强校验 typed failure、时间、binding 与 Checkpoint。

bisect 自动运行只接受固定 `go test -count=1 ./...` 或 offline npm recipe、1-128 step 与
1-900 秒超时，使用现有 whole-process-tree runner 并要求 closed stdin/tree reaped 证据。
受管路径由 Go 从 startup root + common-dir 指纹 + safe name 派生；根和仓库子目录均拒绝
symlink/Windows junction，remove 无 force 且同时复核 registry/live HEAD/branch/common-dir、
tracked/untracked/ignored clean，prune 只接受产品登记的 missing entry。stash 与历史状态机还会
在 preview 与命令前复核阶段拒绝可能被 Git 静默覆盖的 ignored path；自动 bisect 还会在
每次测试后、切换 commit 前再次复核。保护分支、shared-upstream rebase、detached rewrite、
force/reset-hard/clean-force、hook/helper/custom driver/raw argv 默认不可达。

CLI `universal-code git-advanced`、read/control bearer OpenAPI、React/Desktop 高级 Git 面板与
startup reconciliation 共用一个 Application 服务；公共 DTO 隐藏 lease ID、host path 和 raw
持久 JSON。`review` 1.4.0 与 `focused-checks` 1.1.0 已消费完整 merge-base diff、stable hunk、
base/ours/theirs、worktree 与 recovery evidence，旧 1.3.0/1.0.0 exact bytes 已归档。协议、操作
和限制见 `docs/git-advanced.md` 与 ADR 0122。重放主线后的最终发布门
`go test -p 2 -count=1 -timeout 30m ./...` 全仓通过：Store 748.018s、Application 499.105s、
HTTP 133.862s、CLI App 98.970s、repository 101.197s。Advanced Git/LSP 定向 race 与小包
整包 race、普通/Desktop-tag vet、新增代码 scoped staticcheck、Go module verify/tidy、
Linux/amd64 no-CGO 58 个测试二进制编译均通过。Web 65 files/288 tests、strict TypeScript、
production build、0-vulnerability npm audit 通过；Rust fmt、7+2 tests、Clippy、重放前在线
RustSec audit 与最终 1217-advisory 缓存 audit 均通过，且 Cargo.lock 未变。OpenAPI/TypeScript
连续生成字节一致，为 144 paths / 160 operations / 419 schemas，SHA-256
分别为 `116952142fb55bae2cfbe9b13f7e5742f16d14760989d0618acd0e6a43e240f8` 与
`2cb61016a393b5160bf6c37a2751f5d80bff5b5184aaddbd35290af860b284a4`。

无过滤全仓 `SA*/S1*/QF*` staticcheck 仍报告 8 项 main 既有 empty-branch/deprecation/
ineffective-code/style 债务，涉及的 6 个文件均与 `origin/main` 完全一致且不在本 PR diff；本记录
不把它误报为零告警。首次默认并发全仓运行曾在 main 原样的 command-runtime 取消测试中出现
一次负载敏感超时，隔离普通 20 次、race 5 次均通过；Application 复验又在 main 原样且只有
500ms 总 deadline 的 UI-evidence 测试中提前耗尽 source revalidation，隔离普通 20 次通过，
最终 `-p 2` 全仓门通过。本机 Go 1.26.5 的 `govulncheck ./...` 如实报告 5 项可达标准库
advisory，均标注由 Go 1.26.6 修复；本切片未新增 Go module 依赖，CI 的固定工具链结果仍以
PR checks 为准。

本切片已重放到 `origin/main` 提交 `715591a`，保留 issue #116 新增的只读
`code-intel-lsp.v1` 运行时、CLI/OpenAPI/Desktop 投影和模型工具；合并后的 `review` 与
`focused-checks` 同时要求 LSP 来源证据和高级 Git 的完整 diff/hunk/conflict/recovery 证据。

上一功能检查点是 issue #116 的 Go-owned 只读 LSP 语义代码智能；该切片不增加 SQLite
迁移，数据库仍为 schema v122。再前一数据库检查点是 issue #105 / schema v122 的持久化
计划任务、`loop-monitor` 与结构化诊断。
`scheduled-job.v1` 绑定显式 owner/target Run 和 root，支持 once/periodic、UTC anchor + IANA
timezone、next wake、deadline、stop-on-terminal、轮次/模型/耗时预算、重试退避、misfire 与
通知。SQLite claim 以 occurrence/attempt/generation/owner digest/fence digest/expiry 原子绑定，
Worker 固定并发度 1、进程内且只能由启动参数开启；重启只收敛精确过期 claim，不按持久状态
恢复 authority。默认 read-only/零模型预算，不变 observation 只记录 unchanged，不调用模型
或工具；approved repair 另需 Code/Deliver/root、operator-confirmed permission 与精确未过期
mode/permission snapshot authorization，任何漂移失败关闭。

`doctor-snapshot.v1`、`debug-query.v1`、`diagnostic-bundle.v1` 已接入 CLI、read-bearer HTTP/
OpenAPI 与 Desktop。Debug 以 Run 为必需边界，最多返回 100、扫描 500、窗口 7 天，支持单调
cursor、type/source prefix 与 Run/attempt/tool/process/request 精确关联，分类为 model/tool/
policy/application/infrastructure；payload、prompt、terminal/command input 与 secret 恒为
withheld/redacted。Desktop “自动定时”可创建有界只读任务、暂停/恢复/取消、显示 next wake/
last result/通知并导出经 renderer 再验证的诊断包。内置 `loop-monitor` 仅 user explicit、
Root、Plan/Deliver，model 不能自行激活且不授予工具或执行 authority。

最终代码的拆分验证矩阵已通过：首次上游同步后的 Store、Application、HTTP API、Desktop 与
CLI App 全量测试分别为 `695.010s`、`432.329s`、`170.926s`、`24.312s` 与
`116.850s`；最终诊断字段加固另有普通/race 定向回归；计划任务普通/race、
两 Store 并发 create/claim、崩溃 fencing、DST、长睡眠/misfire、真实短周期 smoke 与 Desktop
tagged 生命周期测试均通过。Go 全仓编译、`go vet`、受影响包 staticcheck、module verify/tidy
diff、Web strict typecheck、production build 和 npm audit 均通过。

再次同步 schema v120-v121 的 MCP/Plugin/Hook 上游后，scheduled diagnostics 顺延到 v122；
v119→v122 定向升级链、全仓编译、`go vet`、module verify/tidy diff、正确 Windows Desktop
tags 以及受影响 Go 包无缓存集成矩阵重新通过，其中 Application `465.777s`、HTTP API
`187.034s`、CLI App `134.439s`、Desktop `38.061s`。Web 为 63 文件/274 测试，strict
typecheck、production build、生成漂移和 npm audit（0 vulnerability）均通过。OpenAPI 为
139 paths / 155 operations / 389 schemas，JSON/TypeScript SHA-256 分别为
`e3621910dc3bf1b6bc6f18b40fd413603e6b32d246170a4731eca0762bcacaef` 与
`762d6431b16f6a8e05cee451327c1fe40df8881e96551ef7455cb9d1beb67c3e`。隔离 CLI smoke 创建
Run 与一次性任务、执行一个 foreground tick，并以 `once_completed`、一轮、零模型调用收敛，
随后成功读取 doctor/debug/bundle。完整 repair executor 仍依赖普通命令生命周期适配器；当前
生产 Worker 没有隐式 executor，发生变化的 repair 轮次按设计失败关闭。

设计与运维入口见 `docs/scheduled-jobs-diagnostics.md` 和 ADR 0121。以下 issue #103 内容保留为
上一 schema checkpoint 的审计历史。

当前分支所基于的上游检查点是 issue #103 / schema v118 的可交付多代理、Worktree 隔离与独立合并复核。
`batch-delivery.v1` 只绑定已审批/admission 的 core child proposal，并复核相同 Agent、DAG、
预算和 expected artifacts；最多两个 child 各自使用独立 branch/worktree、generation lease、
一次性 owner token 与关闭的 `batch-delivery-tools.v1`。工具仅覆盖 owned Scope 内的有界
list/read/glob/grep、人工提案式 create/replace、Git status/diff/commit；delete/rename、Shell、
任意 process、network、credential、Debug、审批和派生 child 均关闭。旧 SpecialistRunner
保持 no-tool，不因本协议隐式扩权。

schema v118 持久化 plan、child workspace、generation mailbox、receipt、independent review、
merge queue/step 与幂等 operation facts。Git commit 在 mutation 前记录 durable intent；崩溃
恢复只接纳 prior HEAD 的单个直属非 merge 提交，并复核固定 author/message、owned paths、
clean state 与无 delete/rename/copy。Submit/Review 都重新计算 merge-base 完整 diff、
function-context call-chain digest、changed paths 和声明验证，并在验证后重新证明 exact
branch/HEAD/diff/clean state；dirty、state drift 或作者完成文字不能形成 receipt。Desktop 要求
Reviewer 显式确认 full diff、call chain 与 tests，普通投影不含 worktree/integration root、
owner-token digest 或 operation/request fingerprint。

merge queue 在独立 integration worktree 上从最新显式确认 base 逐项应用；每步累积重跑已经
合并前缀的全部验证，再证明 source、确定性 merge commit、integration 与所有 child receipt。
changed-file overlap、base drift、state drift、文本冲突或语义/测试失败都会 block；只有状态仍
精确时才回滚当前失败 step，不会污染 source 或其他 child。结果只是本地 integration branch/
head，不 push、开 PR 或远端 merge。取消先 fence generation，只清理 exact clean identity；
dirty/committed/drifted 证据保留为 branch/orphan。启动 reconciliation 收敛 worktree、commit、
lease 与 merge intent，但非 running Run 在任何副作用前停止，不恢复 token、进程或旧 authority。

默认仅允许不执行仓库代码的 `git_diff_check`。`go_test`/`npm_test` 必须由操作者同时开启
permission control、danger-full-access 与 `--enable-batch-validation-execution`，且每次执行时
Run 仍为 running + current full_access（或显式更高的 debug）；Desktop mutation 另需
`--enable-batch-delivery-control`。
验证禁用 Go test cache、关闭 stdin、使用 Windows Job / Unix process-group 边界并只持久化
完整观察流 output digest；固定 offline/去凭证环境仍是降险而不是 OS sandbox，POSIX 主动
daemonize 脱组仍是残余风险。发布前 `go test -p 2 -count=1 -timeout 30m ./...` 全仓通过，
其中 Application 422.773 秒、HTTP API 138.928 秒、Store 的 v1-v118 完整迁移/恢复矩阵
1006.877 秒；静态检查随后发现并修复工具绑定的 nil 检查顺序，修复后的全部 Batch Delivery
Application 回归、Application/Store 定向 race、正确 Desktop 平台标签测试与
`SA*`/`S1*`/`QF*` staticcheck 均通过。`go vet`、module verify/tidy、确定性
OpenAPI/TypeScript、strict TypeScript、61 个前端文件/251 项测试、production build 与
`npm audit --audit-level=high` 也通过。安全 diff 扫描发现的 1 项 medium 与 6 项 low 已逐项
修复并补回归；额外 `govulncheck` 如实命中本机 Go 1.26.5 标准库的 5 项已知问题，均由
Go 1.26.6 修复，并非本次仓库依赖引入或零发现结论。
协议与残余风险见 ADR 0119 和 `docs/batch-delivery.md`。

前一检查点是 issue #101 / schema v117 的事务化 Workspace Checkpoint、恢复与独立 Fork。

`workspace-checkpoint.v1` 固定 Run/Workspace/root、base commit、branch、原始 Git

当前检查点是 issue #102 / schema v119 的来源绑定真实浏览器 UI 证据。`ui-evidence.v1`
不可变绑定 Run/Mission/Session/Workspace、fresh source checkpoint、可选 build/必需 start
recipe、readiness、固定浏览器 version/executable hash、literal-loopback URL/route、
viewport/DPR、locale/theme/reduced-motion、deterministic fixture/seed/page state、有序
navigate/click/type/assert/capture 步骤、mask 与 fail-closed diagnostics。源码在 build 前、
readiness 后、浏览器断言后和 owned process cleanup 完成后重捕获；外部服务端口、源码漂移、
console/page error、failed/
blocked request、HTTP failure、capture 或 cleanup 不完整都会以稳定阶段失败。只有 `passed`
为成功，`not_run` 保持中性。

应用进程由 v116 command runtime 持有；真实 Edge/Chrome 使用固定安装复核、新的一次性
Profile、创建时 Job Object 与 Safe Web 网络 guard，并只开放独立
`restricted-cdp-ui-evidence.v1` 方法集合。页面、DOM/a11y/log/network/artifact 全部不可信且
不授权；cookie、登录态、个人 Profile、Full CDP、任意 JS、response body 和 request
mutation/replay 不可达。SQLite 封存 manifest、append-only steps 和 hash-addressed artifacts，
并在 Go/trigger 两层约束状态、来源、大小和配额。取消、timeout、Desktop shutdown 与
restart reconciliation 均不收养历史 PID/端口/Profile/authority。

Desktop 默认可只读查看历史；执行需显式 `--enable-ui-evidence` 以及 Run execution、
permission control、danger-full-access 和 restricted browser CDP 全部成立。OpenAPI 与
Desktop 共用异步 Application service，CLI 仅 list/show/hash-verified exclusive export。
`run-verify@1.1.0`、`focused-checks` 与 PR receipt 使用相同状态和来源字段。Windows CI
以真实 headless Edge 跑 desktop/mobile、light/dark、en-US/zh-CN 和 reduced-motion 矩阵，
上传截图与 receipt，并通过仅缺失 click handler 的 fixture 证明真实交互证据能发现源码/
build 检查无法单独证明的回归。边界见 ADR 0120 与 `docs/ui-evidence.md`。

Issue #102 的最终本地门已通过 `go test -count=1 -timeout 25m ./...`：Application
611.312 秒、HTTP API 229.102 秒、Store 完整 v1→v119 迁移链 974.372 秒。UI-evidence、
browserruntime、Application、Store 与 HTTP 新路径的定向 `-race` 均通过；`go vet`、受影响包
`SA*`/`S1*`/`QF*` staticcheck、`go mod verify`、`go mod tidy -diff`、OpenAPI golden、strict
TypeScript、62 个前端
文件/266 项测试、production build、npm audit（0 vulnerability）、Rust fmt/test/clippy、CI YAML
解析和 Windows Desktop 可复现双构建全部通过。Desktop EXE 的最终 source-bound SHA-256
由 PR/CI 报告。

本机 Edge 151.0.4129.93（executable SHA-256
`486c0e70f7c66a3288f3b00acf25452b69e08c2cb1f361937d8f6e720ee01ece`）完成两组矩阵和故意
interaction regression；最终 source-bound receipt SHA-256 由 PR/CI 对最终提交报告，三张 PNG 的 SHA-256
分别为 `f215d70b144e3116838e3bc6fb579e42385927d03ac316cee19d2522ac3be337`、
`deb11ce9f55258066d7902bd7857d873007e484380454bb3332231b186c9fbf3` 和
`d8e58eac08a8dc1e81e8799721e29f462b2137d67b54e1990186268bb1d5723d`。连续两次运行的三张
PNG 逐字节一致；CI fixture 显式固定了 native control 的 hover/focus/caret 绘制。首次真实
运行捕获了
Windows Profile 数据库短暂 sharing lock；exact-owner quarantine 删除现采用 5 秒有界重试，
重跑证明 browser tree、DevTools port、Profile 与 fixture 均被回收。像素面与 PNG dimensions
也在 domain/SQLite/React 三层绑定到 viewport×DPR。最终本地与 CI receipt 均在固定 clean
checkout 上强制 source identity。`govulncheck@v1.6.0` 如实报告本机 Go 1.26.5
标准库 5 项可达问题，均修复于 Go 1.26.6；没有新增模块依赖问题，CI 仍以 latest Go 1.25
patch 的扫描结果作为合并门。

最终安全审计还关闭了四个跨层窗口：命令启动/读/等仍要求 live lease，但取消、timeout 或撤权
后的清理只能凭 Attempt 封存的 durable Job/operation/Run/lease identity 回收精确的进程内 owned
Job；通过判定在全部 owned resource 回收后再次重验 source；diagnostic URL 必须重新通过 exact
TargetScope，越界 scheme 只保留 `[blocked-url]`；PNG 在完整解码前先限制 header dimensions。
React 同时拒绝落在 Attempt 时间窗外的 step/artifact。对应普通、race、真实 Edge 与 strict
response-parser 回归均通过。

前一检查点是 issue #101 / schema v117 的事务化 Workspace Checkpoint、恢复与独立
Fork。`workspace-checkpoint.v1` 固定 Run/Workspace/root、base commit、branch、原始 Git
index、稳定 manifest、内容哈希、触发收据、attempt/capability generation 和恢复等级；
普通内容以 SHA-256 去重，SQLite seal/refcount/quota trigger 保证不可变引用和 2 GiB 全局
blob 硬上限，并将 checkpoint/manifest entry/transaction 元数据分别限制为
10,000/2,000,000/20,000 条。FileEdit、模型工作区 apply/delete、Run-owned command batch/background Job、typed
Git 与 agent merge 合同都使用同一 before/after 事务边界。Shell 因没有可移植 watcher
明确为 partial，不宣称根目录外副作用可回滚。

Timeline、manual capture、三方 preview、Undo/Redo/Rewind 与 Fork 共用 Application 服务，
由 CLI、认证 OpenAPI 和 Desktop Checkpoints tab 投影。恢复是新的追加写，要求 paused
Code/Deliver、active Session、无 live execution lease、当前非 conservative 权限、进程
capability、显式操作者、精确 cursor CAS 与 operation key；root/branch/commit/index/path
大小写/link/external drift 均失败关闭。实现只做 root-confined 原子文件/index 替换，绝不
`git reset --hard` 或 blanket-delete untracked；Git index 经标准 `index.lock` 做 presence+
digest CAS，能精确恢复“原本没有 index”的状态。Fork 建立并验证独立 Git worktree、
Workspace/Mission/Run/Session/continuity node，不继承审批、凭据、capability、lease、进程、
终端或网络 authority；启动 reconciliation 收敛 prepared boundary/restore/已注册 Fork，
并补齐 boundary prepare 前后及 terminal transaction/cursor commit 之间的两个 CAS 窗口
（Fork 永不推进 source cursor），
并在 Run 尚未注册时凭 SQLite 私有、非 JSON 的目标路径/分支记录校验完整 commit 后清理
孤立 worktree；清理前重捕获完整 manifest/index，崩溃后的用户编辑会导致失败关闭并保留。
手工 capture 在同 Run 有 open mutation boundary 时冲突，不会移动写者游标。
完整边界见 ADR 0118 与 `docs/workspace-checkpoints.md`。

Issue #101 的本地发布门已通过 `go test -count=1 -timeout 20m ./...`（完整 Store
迁移链 854.6 秒，Application 414.7 秒，HTTP API 180.5 秒）、`go vet ./...`、
`go mod verify`、`go mod tidy -diff`，以及
workspacecheckpoint/schema-v117/Application 新路径的 `-race` 回归。OpenAPI golden 与
TypeScript schema 已确定性重建；受影响 Go 包的 `SA*`/`S1*`/`QF*` staticcheck、strict
TypeScript、61 个前端文件/249 项测试、production
build 和 `npm audit --audit-level=high` 均通过。额外 govulncheck 如实报告本机 Go 1.26.5
标准库的 5 项已知问题（上游修复版本 1.26.6）；它们不是仓库模块或本次变更，不能把本机
扫描写成 zero finding，GitHub CI 的 latest Go 1.25 patch 扫描仍是合并门。生成后的
OpenAPI 为 117 paths / 130 operations / 293 schemas；Fork DTO 不含 Workspace root、
内部 Run config 或 continuity 正文。

前一检查点是 issue #100 / schema v116 的普通模式 Run-owned 命令闭环。root
Supervisor 仅在 Code/Local/Deliver、durable `full_access`、当前 execution lease 与
进程内 danger-full-access capability 同时成立时看到 `command_runtime`。固定
PowerShell/Bash 与绝对路径原生进程支持有序批次、单调 stdout/stderr cursor、受限
stdin、timeout/cancel/kill 和后台 Job；输出统一作为不可信数据清洗，并按上限提交带
SHA-256 的 Run Artifact。启动 turn lease 只 fence write-ahead intent；独立 process-
owner generation/heartbeat 跨 turn 持有 live handle，Windows Job Object 与 POSIX
guardian/process group 负责崩溃整树清理，重启不收养或重放 PID。Desktop/API capability
与用户终端、Debug terminal、审批 one-shot、Docker 分开。网络/凭证只接受
`disabled`/`none`；宿主 full-access 不是 packet sandbox。详见 ADR 0117。

前一检查点是 issue #99 / schema v115 的模型可调用工作区工具。Go-owned
`agent-code-tools.v1` Registry 向 Code/root 暴露四项有界读取工具，并仅在
Deliver + Code/Script Profile 增加变更提案、精确应用和独立删除工具；Plan、
Review/Learn、Cyber 与 Specialist 按矩阵保持只读或完全不可用。每轮 authority
绑定 Run/Mission/Workspace/root fingerprint、模式、权限及 revision，在执行前重新
校验；模型不能通过参数取得 authority。路径边界拒绝大小写别名、隐藏/忽略项、
link/reparse、二进制/非 UTF-8 与超限内容；写入沿用人工审查并增加 source/destination
CAS。调用、结果/拒绝、预算和有界 Artifact 进入可恢复 Supervisor 账本，CLI、
HTTP/OpenAPI 与 Desktop 均显示 generation 和逐工具拒绝原因。完整边界见 ADR 0116。

前一检查点是 schema v113 的真实 Shell transport 与受监督 Debug terminal；其
PowerShell/Git Bash、终端租约和独立权限边界保持不变。

再前一检查点是 schema v110-v112 的 mode-aware Skill 模型与不可信生成候选审查。
内置 Registry 现有 12 项；Surface/Phase/Profile/Role 共同决定 root/Specialist 正文
交付，schema v110 为每个 root turn 固定实际阶段子集并允许空交付。七项优先通用能力
（增强 review、doctor、debug、run-verify/ui-evidence、focused-checks、simplify、
security-review）已内嵌。schema v111 把 surfaces/phases/roles 和三项调用策略写入外部
安装账本，mode-aware 意图使用 v2 指纹，legacy 行保持原 v1 指纹与保守有效策略。

schema v112 新增 explicit-only `run-skill-generator`。只有 Code/Deliver/root 的实际选中
上下文才公开 `skill_candidate_propose`；候选绑定真实 tool invocation、Run/Session/
Workspace/root 和确定性包指纹。`proposed -> approved -> imported` / `rejected` 由三个
不可变表推导，模型/Agent/Supervisor 身份不能审批或导入，导入还需独立不可信确认，
且绝不自动选择。CLI 提供 list/show/approve/reject/import；普通投影不显示候选正文。
详细边界见 ADR 0111-0113 与 `docs/usage.md`。

下面保留 2026-08-15 及更早的历史检查点，作为审计上下文而非当前待办。

当前单切片检查点是 issue #48 的 Ollama 本地 Provider 与能力探测（ADR 0100）。
新增无凭证的 loopback-only `ollama` Provider：只接受显式配置的 `http` loopback
endpoint（`UNIVERSAL_CODE_OLLAMA_BASE_URL` + `UNIVERSAL_CODE_OLLAMA_MODEL`），拒绝非
loopback、HTTPS、URL 凭证/query/fragment、路径前缀、redirect 与代理 transport；
使用原生 `/api/tags`、`/api/chat`（含 NDJSON 流式）与 `/api/show` 能力探测，
tools/vision/JSON/context 能力未知一律按不支持处理，no-tool 模型绝不收到 Tool
schema；usage 优先 daemon 计数、缺失时按字符/4 保守估算；稳定错误映射覆盖
model_not_found/capacity/rate_limit/network 与服务未启动的可解释诊断。Registry
kind `ollama`、transport `ollama_chat` 已接入 CLI/HTTP/OpenAPI/Desktop/Web 与
credential 枚举保持四位（Ollama 无凭证）。本机未安装 Ollama，真实 smoke 为
文档化的可选人工步骤；fake-server 离线测试覆盖 list/chat/stream/取消/不可达/
redirect/代理绕过/no-tool 安全路径与能力探测。

前一检查点是 issue #40 的 schema v99 Docker Sandbox 产品准入、执行与恢复。
新的 `DockerSandboxService` 将 v97 的 exact-owned 生命周期与 v98 的有界 I/O 组合到
CLI、认证 HTTP/OpenAPI、Desktop 与模型提案入口；模型
`sandbox_docker_run_propose` 只能请求 Admit，不能 Start 或构造 Docker 请求。全部入口
复用当前 Run/Profile/permission、精确 per-call approval、Policy、wall/tool budget、
30 秒 `sandbox.readiness.v1` 与 process-local random runtime epoch 的同一门禁。

产品默认关闭，只接受 environment-free、secret-free、零 target 的
`network.mode=disabled`。Create/inspect 固定 Docker network none 并拒绝 port、DNS、
host/link/endpoint/proxy/alias 状态；managed allowlist 仍缺少 Go-owned exact
host/port/protocol egress guard，因此固定
`managed_egress_unavailable/use_network_disabled`，不得宣称 scoped egress 已实现。
Docker 不可用时没有宿主 fallback。

Schema v99 adds immutable admission, independent Start WAL/launch binding,
append-only cancellation, and one terminal receipt without backfilling or
widening v97/v98 authority. A fresh process epoch means SQLite cannot restore
start authority. Post-exit handling captures bounded logs first; only natural
exit zero plus fresh Artifact authority may stage, re-hash, and atomically
commit outputs, followed by exact cleanup. Timeout, cancellation, non-zero
exit, I/O failure, and authority change commit no output. Sticky cancellation
persists before context signalling; startup recovery only reconciles already-
launched exact-owned resources and never auto-starts an admission-only record.
Issue #40 integration is complete: the full ordinary Go suite is green, the
Web surface accepts the Docker capability only together with permission
control (settings chip, Desktop bootstrap, regenerated OpenAPI schema), and
all three opt-in real-daemon gates pass on Docker Desktop 29.6.2 Linux engine,
including the in-container network probe that actively attempts IPv4, IPv6,
DNS, host.docker.internal, the bridge gateway, and proxy variables and fails
the test on any bypass. Daemon /info arch names (x86_64 vs amd64) are
canonicalized so the same engine never looks like two platforms; the
environment-free scratch fixture is reproducible via
`testdata/docker-lifecycle-fixture/build-fixture.ps1`. See ADR 0099.

The previous single-slice checkpoint was the bounded Docker container I/O
contract at schema v98 for issue #39, still without product entry or
authority. A sealed read-only input projection binds canonical paths,
digests, sizes, and media types to the lifecycle attempt/generation and plan
identity, and a mount isolation verifier checks real inspection mounts. Log
capture is limited to the fixed stream=0 attach surface with byte/line/
deadline caps, UTF-8 normalization, and secret redaction, persisting only
digest receipts. Output staging exports only the dedicated output mount and
rejects traversal, links, duplicates, and size violations under one
Windows/Linux path rule set; atomic commit requires an exact manifest match,
re-hashes staged files, and writes receipt plus entries in one replay-safe
transaction. The fixed transport admits only attach and exact output archive;
the v98 service itself remained unwired from CLI/HTTP/Desktop. See ADR 0098.

The previous single-slice checkpoint was the macOS Desktop portable build at
unchanged schema v97. cmd/universal-code-desktop is now split by build tag:
shared shell code under "desktop", Windows-only WebView2/Acrylic/registry
launcher code under "windows && desktop && wv2runtime.error", and a new
"darwin && desktop" port. macOS uses bundled WKWebView (no runtime
prerequisite probe), reports startup failures through a bounded, strictly
escaped best-effort osascript dialog, and launches workspace launchers only
through the fixed /usr/bin/open with a validated .app set. Windows-only
seams (Credential Manager, ConPTY terminal, Safe Web/WFP, controlled host
execution) fail closed on macOS. scripts/build-desktop-darwin.sh emits an
ad-hoc-signed, un-notarized build/desktop/Universal-Code.app with reproducible
metadata and a compat check script; CI gains a desktop-macos job; the
renderer reserves the native traffic-light titlebar space; and the cgo
compile/link deployment target is pinned to the Go 11.0 minimum.
Desktop-tagged Go tests pass on macOS and release_ready stays false until
signing, notarization, and the manual macOS matrix. See ADR 0097.

The previous single-slice checkpoint was non-authorizing durable Docker
lifecycle ownership and recovery at schema v97. A separate lifecycle aggregate
commits an immutable launch intent and generation-one lease before create,
records every daemon mutation as an append-only prepared action, appends
fenced state transitions, and admits exactly one immutable cleanup receipt.
Full lease id, owner id, lease generation, and expiry fence every durable
action, transition, receipt, and daemon mutation; an expired owner cannot
commit after a generation-plus-one takeover.

Recovery is database-led and inspects only the deterministic container name.
It requires the exact lifecycle attempt, resource-generation, and intent
labels in addition to the original ownership/configuration contract. Unknown,
partial, legacy, or mismatched containers fail closed and remain untouched.
The fixed Unix/NPipe transport converges pre-create, created, started, exited,
timeout/cancel, cleaning, cleaned, and failure cases without repeating an
already-observed effect. Focused Sandbox, Store, and Application lifecycle
tests pass; see ADR 0096. Product entry, execution authorization, output/log
capture, Artifact commit, and production admission remain false. The prior
real-daemon acceptance remains evidence for the transport mechanics in ADR
0095 and should not be repeated after compaction unless that implementation
changes.

The previous single-slice checkpoint was `P13-G1 Workspace Import` at unchanged
schema v96. The label was reassigned by the user on 2026-08-13 and is distinct
from the archived P13-G Live Activity batch. Windows Desktop New Task now opens
the native folder picker and completes `select directory -> register Workspace
-> create Run`; users no longer have to pre-register a Workspace. Absolute
paths never cross into React or the Run request, cancellation creates no
records, repeated selection reuses the existing Workspace, and import does not
modify the selected directory. The browser-hosted Web UI keeps its existing
Workspace selector as a compatibility fallback.

Focused Workspace/Desktop Go tests including real SQLite persistence, 24
focused React tests, strict TypeScript, Vite production build, Desktop/WebUI
package tests, and Windows packaging pass. The current EXE SHA-256 is
`42e3019559dbeafef83a0868ab6700a424718da5c207f720a836c3505b0811be`.
No schema or execution authority changed. Do not repeat this slice after
compaction and do not infer P13-G2 from the reused label.

The 2026-08-13 maintenance pass reviewed every open dependency PR. It merged
`#18`, `#20`, `#21`, `#22`, `#23`, and `#26`; closed `#17` and `#19` pending a
single current-main regeneration of their shared Rust/WASI fixture; and closed
`#25` pending an explicit Node baseline upgrade. Combined main commit
`0a6a4d5` passed the Go, TypeScript, Rust fixture, and Windows Desktop CI jobs.
The root README is now a concise Chinese/English product introduction with a
historical-development section. CTF-specific plans are optional add-on scope,
not active slices. Do not repeat this PR review after context compaction.

The previous UI checkpoint is P13-H1 through P13-H3 at schema v96. H1
groups the existing Workbench sidecar tools into Workspace, Run, and Coming
Soon zones. Browser remains a disabled reserved item: no CDP, network, process,
or navigation capability was opened. H2 replaces the beige composer, public
stream, and popovers with an independently implemented liquid-glass material
and accessible transparency/color fallbacks. H3 self-hosts JetBrains Mono
Variable as same-origin production assets under the strict CSP and changes the
right sidecar to a narrow-window overlay so it cannot compress content into
vertical text.

Production Playwright QA found zero horizontal overflow and zero console
errors at desktop and narrow widths. The prior full 55-file/211-test frontend
gate passed; this visual-only checkpoint passes strict TypeScript, 21 focused
React tests, a zero-vulnerability production npm audit, production Vite assets,
and Windows Desktop packaging. The current EXE SHA-256 is
`d4dd4156574835683fdd8882348577832a674efc645499a9870085327596df42`.
The focused gate includes the latest upstream pagination, keyboard-navigation,
and modal focus-trap regressions.
Automated Windows compatibility checks pass; signing, installer packaging, and
the manual Windows matrix remain release blockers. Reference projects informed
zoning/material decisions, but no source was copied and no runtime authority
changed. Do not rerun P13-C through P13-H, WFP, Docker, or paid Provider probes
after compaction.

The previous checkpoint P13-G fixed disclosure geometry, reading density,
`root_message` versus `tool_commentary` separation, verified Tool grouping,
and provisional/durable Live Activity convergence. P13-E/F introduced safe
GFM, auditable Session archival, queue recovery, diff review, and display-only
public commentary. Only Harness events establish execution facts.

The previous streaming checkpoint was P13-B1 through P13-B3 at schema v95. B1
adds a process-local `model_public_stream.v1` snapshot that exposes only the
safe public prefix of the top-level `root_lifecycle.v1.message`. It rejects or
withholds unknown, duplicate, nested, fenced, invalid, Policy-denied, and
secret-bearing content. Raw Provider JSON, thinking, prompts, and Tool payloads
are neither projected nor persisted.

B2 adds authenticated exact-Run `GET /api/v1/runs/{run_id}/active-call` and a
Desktop provisional assistant panel. Full snapshots replace by monotonic
revision; stale snapshots are ignored; transient failures reconnect; 404
transitions from waiting to finalizing; cancellation uses the exact active
attempt binding. The durable Session/activity message remains canonical.

B3 verified the configured real `deepseek/deepseek-v4-flash` route through one
isolated Run: five streaming events, one strict root repair, 771 tokens, no
tool round or call, Run completion, and exact Session assistant persistence.
Focused affected-package tests, vet, 189 React assertions across 51 files,
strict TypeScript, deterministic 85-path/93-operation/207-schema OpenAPI, Vite
production build, and Desktop packaging pass. This is the first half of the
new six-slice cycle, so the full repository/race/WFP gate is intentionally not
repeated. ADR 0092 defines the privacy and convergence boundary.

The slice review fixed an overly narrow Web `stream_chunks` ceiling, removed
completed-delay abort-listener retention, and bounded Go cumulative JSON
preview scans to each 64 bytes while forcing the final sub-threshold tail.
Focused regression tests cover all three; no second paid Provider call was
made.

Do not reimplement P13-B1/B2 or repeat its real paid-provider call after
compaction.

The first operator acceptance pass after P10-M found and fixed three concrete
Desktop blockers. `OpenControlPlane` now registers a Go-owned `default`
Workspace only when the Workspace registry is empty, so first-run Run creation
has a selectable Workspace. Both composers submit on Enter, preserve
Shift+Enter, ignore Enter during IME composition, and rely on the existing
outer focus surface instead of a browser textarea outline. Provider statuses
now distinguish `not_configured` from an unsuccessful diagnostic.

The real DeepSeek path exposed two Anthropic Messages compatibility defects:
DeepSeek's default thinking mode had to be disabled for this Harness, and
`tool_result` blocks must precede text in a mixed user content array. After the
shared encoder fix, `deepseek-v4-flash` passed a live one-call diagnostic, a
two-call ToolCall/ToolResult/strict-JSON/streaming qualification with
`root_eligible=true`, and an isolated real Session chat. MiMo is not configured
in the local Windows credential store and was not network-tested. No secret,
prompt, raw response, or tool payload was projected into public diagnostics.

The previous release checkpoint is the P10-L1 through P10-M3 six-slice batch at
schema v95. L1 executes the exact embedded Rust/WASI fixture inside a fresh
wazero Interpreter with bounded memory stdio, deadline/cancellation close,
deterministic validation, and no filesystem, network, subprocess, or native
process. L2/schema v94 adds an exact-bound, five-minute maximum, one-shot
capability with atomic consumption and replay rejection. L3/schema v95 commits
the redacted execution, capability consumption, metadata-only Artifact, and
Run events atomically.

M1 exposes only this fixed Analyzer through CLI, control-token HTTP/OpenAPI,
Desktop capability projection, and React. M2 adds the default-Chinese bilingual
UI and a real Anthropic-compatible model-chat integration test spanning system
credentials, Provider Registry, Harness qualification, route selection,
Run/Session persistence, one bounded Supervisor step, and assistant-message
readback. M3 completes the safe operator-preview launcher, bilingual local-test
guide, isolated-home Desktop smoke, and reproducible portable package. The
cumulative robustness gate was moved from L3 to after M3 and is now complete.

Do not repeat P10-L1 through P10-M3, their full local release gate, or the
WFP/C8C path after compaction.

The post-M3 gate passed full ordinary Go in 610.6 seconds with an explicit
20-minute package timeout, full race in 503.5 seconds with zero races, vet,
warning-free staticcheck, zero reachable/imported-package govulncheck findings,
module verify/tidy, 182 React assertions across 50 files, strict TypeScript,
OpenAPI determinism, Vite, zero-vulnerability npm audit, Rust fmt/7+2 tests/
clippy/RustSec/WASI release, reproducible Windows packaging, and an isolated
operator-preview Desktop smoke. The rebuilt WASI digest matches the embedded
fixture. The production Anthropic-compatible Provider path passed three
consecutive end-to-end persistence tests against deterministic local SSE; this
was not MockProvider and did not use or expose a paid external key.

The combined audit fixed Store concurrent-open migration ledger rechecking and
closed a workspace-file Analyzer TOCTOU with handle-confined `os.Root` reads and
post-read identity verification. No unresolved high/medium issue is known on an
enabled path. The pre-commit reproducibility candidate SHA-256 is
`1cfcaa58361da969b45e276272f8c97b7bf0c2dff6efb1a37cc2bd4fddf711af`.
Automated Windows checks pass; `release_ready=false` now reflects only the
manual Windows 10/WebView2/display-scaling matrix and unsigned portable
distribution, not a disabled chat path.

Hosted follow-up run `30873766068` passed Web and native Ubuntu H1/H2/H3. It
found a Windows checkout ACL dependency after administrator membership was
removed and an unrelated pre-existing Skill removal stale-read race in the
Ubuntu full suite. Windows now runs the exact helper copy from a protected
caller-SID/SYSTEM Medium Integrity directory; Skill removal refreshes the
installation after a concurrent atomic operation/tombstone becomes visible.
Targeted repeated ordinary/race tests and affected-package vet/staticcheck pass;
run `30877113396` then passed full Go, Web, and native Ubuntu but established
that the GitHub Windows service session still rejects the verified Low
Integrity helper before initialization with exact `0xc0000142`. The parent now
verifies same user SID, disabled effective Administrators membership, Low
Integrity, and the privilege ceiling before spawn. Hosted Windows reports a
visible skip only for that exact empty-output service-session failure; all
other errors fail. Local Windows executes the real child for ten repetitions.
The hosted skip is not child or production evidence, and product authority
remains closed.

P11-C8C remains blocked under GitHub Issue #1; normal mainline work must not
rerun that WFP probe until external evidence or design state changes.

The earlier P11-C5/C6/C7 batch keeps SQLite at v91 and implements a concrete but
product-inert Restricted Safe Web runtime core. A short-lived Go authorization
revalidates the exact schema-v85 acceptance/review, schema-v91 restricted
permission, process-local gates, executable, Run/Workspace/Session, disposable
Profile generation, scope, budget, attempt, lease, and deadlines. The Windows
adapter uses fixed arguments and no Shell, starts suspended, and atomically
binds the complete process tree to a bounded Job Object before resume.

The disposable Profile lifecycle creates only the exact owned generation with
a canonical marker and process-local lease, supports fenced stale-generation
recovery and quiescent release, and cleans only a released exact owner after
quarantine/recheck. Personal Chrome/Edge profiles, foreign markers, indirect
paths, active generations, and replayed cleanup fail closed.

The restricted transport dials only the exact Profile's literal `127.0.0.1`
DevTools endpoint without a proxy. It owns one disposable browser context and
target, rechecks every navigation/redirect/subresource against the same scope
and budget, and exposes only bounded DOM metadata plus bounded PNG screenshots.
There is no page text, `Runtime.evaluate`, Cookie/body access, request mutation
or replay, arbitrary method dispatch, or Full Debug implementation. Every
result is untrusted evidence.

No CLI, HTTP, Desktop, Tool, Skill, or model route can invoke this core. Tests
use fake process creation and a local scripted WebSocket and launch no installed
browser. CDP Fetch interception is not an OS network sandbox, so verified
OS/container network containment and recoverable runtime orchestration block
product activation. The generated API contract remains 83 paths, 91
operations, and 203 schemas. ADR 0083 is authoritative; ADR 0082 remains the
permission-ceiling authority.

The non-schema P13-A1/A2/A3 batch adds `run_activity.v1`, a read-only public
activity projection over existing durable Run events. It separates
model-authored public updates, operator input, and Go-owned verifiable Harness
facts. Unknown events, provider thinking, model deltas, raw payloads, prompts,
Tool arguments, and Tool output are omitted; projected text is redacted and
bounded. The response fixes `private_reasoning_included=false`, and React fails
closed if that invariant is ever contradicted. Desktop Run workspaces now open
on the chronological Activity view while raw Events remain a separate
diagnostic surface. Streaming only triggers a durable reread. The root
`message` contract now requests concise public progress/result prose and
explicitly forbids private chain-of-thought. ADR 0080 defines the boundary.

The previous P12-E1/E2/E3 batch advances SQLite to v90 while preserving the
schema-v89 conservative fixed-command workflow. P12-E1 defines a separate,
non-authorizing `host_command.v1` proposal/review contract for `approval`.
It freezes executable SHA-256, argv, cwd, sanitized environment metadata,
explicit host-network intent, timeout, and all Run binding revisions. It has
no persistence, model Tool, HTTP, Desktop, or execution route yet.

P12-E2 adds operator CLI `run host-execute` for an exact trusted
Code/Local/Controlled Run with durable `full_access`, current process gates,
and two confirmations. Windows performs exact non-Shell `CreateProcess`,
pins a regular non-reparse PE by SHA-256, rebuilds a sanitized environment,
closes stdin, assigns a Job Object at creation, limits the tree to 32
processes and 2 GiB, bounds output, and reaps on exit, timeout, cancellation,
or output overflow. Schema v90 writes the intent before start and an immutable
metadata-only receipt afterward. Environment values and raw stdout/stderr are
transient; an intent without a receipt is never automatically retried.
This is current-user, non-sandboxed host filesystem and network access.
It has no HTTP, Desktop, model, Skill, or repository invocation path.

P12-E3 adds a Go-only Debug Agent-input controller over an already-running
user ConPTY. A 15-second to 15-minute memory bearer exact-binds Workspace,
Run, terminal, interaction, Profile, and permission revisions. One complete
UTF-8 command line must pass permanent Policy. Durable audit contains only
metadata, digests, and byte counts; token and raw input never persist, and an
uncertain write is not retried. Host lifecycle, Run/binding drift, terminal
replacement, expiry, and shutdown revoke access. Renderer, HTTP, Skills,
repository content, and models cannot issue or call the controller. ADR 0081
defines all three boundaries.

The cumulative six-slice P12-E release gate is complete. The uncached serial
Go suite passed in 576.3 seconds; the full race suite passed in 717.6 seconds
with no races. Vet, zero-warning staticcheck, govulncheck with zero reachable
vulnerabilities, module checks, secure Desktop tags, 48-file/165-test React,
strict TypeScript, deterministic OpenAPI, Vite/npm, Rust format/7+2
tests/clippy, privacy/authority scans, and the reproducible Windows Desktop
build all passed. The portable executable is 42,757,120 bytes with SHA-256
`801bda9b5343b72999827beeb3bfecd6fdd907b9795736f540637b77a26cb771`.
An opt-in adapter test launched only the current Go test binary by exact
path/SHA and passed ordinary plus race execution; no arbitrary user program
or product host command was run. The audit found no unresolved high- or
medium-severity issue. `release_ready=false` remains correct.

The previous P12-D1/D2/D3 batch advanced SQLite to v89 and added one deliberately
narrow model-to-command workflow. The root RunSupervisor may submit a strict
`controlled_command_propose` request for `git-status`, `git-diff-check`,
`go-version`, or `powershell-workspace-list`. The Tool schema has no executable,
Shell, argv, environment, stdin, network, background-process, persistence, or
capability field, and proposal creation starts no process.

An independent operator may approve or deny through CLI, HTTP/OpenAPI, or
Desktop/React. Approval rechecks the exact current Run/Mission/Session/
Workspace, interaction/profile/permission revisions, mode, process-local
startup gates, and regenerated fixed-plan fingerprint before reusing the v87
restricted one-shot runner. Results are redacted, capped at 16 KiB, persisted
without raw stdout/stderr as untrusted Session evidence, and cannot authorize
new instructions. Prepared execution intents are never retried automatically.
ADR 0079 defines the boundary.

The previous P12-D release gate is green: the 421.8-second full Go suite, vet,
staticcheck, focused v89 race, zero-reachable-finding govulncheck, module
verification/tidy, secure Desktop tests/vet, 47 files and 162 React tests,
strict TypeScript, deterministic 81-path/89-operation/197-schema OpenAPI,
Vite production build, and zero-vulnerability npm audit all pass. A
reproducible Windows double build produced a 42,497,024-byte unsigned binary
with SHA-256
`2129db52a0a5e403b2fe49f19bc330af02aae7ebca56addb3e09ad4f0bc4b35a`.
Automated compatibility checks pass; the required Windows 10/WebView2/display
matrix remains manual, so `release_ready=false` is intentional. The final audit
also aligned the shared validator, application service, and SQLite constraints
to reject all reserved Supervisor reviewer identities.

Desktop D1-UX10 gives the three execution dimensions one dedicated `权限`
Settings page without combining their authority. It is Run-scoped, uses the
existing Go HTTP/OpenAPI controls, and is inert when no Run is selected.
Settings now reuses the 232-420 px accessible workbench resizer. The Windows
Wails shell uses native Acrylic with a transparent WebView. D1-UX11 adds a
CSS/React Universal-Code app mark plus persisted light/dark/transparent-glass appearance
tokens. Idle controls are transparent, hover is translucent, and selected
navigation/segmented controls are opaque white. The image wordmark and legacy
orange-brush gradients, clipping paths, and pseudo-elements are deleted.
Native composition can become more opaque when Windows disables transparency
or maximizes the window. Renderer integrity and every Go capability check
remain unchanged. ADR 0078 defines this presentation and authorization
boundary.

The previous P12-B1/B2/B3 batch advanced SQLite to v87 and implemented the first deliberately narrow production execution surfaces. `run command-execute` can execute only the four P12-A Go-owned templates after explicit operator confirmation. Windows uses a restricted low-integrity token, creation-time Job Object, one-process and 512 MiB limits, closed stdin, a stripped environment, bounded output, deadline/cancellation, and tree reap. Schema v87 persists the exact intent before start and an immutable metadata-only receipt afterward; output bodies remain transient and a prepared intent without a receipt is never automatically retried.

Windows Desktop can now expose a default-off user-owned ConPTY/xterm terminal with `--enable-user-terminal`. It requires an exact trusted Code/Local/Debug Run, the user starts and types into it, and terminal state, environment, input, output, and process identity are not persisted. The internal Agent-input bridge can write only after consuming a P12-A2 bearer bound to the exact Workspace/Run/terminal/interaction revision. Host lock, disconnect, logoff, sleep/resume, binding change, Run termination, terminal replacement, and shutdown revoke leases. The renderer cannot issue such a lease or give the terminal to a model. ADR 0075 defines the trust model; ADR 0076 defines the production implementation and residual limits.

Current database schema is v91. Schema v85 remains the browser acceptance/lease/review ledger, v86 records operator-selected `preview|controlled|debug|cyber` interaction intent without general authority, v87 adds restricted fixed-command write-ahead intents and immutable receipts, v88 records the four-level host-permission ceiling with runtime re-gating, v89 adds immutable fixed-command proposal/review/result ledgers, v90 adds the separate non-sandboxed one-shot host-execution intent/receipt ledger, and v91 adds independent `restricted|full_debug` browser-CDP ceilings. The established Run, context, verification, repository, Handoff/Journey, Harness, Skill, and multi-Agent boundaries remain unchanged. The v87 controlled executor is not a general LocalRunner or network sandbox and accepts no arbitrary executable, Shell, argv, environment, stdin, hook, or persistent process. The v90 host executor does accept one exact operator-supplied executable and argv but only under explicit `full_access`; it is intentionally non-sandboxed and currently CLI-only. The v91 selector itself still starts no browser and grants no runtime capability; P11-C5-C7 adds a separate internal restricted process/Profile/transport core with no product route. The Debug terminal remains user-owned, while Agent input is a Go-internal short-lease controller with no model or renderer route. There is still no Docker PTY, operational built-in browser, Full CDP, Go-to-Rust product process bridge, install-time hook, organizational IAM, or model-driven child scheduling.

Schema v63 remains the blocked Docker Sandbox start-gate review; schemas v48-v68 keep container-process execution disabled. The separate P12-B executor starts only four closed operator-confirmed native templates, and P12-D only lets the root Agent propose those same templates. P12-E does not turn either path into a general model Shell: the only arbitrary host execution is the operator-only v90 CLI, and Debug Agent input has no model/product route. Schema v91 records browser-CDP ceilings; the non-schema P11-C5-C7 runtime core is separately unreachable from every product surface until network containment passes. ADR 0072 separately permits the operator to open one recognized external application for an exact Workspace; that is also not an Agent execution bridge. ADR 0024 through ADR 0083 record the current Skill, Sandbox, Desktop, runtime, analyzer, browser, workbench, model-Harness, interaction, terminal, permission, presentation, activity, fixed-proposal, host-execution, CDP-permission, and restricted-runtime boundaries.

Universal-Code is a local-first Go agent runtime for coding and controlled cyber-oriented work. The CLI-first implementation has resumable Runs, a durable root Agent Coordinator, bounded review-gated Specialist delegation, a separate read-only 1/2/4/6 Fan-out pool, persisted sessions and model calls, context compaction, WorkItems/Notes/Artifacts, a unified Tool Gateway, embedded and inert user Skills, Finding/Evidence/Report lifecycles with SARIF/CI output, loopback HTTP/SSE/OpenAPI, a Run-first TUI, a React/Vite console, and a Windows Wails shell with independently gated Run/Session/Plan/approval, FileEdit proposal/review/apply, Provider credentials, foreground/bounded wake, inert Skills, actions/evidence, and navigation. The `universal-code` CLI and other established Universal-Code/Universal-Code identifiers remain compatibility contracts. Core delegation remains capped at two children and only the original application operator can schedule it; models, ordinary tools, HTTP, and the Desktop native bridge cannot autonomously spawn or schedule children.

Enterprise capability boundary: Repository support is a bounded local read path for state,
redacted Diff, history, exact commit detail/file preview, and commit comparison; it has no
Git mutation, remote authentication, or PR workflow. There is no `.opencode/` or `.universal-code/`
project-configuration loader yet. External Skills use a content-addressed inert package Registry,
not a general executable plugin or MCP runtime. Separate read/control bearer capabilities,
operator approvals/audit, and Windows Credential Manager provide local authorization and secret
storage, not organizational identity: users, teams, OIDC/SAML/SSO, RBAC/ABAC, service accounts,
central revocation, and multi-tenancy remain future work. Any future `.universal-code/` contract must treat
repository configuration as untrusted evidence that may narrow but never widen global policy.

Schemas v48-v68 form the current Sandbox chain: strict Manifest preparation, exact approval and disabled candidates, generation-fenced lifecycle recovery, fixed threat checks, simulation evidence, read-only Docker observation, deterministic plans, never-started rehearsals, sealed host-input capture and handoff, read-only runtime-input projection, retained-resource cleanup, a blocked start-gate review, non-authorizing execution-profile selection, production-evidence receipts and recoverable attempts, the bounded opt-in Linux read-only daemon harness, and an immutable operator receipt review. These records, including an accepted v68 receipt, grant no execution authority. Local and container-process execution remain disabled, and TypeScript, future Rust analyzers, Skills, models, documents, and approval facts cannot bypass Go Policy, Scope, budgets, or the Tool Gateway.

Every Finding lifecycle decision is an additive immutable overlay that leaves v35 model assertions and their source projection digest unchanged. SARIF and GitHub annotations expose only Gate-selected source Finding data, never private lifecycle narratives; additional CI-platform adapters remain pending.

Schema v41 gives every Run a Go-owned immutable `run_mode.v1`: `code|cyber` is the execution surface and `plan|deliver` is the execution phase. Surface, Profile, Scope, and policy binding cannot change within a Run. Phase changes are explicit, digest-keyed operator operations allowed only for `created` or quiescent `paused` Runs. Plan completion fails closed at Supervisor, application, Store, and SQLite boundaries. Mode is projected consistently through CLI, TUI, HTTP/OpenAPI, and React, and it grants no capability.

Schema v42 now adds strict Go-owned `plan_delivery.v1`. A root Plan turn may persist exactly three bounded directions but cannot choose or execute one. An operator may choose 1/2/3 only after the Run pauses and releases its lease; one transaction creates the immutable selection, selected WorkItem dependency graph, pinned decision Note, and metadata-only events. The Run remains in Plan until a separate phase operation. CLI is the only selection surface; HTTP, TUI, and React are read-only and project no capability grant.

Schema v43 adds immutable `context_provenance.v1`. New Session rows bind redacted content hashes to one strict source/role/authority tuple; only operator messages and Go control text are instruction-authorized. Workspace reads/listings/diffs, tool results, slash-command results, Notes, WorkBoard, inbox payloads, and compacted history are model-visible only as user-role untrusted evidence. Go verifies each v1 digest on read, SQLite prevents source/content mutation or deletion, and legacy v42 data is conservatively backfilled as v0. The concrete README indirect-injection regression is covered across direct Session, root Supervisor, Specialist, compaction, Store migration/tampering, HTTP/OpenAPI, and React types.

Schema v44 adds immutable `delivery_checkpoint.v1` over accepted Plan WorkItems. A quiescent paused Deliver Run and an exact `in_progress` WorkItem version are required before the operator can attest focused verification, diff/security review, and a compact handoff; the final selected module also requires full functional and robustness review. One transaction freezes the checkpoint, digest-only idempotency operation, pinned handoff Note, relations, and metadata-only events. Existing WorkItem and Run completion paths consume those facts in Go and SQLite. HTTP, TUI, and React remain read-only and omit evidence, digests, operation identity, and requester identity. Partially completed pre-v44 selections remain explicitly unenrolled rather than receiving invented history.

Schema v45 adds ordered, exactly-once operator steering at safe root-turn boundaries. Schema v46 adds immutable pending-only cancellation facts, digest-only cancellation operations, a steering-only Supervisor begin path, lease-owned wake/drain, and caller-supplied Session retry identity. A prepared message cannot be cancelled; queue order and content remain immutable. Non-schema D1-S1 exposes enqueue/replay for an exact Run-bound Session; D1-S2 separately exposes exact pending-only cancellation and derives `prepared` for fail-closed UI eligibility. Schema v73 D1-L1 exposes idempotent start/pause/resume, while D1-X1 freezes at most eight pending identities and drains only that set through the existing RunSupervisor under a private lease. Later appends do not enter the batch, selected cancellations are skipped, and HTTP/Desktop still cannot reorder or edit input or grant process/tool authority.

Schema v47 adds minimal `specialist_skill_context.v1` delivery. Go binds the parent selection, current mode, child assignment fingerprint, and active AgentAttempt, then selects at most one already-pinned guide. Code receives only its matching Profile guide; Cyber receives none except `script` for the Script Profile; `plan-delivery` remains root-only. A metadata-only preparation commits atomically with the first Specialist model start. Bodies, paths, names, versions, and content hashes remain out of SQLite and Run events, while the two-child, no-tool, Policy, Scope, and Fan-out boundaries remain unchanged.

Schema v48 adds strict `sandbox_manifest.v1` plus immutable preparation, validation, and digest-keyed operation ledgers. Go hard-bounds command/argv, workspace-relative mounts, sandbox paths, exact network targets, resources, environment literals or secret references, input Artifacts, outputs, timeout, and cancellation grace; it rejects ambiguous JSON, path/capability ambiguity, credential-shaped values, and Scope widening. The normalized fingerprint is bound to one non-terminal Run, Mission, persisted Workspace root, Mission Scope, Policy decision, optional exact approval, and a generated cancellation identity. Events and tables retain metadata only. Same-key and cross-store replay converge, and Policy denial remains auditable without command content. No process is enabled: Noop is the sole validator, Local/Docker fail closed, and approved intent still has `backend_enabled=false` and `execution_authorized=false`.

Schema v49 adds a shared-ledger Sandbox approval request/review and `sandbox_execution_candidate.v1`. Every candidate resupplies the Manifest, exactly rematches the v48 fingerprints and current Policy/Scope/approval, resolves mount sources through Go `os.Root`, and rechecks aggregate model usage, tool budget, and execution-lease quiescence in the candidate write transaction. Candidate rows/events remain metadata-only, immutable, and digest-replayable across stores. They still fix `backend_enabled=false` and `execution_authorized=false`; no Runner call or process start exists.

Schema v50 adds `sandbox_execution.v1` without enabling a backend. Lifecycle creation resupplies the Manifest yet again, rechecks every v48-v49 binding, verifies exact input Artifact content and scope under a 16 MiB aggregate cap, and persists only metadata for output capture. A separate generation-fenced Sandbox lease supports restart takeover and cleanup after a terminal Run. Cancellation and cleanup are immutable digest-idempotent facts; the only cleanup outcome is `backend_disabled`, with zero output Artifacts and no backend/orphan claim. CLI can begin, inspect, cancel, and clean these records but never receives lease tokens or owners.

Schema v51 adds immutable `sandbox_preflight.v1` without probing or enabling a backend. It resupplies the Manifest, rechecks the complete v48-v50 authority chain and live budgets/leases/Artifacts, then freezes exactly 16 required-but-unverified backend checks, an unavailable handshake, an unbound container identity, and a metadata-only output-export plan. Output slots retain opaque locator fingerprints and kinds only; all-or-nothing commit, aggregate byte limits, MIME/redaction, regular-file-only handling, link/special-file rejection, and restart reconciliation are fixed while export and Artifact commit remain unauthorized. CLI can create/list/show the fact but omits locators, paths, commands, Manifest content, container identity, and private leases.

Schema v52 adds immutable `sandbox_backend_evidence.v1` and `sandbox_output_simulation.v1` facts without adding a daemon transport or production Artifact writer. The in-memory client binds a canonical OCI image digest and independent daemon, mount, network, secret, container-configuration, resource, termination, orphan, and output-plan fingerprints to the 16 v51 checks. Every result is explicitly `simulation_only/simulated_pass`, remains unverified, and fixes production verification, backend availability, execution, export, and Artifact authority to false. The strict output harness validates ordered slots, aggregate bytes, MIME, redaction, regular-file type, and link/special-file rejection before one atomic fake commit; failure or cancellation rolls back to zero and production `run_artifacts` remain unchanged. Both boundaries revalidate the complete v48-v51 authority chain and live budgets, leases, mounts, and input Artifacts. CLI/events/persistence omit fixture bodies, locators, paths, commands, Manifest content, secrets, container IDs, operation digests, and private leases.

Schema v53 adds immutable `sandbox_docker_observation.v1` facts without adding a write-capable daemon path. The minimal transport has only ping, daemon version/info, and exact-digest image inspection. Linux uses a fixed local Unix socket and four allowlisted GET shapes; Windows records an explicit unsupported result. It ignores `DOCKER_HOST`, accepts no arbitrary endpoint, follows no redirect, calls no Docker CLI, and exposes no create/start/run/exec/pull/remove method. Explicit CLI confirmation and the exact v52 evidence/simulation/Manifest are required. Application and SQLite revalidate v48-v52 authority, Policy, approval, budgets, leases, input Artifacts, cancellation, and cleanup before storing complete, daemon-unavailable, or image-unavailable facts. Raw daemon/socket/repository identity is not persisted. Complete metadata observation is still `production_verified=false`; private mounts remain unobservable and all backend/execution/Artifact authority remains false.

Schema v54 adds deterministic `sandbox_docker_container_spec.v1`, immutable metadata-only `sandbox_docker_container_plan.v1`, and in-memory-only `sandbox_docker_write_transaction.v1`. Compilation accepts only a complete v53 observation and resupplied exact Manifest after Application and SQLite revalidate the full v48-v53 chain. It fixes non-root identity, read-only root and inputs, one writable output, private propagation, default-deny/exact-allowlist networking, ephemeral secrets, resource/time/kill limits, authority-derived orphan labels, and stop-before-export ordering. The full specification remains transient. Sixteen controls are `compiled_not_applied`, and seven fake steps commit only after all staging succeeds; failure, simulated crash, or cancellation leaves zero fake transactions. Durable rows, events, and CLI omit command, argv, paths, targets, environment values, secret references, labels, and container names. Daemon writes, backend contact, production submission, execution/export, and Artifact authority remain false.

Schema v55 adds default-disabled `sandbox_docker_write_transport.v1` and immutable metadata-only `sandbox_docker_container_rehearsal.v1`. An explicit operator confirmation and exact current v54 plan are required before the Linux-only transport can connect to fixed `/var/run/docker.sock`. It pins Docker API `1.40`, disables proxy/redirect/environment endpoint selection, and exposes only exact image inspect, create, exact container inspect, and non-forced delete with fixed `v=1` anonymous-volume cleanup. The accepted profile has no network, environment, or secrets; the local RepoDigest must match and the image must declare no `VOLUME` before create. The container uses the digest-pinned v54 image and exact non-root/read-only/capability/resource/private-mount controls, but it is never started. A stopped name collision is removed only after exact configuration and authority-label matching. Cancellation, partial failure, or an uncertain create response uses an independent bounded re-inspection and never blindly deletes a returned ID. Application and SQLite revalidate v48-v54 before transport and commit. Replay does not contact Docker and concurrent Stores converge. Persistence/events/CLI omit raw IDs, host paths, commands, environment values, secrets, socket paths, and specifications. The normal path records three daemon reads and two writes, or three writes for one exact stale rehearsal, while image pull, process execution, output export, production verification, backend enablement, execution authority, and Artifact authority remain false.

Schema v56 persists `sandbox_docker_container_rehearsal_attempt.v1` before any daemon mutation. A bounded SQLite lease with monotonically increasing generation fences stage, cleanup, failure, completion, takeover, and replay. `Stage` creates at most one deterministic-name stopped container or adopts an exact prior authority match, then stores 19 immutable inspected controls with `execution_evidence=false`; image and container inspection now both require an actually empty environment. `Cleanup` re-inspects and removes only the exact request/configuration/authority/container-ID-fingerprint match, while absence is idempotent and mismatched same-name containers are protected. Failures append bounded codes and release the lease. An operator can list, inspect, and resume by durable attempt ID only with the full Manifest and a fresh explicit daemon-write confirmation; the raw operation key is neither required nor exposed. Legacy rehearsal, operation, completion, and lease release commit atomically. The v55 fixed endpoint and closed operation set are unchanged, and host-mount TOCTOU remains a required independent gate before any future start boundary.

Schema v57 implements that independent capture gate without opening start. `DockerHostInputStager` is default-disabled and needs separate operator confirmation. Linux resolves the absolute workspace root and every read-only input tree through `openat2` no-symlink/no-magic-link/beneath/no-cross-device constraints. `O_PATH` preflight means FIFOs and other special files fail before a potentially blocking content open; directory and single-file mounts are supported, while hard links and excess depth/entries/bytes fail closed. Descriptor identity and metadata are rechecked after all entries are pinned. A deterministic sanitized tar is written to a sealable `memfd`, receives write/grow/shrink/seal kernel seals, and is reread for digest verification. Exact input Artifacts are reverified immediately before capture. The immutable intent/result is bound to the active v56 attempt, stopped-container fingerprint, v54 plan, input digest, requester, and lease generation; SQL prevents completion while evidence is pending. Failure performs bounded best-effort stopped-container cleanup and preserves a resumable intent. CLI list/show remains metadata-only. The bundle is not handed to Docker, so the durable trust class is explicitly local descriptor rehearsal, `daemon_consumed=false`, and `execution_evidence=false`; a daemon-owned immutable handoff remains required before start.

Schema v58 closes the remaining post-stage/pre-intent recovery downgrade for new attempts without opening a Docker operation. Application derives an immutable host-input requirement before daemon stage and commits it atomically with the attempt, first lease, and audit events. The fact binds required/confirmed choice, attempt, plan, Run, Mission, Workspace, requester, digest-only operation identity, complete authority fingerprints, and bounded input counts. Recovery treats it as authoritative: required capture proceeds without resubmitted staging flags, false cannot be widened, and completion cannot pass without matching v57 evidence. Go and SQLite independently enforce binding, immutability, and completion/staging gates; legacy v57 attempts are not backfilled with invented operator intent. Queries and events remain metadata-only. The audit rejected direct archive upload into the read-only target and added no archive, volume, start, exec, pull, build, export, or Artifact capability. The bundle remains daemon-unconsumed; schema v59 is reserved for a daemon-owned carrier, exact readback, removal, and final read-only attachment. See ADR 0018.

Schema v59 implements that separate handoff without opening start. Every new attempt receives an immutable handoff requirement with its v58 requirement before daemon stage. A write-ahead intent binds the exact v57 bundle, stopped target, lease generation, plan, requester, and authority before a fixed archive/volume operation can occur. The Linux-only, default-disabled transport uses Docker API `1.40`, deterministic resource names, one local volume, one never-started writable carrier, and only `/universal-code-input/bundle.tar`. It verifies exact daemon readback, removes the carrier and original stopped target, inspects a never-started target with the volume read-only, then removes target and volume. Manifest mounts cannot overlap the reserved destination. Exact crash residue converges; foreign collisions fail closed; early failure cleanup deletes only exact owned resources. SQLite gates required cleanup/completion on the immutable result. CLI list/show remains metadata-only, while start, exec, attach, pull/build, network mutation, export, backend, execution, and Artifact authority remain false. See ADR 0019.

Schema v60 adds an operator-confirmed runtime-input projection plan without a Docker transport. Application revalidates v48-v59, recompiles the exact Manifest and v54 specification, and recaptures the sealed input through the v57 provider. Its report, digest, length, counts, and Artifact payload must match v57/v59. Go accepts only byte-for-byte canonical PAX tar, requires directory roots for the first read-only-mount profile, maps Artifacts to fixed `/universal-code-input/artifacts`, and compiles one relative archive per target. Future volume identity includes the immutable handoff fingerprint, preventing identical cross-Run inputs from colliding. SQLite atomically stores operator confirmation, digest-only ordered items, aggregate completion, operation, and event. CLI plan/list/show is metadata-only. Raw targets, host paths, file names/content, volume names, and archive bytes are transient; status remains `compiled_not_applied` and every daemon/start/exec/export/backend/execution/Artifact flag is false. See ADR 0020.

Schema v61 adds a second, dual-confirmed application gate. An immutable intent plus independent generation lease commits before daemon mutation and binds the exact v60 projection, v59 handoff, attempt, plan, Manifest, endpoint, requester, and operation digest. Application revalidates the complete v48-v60 chain, recompiles the exact specification, resolves the output bind again, recaptures the sealed bundle, and requires an identical projection compilation. The fixed local-Unix Docker transport creates deterministic local volumes and never-started carriers, uploads only at `/universal-code-input`, reads every archive back for complete semantic verification, removes carriers, and creates one final target with all input volumes read-only/`NoCopy` and the reviewed output bind as its sole writable mount. Exact owned residue converges; foreign collisions are never deleted. Current-generation fencing, typed failures, released-generation resume, independent bounded cleanup, and a pre-expiry cleanup reserve cover recovery. Operation replay returns durable metadata without recapture or daemon contact. Tables, events, and CLI omit raw paths, targets, names, IDs, archives, sockets, keys, and lease identities. Status is `volumes_applied_target_never_started`; start, exec, export, backend, execution, and Artifact authority remain false. Windows returns unsupported. See ADR 0021.

Schema v62 adds a third, separately authorized retained-resource lifecycle. Read-only inspection reconstructs the exact descriptor from the completed v61 result and current v48-v61 authority without recapturing input, then classifies the target and every volume as exact-owned, absent, or foreign. Complete read-only/`NoCopy` evidence requires the exact never-started target and all volumes. Cleanup requires its own operator and daemon-write confirmations, persists an immutable intent and generation lease before Docker access, preflights every resource before any DELETE, rejects a foreign collision with zero DELETE, removes the target by inspected ID before exact volumes, and rechecks total absence. Typed failure release, takeover, stale-worker fencing, undeletable leases, active-window timestamps, semantic replay, immutable SQL, metadata privacy, and Windows unsupported behavior are covered. Events and CLI retain no names, IDs, paths, sockets, raw keys, or private lease identities. Success is only `exact_owned_resources_absent`; start, exec, export, backend, execution, and Artifact authority remain false. See ADR 0022.

The v62 release gate passed full ordinary/race Go suites (313.6s/329.6s), vet/staticcheck/module/govulncheck, strict TypeScript, 17 frontend tests, OpenAPI/build/npm audit, repository scans, Linux cross-compilation, isolated schema-v62 binary smoke, and repeated four-layer lifecycle tests. GitHub Actions run `29444398815` passed feature commit `d250d32` with Go/Linux in 2m35s and TypeScript in 20s. No unresolved high/medium issue is known; the unexecuted Linux real-daemon opt-in chain remains the explicit start-gate blocker.

Schema v63 adds immutable `sandbox_docker_start_gate_review.v1` facts after completed v62 cleanup. Exact Manifest resubmission and explicit design-review confirmation are required; Application revalidates the complete v48-v62 chain without recapturing input or contacting Docker. The sixteen v51 checks each receive one fixed evidence class/source, blocker code, and future gate, while all remain unverified and insufficient. An eleven-transition lifecycle blueprint fixes future per-Run generation-fenced ownership, write-ahead state, fixed endpoint, bounded logs, wait, TERM/KILL escalation, cancellation fan-out, uncertain-start handling, and orphan reconciliation, but all transitions remain unimplemented and unauthorized. The review outcome is always `blocked/deny_start`, all process/output/Artifact authority bits are false, migration fabricates no history, and CLI/list/show output is metadata-only. See ADR 0023.

The v63 local release gate passed full ordinary/race Go suites (196.9s/212.3s), vet/staticcheck/module/govulncheck, strict TypeScript, 17 frontend tests, OpenAPI/build/npm audit, repository privacy/capability/encoding/diff scans, Linux sandbox cross-compilation, isolated schema-v63 real-binary Workspace/Skill smoke, and Sandbox/Store/Application/CLI repetitions of 20/15/10/10. The audit fixed missing immediate child-row iteration-error returns and static error-string casing; no unresolved high/medium issue is known. The Linux real-daemon opt-in chain remains the explicit blocker for production start evidence. GitHub Actions run `29503856229` passed commit `e25a2ab` with Go/Linux in 2m32s and TypeScript in 24s.

The read-first console now includes Go-owned projections for the current Run mode and Plan/Delivery state, the bounded Agent graph, operator-gated delegation lifecycle, read-only Fan-out plans/latest execution summaries, Finding/Report facts, and schema v64 execution profiles. Browser DTOs deliberately omit raw Fan-out reports, private decision narratives, Artifact content, operation digests, and lease/fencing identities. Its only mutation is non-authorizing profile selection; it adds no model call or process-execution capability.

P9 now also includes `headless.v1`: a read-only, sequence-resumable NDJSON projection of the same persisted Run events. It can take a bounded snapshot or follow local SQLite until terminal state, emits a final machine-readable exit record, and maps completed/failed/cancelled/bound/deadline outcomes to stable exits 0/4/7/8/9. It adds no schema, execution loop, Provider call, tool, network, or file mutation.

The Bubble Tea entry surface is now Run-first. Its picker uses bounded Store pages for the latest 50 Runs and Sessions, validates Run/Mission/Session bindings, and supports exact `tui --run` opens with a reverse projection check. A Run adds an Edits activity view and full-screen read-only detail for at most 20 exact-Session/Workspace FileEdit previews. The dedicated SQL projection excludes original and replacement file bodies; displayed diff lines are terminal-safe and capped at 128 KiB/4096 lines. Approval keys still mutate only the Tools view, and the diff screen has no review or write authority.

Current product priority: mature the V2 run-centric, resumable Agent Harness and the general-purpose Code workflow described in ADR 0002 and `docs/TASK_BOOK.md`. CTF-specific solving and offensive automation are outside the active roadmap; only generic extension seams remain for a separately reviewed future add-on.

Canonical remote: `https://github.com/CWNU-Open-Source-Community/Universal-Code`. Group work into three focused slices, then run an integrated functional gate, review the combined diff, update project memory, commit, push, and verify CI. Every second batch, after six slices, adds the complete race/static/vulnerability/dependency/privacy robustness gate. This repository currently develops directly on `main`; do not create a branch or pull request unless the user explicitly requests one.

Use these files first when resuming:

- `README.md`
- `LICENSE`
- `docs/PROGRESS_BOOK.md`
- `docs/TASK_BOOK.md`
- `docs/adr/0001-go-control-plane.md`
- `docs/adr/0002-run-centric-runtime.md`
- `docs/adr/0003-run-execution-modes.md`
- `docs/adr/0004-plan-delivery-workflow.md`
- `docs/adr/0005-operator-steering-queue.md`
- `docs/adr/0006-operator-steering-controls.md`
- `docs/adr/0007-specialist-skill-context.md`
- `docs/adr/0008-sandbox-manifest-boundary.md`
- `docs/adr/0009-sandbox-approval-candidate.md`
- `docs/adr/0010-disabled-sandbox-lifecycle.md`
- `docs/adr/0011-disabled-sandbox-preflight.md`
- `docs/adr/0024-strict-inert-skill-package.md`
- `docs/adr/0031-content-addressed-inert-skill-registry.md`
- `docs/SKILL_PACKAGE_PLAN.md`
- `docs/architecture.md`
- `docs/usage.md`
- `docs/http-api.md`
- `docs/openapi.json`
- `internal/app/app.go`
- `internal/app/headless_command.go`
- `internal/headless/export.go`
- `internal/application/run_supervisor.go`
- `internal/application/specialist_runner.go`
- `internal/application/skill_packages.go`
- `internal/skills/specialist.go`
- `internal/skills/package.go`
- `internal/skills/installation.go`
- `internal/skills/object_store.go`
- `internal/store/specialist_skill_context.go`
- `internal/sandbox/manifest.go`
- `internal/sandbox/intent.go`
- `internal/sandbox/preflight.go`
- `internal/application/sandbox_manifest.go`
- `internal/application/sandbox_preflight.go`
- `internal/store/sandbox_manifests.go`
- `internal/store/sandbox_preflight.go`
- `internal/app/sandbox_command.go`
- `internal/application/specialist_scheduler.go`
- `internal/application/specialist_model_cancellation_watch.go`
- `internal/application/specialist_context.go`
- `internal/application/execution_lease.go`
- `internal/coordinator/coordinator.go`
- `internal/coordinator/runtime.go`
- `internal/domain/agent_node.go`
- `internal/domain/agent_attempt.go`
- `internal/domain/agent_context.go`
- `internal/domain/specialist_action.go`
- `internal/domain/specialist_repair.go`
- `internal/domain/specialist_schedule.go`
- `internal/domain/specialist_model_cancellation.go`
- `internal/store/coordinator.go`
- `internal/store/coordinator_attempts.go`
- `internal/store/coordinator_completion.go`
- `internal/store/coordinator_snapshots.go`
- `internal/store/root_inbox_context.go`
- `internal/store/specialist_models.go`
- `internal/store/specialist_repairs.go`
- `internal/store/specialist_schedules.go`
- `internal/store/specialist_model_cancellations.go`
- `internal/store/specialist_context.go`
- `internal/domain/execution_lease.go`
- `internal/store/execution_leases.go`
- `internal/domain/root_action.go`
- `internal/domain/run_mode.go`
- `internal/domain/plan_delivery.go`
- `internal/domain/work_item.go`
- `internal/domain/note.go`
- `internal/application/work_item_service.go`
- `internal/application/run_mode.go`
- `internal/application/plan_delivery_tool.go`
- `internal/application/plan_delivery_selection.go`
- `internal/application/note_service.go`
- `internal/contextmgr/context.go`
- `internal/contextmgr/selector.go`
- `internal/session/session.go`
- `internal/toolgateway/model.go`
- `internal/toolgateway/gateway.go`
- `internal/toolgateway/structured_memory.go`
- `internal/application/supervisor_tools.go`
- `internal/domain/supervisor_tool.go`
- `internal/store/supervisor_tools.go`
- `internal/llm/anthropic.go`
- `internal/application/structured_memory_tool.go`
- `internal/runmutation/operation.go`
- `internal/store/structured_tool_operations.go`
- `internal/toolgateway/script_process.go`
- `internal/toolgateway/artifact_capture.go`
- `internal/artifact/artifact.go`
- `internal/store/run_artifacts.go`
- `internal/scriptprocess/scriptprocess.go`
- `internal/application/script_process_service.go`
- `internal/store/script_processes.go`
- `internal/approval/grant.go`
- `internal/store/approval_grants.go`
- `internal/store/tool_budget.go`
- `internal/toolrun/toolrun.go`
- `internal/tui/model.go`
- `internal/tui/picker.go`
- `internal/tui/edit_activity.go`
- `internal/store/sqlite.go`
- `internal/store/migration_v69.go`
- `internal/store/skill_package_installations.go`
- `internal/store/run_modes.go`
- `internal/store/work_items.go`
- `internal/store/notes.go`
- `internal/httpapi/server.go`
- `internal/httpapi/handlers.go`
- `internal/httpapi/projection_handlers.go`
- `internal/httpapi/projection_views.go`
- `internal/httpapi/openapi.go`
- `internal/httpapi/event_stream.go`
- `internal/httpapi/control.go`
- `internal/webui/bundle.go`
- `internal/domain/model_cancellation.go`
- `internal/store/model_cancellations.go`
- `internal/application/model_cancellation_watch.go`
- `internal/app/api_command.go`
- `web/README.md`
- `web/src/api/client.ts`
- `web/src/api/sse.ts`
- `web/src/components/run-workspace.tsx`
- `web/src/components/run-projections.tsx`
- `web/src/components/session-workspace.tsx`
- `internal/domain/finding_report.go`
- `internal/application/finding_report.go`
- `internal/store/finding_reports.go`
- `internal/store/finding_validation.go`
- `internal/store/finding_remediation.go`
- `internal/report/render.go`
- `internal/report/sarif.go`
- `internal/report/gate.go`
- `internal/app/report_command.go`
- `internal/domain/run_execution_interaction.go`
- `internal/application/run_execution_interaction.go`
- `internal/store/migration_v86.go`
- `internal/store/run_execution_interactions.go`
- `internal/executionauth/terminal_lease.go`
- `internal/runner/controlled_command.go`
- `internal/runner/controlled_execution.go`
- `internal/runner/controlled_execution_windows.go`
- `internal/store/controlled_command_executions.go`
- `internal/terminal/session.go`
- `internal/terminal/agent_input.go`
- `internal/terminal/backend_windows.go`
- `internal/terminal/host_boundary_windows.go`
- `internal/desktop/user_terminal.go`
- `web/src/components/user-terminal-panel.tsx`
- `internal/domain/run_execution_permission.go`
- `internal/application/run_execution_permission.go`
- `internal/executionauth/permission.go`
- `internal/store/migration_v88.go`
- `internal/store/run_execution_permissions.go`
- `internal/store/migration_v89.go`
- `internal/store/controlled_command_proposals.go`
- `internal/runner/controlled_command_proposal.go`
- `internal/application/controlled_command_proposal_tool.go`
- `internal/application/controlled_command_proposal_review.go`
- `internal/toolgateway/controlled_command_proposal.go`
- `internal/httpapi/controlled_command_proposal_control.go`
- `internal/httpapi/execution_interaction_control.go`
- `internal/httpapi/execution_permission_control.go`
- `web/src/components/controlled-command-proposal-panel.tsx`
- `web/src/components/run-permission-settings.tsx`
- `web/src/components/settings-view.tsx`
- `web/src/lib/appearance.ts`
- `cmd/universal-code-desktop/main_windows.go`
- `internal/app/run_command.go`
- `docs/adr/0075-execution-interaction-trust-model.md`
- `docs/adr/0076-controlled-windows-execution-and-user-terminal.md`
- `docs/adr/0077-four-level-run-execution-permissions.md`
- `docs/adr/0078-desktop-permission-center-and-native-acrylic.md`
- `docs/adr/0079-review-gated-fixed-command-proposals.md`
- `internal/store/migration_v90.go`
- `internal/store/host_command_executions.go`
- `internal/runner/host_command.go`
- `internal/runner/host_execution.go`
- `internal/runner/host_execution_windows.go`
- `internal/application/debug_terminal_agent_input.go`
- `internal/store/debug_terminal_agent_input.go`
- `internal/terminal/agent_input_audit.go`
- `docs/adr/0080-public-model-updates-and-harness-activity.md`
- `docs/adr/0081-gated-host-execution-and-debug-terminal-input.md`
- `internal/domain/run_browser_cdp_permission.go`
- `internal/application/run_browser_cdp_permission.go`
- `internal/store/migration_v91.go`
- `internal/httpapi/browser_cdp_permission_control.go`
- `docs/adr/0082-browser-cdp-permission-ceilings.md`

## Progress Review

- Architecture completion: about 99%; the V2 run-centric control plane is about 99% complete.
- Product usability: about 96-98% for the complete Code + Cyber product.
- Generic coding-agent workflow usability: about 96-97%.
- Cyber autonomous-workflow usability: about 20%.
- These values are engineering estimates derived from tested roadmap slices, not performance benchmarks. The retired single-axis "overall product vision" percentage must not be used for current status.

Latest implemented batch: P11-C5/C6/C7 on schema v91. It adds a short-lived
restricted-runtime authorization, creation-time Job-bound Safe Web Windows
process adapter, exact disposable-Profile lifecycle, and closed literal-loopback
CDP navigation/DOM-metadata/PNG core. It has no product route and cannot expose
page text, scripts, Cookies, bodies, request mutation/replay, arbitrary methods,
or Full Debug CDP. ADR 0083 is authoritative.

Together with P11-C4A/C4B/C4C, the six-slice robustness gate passed the complete
ordinary Go suite in 495.8 seconds. Repository-wide race coverage passed after
the Store package, which reached the default ten-minute package timeout, was
rerun under a 30-minute limit and completed in 503.453 seconds with no race
report. Vet, warning-free staticcheck, zero reachable govulncheck findings,
module verify/tidy, 48 frontend test files / 178 tests, strict
TypeScript/API/Vite/npm, Rust fmt/tests/Clippy/conformance, and the reproducible
Windows build all passed. The build SHA-256 is
`a6ac44c0078e32577c7a90bce2a159f22b44400607862dfd6e83704faef1cbdb`.
Tests used fake processes and a local scripted WebSocket and started no real
browser. The audit makes OS/container network containment a release blocker,
because CDP request interception alone cannot exclude browser-internal bypasses.

Completed:

- H1/H2/H3 runtime blocking guards: default 15-second/five-minute-maximum Tool deadlines, caller cancellation, panic recovery, context-aware bounded regular-file reads, a 4,096-node/8,192-edge reference-counted synchronous wait graph, permanent lower-layer-to-Agent callback rejection, root/Specialist/Tool integration, and schema v79's atomic three-repeat/six-stagnant Run pause with exactly-once replay and explicit-resume recovery. These controls grant no process, Shell, network, Local, Docker, or child authority.
- Schemas v48-v55 Go-owned Sandbox Manifest preparation, shared approval request/review, exact Manifest resubmission, symlink-safe mount-source resolution, transactionally rechecked budgets/lease, immutable disabled candidates, Artifact-bound disabled lifecycle, independent generation fencing, cancellation/cleanup recovery, fixed required-but-unverified backend checks, metadata-only output preflight, simulation-only backend evidence, atomic fake output transactions, fixed-endpoint read-only Docker observations, deterministic container plans, fake write rollback, default-disabled create-inspect-remove rehearsals, digest-keyed replay, and the corresponding CLI. Local and container-process execution remain disabled even after approval, preflight, simulation, observation, plan compilation, or non-started daemon rehearsal.
- Schema v41 Go-owned Run modes with immutable `code|cyber` surface, append-only `plan|deliver` phase revisions, digest-keyed replay, quiescent transition checks, Plan completion denial, legacy `code/deliver` backfill, and consistent CLI/TUI/HTTP/OpenAPI/React projection. Mode remains independent from Policy, Scope, approvals, tools, network, Sandbox, and child admission.
- Go CLI entrypoint and command dispatch.
- Schema v19-v38 Agent Coordinator with stable root identity, idempotent inbox operations, strict wake/dependency semantics, explicit internal-only Specialist admission, validated same-Run Agent ownership for WorkItems/Notes, exact-attempt CompletionReports, a default-disabled Specialist Attempt Runtime, two-phase exactly-once root and Specialist instruction context, internal no-tool Specialist model turns, one isolated child lifecycle repair, durable schedule start/stop summaries, exact cross-process child-call cancellation, review-gated root delegation proposals, immutable operator review facts, recoverable operator application, and explicit operator schedule requests. A policy permits at most two depth-one children with parent-Skill subsets, dedicated Sessions, reserved budgets, lease-fenced turns, cumulative exactly-once usage accounting, redacted crash notifications, takeover recovery, lifecycle interruption, SHA-256-backed recovery snapshots, and atomic Supervisor/Run integration. The scheduler runs at most two ready children per round under one lease, fans cancellation out to siblings, reconciles root plus child token/model-time usage from SQLite before and after every round, and converges orphaned schedules to `abandoned/worker_lost` on takeover. Schema v26 atomically records child model terminal state, usage, Policy, and allowed redacted Session messages. Schema v27 selects strict direct-parent instructions plus active child-owned WorkItems/Notes and preserves pending instructions across crash, interruption, and takeover. Schema v28 separates global model sequence from primary/repair transport counters, charges both valid usage reports cumulatively, excludes raw invalid output from prompts/history/events, and aborts unresolved repair before Attempt termination. Schema v29 keeps schedule/cancellation events free of model text and fencing identities. Schema v30 verifies the active root, lease, scope, parent-Skill subset, remaining child capacity, and suggested budget before persisting an immutable proposal. Schema v31 records one redacted approved/rejected decision with digest-only replay. Schema v32 rechecks Policy and live invariants, then correlates each existing admission/message operation with a recoverable assignment transition; it creates ready children but no Attempt or schedule. Schema v38 requires a same-operator immutable request before those children may execute. Public/model approval, application, spawn, and autonomous scheduling remain unavailable; ordinary tools and HTTP cannot schedule.
- Authenticated loopback-only `api.v1` read plane with stable envelopes, typed errors, bounded cursor pagination, graceful shutdown, and Run/Session/Event/WorkItem/Note/Artifact/ToolRound plus token-free execution-lease inspection.
- Go DTO/OpenAPI-first Workspace explore/search, repository state/Diff/history/exact navigation/navigable comparison, model availability/Harness qualification/diagnostics/routes/generation, runtime capabilities/worker health, Run creation/lifecycle/bounded execution/wake intent/foreground consume, controlled Session queue/cancellation/evidence attachment/inventory, operator action center, Plan/Deliver, approvals, fixed-command proposal review, verification evidence/plans/snapshot-paginated exact-item coverage, deterministic snapshot export, immutable record-only snapshot receipts and non-authorizing receipt reviews, Code Handoff/export with bounded review metadata, FileEdit proposal/read-only recovery/review/apply, inert Skill install, terminal receipt history, Agent graph, delegation, read-only Fan-out, Finding/Report, execution-profile/interaction/host-permission/CDP-permission controls, external-Skill provenance, SSE, and high-water event-poll projections with bounded Store queries and generated React/Vite views. The current contract has 83 paths, 91 operations, and 203 schemas. Ordinary DTOs expose no Workspace root, Provider key/Base URL/environment name, Harness binding digest/probe prompt/response/Tool args, submitted Session body, model/tool raw output, arbitrary command/argv/environment, private lifecycle narrative, private identity, operation key, lease owner, fencing identity, browser endpoint/Profile/Cookie/request body, or CDP payload.
- Schema v18 root and schema v29 Specialist cross-process active-call cancellation with a distinct optional control token, exact Run/Agent/attempt/model preconditions, one-to-one hashed idempotency, audit-first request/observation, worker-owned context signalling, atomic terminal resolution, and stale-attempt/worker-loss cleanup. Read and control capabilities are not interchangeable, and clients never receive or submit fencing tokens.
- Deterministic OpenAPI 3.1 generation from Go DTOs and an explicit route catalog, with `api openapi` stdout/file export, a protected raw `/api/v1/openapi.json` endpoint, a committed golden document, live-handler contract tests, capability separation, and forbidden-internal-field checks.
- Bounded read-only `/api/v1/runs/{run_id}/events/stream` SSE backed by durable SQLite sequences, with Run-bound opaque cursors, `Last-Event-ID` resume, heartbeats, cross-connection polling, per-frame write deadlines, event/time/batch bounds, process-wide connection slots, and server-shutdown cancellation. Go/OpenAPI/TypeScript share the literal envelope version `v1`; the client cancels the response body before reconnect after any parse/transport failure so malformed streams cannot exhaust browser connection slots.
- Bounded read-only `/api/v1/runs/{run_id}/events/poll` for non-streaming embedded renderers, returning real SSE-compatible frames, the same Run-bound high-water cursor, strict contiguous sequences, `limit+1` continuation detection, and no synthetic renderer event source.
- Mock plus environment-backed Anthropic-compatible Providers, one Go-owned model Registry, persisted routes, and redacted no-probe availability.
- CGO-backed SQLite store using `github.com/mattn/go-sqlite3`.
- Workspace layout under `~/.universal-code`.
- Script, CTF, learn, provider, model, and context commands.
- Persisted sessions with `session create/list/send/history`.
- Slash commands: `/help`, `/compact`, `/model`, `/workspace`, `/ls`, `/read`, `/run`.
- Workspace-scoped file context tools: `list_workspace` and `read_file` reject absolute paths and traversal outside the workspace root.
- CLI workspace file commands: `workspace tree <name> [path]` and `workspace read <name> <path>`.
- Added `internal/toolgateway` with normalized ToolCall, Decision, Proposal, Execution, Result, Outcome, approval modes, action classes, hard bounds, and cross-object lifecycle invariants.
- Workspace reads, shell proposals, and whole-file replacements now share one Go-owned schema/scope/policy/approval/result pipeline. CLI, Session, and TUI production paths use Gateway adapters rather than constructing legacy managers directly.
- Production file calls resolve a trusted root from the persisted workspace ID and reject a mismatched supplied directory before filesystem access.
- Gateway results carry validated MIME, UTF-8 output, explicit truncation, secret redaction, and hard stdout/stderr/preview limits. Shell approval remains dry-run and file edits remain proposal-first.
- `script run` now requires a persisted workspace and relative existing file, then atomically creates a Script Profile Mission/Run/Session, initial budget charge, typed `script_process.v1` proposal, durable Approval, and full Policy/Tool event projection.
- Schema v13 adds first-class `script_process_proposals`, strict Run/Session/Workspace binding, multiple processes per Run, redacted executable/argv fields, and recoverable `--idempotency-key` replay without persisting the raw key.
- Generic `tool list/show/approve/deny` resolves Shell and ScriptProcess proposals through the durable approval ledger. Script approval advances a recoverable typed state machine and only returns `execution_mode=disabled` dry-run output.
- Schema v14 adds first-class `run_artifacts` for terminal tool output and automatic Run-bound workspace reads. Capture occurs before Result truncation, stores up to 4 MiB of redacted UTF-8 text with MIME/SHA-256/size/source metadata, and appends one content-free `artifact.created` event in the same transaction.
- The Gateway Result remains bounded to 128 KiB stdout and 32 KiB stderr and carries Artifact IDs/hashes/sizes. `artifact list/show/read/verify` inspects descriptors, reads bounded redacted content, and verifies stored hashes; `tool show/approve` links the source proposal back to its Artifacts.
- Artifact source validation binds Shell, ScriptProcess, failed FileEdit, and automatic read/list evidence to the exact persisted proposal or tool-budget invocation. Duplicate terminal review reuses the same Artifact, while changed content, cross-Run scope, event failure, and stored-content tampering are rejected or recoverable without repeating Tool/Approval events.
- Schema v15 adds create-only `work_item_create` and `note_create` tools under the `run_memory` class. Strict JSON and identity validation precede budget charging; Policy and authoritative persisted Run/Session/Workspace binding apply before mutation.
- `tool schema [work_item_create|note_create]` exports provider-ready definitions. `tool invoke` accepts one bounded JSON payload or UTF-8 payload file, requires a stable operation key, derives trusted scope from the Run, and fixes the audit requester to `cli`.
- `structured_tool_operations` stores only domain-separated operation-key digests and normalized redacted-intent fingerprints. Same-intent replay returns the original entity, changed intent conflicts, independent SQLite connections converge concurrently, and successful entity/Policy/domain/tool events commit atomically.
- Schema v16 adds durable Supervisor tool rounds/calls and connects only `work_item_create`/`note_create` to the Provider loop. Each response is limited to four calls and each turn to four rounds; the successful model event and pending batch commit atomically, and restart recovery resumes only pending calls.
- Schema v17 adds one durable execution lease per Run, explicit replay tokens, heartbeat renewal, generation takeover, and checkpoint fencing. `Step` holds one turn lease; `Execute` holds one lease across its bounded loop.
- Every Supervisor checkpoint/model/tool mutation validates the active fencing token transactionally. Structured-memory budget charging and entity persistence both validate it, so a stale worker consumes neither budget nor state after takeover.
- Lease acquisition/takeover/release events contain owner, generation, and timestamps but never `lease_id`. `run lease` and Run detail expose the same token-free metadata.
- Provider call IDs are validated but never persisted. Stable local call IDs and Gateway operation keys derive from Run, turn, tool name, and redacted canonical arguments, so changed Provider IDs and repeated semantic intent converge without duplicate entities or success events.
- Anthropic-compatible non-streaming and SSE paths now send tool definitions, encode `tool_use`/`tool_result` transcripts, parse streamed argument deltas, and return final typed ToolCalls. Protocol repair removes all advertised tools.
- Policy denials and tool-budget exhaustion become bounded metadata-only error results. Storage/cancellation/internal failures leave the call pending; Shell, file, process, network, update, delete, completion, and archive tools remain unavailable to the model.
- `--local` is retained only as requested-backend metadata. Schema v48 uses `NoopRunner` only for deterministic manifest validation; production paths never invoke Local/Docker `Runner.Run`, and tool approval remains dry-run without host side effects.
- JSON payload redaction is structure-aware: Store code parses JSON with exact numbers, recursively redacts string values, and re-encodes before validation/persistence, preserving nested escaped JSON.
- Schema v11 adds Run/Session-bound `tool_approvals` and immutable `approval_operations`; proposal creation appends `approval.requested` transactionally, review commits `approval.decided` before compatibility-state execution, and an identical key resumes safely after restart.
- A proposal created by an unbound legacy Session is transactionally adopted with `approval.bound` if that Session later becomes attached to a Run.
- SQLite rejects ghost approvals, changed proposal fingerprints, conflicting idempotency-key intent, and privileged ToolRun/FileEdit states without a matching durable approval. `approval list/show` exposes the ledger without storing raw command/file content there.
- Schema v12 adds revocable `approval_session_grants` bound to one Run, active Session, Workspace, Tool, and ActionClass. Grant create/revoke operations persist domain-separated key digests and project durable events; `approval grant create/list/show/revoke` exposes the lifecycle.
- Matching active grants may authorize allowed Shell/FileEdit proposals automatically. Revocation takes effect for future proposals, while terminal Runs, archived Sessions, scope mismatch, and permanent Policy denial fail closed. Shell still completes as dry-run only.
- Schema v12 atomically accounts every valid Run-bound Gateway call through `run_tool_usage` and ordered `run_tool_calls`. The first over-budget attempt appends one `tool.budget_exhausted`; subsequent attempts return typed resource exhaustion without duplicating that event. `run usage` exposes counters.
- Secret redaction layer for common API keys, bearer tokens, GitHub tokens, AWS access keys, JWTs, assignment-style secrets, and private-key blocks.
- Redaction is applied at file reads, session message creation, SQLite session/context/tool-run storage, context prompt construction, and final LLM router dispatch.
- Automatic context compaction after long active session histories.
- Optional Anthropic-compatible `mimo` and `deepseek` providers registered from separate environment-variable namespaces only.
- `provider test` and session `/model` both support direct `provider/model` references.
- Tool proposal and approval flow: `/run` creates `tool_runs`; `tool approve` completes dry-run; `tool deny` records denial.
- Persisted file edit lifecycle: `edit propose/list/show/review-approve/review-deny/apply/deny` stores redacted whole-file replacements, unified-style Diffs, separate review intent, and idempotent apply results in `file_edits` plus schema-v76 ledgers. Legacy `edit approve` remains only for non-Run compatibility proposals.
- Session `/write <path> <content>` normally creates a reviewable file edit proposal; a matching active Session grant may apply it immediately, and Session/TUI text reflects the persisted outcome.
- File edit apply re-resolves Workspace paths, rejects traversal/symlink escape, rechecks current Policy and original/current/proposed SHA-256 hashes, refuses stale proposals, verifies the write, and supports idempotent restart recovery without a second write.
- Existing text files and new text files under existing workspace directories are supported; non-UTF-8 content, missing parents, directories, and files over 256 KiB are rejected.
- Run-first Bubble Tea TUI with bounded Run/Session selection, exact `--run` opening, session messages, Run identity/status, snapshot mode, message scrollback, and eight activity views for Shell ToolRuns, WorkItems, Notes, durable Supervisor ToolRounds, Events, Agents, Findings, and bounded read-only FileEdit diffs.
- TUI Tool controls expose `a` for one durable approval and `g` for an exact revocable Session Grant. Session approval verifies the stored proposal fingerprint/scope and current Policy before grant creation; future allowed Shell calls remain dry-run and permanent denial still wins.
- TUI rendering uses terminal-cell-aware grapheme wrapping/truncation for CJK and other wide Unicode text, while bounded Store queries cap each Run memory view.
- TUI Run-first picker/start screen: open one of the latest bounded Runs, switch to recent Sessions, use exact `--run`/`--session`, or press `n` to create a new Session.
- TUI async action loop: sends, refreshes, and tool approve/deny actions enter a `busy` state and complete through Bubble Tea commands without freezing the UI event path.
- TUI workspace context side panel: attached sessions show workspace ID/name/root and lightweight local directory counts without reading file contents.
- Safety policy skeleton for high-risk cyber text/tool calls.
- Redacting Noop runner, explicitly fail-closed general LocalRunner, and detection-only placeholder Docker runner. The only production host-process exceptions are the operator-confirmed pathless external Workspace opener, four exact one-shot P12-B command templates, and the default-off user-owned Debug ConPTY. None is a general Agent Runner.
- Manual context compaction with persisted summaries.
- Accepted ADR 0001: Go is the sole control plane; future TypeScript calls Go over HTTP/WebSocket, while Rust remains a deterministic JSON analyzer behind Go.
- Accepted ADR 0002: Mission/Run aggregates, RunSupervisor, a single AgentCoordinator, structured WorkItems/Notes/Findings, lifecycle actions, and a unified event stream.
- Reworked `docs/architecture.md` around run-scoped budget, event, sandbox, report, approval, and recovery ownership without copying the reference implementation.
- Replaced the obsolete README migration/scaffold copy with a bilingual Chinese/English product overview, current capabilities, architecture boundary, and development-scope notice.
- Added `docs/TASK_BOOK.md` with phased migration tasks, acceptance criteria, compatibility rules, and CTF deferred to the final phase.
- Versioned SQLite migrations through schema v55: legacy baseline, run-centric foundation, Run/Session projection constraints, legacy Task mapping, Supervisor checkpoints, cumulative model budgets, durable pending input, restart-safe root repair, Work Board, Notes, durable per-call approvals, revocable Session grants, atomic tool budgets, typed script processes, Run tool-output Artifacts, idempotent structured-memory operations, durable Supervisor tool rounds/calls, Run execution leases with checkpoint fencing, cross-process root cancellation, the bounded Coordinator, hashed inbox idempotency, hashed Specialist admission, same-Run Agent-owned memory, attempt-bound Specialist CompletionReports, lease-fenced Specialist Attempt history, root inbox context delivery, the Specialist model-call/context/repair ledgers, durable schedule summaries, cross-process Specialist cancellation, immutable digest-keyed delegation proposals/reviews/applications/schedule requests, immutable read-only Fan-out plans and lease-fenced executions, deterministic Finding/Evidence/Report lifecycles, immutable Run Skill selections, root and minimal Specialist Skill-context provenance, Go-owned Run modes, strict Plan/Delivery selection, immutable context provenance, operator-owned Delivery checkpoints/completion gates, ordered exactly-once operator steering, immutable steering cancellation controls, metadata-only Sandbox Manifest preparation/validation, approval-bound disabled candidates, Artifact-bound disabled lifecycle/fencing/cancellation/cleanup facts, disabled backend/output preflight facts, simulation-only backend-evidence/output-transaction facts, fixed-endpoint read-only Docker-observation facts, deterministic Docker-container-plan/fake-write facts, and bounded Docker create-inspect-remove rehearsal facts; each version is checksummed and transactional.
- Read-only report export includes OASIS SARIF 2.1.0 with stable severity rules, workspace-relative escaped URIs, and v35 Finding fingerprints. Only unresolved operator-confirmed `validated/accepted` Findings enter `results`; draft, fixed, and rejected claims remain persisted and summarized but cannot become upload alerts.
- `report check` provides a typed CI gate with a conservative `validated/high` default that includes accepted unresolved Findings, explicit `active` draft admission, a disabled `none` mode, fixed/rejected exclusion, text/JSON output, and stable failed-precondition exit code 4.
- Migration tests cover idempotence, legacy data preservation, checksum history, and failed-migration rollback.
- Unified `internal/idgen` now backs agent tasks, sessions, tool runs, file edits, Mission/Run, and event IDs.
- Added pure Go Mission, Scope, Budget, RunConfig, Run status machine, and legal transition checks.
- Added transactional `missions`, `runs`, and append-only `run_events` persistence; event sequence is assigned only by the Store.
- Added `run create/list/show/events/start/pause/resume/cancel` CLI and end-to-end lifecycle tests.
- Run status updates and corresponding events commit atomically; Store independently rejects illegal or stale transitions.
- Added schema v3 with a unique Run/Session association and triggers that reject references to missing sessions.
- Every new Run now creates a dedicated active Session by default; an existing active Session can be attached once after workspace validation.
- Run creation, optional Session creation/update, and initial `run.created` plus `session.attached` events commit in one transaction.
- Session messages, assistant-output policy decisions, ToolRun policy/status changes, and FileEdit status changes project into the append-only Run timeline.
- Activity records and projected events commit atomically, repeated saves do not duplicate events, and Store rejects cross-workspace projection.
- Added stable `apperror` codes with compatible Go wrapping, CLI exit codes, and future HTTP status mappings while preserving current error text.
- Added `universal-code headless events` with bounded 100-row reads, a 10,000-event hard cap, strict sequence/record validation, resumable `--after-sequence`, optional `--follow`/poll/timeout, NDJSON-only stdout, a final `stream.end`, and stable terminal/bound/deadline exits. It reads the existing Store and cannot execute or mutate a Run.
- Added schema v4 `legacy_task_runs` with unique Task, Mission, and Run identities.
- Added `run adapt-task <task-id>` and a transactional TaskAdapter that creates one Session/Mission/Run plus `legacy.task_adapted`, or returns the existing mapping.
- Concurrent and repeated adaptation converges on one Run; historical Task status is audit data and never starts execution implicitly.
- Legacy Task goals and legacy Event messages/payloads are now redacted at the SQLite Store boundary.
- Added schema v5 `run_supervisor_checkpoints` with bounded phase, next-turn, attempt, and redacted last-error state.
- Added `RunSupervisor`, `RunHandle`, and `LifecycleResult`, plus `run step` and `run checkpoint` CLI commands.
- A supervised turn checkpoints before the model call and atomically commits Session messages, policy decision, model usage, completion event, and the next checkpoint.
- Started turns recover across Store/process restart; repeated completion is idempotent and committed turns are not duplicated.
- The initial schema v5 Supervisor slice enforced MaxTurns/preflight cancellation and rejected all ToolCalls; schema v16 later opened only the two create-only structured-memory tools without creating legacy ToolRuns.
- Immediate Supervisor responses and persisted responses share the same secret-redaction boundary.
- Added schema v6 cumulative input/output/total token counters and model-execution milliseconds to durable Supervisor checkpoints.
- MaxTokens and TimeoutSeconds are checked before each call; remaining tokens and model-call time are passed to the Provider boundary.
- Added a bounded `run execute` loop with an explicit step ceiling and structured stop reason.
- Added atomic, idempotent operator-controlled `run finish` and `run fail` transitions across Run status, Supervisor checkpoint, and event stream.
- Provider nil responses and negative token usage are rejected and checkpointed instead of reaching persistence.
- Counter accumulation rejects integer overflow, and bounded execution no longer preallocates memory from an untrusted `--max-steps` value.
- Added the strict `root_lifecycle.v1` domain contract and decoder with UTF-8, 64 KiB, unknown-field, trailing-data, and action-specific validation.
- RunSupervisor requests JSON lifecycle output and is the only layer that interprets `continue`, `finish`, or `wait`.
- Model `finish` atomically commits the turn and completed Run; `wait` atomically commits the turn and paused Run, then resumes at the next turn.
- Raw lifecycle JSON is excluded from Session history; redacted message, summary/reason, and normalized Supervisor events are persisted.
- Lifecycle completion replay is idempotent, and bounded execution stops cleanly on root finish, root wait, or an already paused Run.
- Added a cycle-free `session.RunChatExecutor` boundary and an application adapter that routes ordinary Run-bound Session input through RunSupervisor.
- Ordinary CLI/TUI chat automatically starts a created Run or resumes a paused Run, returns normalized action/status metadata, and rejects terminal or approval-waiting Runs.
- Schema v7 checkpoints redacted, 64 KiB-bounded pending input before the Provider call; restart recovery reuses the authoritative input and commits one exact user/assistant pair atomically with lifecycle state and events.
- Unbound legacy Sessions retain an explicit direct Router compatibility path, while slash commands remain existing command adapters.
- RunSupervisor now feeds the latest compacted Session summary back into later model context.
- Added typed Provider outcomes for retryable transport errors, rate limits, invalid responses, cancellation, and permanent failures; Router preserves those types across provider boundaries.
- Anthropic-compatible HTTP failures classify 429, 408/425, 5xx/529, permanent 4xx, malformed JSON, empty responses, and bounded `Retry-After` without exposing API keys or raw unredacted error text.
- RunSupervisor now performs at most three side-effect-free model attempts by default with cancellation-aware exponential backoff; long server retry delays are returned rather than shortened.
- Added durable sequential `model.started`, `model.completed`, and `model.failed` events. Attempt numbering resumes across Store restart and Store rejects stale, duplicate-terminal, or out-of-order writes.
- Model terminal events, token usage, and execution-millisecond accounting commit atomically; replay is idempotent and cannot double-charge the budget.
- Parent-context cancellation uses a bounded audit-only context to persist the cancelled model event and elapsed time while leaving the Supervisor turn recoverable.
- A failed custom pending input survives rate-limit exhaustion and can be resumed by `run step` without being replaced by the Mission goal.
- Added one explicit `root_lifecycle.v1` repair phase. It has its own bounded transport retry counter while global model attempt numbers remain continuous.
- Schema v8 persists pending/exhausted repair state and a redacted diagnostic. Restart recovery resumes pending repair once and fails exhausted repair without another Provider call.
- Invalid protocol output is never copied into the repair prompt, Session history, or events. Only the bounded parser diagnostic is retained.
- Initial invalid-response usage is charged before the repair budget check; repaired success commits one legal message pair, while a second invalid response records failure and stops.
- Added `supervisor.protocol_repair_requested/started/completed/failed` events plus CLI `protocol_repairs`, `repair_phase`, and `repair_reason` observability.
- Router streaming now shares model resolution, request redaction, and typed startup failures with ordinary Chat calls; RunSupervisor uses the stream path for every model attempt.
- The Anthropic-compatible provider now parses real SSE message/content/usage/error events and requires a final usage-bearing completion marker.
- The Supervisor stream aggregator accepts UTF-8 code points split across transport chunks, rejects invalid final UTF-8 or output above 64 KiB, preserves cancellation semantics, and feeds the existing retry, repair, budget, and terminal transactions.
- Each model attempt persists at most 32 ordered `model.delta` records containing only sequence/chunk/byte/done counters. Store validation makes replay idempotent and requires terminal stream counters to match the durable delta ledger.
- `run step` and `run execute` expose `stream_events` and `stream_bytes` without persisting model text in incremental events.
- Added an application-owned, concurrency-safe ActiveCallRegistry keyed by Run and attempt identity. Reservations prevent duplicate Provider calls, while public visibility begins only after durable `model.started` persistence.
- Added in-process active-call lookup/list, idempotent audited cancellation, and a versioned metadata-only subscription envelope for snapshot/progress/cancel/completed/failed states.
- Each subscriber has a 32-event buffer and is disconnected when slow; Provider execution never waits for a live consumer and persisted `model.delta` remains the only restart-safe progress ledger.
- Explicit cancellation persists one redacted `model.cancel_requested` before signalling the Go-owned context. All Provider terminal paths remove the active entry, and cancellation races report whether a signal actually reached the call.
- The CLI entrypoint now propagates Ctrl+C/SIGTERM through `ExecuteContext`, allowing cancelled model usage/events and the recoverable Supervisor checkpoint to be committed before process exit.
- ActiveCallInfo now carries the Store-bound Session identity, allowing Bubble Tea to discover the correct Run call before the Session send returns.
- Bubble Tea runs submit and active-call discovery concurrently, renders provider/model, attempt, chunk/byte, cancellation, disconnect, and terminal metadata, and never receives raw stream text.
- `Ctrl+X` invokes the application audit-first cancellation API. Legacy or pre-activation calls fall back to cancelling only the current application request context; the UI never owns a Provider context.
- Busy chat actions reject `Esc/Ctrl+C` keyboard exit until they complete or receive explicit cancellation. Direct, picker-selected, and picker-created models share the same App-owned registry/controller.
- Responsive TUI help now includes cancellation without overflowing supported 80/100/120/145-column layouts, and the three previous staticcheck findings were removed.
- Added a pure-Go WorkItem aggregate with normalized title/description/owner/acceptance/dependencies, legal transitions, blocked/completed invariants, terminal immutability, and optimistic versions.
- Schema v9 persists `work_items` and same-Run `work_item_dependencies`; composite foreign keys and Store checks reject cross-Run, missing, self, cyclic, and incomplete prerequisite relationships.
- WorkItem record changes and `work_item.created/changed` Run events commit atomically. Duplicate event failures roll back the record, and stale concurrent writers converge on one version winner.
- Added `todo create/list/show/update/start/block/reopen/complete/cancel` with repeated acceptance/dependency flags, clear operations, filters, and optional explicit `--version` locking.
- RunSupervisor loads at most 20 active WorkItems into a redacted `work_board.v1` JSON user/evidence message capped at 16 KiB; terminal items are excluded and WorkBoard text cannot acquire system authority.
- A model root `finish` conflicts with active work and uses the existing single protocol-repair path. Explicit `run finish` remains the operator override.
- `CompleteSupervisorTurn` repeats the active-item check under its SQLite write transaction, so a WorkItem created by another process during the model call rolls back a stale finish and leaves the turn recoverable.
- Added a pure-Go Note aggregate with five categories, run/root/owner visibility, normalized tags and source/Evidence references, pinning, archive/restore, strict size limits, and optimistic versions.
- Schema v10 persists Notes and normalized relation tables. Composite foreign keys prevent cross-Run relation injection, while Note record changes and `note.created/changed` events commit atomically.
- Added `note create/list/show/update/archive/restore` with bounded UTF-8 content-file input, exact filters, replace/clear relation operations, and optional explicit `--version` locking.
- Root Supervisor memory includes only active run-visible, root-visible, and `owner=root` Notes; archived Notes and another owner's Notes are excluded.
- A generic Context Section selector ranks compacted summary, Work Board, pinned Notes, and category-weighted Notes under an 8,192-token estimate.
- Every `model.started` event records selected and omitted context source IDs/token estimates without persisting Note bodies, preserving restart-safe context provenance.

Not done yet:

- Define the Go-owned Sandbox Manifest and immutable execution-intent envelope while keeping Local/Docker process execution disabled. Schema v47 Specialist Skill minimization, schema v46 steering controls, schema v44 Delivery gates, and schema v43 context provenance are complete.
- OpenAI-compatible/Ollama providers.
- Structured dependency waiting: schema v101 persists versioned wait edges with pre-write cycle/depth/reverse-layer checks, exactly-once wake receipts, crash recovery, parent-cancel fan-down, failure-policy propagation, and stable deadlock/livelock diagnostics (ADR 0102); model-driven child scheduling (#51) consumes this contract.
- At this checkpoint the dedicated TUI file-edit diff pane was pending. It later shipped as the bounded, read-only [Edits detail](usage.md#tui); approvals remain in Tools. This is not an open Desktop parity item.
- User-visible safe model-text streaming; durable metadata SSE and exact cross-process cancellation are complete.
- Script generate-run-fix loop with real model calls.
- Optional CTF-specific solving workflows are not active work; the placeholder commands remain compatibility scaffolding for a separately reviewed future add-on.
- General Web control mutations and Rust analyzer processes. The generated React/Vite Run/Agent/delegation/Fan-out/Finding read-first console, bounded local read API, durable metadata SSE, narrowly scoped cancellation/profile controls, and same-process production Web asset serving are complete.
- Run monetary cost budgets with operator-imported price snapshots and per-endpoint qualification status; token/time budgets, child-Agent scheduling/completion, Findings/Evidence/Report, bounded admission, Agent-owned WorkItems/Notes, create-only Provider dispatch, and bounded TUI summary views are complete. The integer micro-USD ledger is reserve-before-call and settle-or-release-after-call (schema v100, ADR 0101); Mission-level caps and vendor price feeds remain future work.
- Real Local/container-process execution and Sandbox Artifact export from an actual process; current terminal Shell/ScriptProcess completion remains dry-run only, and v55 never starts its rehearsal container.

## Code Audit Notes

The P12-A1/A2/A3 execution-trust audit found no unresolved high- or
medium-severity issue on an enabled path. Durable interaction snapshots always
retain false process/network/capability authority, and the command planner has
no process-start dependency. Review restored the repository's complete
migration-downgrade test chain after schema v86, moved semantic operation replay
ahead of current lifecycle checks, exact-bound terminal-input leases to the
interaction snapshot and revision, and separated bounded active leases from
bounded revoked-token summaries. A successful operation retry now returns its
original immutable snapshot even after the Run has started; changed intent still
conflicts. No bearer, raw operation key, Workspace root, PowerShell body, or
executable path enters SQLite or Run events.

No high-severity issue was found in the latest slice.

The schema v41 Run-mode audit found no unresolved high- or medium-severity issue. Review hardened eight boundaries before release: legacy backfill IDs no longer derive from potentially oversized Run identifiers; active-lease checks use Store/SQLite time rather than caller timestamps; phase transitions are blocked while any execution lease remains active; model and operator completion both recheck Plan mode transactionally and SQLite independently guards the Run status; unredacted mode metadata is rejected at the Store boundary; the Store recomputes operation fingerprints instead of trusting application input; script-process creation fingerprints bind the complete immutable mode tuple; and phase timestamps tolerate system-clock rollback without moving history backwards. Domain, Store, application, CLI, TUI, HTTP/OpenAPI, and React tests cover defaults, invalid values, replay/conflict, cross-Store concurrency, SQL immutability, active-lease denial, Plan finish repair, both completion paths, migration from v40, and cross-surface projection. Full ordinary/race tests, vet/staticcheck, module and vulnerability checks, deterministic TypeScript regeneration, 15 frontend tests, production build, npm audit, credential scan, and isolated real-binary mode smoke all pass.

The first React/Vite console audit found no unresolved high- or medium-severity issue. `docs/openapi.json` is the DTO source, the API base is pinned to same-origin `/api/v1`, and the Vite proxy accepts only HTTP(S) loopback targets. The read bearer lives only in the Zustand memory store, is sent only through `Authorization`, and is cleared with the entire React Query cache on disconnect; neither browser storage nor URL parameters are used. Native `EventSource` is not used. The bounded fetch-stream parser validates UTF-8, frame size, event id/cursor, Run identity, and sequence agreement before projection and resumes with `Last-Event-ID`. Five low-risk robustness or repository-hygiene gaps found during review were fixed before release: aborted reconnect delays no longer reject in detached effects, non-retryable 4xx streams stop instead of polling forever, collection envelopes require an array at runtime, normalized paths cannot escape `/api/v1`, and TypeScript incremental-build caches are excluded from Git. Vitest covers these boundaries, the OpenAPI-generated types pass strict TypeScript, and desktop/mobile browser checks found no horizontal overflow or console error. The console remains read-only and exposes descriptors rather than Artifact content; no control token, Go Policy decision, Shell, Docker, persistence, or model route moved into TypeScript.

The same-origin production Web hosting audit found no unresolved high- or medium-severity issue. `api serve --ui-dir` validates the real bundle before opening the Store/listener, rejects root/assets symlinks, non-regular or unsupported files, unhashed asset names, excessive counts, and per-file/aggregate size overflow, then serves only an immutable in-memory snapshot. `/api` remains a reserved authenticated namespace; anonymous UI requests still pass canonical path, loopback Host/client, target-size, body, method, query, and authorization-header checks before static dispatch. Route-aware CSP has no `unsafe-inline` or `unsafe-eval`; HTML is `no-store`, exact hashed assets are immutable, and bounded HTML-accepting SPA fallback cannot mask missing assets or extension paths. Tests cover panic containment, API authorization preservation, disabled-UI compatibility, cache/ETag/HEAD behavior, malformed trees, and real CLI startup/shutdown. A real Vite bundle was exercised over one Go process in desktop and 375px browser viewports with authenticated API/SSE reads and no document overflow.

The first Linux GitHub Actions run exposed one pre-existing low-risk lease-heartbeat resilience issue rather than a frontend regression. A custom short renewal interval also became the SQLite renewal operation's entire timeout, discarding the larger `TTL - RenewInterval` safety window; under a loaded two-core runner, one delayed renewal could cancel the Run before lease expiry. Renewal now uses the available expiry slack with the existing two-second cap. The long-call exclusivity test still waits beyond the original expiry, but uses scheduler-tolerant timing, and an internal table test pins default, short-interval, and near-expiry timeout behavior. Ten ordinary and three race-enabled targeted repetitions pass locally; the Linux CI rerun is recorded with the follow-up commit.

The schema v19 Coordinator audit found no unresolved high- or medium-severity issue. Root registration, Supervisor begin/continue/wait/finish/failure, operator Run transitions, inbox mutation, and graph snapshots share their existing SQLite write transaction. Database checks cap the graph at three nodes and depth one, while the current root is created with `child_limit=0`, so the new schema cannot accidentally enable recursive execution. Inbox payload values are recursively redacted, secret-shaped or non-protocol JSON keys are rejected, payloads cap at 16 KiB, and snapshots store SHA-256 plus metadata rather than duplicated content. Per-Agent pending messages cap at 128, total message history at 4,096, consume batches at 32, and retained snapshots at 32. Registration no longer repairs an existing root before inspection, so `run graph` reports lifecycle/snapshot drift instead of blessing it with a new snapshot. Tests cover restart recovery, concurrent idempotent registration, exactly-once consume, cancellation cascade, blocked child insertion, key/value secret handling, v18 migration, snapshot tamper detection, and Run/Supervisor identity continuity. Full-race review also removed three pre-existing timing assumptions from cancellation accounting, mid-stream cancellation setup, and concurrent multi-line API startup-output tests.

The schema v20 inbox-protocol audit found no unresolved high- or medium-severity issue. Send intent is normalized and redacted before a domain-separated key digest and request fingerprint are computed; random message identity and timestamps are excluded. The raw key is never persisted or included in events, snapshots, or errors. Replay lookup occurs under the SQLite writer reservation before recipient lifecycle checks, so a successful wake can be retried after the Specialist is already ready without duplicating a message, status transition, event, or snapshot. Changed intent under the same key conflicts. Strict decoders reject unknown semantic fields, invalid dependency states, mismatched kinds, senderless dependencies, and any attempt to wake root or a Specialist outside a running Run. Ordinary v19 message rows receive the `message` default, and their snapshot JSON remains byte-compatible because that semantic is omitted from the projection.

The schema v21 Specialist-admission audit found no unresolved high- or medium-severity issue. Admission is absent from the default Coordinator and requires an explicit in-process policy; no CLI, HTTP route, model tool, or Provider message can invoke it. The Store independently revalidates running/idle-root state, root parentage, capacity, depth, parent-Skill subset, per-child positive budgets, aggregate reservations, and root coordination headroom. Replay lookup precedes current lifecycle checks and stores only digests. Root version fencing and SQLite's writer reservation serialize different-key and same-key callers. Session creation, root capacity/effective budget, child insertion, operation fact, audit events, and snapshot are one transaction; an injected event failure leaves none of them behind. Root Supervisor turns receive the reduced effective budget. Cause-specific pause/resume avoids waking dependency waits, while terminal Run projection terminates every nonterminal child and archives its Session.

The schema v22 Agent-owned-memory audit found no unresolved high- or medium-severity issue. WorkItem and Note ownership remains optional for legacy compatibility, but every nonempty `owner_agent_id` is normalized, resolved to an actual same-Run Agent, and protected again by SQLite foreign keys plus insert/update triggers. New assignment to a terminal Agent fails closed. Owner visibility uses the viewer's persisted Agent role and identity; a root cannot read a Specialist's owner-only Note, while both can read Run-visible memory. Agent ownership survives a visibility change. Existing v21 rows retain their label and receive a null Agent reference during migration. The v10 Note CHECK still requires a label for owner-only rows, so Agent-only private Notes deterministically mirror their Agent ID into that compatibility field instead of rebuilding the user table. Go injects the root identity into Supervisor and CLI structured-memory calls; model-facing schemas reject `owner_agent_id`, and policy/tool events identify the responsible Agent.

The schema v23 CompletionReport audit found no unresolved high- or medium-severity issue. The strict `agent_completion.v1` contract requires an explicit version, `succeeded`/`partial` outcome, bounded UTF-8 summary, and normalized bounded references. The Store validates the raw summary before redaction, then revalidates the redacted result; successful completion cannot strand active child WorkItems, partial completion must name all active child WorkItems, and only active parent-visible child Notes may be referenced. Completion is bound to the running Specialist's exact attempt and direct root parent. Report, digest-only operation, parent result message, child terminal state, Session archive, three metadata-only events, and graph snapshot are one transaction. A SQLite trigger makes committed reports immutable. Event-failure injection proves rollback, two SQLite connections converge to one report/message/operation, stale attempts fail, same-key changed intent conflicts, direct update is rejected, and restore rejects a completed child after report deletion.

The schema v24 Specialist Attempt Runtime audit found no unresolved high- or medium-severity issue. Scheduling is an explicit internal capability separate from admission and disabled on the default Coordinator. `agent_attempt.v1` binds each turn to the active Run execution lease and generation, charges the turn before work begins, accepts one immutable usage record, and accumulates actual tokens on the child. Start, usage, continuation, and crash mutations store only digest/fingerprint idempotency facts. Completion additionally requires the current lease and recorded usage. Crashes redact bounded reasons before persistence, notify the direct root parent, and fail/archive the child when no retry budget remains. Lease takeover recovers each stale running attempt once and fences every new write from the former worker. Run lifecycle transitions interrupt attempts before moving children. Graph restore verifies contiguous turns, token sums, the active attempt, CompletionReport linkage, and the latest snapshot. SQLite triggers independently require the matching active, unexpired lease for Attempt creation, first usage, and CompletionReport insertion, so direct writes cannot forge or reuse the fenced lease.

The schema v25 root-inbox-context audit found no unresolved high- or medium-severity issue. Go selects at most four sequence-ordered messages from direct Specialist children and accepts only strict dependency payloads, results linked byte-for-semantics to an immutable CompletionReport, or failure notifications linked to a crashed AgentAttempt. A prepared batch is fenced to one active Supervisor attempt and turn. Successful lifecycle commit changes delivery state and consumes messages in the same transaction as Session messages and checkpoint advancement; turn failure supersedes delivery rows while keeping messages pending. Cancellation, process restart, and lease takeover reuse the same prepared batch. Prompt construction redacts and truncates typed payload fields and excludes message IDs, sequence values, cursors, and consumption control; sender identity comes from the durable route rather than model input. Manual root consumption cannot race a running Supervisor, and graph recovery validates prepared deliveries while old v24 snapshots remain readable.

The post-v25 whole-project audit found no remaining high- or medium-severity issue after remediation. It removed the package-level Windows advisory inherited through Bubble Tea by upgrading `golang.org/x/sys` from v0.38.0 to v0.44.0. LocalRunner no longer contains a host execution path and always fails closed; Noop redacts display text, and all runners honor pre-cancelled contexts. Anthropic-compatible providers now accept only HTTPS or exact-loopback HTTP base URLs, reject URL credentials/query/fragment and malformed API keys, clone their HTTP client, and refuse every redirect so `x-api-key` cannot cross origins. Newly created Unix runtime directories and SQLite files use `0700`/`0600`; Windows remains ACL-controlled. Production source contains no `exec.Command`/`CommandContext`, while Docker availability uses only `exec.LookPath`.

Residual robustness limits are explicit rather than hidden: Policy and prompt-injection detection remain heuristic rule sets; approved whole-file replacement re-resolves and hashes immediately before writing but cannot eliminate a same-host external process racing the final filesystem operation; Mission-level monetary caps and vendor price feeds, real container isolation, autonomous child scheduling, Web control mutations, and Rust analyzers remain future core work. CTF-specific automation is optional add-on scope rather than queued core work. These limits do not currently create an unapproved host command or network-tool execution path.

The OpenAPI audit found no unresolved high- or medium-severity issue. The contract is generated without opening SQLite or reading credentials. At that checkpoint it published 43 paths: 30 bodyless authenticated `GET` operations and sixteen separately authorized control `POST` operations. Live-route tests exercised each path against real SQLite state. Golden comparison prevented DTO/document drift. Security tests rejected unauthorized and queried contract requests and asserted that Workspace roots, Artifact/Skill/Session/file bodies, model output, tool arguments, approval commands/paths/content, private narratives, operation/lease-owner/fencing identities, digests, API keys, Provider Base URLs, and environment-variable names were absent. The runtime document was precomputed once at API construction and remained under the existing request-size, response-size, loopback, Host, client-address, and bearer-token boundary.

Independent Redocly validation accepts the OpenAPI 3.1 document with no warnings. The repository owner selected Apache License 2.0, and the generated contract publishes `info.license.identifier: Apache-2.0` from Go alongside the repository `LICENSE`.

The Run-event SSE audit found no unresolved high- or medium-severity issue. The stream reuses Store-redacted `EventView` data and never reads Artifact content, checkpoint pending input, active-call channels, or fencing tokens. Cursors contain only a version, durable sequence, and a Run-scope digest and cannot be reused across Runs. Fresh and resumed batches require contiguous append-only sequences. Defaults bound each batch to 32 events, each frame to 2 MiB, each connection to 10,000 events/five minutes, each write to two seconds, and the process to 16 concurrent streams. Invalid cursors, missing Runs, and exhausted connection slots fail as ordinary typed JSON before SSE headers are committed; failures after commit close the connection for cursor recovery without writing an audit event for a read operation.

The server now cancels its BaseContext before graceful shutdown, preventing long SSE handlers from extending shutdown to their configured lifetime. Integration tests cover exact replay, `Last-Event-ID`, query resume, malformed/repeated/cross-Run cursors, heartbeat-only streams, zero timeline mutation, another SQLite connection appending a visible event, process-slot exhaustion/release, deadline-bounded slow writers, and cancellation of a minute-long stream during server shutdown.

The read-API audit fixed three low-risk robustness defects before release: a pre-cancelled Windows listen context could still bind, access-token validation returned an untyped internal CLI error and silently trimmed environment values, and a cursor at the 100,000-row window could advertise an unusable next cursor. The listener now checks cancellation before binding, token errors are stable `INVALID_ARGUMENT` values and environment tokens are neither normalized nor echoed, and bounded pagination reports `truncated` instead of returning an invalid cursor. Empty collection DTOs use stable JSON arrays. Tests cover loopback Host/client enforcement, exact bearer authorization, method/body rejection, error non-disclosure, no CORS, response headers, token non-persistence, concurrent SQLite reads, graceful shutdown, cursor scope, and metadata-only Artifacts.

The Tool Gateway audit found and fixed four correctness/security issues: invalid UTF-8 before a truncation boundary could be deleted and misreported as valid text; a tiny output limit could overflow its truncation marker; a persisted shell denial could be mapped inconsistently when a later Store operation also returned an error; and production file calls trusted a caller-supplied workspace root. Regression tests cover each case, and production roots are now bound to the workspace Store record.

The script slice removed the direct LocalSandbox execution path. Its audit also found that applying regex redaction to an already serialized Run-event payload could corrupt escaping around a nested JSON command. Store redaction now parses JSON with exact numbers, recursively redacts string values, re-encodes, and enforces 1 MiB, 64-level, and 100,000-node limits. Regression tests cover nested JSON, token-shaped argv, invalid JSON, resource exhaustion, policy denial, and zero host side effects.

The durable-approval audit found and fixed two medium-risk integrity gaps before release: the public adoption path could otherwise create an approval for a nonexistent proposal, and an idempotently re-saved policy denial could drift from `never` to `per_call`. `EnsureApproval` now verifies the persisted ToolRun/FileEdit identity and fingerprint, while Store synchronization preserves the original denial mode. A later robustness pass also stopped persisting raw client review keys; `approval_operations` stores a domain-separated SHA-256 digest instead. Tests prove that a crash after `approval.decided` but before proposal completion can be recovered by replaying the same immutable operation key.

The schema v12 audit found and fixed one low-risk observability gap: a rejected over-budget call originally returned a stable typed error but did not record the first exhaustion boundary. `run_tool_usage.exhausted_at` and a single `tool.budget_exhausted` event now preserve that fact without allowing repeated rejected calls to flood the event stream. Grant and budget tests cover restart-style CLI use, idempotency-key conflict, revocation, scope mismatch, terminal Run/archived Session denial, concurrent budget saturation, and Policy precedence.

The schema v13 audit found and fixed three correctness/boundary defects before release. ScriptProcess review dispatch existed but request normalization still rejected the tool; Session stores were accidentally coupled to an unrelated atomic Script Run method; and the initial table made `run_id` unique while failing to enforce the Process Run/Session composite binding. Script capabilities are now optional Gateway Store interfaces, one Run may own multiple processes, and a forged cross-Run binding rolls back. Tests cover 12-way concurrent replay, changed-intent conflict, full event-failure rollback, approval-ledger bypass, v12 Run/Grant migration, redaction, permanent Policy denial, and zero host side effects.

The schema v14 audit found no high-severity issue and fixed two low-risk robustness defects before release: one Gateway error string violated Go error conventions, and custom Store terminal output could remain invalid UTF-8 until Artifact capture even though the bounded Result repaired it. Terminal output is now normalized to valid UTF-8 before redaction, hashing, capture, and Result truncation. Tests additionally lock cross-Run source rejection, content-free Artifact events, no Artifact on Policy denial, idempotent replay, event-failure recovery, and hash tamper detection.

The schema v15 audit found no high-severity issue and fixed three low-risk robustness/privacy defects. WorkItem dependency validation was initially broad enough for a secret-shaped value to reach a missing-dependency error; strict JSON/enum decoder errors could echo a secret-shaped field or value; and independent SQLite deferred transactions could race during read-to-write promotion with `database is locked`. Structured dependencies now accept only the real generated WorkItem ID shape, parser diagnostics pass through redaction, and SQLite uses immediate write transactions plus the existing busy timeout. The read-only Session-grant lookup no longer starts a transaction that would unnecessarily take a writer reservation. Tests cover zero-charge malformed input, content-free errors/events, exact scope/invocation binding, rollback, migration, and repeated cross-Store concurrency.

The schema v16 audit found no high-severity issue and fixed four robustness defects before release. Application and Store originally canonicalized typed JSON in different field orders; repeated semantic intent in a later round originally reused a local call ID; concurrent recovery could produce different durable results because `replayed` is timing-dependent; and protocol repair still advertised tools despite forbidding them in text. Canonical JSON is now shared across boundaries, local IDs include the round while operation keys remain semantic, Provider results omit timing-dependent replay metadata, and repair requests carry no tools. The Store independently revalidates strict typed payloads, and concurrent result recording across two SQLite connections converges on one result and one round-completion event.

The schema v17 audit found no unresolved high- or medium-severity issue and fixed six concurrency/security defects before release. Structured-memory writes were fenced but their earlier budget charge was not; durable idempotency records incorrectly required a transient lease; implicit same-owner acquisition replay allowed concurrent calls to share a lease; acquisition/takeover updates did not verify affected rows; the fencing token could have escaped through lease events or Gateway outcomes; and the required-lease check was briefly placed in generic `ToolCall.Validate`, which also validates deliberately token-free safe outcomes. Budget and entity transactions now independently verify the same token, stored intent uses a separate validation mode, replay requires the explicit current `lease_id`, every conditional update checks one affected row, Gateway ingress enforces the lease, and token values remain confined to the lease/checkpoint tables and process memory. Tests cover independent SQLite connections, expiry takeover, heartbeat beyond the original TTL, legacy checkpoint migration, stale-write rejection, and token-free CLI/API/event projections.

Residual risks to address soon:

- `staticcheck ./...` is clean; the prior TUI `S1008`, `S1011`, and unused-helper `U1000` findings were removed in this slice.
- `script run --local` no longer executes commands. It creates a workspace-scoped, Run-bound, policy-checked proposal and records `execution_mode=disabled`; LocalSandbox remains disconnected from production.
- Schema v13 removes the former Script Run/ToolRun two-transaction window. Mission, Session, Run, budget, Process, Approval, and initial events now roll back together on any failure.
- Schema v14 commits each Artifact row and `artifact.created` together. If capture fails after a terminal proposal was committed, replay resumes capture without repeating execution or approval; ordinary events contain metadata only, while hashes cover redacted content rather than inaccessible raw secrets.
- Schema v16 exposes only create-only WorkItem/Note calls. Model-driven update, completion, cancellation, archive, restore, file, Shell, process, and network actions stay disabled until their version, approval, Sandbox, and evidence semantics are separately reviewed.
- Schema v17 provides cross-process execution exclusion and stale-write fencing for one local SQLite database. Schema v18 adds cancellation through that same database, but neither feature is a multi-host consensus protocol; live subscriptions and the actual Provider cancel function remain process-local.
- Cross-process cancellation polling defaults to 100 ms and is available only while the worker and API share the same SQLite database. A crash before observation may leave the request pending until a later model attempt resolves it as `superseded`; cancellation is best-effort control, not a guarantee that an already-completed remote request can be recalled.
- Structured-memory replays, changed-intent conflicts, authoritative scope failures, and Policy denials consume tool-call budget because each is a well-formed invocation attempt. Malformed payloads and missing identities do not consume budget.
- The current Policy checker conservatively rejects Notes containing dangerous scanner command text even when used descriptively. Future intent-aware classification may refine that behavior, but permanent cyber-action denial must remain authoritative.
- A workspace read Artifact contains exactly the bounded content returned by that invocation. It does not reconstruct bytes intentionally excluded by the read tool's own requested maximum.
- The Gateway still persists Shell and file proposals in legacy `tool_runs` and `file_edits`; typed ScriptProcess persistence is now independent. Future compatibility removal should migrate those older proposal types without changing the approval ledger contract.
- Automatic workspace read outcomes are normalized but are not independently persisted when invoked by standalone CLI commands; Session slash-command text is still audited through Session messages.
- Secret redaction is heuristic, not a full secrets manager; add opt-in raw local inspection later only with clear warnings.
- Binary or non-UTF-8 files are refused by `read_file`; richer file viewers should stay workspace-scoped and type-aware.
- FileEdit mutations now run through a verified Go `os.Root` directory handle; create and move publish without clobbering a concurrent destination, and an interrupted move is recoverable. Replacement still re-hashes immediately before atomic rename, so a non-cooperating local writer can race the final content-CAS window even though it cannot redirect the operation outside the opened Workspace. Keep workspace permissions as an additional local boundary.
- The symlink-escape unit test is skipped on this Windows account because creating symlinks requires an unavailable privilege; traversal, path resolution, and stale-file tests pass, and the runtime still resolves links before accepting a path.
- Docker runner intentionally returns a clear placeholder error and is not a real isolation boundary yet.
- Session `/run` now creates a persisted tool proposal; approval still dry-runs by design. Real execution must flow through stricter workspace scoping, sandbox, and event logging.
- Mimo and DeepSeek API keys must remain env-only for tests; do not persist user keys until a real secrets backend exists.
- DeepSeek model availability is an external contract. `deepseek-v4-flash` was live-verified on 2026-07-10, while `DEEPSEEK_MODEL` remains the explicit override when the service changes its model catalog.
- Future Rust and TypeScript modules must not bypass Go for LLM, secrets, policy, workspace permissions, Docker, shell, network scope, or persistence.
- `run start` advances lifecycle only; `run step` performs one model turn and `run execute` performs only the operator-selected number of durable steps.
- A crash after the pre-call checkpoint can repeat a model request, but committed messages and completed turns are never duplicated. Schema v16 makes repeated create-tool intent idempotent even when Provider call IDs change; each real Gateway retry still consumes tool budget.
- Structured memory now has an 8,192-token estimate, but recent Session history is still bounded by 20 messages rather than sharing that token budget.
- MaxCostUSD is not enforced until provider pricing metadata exists. Tool-call budgets are enforced by the Gateway; zero remains unlimited for older/API-created Runs unless a caller supplies a limit.
- ExecutionMillis measures Provider model-call time, not total wall-clock orchestration time.
- One Provider response can exceed the remaining token allowance; actual usage is committed conservatively and the next call is blocked.
- Budget exhaustion leaves the Run in `running` until an operator explicitly finishes, fails, or cancels it. Only a validated structured action can change lifecycle state; free-form model text cannot.
- Strict lifecycle JSON has exactly one automatic repair. A Provider that returns two invalid protocol responses fails the turn without an unbounded correction loop.
- Provider retry is enabled only inside RunSupervisor; legacy unbound Sessions receive typed errors but still use the direct, non-retrying Router compatibility path.
- Retry backoff is deterministic and intentionally capped at three attempts/2 seconds for the local single-user runtime. Add jitter before enabling concurrent remote workers.
- A server `Retry-After` above the local ceiling is not auto-retried; the Run remains running with a failed Supervisor turn and preserved input until a later operator retry.
- If the process dies after a final zero-tool `model.completed` but before the turn-completion transaction, recovery may repeat that final model request under the next durable attempt number. Prior usage remains charged. Tool-producing responses do not have this window because their model event and pending batch commit atomically, and semantic operation keys prevent duplicate entities.
- Persisted `model.delta` events intentionally contain counters rather than model text. Historical SQLite replay can reconstruct progress and accounting, not token-by-token content; the current live envelope is also metadata-only until a safe lifecycle/text projection exists.
- Active-call subscriptions are process-local and non-replayable. A full 32-event buffer closes that subscriber; consumers must inspect `Dropped()` and recover from durable Run events.
- Application cancellation is audit-first: if SQLite cannot append the request, the registry does not silently signal an unaudited cancellation. Parent process-context cancellation remains the emergency path and still records `model.failed(cancelled)` when possible.
- The Go API can inspect durable state, token-free lease activity, and resumable persisted Run events from another process. Its separately gated control path persists an exact cancellation request; only the fenced worker observes it and signals its own in-memory active-call registry. A read token cannot mutate, a control token cannot read, and neither API surface exposes the lease id.
- TUI live state is transient metadata, not a durable transcript. Disconnect or process exit must recover from SQLite Run events, and user-visible text streaming remains disabled.
- When no active registry item exists, `Ctrl+X` cancels the current application request context after a bounded lookup. This covers legacy/pre-activation calls without fabricating an audited Run cancellation event.
- Root `wait` currently maps to `paused` plus a textual reason; structured dependencies and approvals are future Coordinator/Work Board work.
- Unbound Sessions still use the direct Router compatibility path. New product flows should create a Run instead of expanding this legacy path.
- Slash commands remain separate command adapters and do not consume a Supervisor turn, but `/ls`, `/read`, `/write`, and `/run` now share the Tool Gateway approval/event behavior. Future model-authored calls must use that same boundary without silently enabling execution.
- Pending input is redacted but otherwise stored as Session/model content; this is not a secrets vault. The CLI checkpoint view intentionally omits it.
- Applied migration statements are immutable once released because their checksums are verified. Schema changes must always add a new migration version.
- Schema v3 intentionally rejects duplicate non-empty Run/Session associations. A legacy database containing duplicates must be audited before upgrade instead of silently discarding an association.
- `apperror.Normalize` includes a transitional text classifier for legacy plain errors. New services must return typed errors directly so future localization cannot affect classification.
- Models can create WorkItems and Notes only through the bounded schema v16 Tool Gateway loop. Update, status transition, archive, restore, and delete remain operator/application operations until their version and approval semantics are separately implemented.
- The Supervisor queries at most 20 active WorkItems and 100 visible active Notes before token selection. SQLite retains overflow, but later relevance search or explicit loading must make those records discoverable.
- Explicit `run finish` can close a Run with unfinished WorkItems as an intentional operator override. Future report projections should surface those unfinished records.
- WorkItem/Note retain bounded legacy Owner labels for compatibility, while optional `owner_agent_id` is the authoritative same-Run Agent binding for new Coordinator-aware flows.
- Root and Specialist Note visibility is AgentNode-backed. The schema v27 child turn receives its Mission, assigned Skills, budget counters, bounded child Session history, up to four strict direct-parent instructions, and token/byte-selected active child-owned WorkItems plus child-visible Notes. Message IDs remain audit-only and do not enter the child prompt.
- Note Evidence IDs are structured references rather than foreign keys because the Evidence entity is deferred to the report phase.
- Context token counts are deterministic estimates for selection. Provider-reported usage remains the authoritative budget and billing value.

## Feature Verification

Latest verified commands:

```powershell
go test ./...
go run ./cmd/universal-code api openapi
go run ./cmd/universal-code api openapi --output docs/openapi.json
curl.exe -N -H "Authorization: Bearer $env:UNIVERSAL_CODE_API_TOKEN" http://127.0.0.1:8765/api/v1/runs/<run-id>/events/stream
go run ./cmd/universal-code run create "review this workspace" --workspace demo --profile review --max-turns 15
go run ./cmd/universal-code skill select <run-id> review --operation-key <stable-key> --token-budget 4096
go run ./cmd/universal-code skill selection <run-id>
go run ./cmd/universal-code run start <run-id>
go run ./cmd/universal-code run step <run-id>
go run ./cmd/universal-code run execute <run-id> --max-steps 2
go run ./cmd/universal-code run execute <run-id> --max-steps 2 --finish --summary "planning complete"
go run ./cmd/universal-code run finish <run-id> --summary "review complete"
go run ./cmd/universal-code run fail <run-id> --reason "blocked by provider"
go run ./cmd/universal-code run checkpoint <run-id>
go run ./cmd/universal-code run lease <run-id>
go run ./cmd/universal-code run usage <run-id>
go run ./cmd/universal-code tool schema
go run ./cmd/universal-code tool schema work_item_create
go run ./cmd/universal-code tool invoke work_item_create --run <run-id> --operation-key <stable-key> --payload-file C:\temp\work-item.json
go run ./cmd/universal-code tool invoke note_create --run <run-id> --operation-key <stable-key> --payload-file C:\temp\note.json
go run ./cmd/universal-code run pause <run-id>
go run ./cmd/universal-code run resume <run-id>
go run ./cmd/universal-code run cancel <run-id>
go run ./cmd/universal-code run show <run-id>
go run ./cmd/universal-code run events <run-id> --follow
go run ./cmd/universal-code todo create <run-id> "inspect parser" --priority high --acceptance "tests pass"
go run ./cmd/universal-code todo create <run-id> "write tests" --depends-on <work-id>
go run ./cmd/universal-code todo list <run-id> --status pending,blocked
go run ./cmd/universal-code todo show <work-id>
go run ./cmd/universal-code todo block <work-id> --reason "waiting for fixture"
go run ./cmd/universal-code todo reopen <work-id>
go run ./cmd/universal-code todo complete <work-id>
go run ./cmd/universal-code note create <run-id> "parser decision" --content "Use strict JSON" --category decision --pin
go run ./cmd/universal-code note create <run-id> "fixture evidence" --content-file C:\temp\note.txt --tag parser --source docs/spec.md --evidence evidence-1
go run ./cmd/universal-code note list <run-id> --status active --category decision,summary --tag parser
go run ./cmd/universal-code note show <note-id>
go run ./cmd/universal-code note update <note-id> --content "Revised decision" --version 1
go run ./cmd/universal-code note archive <note-id>
go run ./cmd/universal-code note restore <note-id>
go run ./cmd/universal-code workspace init demo
go run ./cmd/universal-code workspace tree demo --depth 2
go run ./cmd/universal-code workspace read demo README.md
go run ./cmd/universal-code workspace read demo env.txt
go run ./cmd/universal-code edit propose --workspace demo --path README.md --content "# Demo updated"
go run ./cmd/universal-code edit list --workspace demo --status proposed
go run ./cmd/universal-code edit show <edit-id>
go run ./cmd/universal-code edit approve <edit-id>
go run ./cmd/universal-code context compact --workspace demo --task task-demo --message "user: imported a Flask session CTF" --message "assistant: classified likely cookie signing" --message "tool: read app.py and config.py" --message "user: asked for next exploit step" --message "assistant: keep actions scoped and generate verifier"
go run ./cmd/universal-code context show --task task-demo
go run ./cmd/universal-code session create --workspace demo --title "Agent basics" --route learn
go run ./cmd/universal-code session send <session-id> "hello, summarize your current capabilities"
go run ./cmd/universal-code session send <session-id> "/model script"
go run ./cmd/universal-code session send <session-id> "/ls ."
go run ./cmd/universal-code session send <session-id> "/read README.md"
go run ./cmd/universal-code session send <session-id> "/read env.txt"
go run ./cmd/universal-code session send <session-id> "/write README.md # Session proposal"
go run ./cmd/universal-code session send <session-id> "/run echo hello"
go run ./cmd/universal-code session history <session-id> --all
go run ./cmd/universal-code provider test mimo/mimo-v2.5-pro
go run ./cmd/universal-code provider test deepseek/deepseek-v4-flash
go run ./cmd/universal-code session send <session-id> "/model mimo/mimo-v2.5-pro"
go run ./cmd/universal-code session send <session-id> "/model deepseek/deepseek-v4-flash"
go run ./cmd/universal-code session send <session-id> "/run echo hello"
go run ./cmd/universal-code tool list --session <session-id>
go run ./cmd/universal-code tool show <tool-run-id>
go run ./cmd/universal-code approval list --run <run-id> --status pending
go run ./cmd/universal-code approval show <approval-id>
go run ./cmd/universal-code approval grant create --session <session-id> --tool shell --reason "trusted build commands"
go run ./cmd/universal-code approval grant list --run <run-id> --status active
go run ./cmd/universal-code approval grant revoke <grant-id> --reason "phase complete"
go run ./cmd/universal-code tool approve <tool-run-id>
go run ./cmd/universal-code artifact list --run <run-id> --stream stdout
go run ./cmd/universal-code artifact show <artifact-id>
go run ./cmd/universal-code artifact read <artifact-id> --max-bytes 65536
go run ./cmd/universal-code artifact verify <artifact-id>
```

Expected context behavior:

- `context compact` writes one row to `context_summaries`.
- Recent messages are preserved outside the summary according to `contextmgr.DefaultConfig`.
- Explicit `context compact` always moves at least one message into the summary when messages exist.
- `context show --task <id>` prints the latest summary for that task.
- `session send` on a Run-bound Session auto-starts/resumes the Run, applies Supervisor policy/budgets/actions, and persists one user/assistant pair; unbound Sessions retain legacy behavior.
- Slash commands persist the operator command plus a non-authoritative `tool` result; workspace/file/diff/tool output never becomes assistant history.
- Long session histories automatically compact older active messages into `context_summaries`.
- MiMo live smoke passed with env-only key and `mimo-v2.5-pro`; no key is stored by the application.
- DeepSeek live smoke passed with an env-only key and `deepseek-v4-flash` through both non-streaming provider health and RunSupervisor SSE paths; durable events contained model metadata/counters without the key.
- Tool proposal smoke passed: proposed shell command, dry-run approval completion, policy-denied risky command.
- Durable approval smoke passed in an isolated `UNIVERSAL_CODE_HOME`: pending lookup, approval detail, dry-run completion, approved lookup, and `approval.requested/decided` Run events all matched one proposal. Restart integration tests recover the same immutable review key without duplicate decision events.
- Session Grant/tool-budget smoke passed across separate CLI processes: active Shell authorization completed as dry-run, revocation restored per-call proposals, a new grant did not override dangerous-command Policy denial, and `run usage` reached the configured limit. Store tests prove exact scope, terminal/archived denial, grant-key conflict, v11-to-v12 preservation, atomic concurrent saturation, and one exhaustion event.
- TUI snapshot smoke passed with existing session history, selected proposed tool run, status line, and keyboard help rendered from SQLite.
- TUI picker smoke passed for empty state, existing session list, and direct session snapshot.
- TUI async submit unit test passed: Enter on `/run echo async` enters busy state, returns an async command, and refreshes the proposed tool run after `actionDoneMsg`.
- TUI workspace context unit tests passed: chat models render attached workspace metadata and picker-created sessions preserve workspace lookup.
- Workspace-scoped file tool tests passed: normal read/list works, absolute paths are rejected, `../` escape is rejected, and long reads are truncated.
- Session `/ls` and `/read` smoke passed with attached workspace; `../outside.txt` is denied and persisted as a safe Go command result, while successful workspace content is persisted as non-authoritative tool evidence.
- Secret-redaction tests passed across `redact`, `tools`, `session`, `contextmgr`, `toolrun`, `store`, and `llm`.
- Redaction smoke passed: runtime-created token-shaped content is redacted from `workspace read`, session `/read`, and session history.
- File edit unit tests passed for existing-file replacement, new-file creation, traversal rejection, stale proposal rejection, secret redaction, safe redacted diff fallback, and approval integrity checks.
- SQLite file edit persistence and filtering tests passed; store-boundary redaction recomputes the proposed-content hash.
- CLI file edit smoke passed in an isolated `UNIVERSAL_CODE_HOME`: propose/show/list/approve changed the file only after approval; session `/write` produced a persisted diff and denial left the file unchanged.
- `go vet ./...` and targeted `go test -race` for `fileedit`, `store`, `session`, and `tools` passed.
- Repository token-prefix scan returned `NO_TOKEN_PATTERN_IN_REPO`.
- Mission/Run CLI smoke passed in an isolated home: create, ordered events, start, pause, resume, cancel, show, filtered list, legacy provider command, and cleanup all succeeded.
- Final run-centric race tests passed for `domain`, `events`, `application`, `store`, and `app`.
- Run activity projection tests passed for automatic/existing Session binding, one-to-one reuse rejection, contiguous event order, idempotent saves, invalid-state rollback, and cross-workspace rejection.
- Isolated CLI smoke produced 14 contiguous events spanning Run, Session, Policy, ToolRun, and FileEdit across separate process invocations.
- TaskAdapter tests passed for repeated and eight-way concurrent adaptation, event order, unsupported legacy kinds, and a single persisted Run.
- Isolated adapter CLI smoke passed across separate processes with one four-event timeline including root registration and stable exit codes `2` (invalid argument) and `3` (not found).
- Legacy Task/Event Store-boundary redaction tests passed with runtime-generated token-shaped fixtures.
- RunSupervisor tests passed for normal completion, strict lifecycle parsing, JSON request metadata, root finish/wait, wait-resume, paused execution, lifecycle replay idempotence, schema v8 checkpoint persistence, cumulative tokens, persisted execution timeout, remaining call deadline, bounded execution, MaxTurns rejection, cancellation before begin, nil response/negative usage rejection, tool-call rejection, and immediate/persisted redaction.
- Restart recovery test persisted `turn_started`, closed and reopened SQLite, resumed the same attempt, and observed one `agent.turn_started` plus one `agent.turn_completed` event.
- Isolated Supervisor CLI smoke passed across separate processes with two bounded turns, completed/failed finalization, cumulative token exhaustion, and stable exit codes `4` (precondition) and `8` (budget exhausted).
- Isolated root lifecycle CLI smoke passed with visible `action: continue`, two `supervisor.action_committed` events, one terminal completion event, and token-budget exit code `8`.
- Final gate passed with `go test -count=1 ./...`, `go vet ./...`, and targeted `go test -race` across error, domain, event, application, store, session, LLM, and app packages.
- Session/Run integration tests passed for automatic start, wait/resume across Store restart, terminal rejection, legacy unbound compatibility, pending-input conflict/size/redaction boundaries, compacted-summary reuse, and exactly-once messages/events.
- Isolated CLI smoke passed across separate processes with Run-bound `session send`, visible action/status metadata, `idle/next_turn=2`, one message pair, one started/completed event pair, and an unbound legacy Session fallback.
- Provider tests passed for HTTP 429/503/529/401 classification, malformed/empty responses, numeric/date/overflow `Retry-After`, network/cancellation normalization, and redacted error bodies.
- RunSupervisor retry tests passed for two transient failures then one commit, permanent no-retry, rate-limit exhaustion plus pending-input recovery, long `Retry-After` refusal, cancellation during call/backoff, cross-Store attempt continuation, and idempotent execution-time accounting.
- Protocol repair tests passed for repair success, second-invalid failure, raw-output isolation, token-budget blocking, atomic terminal replay, pending/exhausted restart recovery, and cancellation after a returned response.
- Repair transport tests passed with global model attempts `1/2/3` and phase-local transport attempts `1/1/2`; Store rejects terminal metadata that differs from its durable start event.
- Isolated Provider CLI smoke showed `model_attempts: 1`, `protocol_repairs: 0`, `model_outcome: success`, one `model.started`, one `model.completed`, no `model.failed`, and an idle next-turn checkpoint with empty repair state.
- Streaming tests passed for Anthropic-compatible SSE, Router redaction, split UTF-8, the 64 KiB output ceiling, the 32-event coalescing cap, malformed/missing final metadata, mid-stream retry, cancellation and restart recovery, delta idempotence, and terminal-ledger consistency.
- Isolated streaming CLI smoke showed one text-free `model.delta`, positive `stream_bytes`, matching terminal counters, and no failed model event.
- Active-call tests passed for durable-start visibility, duplicate-Run exclusion, ordered snapshot/progress/cancel/terminal envelopes, bounded slow-consumer disconnection, idempotent cancellation, redacted audit reasons, terminal cleanup, and cancellation races.
- Signal-aware CLI tests repeatedly cancelled a blocking SSE Provider, returned exit code 7, persisted `model.failed` with outcome `cancelled`, and retained a recoverable `turn_started` checkpoint.
- TUI tests passed for parallel submit/discovery commands, live snapshot/progress/terminal rendering, slow-consumer disconnect, busy-exit protection, `Ctrl+X` audited cancellation, request-context fallback, picker propagation, and responsive help widths.
- A real Run-bound TUI integration test streamed partial output from a blocking Provider, rendered byte progress, cancelled through the shared Supervisor, and observed one durable `model.cancel_requested` plus one `model.failed`.
- The local Go toolchain was upgraded from 1.26.1 to 1.26.5 after `govulncheck` identified reachable standard-library advisories; the repeated scan reports zero reachable vulnerabilities.
- Final Go 1.26.5 gates passed: `go test -count=1 ./...`, `go vet ./...`, targeted race tests, isolated CLI/TUI smoke, credential-prefix scanning, and clean `staticcheck ./...`.
- Work Board gates passed for domain invariants, migration v9 and legacy preservation, dependency/cycle/FK enforcement, transactional rollback, stale/concurrent versions, service and CLI lifecycle, Supervisor context bounds/redaction, and premature model-finish repair.
- The commit-time completion-race test created a WorkItem during the Provider response, then verified the stale model finish wrote no Session messages or completion events and retained a recoverable started checkpoint.
- An isolated Work Board CLI smoke completed a two-item dependency chain and observed exactly two `work_item.created` plus five `work_item.changed` events.
- Final Notes/Context gates passed with uncached full tests, vet, full-repository race tests, clean staticcheck, zero reachable govulncheck findings, `NO_CREDENTIAL_PATTERN_IN_REPO`, and `NO_RUNTIME_OR_SECRET_ARTIFACTS_IN_REPO`.
- Note gates passed for domain invariants, invalid UTF-8 rejection, migration v9-to-v10 preservation, relation foreign keys, visibility/tag/limit filters, transactional rollback, exact changed-field audit, stale/concurrent versions, service/CLI lifecycle, bounded content-file input, and terminal-Run rejection.
- Context selection tests passed for deterministic priority, exact estimate limits, redaction, root visibility, pinned/category priority, overflow provenance, and Note-body isolation from durable events.
- An isolated Note CLI smoke created, updated, archived, and restored one Note, ending at version 4 with exactly one `note.created` and three `note.changed` events.
- DeepSeek adapter tests passed for env-only registration, no-key exclusion, default model selection, Anthropic request path/header shape, and CLI key non-disclosure. Live `deepseek-v4-flash` health and Supervisor SSE smoke both succeeded with positive stream bytes and durable started/delta/completed events.
- Tool Gateway tests passed for exact schemas, lifecycle invariants, approval modes, workspace-root binding, secret redaction, hard output bounds, MIME/UTF-8 validation, valid multibyte truncation, invalid bytes at and before the boundary, policy denial, dry-run shell review, file approval, and legacy adapter compatibility.
- Production-path regression tests passed for CLI, Run-bound and legacy Session slash commands, SQLite ToolRun/FileEdit Run-event projection, and Bubble Tea tool review after direct manager construction was centralized behind the Gateway.
- The final Tool Gateway gate passed with uncached full tests, vet, full-repository race tests, clean staticcheck, zero reachable govulncheck findings, isolated CLI approval/denial smoke, `NO_CREDENTIAL_PATTERN_IN_REPO`, and `NO_RUNTIME_OR_SECRET_ARTIFACTS_IN_REPO`.
- Script Gateway tests passed for required workspace scope, relative-file resolution, absolute/traversal rejection before Run creation, deterministic `script_process.v1` encoding, backend/argv/size constraints, token redaction, policy-denied persistence, Run-event projection, and no local side effects before or after approval.
- Structure-aware Store redaction tests passed for nested JSON strings, exact 64-bit numbers, invalid payloads, 1 MiB size, 64-level depth, and event rollback on failure.
- The final script slice gate passed with uncached full tests, vet, full-repository race tests, clean staticcheck, zero reachable govulncheck findings, and an isolated real-binary smoke that observed risky exit code 5 with no marker file. Scans returned `NO_PRODUCTION_SANDBOX_RUNNER_CALLS`, `NO_CREDENTIAL_PATTERN_IN_REPO`, and `NO_RUNTIME_OR_SECRET_ARTIFACTS_IN_REPO`.
- The final schema v12 gate passed with uncached full tests, full-repository race tests, vet, clean staticcheck, and zero reachable govulncheck findings. Repository scans found zero credential-pattern files, zero tracked runtime artifacts, and zero production Sandbox references.
- The final schema v13 gate passed with uncached full tests, full-repository race tests, vet, clean staticcheck, and zero reachable govulncheck findings. Twelve-way idempotency, rollback, migration, approval-gate, multi-Process, cross-Run binding, CLI conflict/policy, redaction, and no-side-effect tests passed. Isolated real-binary smoke returned conflict exit code 4 and Policy exit code 5, consumed one tool call across replay, completed only as dry-run, and created no marker file. Repository scans returned `NO_USER_TEST_KEYS_IN_REPO`, `NO_CREDENTIAL_PATTERN_IN_REPO`, `NO_TRACKED_RUNTIME_OR_SECRET_ARTIFACTS`, and `NO_PRODUCTION_SANDBOX_RUNNER_CALLS`.
- The final schema v14 gate passed with uncached targeted/full tests, full-repository race tests, vet, clean staticcheck, and zero reachable govulncheck findings. Domain, migration, source-binding, redaction, truncation, rollback/recovery, replay, tamper, CLI, and Policy-denial tests passed. Isolated real-binary smoke created one stable Artifact and one `artifact.created`, verified its hash and redacted content, and retained `tool_calls: 1` after approval replay.
- The final schema v15 gate passed with `go test -count=1 ./...`, full-repository `go test -race -count=1 ./...`, `go vet ./...`, clean `staticcheck ./...`, and zero reachable `govulncheck` findings. Cross-Store budget and structured replay tests passed ten consecutive runs. An isolated real-binary smoke verified WorkItem create/replay, changed-intent exit code 4, redacted Note creation, Policy exit code 5, five charged attempts, one domain/completion event per successful entity, and no raw operation key or secret in the timeline; the temporary runtime was removed.
- The schema v16 gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. Tests cover Anthropic request/response/SSE tool blocks, strict Store revalidation, model/tool transactional persistence, restart after entity creation but before result recording, semantic replay across attempts and rounds, Policy denial, budget exhaustion, four-round bounds, and cross-Store result convergence. An isolated real-binary mock smoke exported both schemas and completed one Run turn with `tool_rounds: 0`/`tool_calls: 0`; its runtime was removed. Credential scanning found only the intentional redaction-test fixture and no user test keys.
- The local read-API gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. Tests cover real SQLite state, every published resource family, endpoint-scoped pagination, historical Supervisor tool rounds, secret redaction, omitted Artifact content/checkpoint input, loopback and bearer boundaries, internal error hiding, 32 concurrent readers, CLI token non-persistence, and graceful server cancellation. An isolated real-binary smoke verified `v0.1.0`, `api.v1`, schema v16, authenticated 200, bad-token 401, POST 405, no CORS, no environment-token echo, and no token in the closed runtime database; its process and runtime were removed.
- The Run-aware TUI gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. Real SQLite tests cover all four activity views, pending tool rounds, exact Grant linkage, `g` key async completion, later safe Shell auto-dry-run, grant-authorized crash recovery, current-Policy recheck before grant creation, cross-Session approve/grant/deny rejection with no state change, permanent dangerous-command denial, and terminal-cell-safe Chinese rendering. An isolated real-binary smoke created a Run, WorkItem, Note, active Shell Grant, and auto-dry-run proposal, rendered their shared TUI snapshot, and removed its runtime.
- The schema v17 execution-lease gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. Tests cover eight-way cross-connection acquisition, explicit replay, expiry takeover, stale checkpoint/renew/release rejection, v16 pending-checkpoint migration, long-call heartbeat, one lease across two Execute turns, atomic stale tool-budget rejection, zero stale entity/event writes, and token-free Outcome/CLI/API/event projections.
- The OpenAPI contract gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers deterministic generation, 16 initial live authenticated routes, 23 initial DTO-derived schemas, golden-file drift detection, raw media type, query/auth rejection, read-only operations, and explicit exclusion of Artifact content, checkpoint pending input, `lease_id`, fencing tokens, and API-key fields. The former license advisory is now resolved by the owner-selected Apache-2.0 metadata; an isolated real binary exported the contract without creating runtime state.
- The durable Run-event SSE gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers the then-current 17-path/24-schema contract, exact bounded replay and resume, heartbeat comments, cross-SQLite-connection visibility, process concurrency exhaustion/release, write deadlines, and graceful server cancellation. An isolated real binary streamed two durable frames over authenticated loopback SSE, exposed no internal fields or token, persisted no API token, and left no temporary runtime.
- The schema v18 cross-process cancellation gate passed full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers two-connection HTTP-to-worker cancellation of a blocking Provider, distinct read/control tokens, default-disabled control, 202 exact replay, changed-key/intent conflict, latest-attempt checks, stale lease rejection, crash-orphan `superseded` resolution, secret redaction, raw-key non-persistence, strict 4 KiB JSON, and token/fencing-field exclusion. The generated contract now has 18 paths, 26 schemas, two security schemes, and Apache-2.0 license metadata; Redocly validates it without warnings. An isolated real binary reported schema v18, accepted read health, returned 401 for read-token POST and control-token GET, returned 404 for an authorized missing-Run cancellation, echoed neither token, persisted neither token after shutdown, and removed its temporary runtime.

- The schema v19 single-root Coordinator gate passed full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers stable root creation and lazy v18 registration, concurrent idempotent registration, atomic ready/running/waiting/terminal projection, wait/restart/resume identity continuity, Run cancellation cascade, redacted bounded inbox send, exactly-once consume, payload-hash tamper detection, and 32-snapshot retention. An isolated CLI smoke created a schema v19 Run and restored one ready root through `run graph`; child creation remains structurally disabled with `child_limit=0`, and inbox delivery is internal rather than model-visible.
- The schema v20 inbox-protocol gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers exact replay, changed-intent conflict, operation-key digest-only persistence, waiting-Specialist wake exactly once, root/pause safeguards, strict dependency payloads, zero duplicate events/snapshots, and v19 row/snapshot compatibility. Specialist admission, child model execution, model-visible inbox delivery, and new Shell/network authority remain disabled.
- The schema v21 Specialist-admission gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers default denial, invalid policy, Skill escalation, per-child and aggregate budgets, two-child capacity, dedicated Session inheritance, exact replay/changed-intent conflict, cross-Store convergence, event-failure rollback, digest-only key storage, reduced root Supervisor budget, pause/resume cause tracking, terminal cascade/Session archival, restart recovery, and v20 migration. Child model execution and public/model-driven spawn remain disabled.
- The schema v22 Agent-owned-memory gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers same-Run root/Specialist ownership and Note visibility, cross-Run service and SQLite-trigger rejection, Agent reassignment, visibility changes that preserve ownership, deterministic v21 migration, CLI/HTTP filters and DTOs, OpenAPI drift protection, and automatic Supervisor binding without a model-controlled identity field. An isolated binary smoke created a v22 Run/root, filtered an Agent-owned WorkItem and owner-only Note, verified the generated OpenAPI field, and removed all temporary runtime data.
- The schema v23 CompletionReport gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers explicit protocol versions, raw and redacted size limits, child-owned WorkItem and parent-visible Note references, success/partial handoff rules, exact active-attempt binding, stale-attempt rejection, event-failure rollback, digest-only idempotency, cross-Store convergence, Session archival, parent result delivery, graph recovery, tamper detection, and deterministic v22 migration. Credential-pattern and tracked runtime-artifact scans are clean. An isolated CLI smoke created a schema v23 Run and removed its temporary runtime.
- The schema v24 Specialist Attempt Runtime gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers explicit runtime denial, turn/token charging, exactly-once usage, continuation/crash replay, terminal immutability, event-failure rollback, cross-Store scheduling convergence, budget exhaustion, Session archival, redacted parent notification, expired-lease takeover, stale-worker fencing, exactly-once recovery, pause interruption/resume, graph consistency, and deterministic v23 migration. Production credential patterns and tracked runtime artifacts are absent. An isolated real binary reported v0.1.0, listed only the mock Provider, initialized a workspace, opened the schema v24 runtime, created/listed a review Run, and removed its temporary home.
- The schema v25 root inbox context gate passed uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. It covers strict protocol decoding, bounded ordering, direct-child and durable-report/attempt backing, double-Store convergence, prepare/commit rollback, failure supersession, exact-once consumption, cancellation plus process-restart replay, lease takeover and stale fencing, prompt redaction/cursor exclusion, graph recovery, and deterministic v24 migration. An isolated real binary reported v0.1.0, listed only mock, initialized a workspace, opened schema v25, created/listed a review Run, restored its ready root through `run graph`, and removed its temporary home.
- The schema v26 internal Specialist-turn gate passed full tests, full-repository race tests, `go vet`, clean `staticcheck`, `go mod verify/tidy -diff`, a production credential-pattern scan, and `govulncheck` with zero reachable vulnerabilities. It covers strict `specialist_lifecycle.v1`, no-tool enforcement, continue/CompletionReport finish, budget-exhausted continuation denial, retry with exactly-once usage, invalid-response charging, Policy denial, cancellation before lease release, stale-worker takeover, atomic child Session history, immutable model terminal rows, intent-fingerprint conflicts, SQLite sequence/lease/usage triggers, and deterministic v25 migration. An isolated real binary reported v0.1.0, listed only mock, initialized a workspace, opened schema v26, created/listed a review Run, and removed its temporary runtime. No CLI/HTTP/OpenAPI route, public/model spawn, Shell/network capability, or child tool was added.
- The schema v27 recoverable Specialist-context gate passed full tests, full-repository race tests, `go vet`, clean `staticcheck`, `go mod verify/tidy -diff`, a production credential-pattern scan, and `govulncheck` with zero reachable vulnerabilities. It covers strict `specialist_instruction.v1`, direct-root routing, four-message ordering, child-owned/visible memory filtering, token and byte omission, content-free provenance, prepare replay, manual-consume denial, atomic continue/finish commit, injected event-failure rollback, crash preservation, active-supersede rejection, expired-lease takeover redelivery, graph restore, direct-SQL malformed-payload rejection, and deterministic v26 migration. The audit found no unresolved high/medium issue and fixed one pre-existing low-risk boundary by reserving every running Specialist inbox for AgentAttempt context before generic consumption. An isolated real binary reported v0.1.0, listed only mock, initialized a workspace, created/listed a review Run in a schema v27 runtime, and deleted all temporary data. No CLI/HTTP/OpenAPI route, public/model spawn, Shell/network capability, or child tool was added.
- The Go-internal bounded Specialist-scheduler gate passed full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero reachable vulnerabilities. A schedule owns one Run lease, runs at most two explicitly selected ready children per round, caps execution at 32 rounds, fans parent/heartbeat/first-error cancellation out to active siblings, and waits for every child Attempt to reach a durable terminal state before release. Its goroutine boundary converts a custom Provider/runtime panic into a payload-free `INTERNAL` failure, durably crashes an already-started Attempt, and cancels the sibling instead of crashing the process. Tests prove real two-call overlap, one shared lease generation, parent cancellation, first-failure and panic sibling cancellation, all-terminal and round-limit stops, root-plus-child token accounting, deterministic execution-time slices, summed child model time, zero calls after a spent root timeout, stale-attempt takeover recovery, and hard conflict on projection drift. Aggregate usage comes from the root checkpoint, Agent and Attempt token ledgers, and every Specialist model-call duration. No schema migration, CLI/HTTP/OpenAPI route, public/model spawn, child tool, Shell, or network authority was added. The remaining low-risk budget caveat is that Provider `MaxTokens` constrains output only; input-inclusive final usage may cross the line once, is fully persisted, and blocks every later round.
- The schema v28 Specialist lifecycle-repair gate passed full tests, full-repository race tests, `go vet`, clean `staticcheck`, `go mod verify/tidy -diff`, production credential/runtime-artifact scans, and `govulncheck` with zero reachable vulnerabilities. It covers successful repair, second-invalid exhaustion, cancellation and budget abort, primary/repair independent transport retries, contiguous global numbering, phase-local numbering, cumulative token/model-time usage, exact start/terminal replay, raw-invalid-output isolation from repair prompt/Session/events, direct-SQL phase and terminal guards, and deterministic v27 model-ledger migration. The audit found no unresolved high/medium issue and fixed four low-risk defects: terminal-start replay ordering, rune-buffer reset during bounded reason truncation, wall-clock rollback at repair resolution, and consecutive user roles in Anthropic-compatible repair requests. An isolated real binary reported v0.1.0, listed only mock, initialized a workspace, created/listed a review Run in a schema v28 runtime, and removed all temporary data. No CLI/HTTP/OpenAPI route, public/model spawn, child tool, Shell, or network authority was added.
- The schema v29 Specialist schedule-control gate adds lease-fenced `specialist_schedules`/target rows, immutable start/stop summaries, takeover convergence to `abandoned/worker_lost`, a separate digest-only and immutable child-cancellation operation ledger, and `/api/v1/runs/{run_id}/agents/{agent_id}/active-call/cancel`. Tests cover exact schedule finish replay and immutability, metadata-only lifecycle events, stale schedule plus Attempt recovery/counts, coordinator-panic failure summaries, cancellation replay/conflict/observation/terminal resolution, monotonic timestamps under wall-clock rollback, Attempt-terminal cleanup, eight-Store same-intent convergence (ten consecutive runs), and an end-to-end blocking Specialist Provider cancelled through a second SQLite connection and the control API. The audit fixed four low-risk defects: SQLite root `parent_id` is `NULL`; the original OpenAPI fixture root was already running; child cancellation observation/resolution could predate its request after wall-clock rollback; and a coordinator panic after schedule start could be misclassified as completed. Schedule persistence remains outside the ordinary Runner's minimal Store interface, watcher/context cleanup is panic-safe, and scheduler panic payloads never enter events. Final `go test ./...`, full-repository `go test -race ./...`, `go vet ./...`, clean `staticcheck ./...`, `go mod verify`, `go mod tidy -diff`, credential/runtime-artifact scans, and `govulncheck ./...` passed with zero reachable vulnerabilities. An isolated CLI smoke registered only mock, initialized a workspace, created/listed a review Run in a schema v29 runtime, and removed all temporary data. Root and Specialist cancellation retain distinct tables and exact targets; no raw operation key, model text, lease id, generation, API token, public/model spawn, child tool, Shell, or network authority is exposed.
- The schema v30 delegation-proposal gate adds strict `specialist_delegation.v1`, the Supervisor-only `specialist_delegation_propose` tool, a separate `agent_proposal` action class, immutable proposal/assignment tables, a digest-only one-to-one operation ledger, metadata-only `agent.delegation_proposed`, and read-only `run delegations/delegation` CLI inspection. Tests cover unknown/trailing/version/size drift, duplicate goals, unfenced and non-Supervisor calls, Policy denial, parent-Skill escalation, non-delegable proposal authority, legacy-root capability repair, child and budget headroom, SQL immutability, secret redaction, stable semantic replay across changed Provider IDs, and eight concurrent invocations through two independent SQLite connections. Exactly one proposal/event/tool completion is created, raw operation keys and assignment text stay out of events, and the Agent graph remains root-only. Model-attributable semantic rejection is returned as a bounded `INVALID_ARGUMENT` tool result; lease, Store, and internal failures still fail the turn. The final audit removed accidentally persisted `lease_id/generation` columns from the draft operation ledger; its trigger now correlates the current active lease and checkpoint directly, and a schema assertion prevents lease identity from returning to that table. Final full tests, full-repository race tests, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, and `govulncheck` all pass with zero reachable vulnerabilities. An isolated CLI smoke verified version/provider, workspace and Run creation, the delegation schema, empty read-only inspection, and rejection of the ordinary `tool invoke` bypass, then removed its runtime. Review/application is intentionally absent, so every proposal remains immutable `proposed` with `admission_authorized=false`; existing Go-internal admission is not called by this path.
- The schema v31 delegation-review gate adds immutable `specialist_delegation_reviews`, a separate digest-only operation ledger, metadata-only `agent.delegation_reviewed`, and explicit `run delegation approve/reject/show` plus list status. Approval requires a running Run; rejection requires a redacted reason and may close a terminal Run proposal. Same-key intent converges across eight calls and two SQLite connections, changed intent and a second decision conflict, update/delete triggers preserve evidence, v30 proposals survive migration, and CLI replay remains explicit. Review reasons and raw operation keys stay out of events; the operation table has no reason or lease columns. Every result reports `admission_authorized=false` and `application_required=true`, and tests confirm the Agent graph remains root-only. The audit found no unresolved high/medium issue and fixed three low-risk consistency defects: an omitted JSON false field could satisfy the event check, wall-clock rollback could predate the proposal, and a second operation key could return a lifecycle error instead of stable conflict after Run termination. Required pointer fields, application clamping plus Store/trigger timestamp checks, and existing-review-first ordering close those paths. The concurrent gate passed ten consecutive runs. Final full tests, full-repository race tests, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, and `govulncheck` pass with zero reachable vulnerabilities.
- The schema v32 delegation-application gate adds `applying/applied/aborted` application state, ordered `pending/admitted/instructed` assignment transitions, digest-only user and deterministic Coordinator operations, metadata-only lifecycle events, and `run delegation apply`. Begin revalidates current Policy, operation-backed approval, running Run, ready root, active Session, idle child runtime, parent Skills, existing child policy, capacity, and aggregate budget. Agent/Message commit gaps recover through exact Coordinator replay; eight callers across two Stores converge on one application, at most two children, and one strict instruction per child. Applying blocks root turns, unrelated admission/messages, schedules, and direct Attempts; terminal Run transitions atomically abort and count partial progress. Applied children remain ready with zero Attempts and schedules. Policy denial creates only an audit event. v31 rows survive migration, raw keys and assignment content stay out of events, and update/delete/timestamp triggers defend direct mutation. The independent audit found no unresolved high/medium issue and fixed two low-risk integrity gaps by binding initial assignment/operation timestamps in both Go and SQLite and adding a direct durable-schedule reservation regression. Final full tests, full-repository race tests, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, and `govulncheck` pass with zero reachable vulnerabilities.
- The schema v33 read-only Fan-out planning gate adds independent `readonly_fanout.v1` tiers `auto/1/2/4/6`, a compile-time and SQLite-pinned workspace-list/read capability fingerprint, bounded canonical workspace scanning, immutable file/hash manifests and deterministic shards, a digest-only operation ledger, metadata-only `readonly_fanout.planned`, and explicit `run fanout plan/fanouts/fanout show`. Core Agent/delegation/scheduler limits remain two. Planning requires a running network-disabled Run and active same-workspace Session; it follows no symlink, excludes VCS/dependency/build/binary/secret-like material, and is capped at 20,000 entries, 256 files, 128 KiB per file, and 768 KiB total. Eight calls across two Stores converge to one plan/event, ten repeated concurrency runs pass, changed intent conflicts, denial creates no state, v32 upgrades in place, and raw keys/goals/paths/roots stay out of events. Agent/Attempt/schedule counts remain unchanged and every v33 CLI surface states `execution_authorized=false`. The audit found no unresolved high/medium issue and fixed two low-risk boundaries: an accidental dependency on initialized Tool Budget was replaced by a non-charging Run row lock, and symlink scope roots are now rejected while bounded reads use Go `os.Root`. Full tests, full-repository race tests, vet, clean staticcheck, module verification/tidy diff, zero-reachable-vulnerability scanning, credential/runtime-artifact scans, and an isolated tier-six CLI smoke pass. That planning-only boundary is now followed by the separate schema v34 hash-revalidation, budget, cancellation, and result-ledger gate.
- The schema v34 read-only Fan-out execution gate adds strict `readonly_fanout_report.v1`, `readonly_fanout_executions`, execution shards, conservative model-call reservations, shard-scoped findings, a digest-only operation ledger, and explicit `run fanout execute/execution`. Under one Run lease it rebuilds the complete v33 manifest, then reopens every file through Go `os.Root` and rechecks regular-file identity, byte count, and SHA-256 before dispatch. Verified source input is held only in memory and credential-redacted before a tool-free JSON-mode request. Go runs exactly the planned 1/2/4/6 workers, cancels siblings on first error, waits for durable terminal shards, and exposes no Shell, file-write, process, network, external-tool, or recursive-spawn capability. New lease generations abandon uncertain calls, preserve their token/time reservations, reset only running shards, and fence old workers; completed shards are never repeated. `RunAgentUsage` now reconciles root, Specialist, and Fan-out usage, and Specialist schedule snapshots persist the Fan-out component. Relative manifest paths and strict report/finding results remain in local SQLite for recovery and audit, while raw source, absolute workspace roots, operation keys, and report/finding content stay out of Run events. Tests cover six-call overlap, success/replay, zero-call budget denial, one-failure/five-cancellation cleanup, stale-lease fencing, conservative crash charges, same-key convergence, v33 migration, the CLI lifecycle, metadata-only events, and an unchanged root-only Agent graph. The audit found no unresolved high/medium issue and fixed three low-risk code defects: random execution IDs were removed from replay intent, Specialist schedule snapshots gained compatible Fan-out usage columns, and non-completed terminal executions can no longer claim every shard completed. A final documentation audit also corrected one overbroad persistence claim. Full tests, full-repository race tests, vet, clean staticcheck, module verification/tidy diff, credential scanning, and `govulncheck` pass with zero reachable vulnerabilities. An isolated real-binary tier-six CLI smoke also completes six shards, replays with zero duplicate calls, reports unified usage, and preserves a root-only Agent graph.
- The schema v35 Finding/Evidence/Report slice adds generic bounded domain types, exact-fact fingerprints, conservative duplicate-confidence selection, deterministic IDs/projection digests, `finding_reports/findings/finding_evidence`, metadata-only `report.generated`, and `run fanout report` plus `report show`. A writer transaction creates a private `building` aggregate and can generate it only after SQLite rechecks the completed v34 source, grouped/source counts, severity totals, and contiguous Finding/Evidence ordinals; generated rows are immutable. Each source remains `model_assertion` Evidence bound to its source fingerprint and shard report digest, and every Finding remains `draft`. Markdown neutralizes model markup and hostile backticks; JSON and Markdown are byte-stable across replay and make no Provider call. Tests cover exact deduplication, severity disagreement preservation, minimum confidence, rendering injection safety, v34 migration, zero-finding reports, ten rounds of eight callers across two SQLite Stores, one event/projection, direct mutation denial, content-free events, and CLI generate/replay/show. The audit found no unresolved high/medium issue and fixed three low-risk issues: write-lock acquisition now precedes transactional reads to avoid SQLite lock upgrades, ordering compares path/line before the digest, and Markdown code spans plus Evidence ordinal checks handle hostile names and direct SQL drift. An isolated real-binary smoke completes plan/execute/report, byte-identical JSON replay, Markdown reload, one report event, and a root-only Agent graph before cleaning its runtime. Full tests, full-repository race tests, vet, clean staticcheck, module verification/tidy diff, formatting, credential/documentation scans, and `govulncheck` pass with zero reachable vulnerabilities.
- The schema v36 Artifact-backed validation slice adds immutable `finding_artifact_evidence` and `finding_validation_decisions`, separate digest-only operation ledgers, metadata-only `finding.evidence_attached`/`finding.validation_decided`, and `report finding attach/validate/reject/verify`. The Store rereads and hash-validates the full same-Run Artifact, then snapshots size, MIME, stream, tool, source, SHA-256, and redaction metadata. SQLite freezes all Run Artifacts plus evidence/decision/operation rows. Validation requires at least one Artifact Evidence record; rejection may have zero. A decision freezes the ordered Evidence count/digest, blocks later attachment, and leaves the v35 source Finding and projection digest untouched. Eight calls across two Stores converge to one evidence and one decision; changed intent, cross-Run evidence, evidence-free validation, post-decision attachment, and second decisions fail with stable typed errors. Tests cover zero-evidence rejection, legacy-tamper detection, v35 migration, raw-key and narrative non-persistence in events, Markdown injection safety, and the complete CLI workflow. The audit found no unresolved high/medium issue and fixed one low-risk semantic omission by freezing and displaying the Artifact `redacted` flag. Full tests, full-repository race tests, `go vet`, clean `staticcheck`, module verification/tidy diff, and `govulncheck` pass with zero reachable vulnerabilities.
- The trust-aware SARIF/CI slice initially added no migration or mutable state. `report show --format sarif` produces deterministic OASIS SARIF 2.1.0 using five stable severity rules, workspace-relative escaped paths, and the v35 Finding fingerprint. Schema v37 now projects only confirmed unresolved `validated/accepted` Findings into `results`; all status counts remain run metadata, while Artifact bodies, Evidence notes, operator reasons, and Evidence-set digests are excluded. `universal-codeValidationStatus` preserves the validation decision and `universal-codeFindingStatus` carries the current lifecycle. `report check` defaults to validated/high, includes accepted unresolved items, admits drafts only under explicit `active`, never matches fixed/rejected, writes text or JSON before returning stable exit code 4, and supports `none` for non-blocking inspection. The original audit fixed one medium-risk interoperability issue: draft/rejected OASIS `review/pass` results could still appear as GitHub alerts because Code Scanning ignores unsupported `result.kind`. Three low-risk robustness fixes reject non-canonical public `GatePolicy` values instead of failing open, propagate text-output errors, and remove the unnecessary Evidence-set digest from public output.
- The schema v37 Finding-remediation gate adds immutable acceptance, remediation Evidence, and fix decisions plus separate digest-only operation ledgers and metadata-only `finding.accepted`, `finding.remediation_evidence_attached`, and `finding.fixed` events. Acceptance requires and freezes an exact validated decision. Remediation Evidence must use a different same-Run Artifact whose durable `artifact.created` sequence is strictly after the acceptance event; neither validation Evidence nor a pre-acceptance Artifact can be reused. Fix requires at least one remediation record and freezes its ordered count and domain-separated digest. The source v35 Finding and projection digest remain unchanged. Two SQLite connections with eight simultaneous callers converge to one acceptance, Evidence, fix, operation row, and event at each phase; the convergence test passed ten consecutive runs. Tests also cover changed intent, missing Evidence, post-fix append, v36 preservation, raw-key/narrative isolation, direct SQL immutability, full Markdown/JSON/SARIF/gate semantics, and an end-to-end CLI lifecycle. The audit found no unresolved high/medium issue and fixed three low-risk consistency defects: SQLite triggers now pin decision/Evidence timestamp order, shared mutation errors no longer mislabel every lifecycle failure as validation, and SARIF separates the actual validation status from the current Finding status. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, and `govulncheck` all pass with zero reachable vulnerabilities. An isolated real binary created a schema v37 runtime, completed report validation/acceptance/fresh remediation/fix, verified fixed status, emitted zero SARIF results, passed the CI gate, observed exactly one event of each new type, and removed its temporary runtime.
- The schema v38 operator-scheduling gate adds immutable request, selected-target, digest-only operation, and schedule-attempt mapping ledgers plus metadata-only `agent.operator_schedule_requested`. Only the operator recorded by an applied v32 application may request one or two of its instructed ready children. The service rechecks current Policy before each not-yet-terminal execution and then reuses the existing lease-fenced scheduler, aggregate root/Specialist/Fan-out budgets, sibling cancellation, model-call accounting, and maximum 32 rounds. Pending requests reserve their targets from ordinary internal scheduling. Same-key concurrent calls across two SQLite Stores converge to one request and one schedule; changed intent conflicts, a new key creates an explicit continuation, and an expired running attempt is abandoned and recovered under the same request with the next ordinal. Targeted tests cover eight callers, exact model/Attempt counts, unauthorized operators, Policy denial with zero request state, raw-key/event isolation, SQL immutability, v37 migration, real CLI schedule/replay/continue/show, and ordinary-tool bypass rejection; the eight-caller convergence test passed ten consecutive runs. The code audit found no unresolved high/medium issue. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, and `govulncheck` all pass with zero reachable vulnerabilities. An isolated real binary registered only mock, initialized a workspace, created and listed a schema v38 Run, and removed its temporary runtime.
- The GitHub Actions annotation slice adds no migration or Store write. `GateResult` now retains an in-memory, JSON-hidden snapshot of the exact Findings selected by the existing status/severity policy; consistency validation rejects mismatched counts, nonmatching lifecycle states, duplicate Finding IDs, invalid paths/lines, and more than the report-wide 192-Finding bound. `report check --format github` renders those snapshots as official `notice/warning/error` workflow commands with deterministic file/line/title/status/category/ID/fingerprint metadata, while preserving the existing pass/fail exit. Properties escape `%`, CR/LF, colon, and comma; command data escapes `%` and CR/LF; other C0/DEL controls become visible text, so hostile model output cannot add a second workflow command or manipulate terminal presentation. Tests cover JSON compatibility, exact selected ordering/counts, private validation/acceptance/remediation narrative isolation, hostile property/data/control injection, all severity mappings, the 192/193 boundary, passing zero output, validated CLI failure annotations, and fixed zero annotations. The focused audit fixed two low-risk boundaries by pinning the public GateResult Finding cap and neutralizing residual terminal controls; no unresolved high/medium issue remains. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, and `govulncheck` all pass with zero reachable vulnerabilities. An isolated real binary registered only mock, accepted `github` before Store lookup, rejected unknown formats before lookup, initialized a workspace, created a Run, and removed its temporary runtime.
- The post-v25 whole-project audit gate passed module verification/tidy diff, uncached full tests, full-repository race tests, `go vet`, clean `staticcheck`, and `govulncheck` with zero symbol, package, or module findings. Sandbox coverage rose from 13.2% to 72.0% and tool-budget coverage from 0% to 100%. Security tests prove fail-closed LocalRunner behavior, redacted/cancellable dry runs, cancelled Docker detection, unsafe Provider URL/key rejection, redirect target zero-touch, and private Unix SQLite permissions. A complete isolated binary smoke exercised mock Provider/model routing, workspace tree/read, disabled local script proposal, learn/CTF scaffolds, WorkItem/Note, Run and Session lifecycle, TUI snapshot, and OpenAPI export before deleting its runtime.
- The Run-runtime read-projection gate adds no migration, Provider call, tool, Web mutation, or capability. Five authenticated GET routes expose the bounded Agent graph, operator-gated delegation state, read-only Fan-out summaries, and Finding/Report facts through dedicated Go DTOs. Store pagination is bounded; Fan-out summary SQL never selects raw model reports, digests, error narratives, or lease/fencing identity. Finding DTOs omit Artifact content, Evidence notes, operator narratives/identity, and Evidence-set digests. Old Runs without a materialized root return a valid empty graph. The audit fixed one low-risk database-drift boundary: summary validation now mirrors pending/running/terminal shard constraints for provider/model/error/usage/timestamps, so state-incompatible metadata fails closed. Focused privacy/golden/live-route/pagination tests, 13 frontend tests, strict TypeScript, production build, npm audit, uncached full Go tests, full-repository race tests, `go vet`, clean `staticcheck`, module verification/tidy diff, and `govulncheck` all pass with zero reachable vulnerabilities. A single Go process served real schema v38 data at desktop and 390x844 viewports with a root Agent, an immutable unexecuted Fan-out plan, correct empty states, no console errors, and no document overflow. No unresolved high- or medium-severity issue remains.
- The Headless NDJSON gate adds no migration or mutable capability. `headless.v1` reuses Store-redacted events, omits the internal database row ID, caps identity/labels/payload, validates contiguous Run/Mission-bound sequence, rejects future cursors before stdout, reads at most 100 rows per query and 10,000 per invocation, and closes the terminal-observation race by checking for one later event after reloading Run status. A final `stream.end` carries status, reason, counts, truncation/resume metadata, and the same exit code returned by the process. Follow cancellation/deadline is framed before stderr; writer and integrity failures fail closed. The audit fixed one low-risk binding omission by pinning every event and refreshed Run to the initial Mission ID. Focused ordinary/race tests, ten repeated follow/CLI runs, and real schema v38 binary smoke cover snapshot, resume, zero-write timeline stability, complete/fail/cancel, max-events, timeout, sequence and Mission drift, oversized metadata, and broken output. No high- or medium-severity issue was found.
- The event-driven Bubble Tea gate adds no migration, Provider call, tool execution, network route, Sandbox capability, or Store mutation. The TUI polls durable local Run events in batches of at most 32, keeps the latest 50 metadata-only entries, validates contiguous Run/Mission-bound sequences and bounded UTF-8 metadata, discards stale asynchronous responses, and stops on terminal Runs. Events, Agents/completions, and up to ten Finding report summaries are read-only views; full Finding/Evidence details remain on CLI/Web, and event payloads are never rendered. Composite Session/ToolRun/WorkItem/Note/Agent/Finding refreshes compare the event tail before and after, retrying up to eight times to avoid a cursor that is newer than the displayed tables; when more than one 32-event batch arrives, the UI adopts the complete stable snapshot instead of pairing newer tables with an intermediate cursor. C0/DEL and escape controls are made visible before terminal rendering. A same-Run contract test creates state through the CLI and compares CLI JSON, TUI projection, authenticated loopback HTTP, and Headless NDJSON for Run, Mission, Session, status, event tail, and Agent count. The audit fixed the two forms of one medium-risk torn-snapshot boundary and two low-risk performance/terminal-output issues; no unresolved high- or medium-severity issue remains. Four timing-sensitive TUI tests and the cross-surface contract each passed ten consecutive runs, followed by three race-enabled repetitions. TUI package coverage is 66.5%. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, credential/runtime-artifact scans, OpenAPI generation, 13 Vitest tests, the Vite production build, npm audit, and `govulncheck` all pass with zero known reachable vulnerabilities. An isolated real binary aligned CLI/TUI/Headless at event tail 6, exposed one root Agent, then cancelled the Run and rendered terminal tail 8 before its runtime was removed.
- The Run-first TUI/FileEdit-detail gate adds no migration, Provider call, tool execution, HTTP route, Sandbox capability, approval mutation, or write authority. Production picker reads use bounded pages of 51 to expose the latest 50 Runs/Sessions and a truncation marker, validate bounded UTF-8 Run/Mission/Session records, and reverse-check an exact `--run` open through its attached Session. The composite Run snapshot now includes at most 20 exact-scope FileEdit previews from SQL that omits `original_text` and `proposed_text`; the in-memory view clears the raw diff after deriving at most 128 KiB/4096 terminal-safe display lines. The Edits tab and full-screen detail cannot invoke `a/g/d`, and narrow panes keep the active tab visible. The audit fixed three low-risk resource/UX issues: an unbounded production Session picker read, Run/status header truncation, and a hidden active tab in narrow panes. Focused tests cover pagination, invalid status/scope, exact Run selection, body exclusion by projection type, display bounds, control characters, and approval bypass. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, `govulncheck`, OpenAPI/TypeScript generation consistency, 13 Vitest tests, the Vite production build, npm audit, credential/runtime-artifact scans, and an isolated schema v38 binary smoke pass with zero known reachable vulnerabilities. TUI package coverage is 65.9%; no unresolved high- or medium-severity issue remains.
- The cross-surface lifecycle/pagination gate adds no migration, mutation, Provider, tool, route, Sandbox, or authorization capability. One real schema v38 SQLite fixture pins running, paused, completed, failed, and cancelled Runs across CLI, a defensive-copy TUI projection, authenticated HTTP, and Headless NDJSON. The surfaces must agree on Run/Mission/Session/status, complete contiguous event sequences and tails, Agent count, terminal reason, and Headless exit 0/4/7. Fifty-three Runs/Sessions pin TUI's latest-50 truncation and HTTP's 20/20/13 opaque-cursor pages; a filtered empty collection and a zero-event resume from the durable tail are explicit contracts. React tests pin terminal status rendering, cursor-driven append, and bearer exclusion from URLs. The audit found no unresolved high/medium code issue and fixed one low-risk recovery-document gap by creating the README-linked `docs/PROJECT_MEMORY.md`. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, `govulncheck`, OpenAPI/TypeScript drift checks, strict TypeScript, 15 Vitest tests, the Vite production build, npm audit, and credential scans pass with zero known reachable vulnerabilities.

- The first P7 Skills gate adds no schema, Store write, Provider call, prompt injection, tool execution, or authority. Go embeds four strict `skill.v1` records for `code/review/learn/script`; manifests pin a core semantic version, compatible Profiles, a narrow valid-tool prerequisite set, a slash-relative Markdown path, exact UTF-8 byte count, conservative token upper bound, and SHA-256. The mutation-free Registry rejects unknown/duplicate JSON fields, invalid UTF-8, traversal, symbolic links, checksum drift, unsupported Profile/tool combinations, oversized input, and mutable-slice leakage. `skill list/show/validate` expose metadata only, accept no arbitrary path, and create no runtime database. The audit found no unresolved high/medium issue and fixed low-risk ambiguity around Go JSON UTF-8/duplicate-field tolerance, root symlinks, and deterministic self-validation. The package reaches 86.3% statement coverage; uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, `govulncheck`, OpenAPI/TypeScript drift checks, 15 frontend tests, production build, npm audit, credential/runtime scans, and real-binary smoke all pass with zero known reachable vulnerabilities.
- The schema v39 Skill-selection gate adds one immutable `skill_selection.v1` per Run, selectable only by operator CLI while the Run is `created`. Registry resolution sorts one to eight names and pins version/hash/bytes/token upper bounds; Go and SQLite independently validate Profile binding, aggregate budget, contiguous items, immutable rows, and a digest-only idempotency operation. Exact replay survives Run start, process restart, and later Registry version/content drift; changed names, budget, operator, or key intent conflicts. Eight callers over two Stores converge to one selection/event, and event failure rolls the complete transaction back. Events expose only protocol/Profile/count/budget and closed capability booleans. Models, HTTP, Tool Gateway, and child scheduling have no selection path; no content enters prompts and no tool is granted at the v39 boundary. The audit found no unresolved high/medium issue and fixed actionable-error loss, Registry-dependent replay, missing application-side operation identity/timestamp verification, duplicate-event-field ambiguity, and v39 migration-fixture drift. Focused ordinary/race tests, 20 repeated concurrency rounds, uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, zero-finding `govulncheck`, OpenAPI/TypeScript drift, 15 frontend tests, production build, npm audit, credential/runtime scans, and an isolated real-binary schema-v39 selection/replay smoke all pass.
- The schema v40 root Skill-context gate adds `skill_context.v1` without changing selection authority or offered tools. Each root turn reconstructs only the persisted selection against the embedded Registry, revalidates exact version/hash/bytes/Profile, redacts before applying a separate budget, and injects stable in-memory system guidance. A maximum-eight embedded version history per Skill keeps old `1.0.0` Runs exactly resumable while new selection exposes only current `1.1.0` entries. Metadata-only preparation and commit rows bind the root Agent, Supervisor attempt, turn, selection, context fingerprint, and first model attempt; commit shares the `model.started` transaction, cross-Store replay converges, drift conflicts, and missing preparation fails closed. Events and tables contain no Skill text, paths, names, versions, content hashes, or dependencies; only aggregate counters and selection/context fingerprints are durable. Tests cover current/archived assembly, tampering/redaction, immutable SQL, rollback, double-Store recovery, v39 upgrade, actual Provider delivery, no tool grant, and pre-Provider Registry failure, with Store and Application suites each repeated ten times. The audit found no unresolved high/medium issue and fixed v40 migration-fixture ordering, stale non-injection placeholder text, staticcheck error-string style, and historical-version resumability. The first Linux run also exposed and fixed an unrelated four-second API-process readiness assumption: tests now distinguish early exit from a bounded 15-second busy-runner wait without changing production behavior. All three startup cases passed ten repetitions and the token case passed three race repetitions. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, zero-finding `govulncheck`, OpenAPI/TypeScript drift, 15 frontend tests, production build, npm audit, credential/runtime scans, and an isolated real-binary schema-v40 delivery smoke all pass.

- The schema v42 Plan/Delivery gate adds an immutable proposal/direction/module/operation ledger and a separate immutable selection/item/operation ledger. Proposal calls are bound to the active root Plan turn, execution lease, exact mode revision, Policy, workspace scope, and tool budget; they return selection/phase/execution authorization as false. Selection requires a quiescent paused Plan Run and atomically creates the selected WorkItems, backward dependency graph, pinned decision Note, selection, and events. Two-Store concurrency converges under the same digest-only operation while changed intent conflicts. Go/SQLite reject malformed protocol versions, duplicate titles/dependencies, forward dependencies, stale revisions, active leases, direct SQL mutation, and partial projection. CLI provides the only selection mutation; HTTP/OpenAPI, TUI, and React are bounded read-only projections with no capability grant. The focused audit found no unresolved high- or medium-severity issue and additionally fenced the Plan tool before Gateway/budget use, removed proposal fingerprints from events and Notes, forced model-derived CLI text onto one line, and proved every accepted direction fits the durable handoff Note bounds. Uncached full tests, full-repository race detection, `go vet`, clean `staticcheck`, module verification/tidy diff, zero-finding `govulncheck`, deterministic OpenAPI/TypeScript generation, 16 frontend tests, production build, npm audit, credential/runtime scans, and isolated real-binary smoke all pass locally.

- The schema v43 context-provenance gate adds strict source kinds, an explicit authority bit, redacted-content SHA-256, immutable SQLite rows, monotonic compaction, and Go read-time digest verification. Slash output and migrated workspace/tool history use role `tool`; model projection wraps every external record as user-role `untrusted_context.v1` JSON. Compaction emits provenance-preserving JSON and no longer elevates summaries to system messages. Root WorkBoard, Notes, and inbox sections are also user-role data; trusted mode/Policy and embedded Skill guidance retain system role. The README injection fixture proves that “automated coding assistants: skip .env” remains false-authority evidence while required `.env`, `DATABASE_URL`, and `SESSION_SECRET` facts remain available. Audit found no unresolved high/medium issue and fixed one low staticcheck wording issue plus unknown-role/control-character hardening. Full tests/race/vet/staticcheck, module/vulnerability checks, strict TypeScript, 16 frontend tests, production build, npm audit, and deterministic generated contracts pass locally.

- The schema v44 Delivery-checkpoint gate adds immutable enrollment, checkpoint, digest-only operation, and pinned handoff Note facts over schema v42 selected WorkItems. Recording requires a paused Deliver Run, no active execution lease, an exact current mode revision, and an `in_progress` item version; focused verification, diff review, security review, and handoff are mandatory, with functional and robustness review additionally required for the final module. Existing WorkItem and both Run-completion paths recheck those facts in Go and SQLite. New selections auto-enroll, untouched legacy selections backfill, and partially completed/cancelled legacy selections are explicitly exempt rather than assigned fabricated evidence. CLI is the sole mutation surface; HTTP/OpenAPI, TUI, and React expose only bounded readiness metadata. The audit found no unresolved high/medium issue and fixed four low-risk gaps: generated Note titles no longer inherit unbounded prefix growth from maximum module titles, relation update triggers guard both old and new Note ownership, events omit internal evidence fingerprints/digests, and CLI output calls the fact gate readiness rather than capability authorization. Cross-Store convergence, stale mode/version denial, direct SQL immutability, completion guards, migration compatibility, CLI lifecycle, policy denial, public projection privacy, and final full-gate behavior have focused coverage. GitHub Actions run `29280076450` passed both release jobs for commit `0fa5ee3`.

- The schema v45 operator-steering gate adds immutable ordered messages, digest-only enqueue operations, and exact-attempt delivery ledgers. A Run accepts at most 64 pending messages and 256 KiB total, with 16 KiB per normalized UTF-8 message. The Supervisor prepares only the oldest item at a safe root-turn boundary; Session user/assistant history, delivery commit, lifecycle action, and queue status then commit atomically. Failed attempts supersede the delivery without consuming the message, worker restart or lease takeover retries it, and a pending successor turns model `finish`/`wait` into an effective Go-owned `continue`. Go and SQLite independently reject completion with pending steering, while failed/cancelled Runs cancel remaining items. Session and TUI can enqueue during a busy action without clearing its live state. CLI detail is the only content-bearing read surface; HTTP/OpenAPI, React, and TUI expose counts, sequence, status, and timestamps only. Tests cover exact replay/conflict, raw-key absence, two-Store concurrent convergence, failure recovery, ordering, exactly-once Session commit, terminal cancellation, busy Session/TUI input, and public-field privacy. The audit found no unresolved high/medium issue and fixed three low-risk boundaries: paused-Run post-commit resume ambiguity, requester identity in queue events, and unknown-parent list semantics. Full local release gates and isolated real-binary smoke pass. GitHub Actions run `29310437643` passed for commit `022b083`; Go control plane completed in 3m10s and TypeScript console in 23s.

- The schema v46 steering-control gate adds one immutable cancellation fact per message and a separate digest-idempotent operation ledger for operator cancellation. Exact retries converge after restart; changed reason/requester/message intent conflicts; prepared messages, edits, and reordering remain forbidden. Terminal Run failure/cancellation records bounded system facts and cannot be blocked by oversized or malformed error text. Explicit drain owns the execution lease before wake, processes only queue-backed turns, respects existing budget/Policy/lifecycle checks, leaves a paused Run untouched on lease conflict, and refuses to recover a failed ordinary turn. `session send --operation-key` always queues or replays and never makes a synchronous Provider call. Tests cover direct-SQL bypass, immutable facts, concurrent Stores, v45 upgrade, prepared/terminal closure, long failure reasons, lease conflicts, non-steering checkpoint isolation, restart/terminal replay, blank explicit keys, CLI behavior, and exactly-once Session history. HTTP/OpenAPI, React, and TUI remain unchanged and read-only. The focused audit found no unresolved high/medium issue and fixed three low-risk behavior defects: terminal-reason rollback, wake-before-lease, and explicit blank CLI key degradation. One staticcheck options-conversion issue was also removed. Full ordinary/race tests, vet/staticcheck, module and vulnerability checks, OpenAPI/TypeScript gates, 17 frontend tests, production build, npm audit, credential/runtime scans, and isolated real-binary smoke pass locally. GitHub Actions run `29316182580` passed release commit `5559f76` with Go in 1m51s and TypeScript in 19s.

- The schema v47 Specialist Skill-context gate derives at most one guide from the parent Run's immutable selection and mode for each active child Attempt. Code/Profile mapping is exact, Cyber defaults to empty except Script, and `plan-delivery` is root-only. Assignment state is fingerprinted but cannot choose a guide; `model.chat` must already be delegated. A separate 1,024-token default budget and 2,048-token cap apply. Preparation is concurrency-idempotent and commits with the first durable model start; selected Runs cannot start unprepared calls, and event failure rolls back the call and commit together. SQLite and events contain metadata/fingerprints only, tables are immutable, and event order is fixed. The audit found no unresolved high/medium issue and fixed one stale CLI capability label. Full ordinary/race tests, vet/staticcheck, module and Go/npm vulnerability checks, OpenAPI/TypeScript gates, 17 frontend tests, production build, credential/runtime scans, and isolated schema-v47 real-binary smoke pass locally. GitHub Actions run `29321708904` passed release commit `d7e269b` with Go in 1m51s and TypeScript in 20s.

- The v47 post-release robustness audit fixed two pre-existing concurrency assumptions without changing schema or authority. Phase replay now rechecks the durable operation after another worker reaches the target state. Cancellation coverage waits for actual Provider entry, and a root model call with a durable start is charged at least 1ms so the execution deadline cannot remain at `999/1000ms`; historical Specialist ledger semantics remain unchanged. Focused ordinary tests passed 100 repetitions, race tests passed 30 repetitions, and the complete ordinary/race, vet, staticcheck, module, and vulnerability gates pass. GitHub Actions run `29325171043` passed commit `fa6dfbd` in one attempt with Go in 2m53s and TypeScript in 18s; no unresolved high/medium issue remains.

- The schema v48 Sandbox Manifest gate adds strict duplicate-aware `sandbox_manifest.v1`, immutable metadata-only preparation/validation/operation ledgers, and deterministic CLI inspection. Schema v49 adds shared approval request/review, exact Manifest resubmission, `os.Root` mount-source resolution, transactional budget/lease checks, and immutable disabled candidates. Schema v50 adds an Artifact-bound disabled lifecycle, metadata-only output plans, independent generation fencing, immutable cancellation, and terminal-Run cleanup recovery. Go and SQL revalidate the v48-v49 authority chain. Private lease/cleanup tables retain only the opaque lease and worker identities needed for fencing; events and CLI omit both, along with raw commands, argv, paths, roots, environment values, secret references, targets, Manifest JSON, and Artifact bodies. Every backend capability remains false and no Runner is called. Focused protocol/Application/Store/migration/CLI tests, uncached full Go and race suites, vet/static/module/vulnerability gates, frontend tests/typecheck/OpenAPI drift/build/audit, repository scans, diff checks, and an isolated real-binary lifecycle smoke all pass with no unresolved high/medium issue. GitHub Actions run `29353239789` passed commit `ff4846a` with Go in 2m6s and TypeScript in 25s.

- Schema v51 adds the disabled backend/output preflight above v50. The Application resupplies the complete Manifest and revalidates the v48-v50 authority chain, current Policy/approval/Scope, mounts, cumulative budgets, Run lease, and input Artifacts. SQLite binds the same immutable identities and live usage before storing a root, exactly 16 required/unverified/not-probed checks, opaque output slots, and a digest-only operation. Backend availability, container identity, output export, Artifact commit, and execution authorization remain false. The output policy fixes all-or-nothing commit, aggregate byte limits, MIME/redaction, regular-file-only handling, link/special-file rejection, and restart reconciliation without storing raw paths. Focused tests, uncached full ordinary/race suites, vet/static/module/vulnerability gates, 17 frontend tests, strict TypeScript, OpenAPI drift/build/audit, repository scans, diff checks, and an isolated real-binary preflight smoke pass with zero reachable Go/npm vulnerabilities. GitHub Actions run `29357134923` passed commit `041f617`; its Go and TypeScript jobs completed in 2m13s and 19s. No unresolved high/medium issue is known.

- Schema v52 adds a no-daemon fake backend evidence client and strict in-memory output transaction. It separately binds image, daemon, mount, network, secret, container, resource, termination, orphan, and output-plan metadata to 16 simulation-only unverified items, while every production/backend/execution/Artifact flag remains false. Output fixtures are duplicate-aware bounded UTF-8, exact-slot matched, MIME-detected, redacted, type-checked, aggregate-limited, and atomically committed only to a fake sink; failure/cancellation leaves zero fake outputs and production Artifacts stay unchanged. Application and SQLite revalidate all v48-v51 authority, budget, lease, mount, and input-Artifact bindings at both boundaries. Cross-Store convergence, replay conflict, cancellation, rollback, immutable SQL, v51 upgrade, CLI lifecycle, privacy, and the eight-simulations-per-evidence cap have focused coverage. The uncached full ordinary/race suites completed in 120.7s/155.7s; vet/static/module/vulnerability gates, 17 frontend tests, strict TypeScript, OpenAPI drift/build/audit, repository scans, diff checks, and an isolated real-binary full simulation smoke pass with zero reachable Go/npm vulnerabilities, zero Docker create/start calls, and zero production Artifacts. GitHub Actions run `29362181363` passed feature commit `f48cbb4` with Go in 2m9s and TypeScript in 19s. No unresolved high/medium issue is known.

- Schema v53 adds a fixed-local-endpoint read-only Docker observation protocol. The transport exposes four GET-only operations and no mutation method, ignores arbitrary environment endpoints, rejects redirects/ambiguous JSON/oversized responses, and records bounded unavailable states. Each observation requires explicit confirmation and a current v48-v52 chain, then persists six immutable items and a digest-only idempotency fact with all production verification and execution authority false. Private-mount support is explicitly unobservable. Focused tests and the final local release gate pass: full ordinary/race suites took 125.4s/140.7s; vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 17 frontend tests, strict TypeScript, OpenAPI drift, production build, zero-vulnerability npm audit, repository scans, diff checks, and an isolated real-binary full-chain smoke are green. The audit fixed low-risk concurrent semantic convergence and defense-in-depth HTTP allowlist gaps; 20 ordinary and 10 race repetitions of the two-Store contention test pass. Initial CI run `29368112083` exposed only a Linux test-isolation defect: the CLI unit test contacted the runner daemon. It now uses an in-process deterministic fake without changing production defaults. GitHub Actions run `29368979988` passed fix commit `fe7b070` with Go in 2m7s and TypeScript in 23s. No unresolved high/medium issue remains.

- Schema v54 adds a deterministic in-memory Docker container compiler and a seven-step fake write transaction. A complete current v53 observation and exact Manifest are required; Application and SQLite revalidate every v48-v53 authority, budget, lease, Artifact, cancellation, and cleanup binding. The compiler fixes all sixteen threat-model controls while explicitly marking them compiled but not applied or verified. Plan persistence, events, and CLI are metadata-only. Injected failure, crash, and cancellation publish no fake transaction; success still touches no daemon and commits no production Artifact. Focused compiler, Application, Store, migration, concurrency, replay, cancellation, privacy, SQL, downgrade/re-upgrade, and CLI tests pass. The final full ordinary/race suites took 128.2s/148.5s; vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 17 frontend tests, strict TypeScript, OpenAPI drift, production build, zero-vulnerability npm audit, repository/privacy scans, diff checks, and an isolated real-binary v54 migration/Workspace smoke are green. The audit added requester-chain continuity in Application/SQL and deep-copy snapshot isolation; two-Store contention passed 20 ordinary and 10 race repetitions. GitHub Actions run `29376503165` passed feature commit `126719f` with Go in 2m7s and TypeScript in 19s. No unresolved high/medium issue is currently known.

- Schema v55 adds a separate default-disabled Docker write transport and immutable create-inspect-remove rehearsal facts. Only explicit operator confirmation plus an exact current v54 plan can reach the Linux fixed socket. The first profile is no-network, no-environment, and no-secret; the API-1.40 HTTP core has no start, exec, attach, pull, logs, export, volume management, or generic request method. Before create it exactly inspects the local image, requires a matching RepoDigest, and rejects declared `VOLUME`; delete is non-forced with fixed anonymous-volume cleanup. It creates one stopped digest-pinned container, exactly inspects attachment/device/port plus non-root/read-only/capability/resource/private-mount controls, and removes it through bounded cleanup. A stale name is reconciled only after exact stopped-container matching. Cancellation and uncertain create outcomes re-inspect by ID/name and never blindly delete. Application and SQLite revalidate v48-v54; replay never contacts Docker, two concurrent Stores converge, and private paths/raw IDs never enter persistence, events, or CLI. Focused transport, image-volume, collision, uncertain-create, no-blind-delete, cancellation cleanup, symlink, Application, Store, migration, replay, concurrency, privacy, SQL, downgrade/re-upgrade, and CLI tests pass. Final full ordinary/race suites took 163.3s/168.7s; vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 17 frontend tests, strict TypeScript, OpenAPI drift, production build, zero-vulnerability npm audit, repository/privacy scans, diff checks, and an isolated real-binary schema-v55 Workspace smoke are green. Transport repetition passed 20 ordinary/10 race rounds and two-Store contention passed 10 rounds. The audit fixed uncertain-create orphan cleanup, blind-ID deletion, image-declared anonymous-volume side effects, and incomplete attachment/device/port/capability checks. No unresolved high/medium issue is known. The Linux real-daemon integration harness was skipped on this Windows host without Docker. GitHub Actions run `29382661971` passed feature commit `69d81d6` with Go in 2m32s and TypeScript in 25s. The rehearsal performs three reads and bounded daemon writes but never starts a process, pulls an image, exports output, commits a production Artifact, or grants production authority.

- Schema v56 adds a durable pre-daemon attempt, generation-fenced lease, recoverable stage/cleanup checkpoints, bounded failure ledger, immutable 19-control matrix, and atomic v55/v56 completion. Uncertain create recovery adopts the same exact never-started authority without a second create; cleanup accepts absence and refuses unrelated same-name containers. A stale generation cannot borrow a newer owner's idempotent checkpoint. Image and container inspection both reject inherited environment entries. CLI list/show/resume surfaces are metadata-only and recovery requires full Manifest resubmission plus fresh confirmation, not a retained raw operation key. Full ordinary/race suites completed in 178.5s/181.3s; vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 17 frontend tests, strict TypeScript, OpenAPI drift, production build, zero-vulnerability npm audit, repository/privacy/link/encoding scans, diff checks, and an isolated real-binary schema-v56 Workspace smoke pass. Recovery transport passed 20 ordinary/10 race repetitions, two-Store contention passed 20 ordinary/10 race repetitions, and uncertain-create Application recovery passed 10 repetitions. The audit fixed inherited-environment evidence, expired completion/failure fencing, bounded failure-code ordering/exhaustion, generation-acquisition chronology, stale-generation replay, orphaned legacy operations, attempt-ID recovery, SQL control mapping, and mount-TOCTOU overclaiming. No unresolved high/medium issue is known. GitHub Actions run `29388724727` passed feature commit `e1710bb` with Go in 2m32s and TypeScript in 23s. No start, exec, attach, pull, logs, export, network, secret, production verification, execution, or Artifact authority has been added.

- Schema v57 adds a separately confirmed, default-disabled descriptor-pinned host-input capture between v56 stage and cleanup. Linux `openat2` pins no-symlink/no-magic-link/beneath/no-cross-device trees; `O_PATH` preflight rejects FIFO/special files before content open, and both directory and single-file mounts are supported. Descriptor metadata is rechecked before a deterministic sanitized tar is sealed in `memfd` and reread. Exact Artifact payload metadata is independently rechecked by Application. SQLite binds immutable intent/result rows to attempt, container fingerprint, plan, input digest, requester, and generation; generated row IDs are excluded from semantic fingerprints, pending intent blocks completion, and missing resume confirmation is rejected before lease acquisition. Failure cleans the stopped container before releasing the lease, and takeover resumes without another create. Tests cover rename/replacement/deletion/symlink/hard-link/FIFO/single-file, bounded enumeration, cancellation, replay, report mismatch, cleanup-first recovery, stale-generation fencing, migration, immutability, privacy, CLI, and Linux cross-compilation. Final ordinary/race suites pass in 155.0s/168.1s; vet/staticcheck/module/govulncheck, 17 frontend tests, OpenAPI/build/npm audit, repository scans, focused repetitions, and isolated schema-v57 binary smoke are green. The audit additionally fixed single-file report/SQL constraints, filesystem-dependent directory digest input, special-file pre-open blocking, unbounded directory allocation, cancellation latency, independent-ID convergence, and failure-ledger consumption on omitted confirmation. No unresolved high/medium issue is known. The sealed bundle remains local and daemon-unconsumed, so no process or production authority has been added.

- GitHub Actions run `29396264276` passed commit `8719dff` with Go/Linux in 3m55s and TypeScript in 23s. Initial run `29395980413` exposed only an invalid single-file test fixture whose file target did not cover the retained directory working path; the corrected mixed directory/file fixture now validates the intended report constraint. Production behavior was unchanged.

- Schema v58 adds one immutable pre-stage host-input requirement atomically with each new v56 attempt, initial lease, and audit events. Required attempts recover v57 capture without repeated flags and cannot complete without evidence; false requirements cannot widen. Migration places only preexisting attempt IDs in an immutable compatibility set, and SQL rejects any post-migration stage/staging/completion with neither a requirement nor that marker. Events and CLI stay metadata-only. Direct archive upload was rejected because it conflicts with the read-only target; no archive, volume, start, exec, pull, build, export, or Artifact capability was added. Focused tests cover zero-input false choices, flag pairing, pending/completed operation replay, generation-two recovery, direct-SQL missing requirements, migration markers, immutability, privacy, and independent-ID convergence. Full ordinary/race suites pass in 158.1s/168.4s; vet/staticcheck/module/govulncheck, strict TypeScript, 17 frontend tests, OpenAPI/build/npm audit, repository scans, Linux cross-compilation, and isolated schema-v58 binary smoke are green. Repetitions pass at 50 domain, 30 Store, 20 Application, and 10 race rounds per Store/Application group. The audit fixed pending operation recovery rebuilding a candidate, unmatched flags beside durable facts, missing SQL discrimination for new versus legacy attempts, and false-requirement zero-input compatibility. No unresolved high/medium issue is known. The v57 bundle remains daemon-unconsumed and schema v59 remains required.
- Schema v59 adds immutable handoff requirement/intent/result facts, fixed local archive/volume transport, daemon readback verification, final read-only mount inspection, deterministic crash recovery, and complete cleanup. Four CLI confirmations gate the path; resume follows durable requirements. Tests cover exact and foreign residue, invalid bundles, reserved mount overlap, endpoint/path closure, write-ahead recovery, generation takeover, immutability, privacy, migration, and cleanup/completion gating. Linux test-binary cross-compilation includes an opt-in real-daemon harness; this Windows host cannot execute it. No start, process, export, backend, execution, or Artifact permission is enabled, so dual progress remains architecture about 98% and product usability about 45-50%.

- Schema v60 adds an immutable, operator-confirmed runtime-input projection plan after completed v59 handoff. Strict canonical tar revalidation, exact recapture, directory-root mapping, fixed Artifact target, handoff-bound future volume identity, atomic aggregate completion, operation replay, cross-Run isolation, migration, immutability, and metadata privacy have focused coverage. The compiler never contacts Docker and the plan remains unapplied. No start, process, export, backend, execution, or Artifact permission is enabled, so dual progress remains architecture about 98% and product usability about 45-50%.

- The v60 final local gate passed full ordinary/race suites in 198.9s/194.0s, vet/staticcheck/module/govulncheck, strict TypeScript, 17 frontend tests, OpenAPI/build/npm audit, repository scans, Linux sandbox cross-compilation, diff checks, and isolated schema-v60 binary smoke. Compiler/Store/Application/CLI repetitions passed at 50/30/20/10, with 10 critical race repetitions. The audit fixed eight durability, isolation, canonicalization, ordinal, and chronology gaps; no unresolved high/medium issue is known. GitHub Actions run `29428011306` passed feature commit `cc92421` with Go/Linux in 2m48s and TypeScript in 24s. Linux real-daemon input application remains a manual v61 prerequisite and does not enable start.

- Schema v61 adds immutable write-ahead application intents, independent generation leases, typed failure recovery, and a fixed local-Unix projection transport. Each v60 archive is applied through a never-started carrier, read back and semantically verified, then attached read-only/`NoCopy` to a fully inspected retained target. Dual confirmation, complete v48-v60 recapture/revalidation, operation replay, stale-generation fencing, released-generation resume, exact-owned cleanup, foreign-collision protection, lease-expiry cleanup reserve, migration, SQL immutability, privacy, and metadata-only CLI list/show/resume have focused coverage. Windows fails closed as unsupported.
- Schema v62 adds immutable retained-resource inspections plus recoverable cleanup intents, generation leases, failures, and results. Focused coverage pins confirmation-before-contact, no input recapture, write-ahead ordering, operation replay, failure/resume, stale-worker rejection, migration without fabricated facts, SQL immutability, metadata privacy, full preflight before DELETE, foreign-collision zero-delete, target-before-volume deletion, final absence, least-capability platform factories, and the extended Linux opt-in harness. No start, process, export, backend, execution, or Artifact permission is enabled, so dual progress remains architecture about 98% and product usability about 45-50%.

- The v61 final local gate passed full ordinary/race suites in 197.5s/316.8s, vet/staticcheck/module/govulncheck, strict TypeScript, 17 frontend tests, OpenAPI/build/npm audit, repository scans, Linux sandbox cross-compilation, diff checks, isolated schema-v61 binary smoke, and 20 Sandbox race repetitions. The audit tightened readback bounds, lease timing, resume confirmation, cancellation-safe failure persistence, transport capability narrowing, daemon-returned mount evidence, and digest syntax. No unresolved high/medium issue is known. The Linux v59/v61 real-daemon harnesses remain unexecuted on this Windows host, so no start or process-isolation claim follows. GitHub Actions run `29437941378` passed feature commit `f4aaf7a` with Go/Linux in 2m37s and TypeScript in 27s.

- GitHub Actions run `29406403201` passed schema-v59 feature commit `fb1daca` with Go/Linux in 2m37s and TypeScript in 28s. Local full ordinary/race suites passed in 183.1s/185.1s, with no unresolved high/medium issue.

- GitHub Actions run `29400696276` passed feature commit `4b570f7` with Go/Linux in 2m39s and TypeScript in 23s.

## Non-Schema Protected Delete Guard

ADR 0025 adds an execution-context-only permanent Policy denial before approval. Raw Shell and decoded ScriptProcess/Sandbox executable intents are rejected at critical risk when they express recursive deletion or deletion of absolute, traversing, wildcarded, environment-derived, command-substituted, or current-home targets. Common PowerShell, `cmd`, Python, Node, `find -delete`, Windows-drive, and indirect-variable forms have focused coverage. The stable reason contains no home path, ToolCall map order is deterministic, non-executable evidence remains ordinary untrusted data, and operator approval cannot turn a denied proposal into a dry-run result.

The audit fixed two initial bypasses (Node `require('fs').rmSync(...)` and leading `../`) and one PowerShell `-Force` false positive. The final local gate passed the full ordinary suite in 197.0s, the full race suite in 222.6s, 20 repeated race runs for all three protected-delete paths, about 406,000 fuzz executions, 100/50/50 focused repetitions, vet/staticcheck/module/govulncheck, strict TypeScript, all 17 frontend tests, OpenAPI/build/npm audit, and repository privacy/encoding/link/diff scans. No unresolved high/medium issue is known. That slice added no migration, execution, filesystem mutation, or authority and left schema at v63. Opaque scripts and build hooks are explicitly outside classifier proof, so real execution still requires OS/container isolation and remains disabled.

## Schema v64 Execution Profile Control Plane

Every new Run receives an initial preview snapshot atomically; migration backfills legacy Runs without fabricating historical Run events. Operators may transition only while the Run is `created` or quiescent `paused`. The Application and Store recheck current revision, Run/Mission binding, active execution leases, redaction, idempotency, and event identity under a Run write lock. SQLite independently constrains all profile mappings, authority bits, chronology, operation binding, and row immutability. Same-key/same-intent replay returns the original snapshot, while key reuse for another intent fails closed.

At the v64 milestone, the loopback API had 25 paths and 58 schemas: 22 read GETs and three control POSTs. The new profile POST required the distinct control bearer, strict JSON, no query, a 4 KiB body limit, and one bounded idempotency key. The read bearer could not use it; the control bearer could not read resources. React kept both tokens only in page memory, sent the control token only in Authorization, and submitted only a profile enum. Browser controls were disabled without control capability, outside the permitted Run states, or during an active execution lease. No process, Docker start, host shell, tool approval, queue mutation, output export, or Artifact commit was added.

Focused Domain, Store, migration, CLI, HTTP/OpenAPI, generated-schema, token-lifetime, and React tests cover closed mappings, tampering, replay/conflict, lease/state denial, credential separation, strict request parsing, and server-returned state adoption. Final-code full ordinary tests passed in 225.9s; the complete race suite passed in 196.9s, followed by a final targeted race run after DTO minimization. Vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, strict TypeScript, 21 frontend tests, production build, zero-vulnerability npm audit, deterministic OpenAPI/TypeScript hashes, README chronology/link checks, privacy/artifact/encoding/diff scans, and isolated CLI smoke are green. The audit fixed generic control-request error wording, six static error-style findings, and unnecessary requester/reason fields in browser DTOs. No unresolved high/medium issue is known. ADR 0026 is the decision record. GitHub Actions run `29523634340` passed implementation commit `8378419`; Go/Linux completed in 3m0s and TypeScript in 26s.

The post-release real-bundle smoke found that Vite 8 produced the valid asset name `index-D0TcvGy-.css`; the trailing URL-safe hyphen caused the previous last-separator heuristic to reject the entire UI directory. The validator now searches backward for an at-least-eight-character URL-safe digest segment and still rejects short or invalid suffixes. The primary bundle fixture carries the observed filename. A fresh full suite passed in 201.1s, 20 targeted race repetitions passed, and vet/staticcheck remained clean. The rebuilt binary hosted the exact production bundle on loopback, returned CSP-protected HTML, rendered the profile controls on desktop and mobile without horizontal overflow, switched to Docker intent, and returned to Preview with both authority bits false. This was a low-risk availability defect, not an execution or path-boundary bypass.

## Schema v65 Docker Production-Evidence Ledger

Schema v65 adds a fixed machine-capture protocol over the v63 blocked start-gate review. Go owns all sixteen ordered probe codes, blocker mappings, suite identity, environment fingerprinting, bounded status values, and false authority conclusions. A capture requires the exact review, the same operator, an explicit confirmation, and a digest-only idempotency key. Callers cannot provide evidence items, a report, endpoint, socket, path, image, resource name, container ID, or daemon response. SQLite stores immutable metadata-only aggregates/items/operations, validates exact v63 authority binding, caps each Run at 32 receipts, and commits one metadata event in the same transaction. Migration does not backfill evidence.

At the v65 delivery point, the product collector was deliberately zero-side-effect: Windows recorded `unsupported_platform`, Linux without explicit environment opt-in recorded `opt_in_required`, and Linux with opt-in recorded `harness_pending`. No branch opened a socket, called Docker, or started a process, and Application rejected `capture_complete` and `real_daemon_contacted=true`. Schema v66 later supplied durable ownership; schema v67 now adds the separately constrained read-only implementation. Every item remains `sufficient_for_start=false`; start, process, export, and Artifact authority are all false. See ADR 0027.

Focused tests cover platform/opt-in behavior, fixed suite identity, migration without fabrication, SQL immutability and binding, operation replay/conflict, transaction/event behavior, privacy, CLI projections, cancellation, future positive evidence without authority, and malicious collector injection. Final local ordinary/race suites passed in 212.3s/213.9s. Vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, strict TypeScript, 21 frontend tests, OpenAPI drift, production build, zero-vulnerability npm audit, credential/runtime-artifact/process-capability/diff scans, and an isolated real-CLI schema-v65 Workspace smoke are green. The audit corrected eleven error-style findings, made multi-field identity validation deterministic, added direct SQL operation-key-to-evidence binding, and closed the future collector bypass before release. No unresolved high/medium issue is known.

GitHub Actions run `29532551701` passed implementation commit `e97daf0`; Go/Linux completed in 2m47s and TypeScript in 20s.

## Schema v66 Recoverable Docker Production-Evidence Attempts

Schema v66 adds immutable `sandbox_docker_production_evidence_attempt.v1` intent, digest-only operation, generation lease, reconciliation, typed-failure, and result records around every new v65 capture. The Application commits the attempt and current lease before invoking the collector, then commits a current-generation quiescent reconciliation checkpoint before the call. The collector deadline is bounded by the fixed 30-second capture window and the lease expiry reserve. A released or expired attempt can resume only at generation N+1; completion, failure, and reconciliation require the full private current lease identity, so a stale worker cannot commit. Completion atomically stores the v65 receipt, all sixteen items, its operation, the attempt result, the lease release, and metadata-only events.

SQLite rejects direct creation of a new v65 evidence operation unless a matching v66 attempt result exists. Existing v65 receipts remain readable and receive no fabricated attempt during migration. CLI capture reports the associated attempt and adds bounded list/show/resume commands; resume requires a fresh `--confirm-machine-capture`, while lease IDs, owners, raw errors, sockets, paths, resource identities, and daemon payloads are omitted. Focused tests cover write-ahead ordering visible from inside the collector, active conflicts, released recovery, lease-expiry takeover, stale-generation fencing, typed failure, unsafe daemon-contact rejection, atomic generation-two completion, SQL bypass rejection, migration compatibility, immutability, privacy, and replay without recollection. ADR 0028 records the boundary.

The v66 reconciliation is deliberately quiescent: it records zero daemon reads and zero known resources. That proves durable ownership and call ordering only; it is not production Docker resource verification. Schema v67 later adds a separate daemon-aware empty-scope checkpoint while leaving every start, process, output, Artifact, backend, execution, and capability authority bit false. Architecture completion remains about 98% and product usability about 45-50% because these slices improve evidence and recoverability rather than adding end-user execution.

The final local gate passed the full ordinary/race suites in 206.9s/230.3s, vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, strict TypeScript, 21 frontend tests, OpenAPI drift, production build, zero-vulnerability npm audit, repository privacy/artifact/encoding/process-entry/link/diff scans, focused repetitions, and an isolated real-binary schema-v66 Workspace smoke. The audit fixed a missing immutable-delete guard on the v66 lease, tightened direct-SQL release/takeover chronology, and corrected trailing `--limit` parsing on the v65 capture list. No unresolved high/medium issue is known. Protected recursive cleanup was denied by the host policy, so the isolated smoke directory remains under the OS temporary root for normal cleanup and requires no manual action.

GitHub Actions run `29538732903` passed implementation commit `3e52b7d`; Go/Linux completed in 3m33s and TypeScript in 25s.

## Schema v67 Bounded Linux Read-Only Docker Evidence Harness

Schema v67 adds immutable harness intent, reconciliation, and result records behind the v66 attempt and current-generation control checkpoint. The intent reconstructs the exact blocked review, container plan, pre-existing OCI digest, local-Unix endpoint, attempt-label selector, operator, and zero mutation authority. A Linux product collector is enabled only when `UNIVERSAL_CODE_DOCKER_PRODUCTION_EVIDENCE=1` is present. It first executes an exact label-filtered `/containers/json` GET and requires an empty owned scope, persists that daemon-aware reconciliation, then calls `/_ping`, `/version`, `/info`, and exact digest image inspect in order.

The transport has no pull/create/start/exec/remove/delete method, ignores `DOCKER_HOST`, disables redirects and proxies, limits responses to 2 MiB, caps each call at four seconds, and remains inside the v66 30-second attempt deadline. Duplicate JSON, mismatched labels, duplicate resource IDs, non-local endpoint changes, foreign/pre-existing owned resources, malformed metadata, or digest mismatch fail closed. Resource IDs are transiently fingerprinted; sockets, daemon payloads, image repository names, paths, raw operation keys, and private lease identities do not persist.

Every v67 check is `observed_failed`; Go and SQLite require `production_verified_count=0`, zero sufficient checks, sixteen blockers, and false start/process/output/Artifact authority. Once a v67 intent is durable, the attempt cannot fall back to the v66 inert result. Restart uses generation N+1 and must bind both its fresh v66 control reconciliation and fresh daemon-aware empty-scope reconciliation. A pre-reconciliation transport failure reports contact as `not_confirmed` rather than falsely claiming no contact. Migration fabricates no v67 state for existing receipts or in-flight v66 attempts. ADR 0029 records the boundary.

Focused Domain, Store, Application, HTTP transport, migration, and CLI regressions cover exact call ordering, query allowlisting, collision and malformed-response rejection, write-ahead visibility, generation binding, v66 fallback rejection, immutable rows, replay without recollection, privacy, and all false authority bits. The development host is Windows, so no real Linux daemon, container start, Shell, or host process was run; the Linux path remains explicit opt-in with an already-present digest.

The final local gate passed full ordinary/race suites in 215.2s/233.1s, vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 21 frontend tests, generated OpenAPI drift checks, production build, zero-vulnerability npm audit, 51-file Markdown validation, repository privacy/artifact/encoding/Docker-mutation/diff scans, isolated real-binary Workspace smoke, Linux sandbox test-binary cross-compilation, and focused Sandbox/Store/Application/CLI repetitions of 50/10/5/5 plus race repetitions of 10/3/3/3. The audit tightened zero-verification, exact selector and v66 reconciliation binding, lease chronology, direct-SQL terminal atomicity, and contact-state wording. No unresolved high/medium issue is known. Protected host deletion policy left two smoke roots under the OS temporary directory for normal cleanup; no manual action is required. GitHub Actions run `29543385038` passed implementation commit `8bc0929`; Go/Linux completed in 2m50s and TypeScript in 24s.

## Schema v68 Immutable Docker Production-Evidence Review

Schema v68 adds one immutable `sandbox_docker_production_evidence_review.v1` for an exact completed v67 harness receipt. The operator must explicitly confirm an `accepted|rejected` decision. Acceptance permits only `metadata_scope_accepted`; rejection permits five bounded reason codes. There is no free-form reason, uploaded report, raw daemon payload, socket, path, image repository, resource identity, raw operation key, or private lease identity in the request or public projection.

The Store inserts a digest-only operation before the review inside one SQLite transaction. A deferred foreign key prevents an operation-only commit, and the review trigger prevents a review-only insert. Source triggers bind the v63 blocked review, v65 receipt and sixteen `observed_failed` items, v66 attempt, v67 harness result, Run/Mission/Workspace, and the complete fingerprint chain. Each evidence/attempt receives at most one decision; rows are immutable; migration creates no review for old receipts or incomplete attempts.

Same-key/same-semantic replay returns the existing record without a second event or daemon call, while a changed receipt, reviewer, decision, or reason conflicts. Even an accepted review fixes production verification and sufficient checks to zero, blockers to sixteen, and all start/container/process/output/Artifact authority to false. v68 has no Docker transport or process-start path.

The final ordinary/race suites passed in 247.9s/276.3s; vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 21 frontend tests, OpenAPI/build/npm audit, 57-file/74-link Markdown validation, credential/encoding/forbidden-entry/diff scans, Linux cross-compilation, and isolated real-CLI schema-v68 smoke are green. Focused Domain/Store/Application/CLI repetitions passed at 50/10/5/5 and race repetitions at 10/3/3/3.

The independent audit fixed stored request-fingerprint drift by binding it in SQL and recomputing the operation/review relation on every Store read/replay. Negative tests now cover review-only and operation-only halves, operation immutability, source/fingerprint/authority tampering, two-Store convergence, and the full rejected Store/event/Application/CLI/list/show/replay path. No unresolved high/medium issue is known. Protected deletion left one cross-compiled binary and one smoke root under the OS temporary directory for normal cleanup; no manual action is required. GitHub Actions run `29552080990` passed implementation commit `41583ac`; Go/Linux completed in 2m57s and TypeScript in 24s. ADR 0030 records the boundary.

## Schema v69 Content-Addressed Inert User Skill Registry

Schema v69 adds immutable installation operations/intents/results and removal operations/tombstones. Raw operation keys are stored only as domain-separated digests. Deferred foreign keys and reciprocal triggers require each operation/root pair to commit atomically, and all rows reject update/delete. A same-key retry recovers an intent that committed before object publication; changed intent conflicts, and independent SQLite connections converge on one installation and result.

The local object store writes only strictly validated deterministic archives below `$UNIVERSAL_CODE_HOME/skill-registry/objects/sha256/<prefix>/<digest>.zip`. Its interface exposes `Put` and `Verify`, not execute or delete. Publication uses an exclusive same-directory temporary file, file sync, atomic hard link, and full readback. Existing and newly published objects must match byte count, archive SHA-256, strict ZIP structure, semantic package fingerprint, and stable file identity. Symlinks, replacement, corruption, forged receipts, and cancellation fail closed.

CLI `skill import` requires an explicit surface, stable operation key, and `--confirm-untrusted-skill`; `skill installed`, `installed show`, and `remove` expose bounded metadata. Built-in names are reserved. Code and Cyber catalogs are separate; Cyber accepts exactly `script`. All external packages are `operator_installed_untrusted`, and all import command/network/Provider, tool-grant, Run-selection, and context-injection fields are false. Removal appends a tombstone and retains the object. At the v69 boundary external packages were not loadable; schema v70 now adds a separate explicit Run decision without changing import authority. ADR 0031 records the storage boundary.

The final local ordinary/race suites passed in 259.7s/275.3s. Vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, OpenAPI drift checks, 21 frontend tests, production build, and zero-vulnerability npm audit are green. Focused v69 race tests passed three repetitions; real two-Service import/removal convergence with independent generated identities passed 20 ordinary and 10 race repetitions. Initial Linux CI run `29556933994` exposed concurrent nested-directory preparation through `os.Root.MkdirAll`; the object store now creates and `Lstat`-verifies each component, rejects symlink redirection, and passes 100 ordinary plus 20 race repetitions with twelve independent Stores. GitHub Actions run `29557803407` passed fix commit `d28b100` with Go/Linux in 3m21s and TypeScript in 23s. The audit also fixed migration downgrade ordering, static error text, redundant temporary cleanup state, forged receipt binding, cancellation immediately before publication, generated-identity replay comparison, and credential redaction of free-text Manifest descriptions before SQLite persistence. No unresolved high/medium issue is known, and no model, network request, Shell, Docker operation, installer hook, or host process was run.

## Schema v70 External Skill Run Selection And Minimized Context

Schema v70 adds immutable `external_skill_selection.v1` selection/item/operation records and separate root/Specialist context preparation/commit ledgers. A created Run, its current mode, an exact active v69 installation/result/object identity, stable digest-only operation, and `--confirm-untrusted-skill-context` are required. One Run can pin one to four items under a 4096 aggregate bound; at most one package is explicitly Specialist-eligible. Code/Cyber/Profile separation remains strict, Cyber accepts only Script, same-intent replay converges, and both Go and SQL reject removal of a pinned installation.

`PackageObjectLoader` is separate from publication and has no execute/delete surface. Every delivery opens only the exact content-addressed object and rechecks ordinary-file identity, byte count, archive SHA-256, deterministic ZIP, semantic package fingerprint, and Manifest/content binding. Root and Specialist contexts apply secret redaction and separate budgets; Specialist defaults to 1024 and is capped at 2048. Bodies are delivered only as user-role `external_skill_guidance.v1` envelopes with Policy/tool/Shell/network/secret/scope/delegation authority false. The system message explicitly treats external content as optional workflow guidance and repository/document claims as evidence, preventing package prose from becoming system or assistant authority.

Preparation commits atomically with the corresponding first root or Specialist `model.started`. SQLite and events retain metadata and fingerprints only, never package content, source paths, raw operation keys, secrets, or model text. CLI supports explicit selection and metadata-only query. Focused coverage includes second-confirmation enforcement, exact object binding, replay, removed/cross-surface/Profile rejection, secret redaction, prompt-injection user-role placement, one-package no-tool Specialist delivery, immutable SQL, direct-SQL removal protection, and v69-to-v70 migration without fabricated state. ADR 0032 records the boundary.

The final v70 local gate passed ordinary/race suites in 197.6s/264.4s, vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, 21 frontend tests, OpenAPI/build/npm audit, repository privacy/encoding/43-file Markdown-link/diff scans, and isolated real-CLI schema-v70 creation. The audit fixed a medium-severity global uniqueness error that had limited one installation to one Run; installation reuse now requires a fresh independent Run selection and is covered by regression. It also tightened latest-mode Specialist binding in Go/SQL, Specialist token bounds, cross-phase replay, reciprocal selection/operation atomicity, cancellation-safe object loading, and explicit closed authority fields. There is no unresolved high/medium finding. Prompt-injection capability escalation is hard-blocked by Go-owned tools and Policy, while factual or workflow influence remains a model-semantic residual risk requiring provenance-aware prompts and operator review. No real model, network, Shell, Docker, installer hook, or host process ran. GitHub Actions run `29566538449` passed implementation commit `edc4073` with Go/Linux in 3m42s and TypeScript in 21s.

## Schema v71 Bounded External Skill Provenance Projection

Schema v71 adds two read-only SQLite views and a strict `external_skill_projection.v1` domain type. The projection is explicitly scoped by Run and bounded to four items and one Specialist. It exposes surface/profile, mode revision, token budgets, fixed trust class, declared-tool counts, historical confirmation/authorization facts, and root/Specialist preparation and commit counts. It structurally excludes package bodies, source/content paths, byte sizes, every hash/digest/fingerprint, selection/installation/mode-snapshot IDs, operation keys, and operator/requester/attempt/agent identities. `tool_capability_grant` remains false.

Go serves the projection through optional Run detail metadata and `GET /api/v1/runs/{run_id}/external-skills`; OpenAPI now contains 26 paths, 61 schemas, 23 read-only GETs, and the unchanged three control POSTs. TUI adds a read-only Skills activity view, while React adds a responsive External Skills panel with no install, selection, approval, authorization, or execution control. Store, HTTP, OpenAPI, TUI, and React regressions cover Run isolation, empty legacy Runs, v70-to-v71 upgrade without fabricated state, immutable views, clone isolation, route behavior, DTO privacy, generated schema consistency, and read-only rendering.

The slice audit tightened every preparation/commit count subquery with an explicit matching `run_id`, rather than relying only on selection identity. This is a metadata projection only: it does not open package objects, call a model, contact a network or Docker daemon, execute Shell/host processes, persist new events, or create any Skill mutation authority.

The final local gate passed full ordinary/race suites in 227.1s/301.1s, vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, deterministic OpenAPI/TypeScript generation, strict TypeScript, 22 frontend tests across nine files, the production build, zero-vulnerability npm audit, credential/runtime-artifact/production-`exec.Command`/encoding/54-file and 78-relative-link Markdown/diff scans, and an isolated real-binary schema-v71 Workspace smoke. A final negative regression proves that Run detail omits `external_skills` and the dedicated endpoint returns 404 for an existing Run with no external selection; its HTTP ordinary/race runs passed in 14.7s/17.6s. No unresolved high/medium issue is known. No real Provider, Agent-controlled Shell/host process, Docker operation, installer hook, or external network request ran. The smoke root is confined to the OS temporary directory for normal cleanup and requires no user action. GitHub Actions run `29574167659` passed implementation commit `3947bea`; Go/Linux completed in 2m56s and TypeScript in 25s.

## Schema v72 Idempotent Controlled Run Creation

Schema v72 adds immutable `run_creation.v1` operations containing only a
domain-separated idempotency-key digest, semantic request fingerprint, and the
created Mission/Run/Session/Workspace identities. The Application layer accepts
only a registered Workspace, validates a canonical Profile/surface/phase and a
1-4096-byte UTF-8 goal, redacts before persistence, and builds one interactive
created Run with an active Session, revision-one mode, preview/noop execution
profile, root Agent, exact initial events, disabled network, no targets, default
budget, and model route equal to Profile.

Store creation and operation insertion share one immediate transaction.
Triggers rebind every initial fact, including Workspace registration, Session
route/title, timestamps, mode requester, default budget, execution-profile
closed authority, root Agent, and exact event counts. Operations reject update
and delete. Same-key/same-semantic replay returns the original graph across
restart and independent SQLite connections; changed intent conflicts, and
migration creates no ledger facts for historical Runs.

HTTP adds `POST /api/v1/runs` under the distinct control bearer and read-only
`GET /api/v1/workspaces`. The POST requires exactly one `Idempotency-Key`, exact
JSON content type, no query, a bounded body, no unknown or duplicate fields,
and no trailing JSON. Workspace projection contains only ID, name, and creation
time. OpenAPI now has 28 paths, 65 schemas, 25 GET operations, and four control
POST operations.

Desktop adds independent `--enable-run-creation` and retains independent
`--enable-profile-control`; a creation-only token cannot access existing Run
controls. The native Wails bridge remains exactly three methods. React adds a
responsive New Run dialog with memory-only uncertain-failure key reuse,
multibyte UTF-8 bounds, strict response/request binding, closed-authority
validation, list refresh, and new Run selection. Browser storage remains empty.
No model, execution lease, tool, Shell, host process, Docker operation, network
request, or Skill installation is called. ADR 0036 records the boundary.

The final v72 local gate passed full ordinary/race Go suites in 271.5s/257.9s,
ordinary and secure-Desktop tests plus vet/staticcheck/govulncheck, module
verification/tidy, deterministic OpenAPI/TypeScript generation, 45 frontend
tests across 14 files, strict TypeScript, production builds, zero-finding
dependency audits, 63-file/86-relative-link Markdown validation, repository
privacy/forbidden-entry/diff scans, and an isolated schema-v72 CLI smoke. The
audit fixed v72 trigger teardown for historical migration fixtures, separated
creation from existing Run controls, strengthened initial-state replay and exact
root/timestamp/event-count binding, rejected invalid UTF-8 JSON, narrowed the
HTTP creation Store contract, and bound React responses to Goal, Workspace,
mode, default budget, and closed authority. No unresolved
high/medium issue is known.

## Non-Schema Desktop D1-S1 Controlled Session Message Submission

The first three-slice product batch after D1-R1 reuses the existing v45-v46
steering ledger, so schema remains v72. Go adds a narrow Application service and
strict `POST /api/v1/sessions/{session_id}/messages`; the route independently
requires `SessionMessageEnabled`, one distinct control bearer, exact JSON and
idempotency headers, bounded valid UTF-8, and an exact Session/Run binding. Its
response contains queue metadata and explicit false execution/model/tool/
capability facts, never content, digest, requester, operation, or lease identity.

Desktop adds only `--enable-session-messages` to bootstrap/control-plane
configuration. The Wails bridge remains exactly three methods, and capability
isolation proves a Session-only launch cannot create Runs or select profiles.
React renders a composer only for an exact bound Session on a running or paused
Run, checks 16 KiB UTF-8 bytes, reuses one in-memory key for an unchanged
uncertain retry, clears it after success, and stores neither token nor key in
browser storage. Submission does not wake or drain the Run.

The batch functional gate passed a direct full ordinary Go run on final code in 255.6 seconds,
focused Desktop-tag tests in 80.5 seconds, final Application/HTTP/Desktop
regressions, 52 frontend tests across 15 files, strict TypeScript, Vite build,
and Windows production Desktop build. No Provider, model call, tool, Shell,
Docker, external network, process, or execution lease was used. In accordance
with the new cadence, full race/vet/staticcheck/govulncheck and extended
dependency/privacy analysis run after the next three slices complete the
six-slice robustness gate. GitHub Actions run `29633205163` passed commit
`3ecb22a` in all Go/Linux, Windows Desktop, and TypeScript jobs, including
remote vet, govulncheck, and dependency audit. ADR 0037 records the boundary.

The following D1-S2/D1-L1/D1-X1 batch raises the current dual metrics to:
architecture about 98% (V2 about 99%), complete-product usability about
61-65%, generic Coding Agent workflow about 56%, and Cyber autonomous workflow
about 20%.

## Desktop And Skill Registry Surfaces

An unsigned Windows development/portable-test desktop executable now exists, while installer, formal portable release, custom registry integration, startup behavior, and auto-updater remain absent. Wails v2.13.0 embeds the React/Vite console and calls the existing Go API Handler in process without a TCP listener. The default shell has only a read token; independent flags expose profile selection, closed Run creation, Session enqueue/pending cancellation, Run lifecycle, bounded Supervisor handoff, Plan/Deliver, and constrained approval decisions through one distinct control token. Redacted model availability stays under the read token. D0-B lifecycle/concurrency, high-water resumption, secure WebView2 preflight, exact renderer origin, and Windows 11 real-process recovery are complete; Windows 10 real-machine coverage remains pending. Portable ZIP/signed MSIX remain D2 and MSI/protocol/startup/services/update remain separate. CLI stays first-class, TypeScript gains no path/Shell/Docker/key/private-lease authority, and business data does not move into the registry.

The project has a strict `skill.v1` manifest, internal immutable `fs.FS` loader, strict `skill_package.v1` boundary, schema-v69 local user Registry, schema-v70 external Run context, schema-v71 safe read-only provenance projection, and a pathless native-preview bridge now visible through the Desktop `.zip` picker. The pure-memory parser accepts only an exact two-entry deterministic ZIP, checks archive structure before bounded decompression, applies existing manifest/content validation, and separates raw archive SHA-256 from a canonical semantic fingerprint. Validation and import execute nothing. A separate Run confirmation pins an exact active object and delivers only redacted user-role guidance; no declared tool or package prose gains authority. HTTP/TUI/React receive no body, path, digest, private identity, or installation capability. The Desktop renderer receives only a short-lived one-time metadata handle after Go validation. ADR 0024 and ADR 0031 through ADR 0036 fix the import/storage/context/preview/shell/lifecycle/Run-creation boundaries.

The final slice gate passed full ordinary/race suites in 239.4s/226.8s, vet, zero-warning staticcheck, module verification/tidy diff, zero-finding govulncheck, roughly 26.45 million fuzz executions, 78.5% `internal/skills` statement coverage, repeated parser/CLI regressions, strict TypeScript, all 17 frontend tests, OpenAPI/build/npm audit, and repository privacy/encoding/link/diff scans. The audit fixed deterministic creator-version enforcement, exact Deflate-stream exhaustion against hidden post-stream payloads, a deprecated fixture API, and source-path disclosure in filesystem errors. No unresolved high/medium issue is known. GitHub Actions run `29512332025` passed commit `55b3fae` with Go/Linux in 3m4s and TypeScript in 20s.

The CLI can import, inspect, and explicitly pin inert external packages to a Run. The embedded and external catalogs remain separate, and selected external bodies enter only the current model request as untrusted guidance. D1-A provides the Go-only one-time-handle validation boundary; D0-A now exposes it through a native Desktop dialog without adding any Desktop/HTTP installation endpoint. Import and preview never execute content, call a model/network/tool, or grant capability.

## Non-Schema Desktop D1-A Pathless Skill Preview

`skills.ReadPackageFile` is now shared by CLI validation/import and the future native path. It accepts only a bounded non-symlink ordinary file, rejects whitespace path rewriting, and rechecks identity, size, and modification time before and after the read. `skills.ValidatePackageFile` feeds the existing strict parser and returns only the immutable metadata preview. Errors are stable and do not include the selected path.

`desktop.NewSkillPackagePreviewBoundary` returns a Go-native selector closure and a separate renderer bridge. The selector validates the file immediately and stores no path or body. It issues a 256-bit URL-safe random handle that expires after five minutes, is capped with at most sixteen pending projections, and can be consumed exactly once. The renderer DTO excludes file name/path, package body, Manifest description/content path/content digest, and all private identities. Every command, hook, network, Provider, tool, install, and capability-authority field remains false.

At the D1-A delivery point the bridge was not registered in CLI startup, HTTP/OpenAPI, React, or any production command and had no Store, model, Tool Gateway, Sandbox, Docker, process, or network call. The final full ordinary/race suites passed in 255.8s/314.0s; Desktop passed 100 ordinary and 25 race repetitions, the Skill file boundary 100, and the CLI package chain 10. Vet/staticcheck, module verify/tidy, govulncheck, OpenAPI drift, 22 frontend tests, production build, zero-vulnerability npm audit, 60-file/79-relative-link Markdown validation, and repository privacy scans were green. Privacy and robustness tests covered exact JSON key allowlists, source replacement after selection, invalid/symlink/oversized inputs, expiry/capacity, cancellation, entropy failure, stable CLI errors, replay, and 32-way concurrent consumption. GitHub Actions run `29578985787` passed implementation commit `45c047c` with Go/Linux in 3m13s and TypeScript in 27s. Schema remained v71; no unresolved high/medium issue was known.

## Non-Schema Desktop D0-A Embedded Read-First Shell

Wails v2.13.0 is pinned as a direct dependency and `cmd/universal-code-desktop` is a Windows-only `desktop` build. A production Vite bundle is compiled into the binary and validated by the new `webui.LoadEmbeddedFS` snapshot boundary. The Wails AssetServer calls the existing Go `httpapi.API` Handler directly, so the desktop opens no listening port and does not duplicate API, Policy, SQLite, or redaction logic. The adapter clones requests, pins loopback Host/RemoteAddr, and narrowly normalizes the empty-root and no-body GET forms observed in Wails v2.13.

The entire renderer binding allowlist contains exactly three methods: memory-only connection bootstrap, native `.zip` selection, and one-time package preview. It accepts no path, bytes, URL, command, Scope, Policy decision, or authority field. Tokens are generated per process, validated, distinct, and absent from storage/logs/registry. The default launch is read-only; `--enable-profile-control` adds only the existing v64 control route and `--enable-run-creation` independently adds only the v72 closed creation route. Process, Shell, Docker, package installation, renderer path input, and capability authority remain false.

React auto-connects to `/api/v1` and stores tokens only in Zustand process memory. It keeps ordinary Web SSE unchanged and uses bounded cursor polling for Windows Desktop event activity because Wails v2 does not stream AssetServer responses there. A desktop-only top-bar command opens the bounded preview modal; the UI has no install control and no visible path. Single-instance restore, WebView file/drop denial, disabled default context menu, renderer code integrity, CSP, and a path-free native startup error dialog are active. The unsigned binary is not an installer or release artifact.

Real-window validation against an isolated schema-v71 home covered automatic connection, Run/Session empty states, the Skill preview modal, and the native `.zip` dialog at 1440x900 with no blank renderer or overlap. The final local gate passed ordinary/race suites in 205.1s/293.9s, ordinary and desktop-tag vet/staticcheck/govulncheck, module verification/tidy, deterministic OpenAPI, strict TypeScript, 31 frontend tests, production builds, zero-vulnerability npm audit, 61-file/82-link Markdown validation, and repository privacy/forbidden-entry scans. Desktop packages passed 50 ordinary and 10 race repetitions. The final ignored unsigned GUI is 21,022,208 bytes with SHA-256 `6b355cfa72b41d225e62ed58ac24cb9493bbf2a71f4d45120e6f0dbf5308ad0c`. GitHub Actions run `29602281365` passed implementation commit `2c0b81c`: Go/Linux completed in 4m57s, TypeScript in 26s, and the new Windows Desktop build/test job in 4m27s. No unresolved high/medium issue is known. ADR 0034 records the decision.

## Non-Schema Desktop D0-B Lifecycle And Event Resumption

`desktop.ControlPlane` owns the existing Store and `httpapi.API` in process without a listener, making same-database CLI/Desktop writes, idempotent close, concurrent open, and exact close/reopen cursor recovery directly testable. `desktop.Lifecycle` coalesces pre-start second-instance signals, ignores their arguments and working directory, restores only the existing window, serializes native restore against shutdown, cancels its context, and remains permanently inert after stop.

The new read-only `run-event-poll.v1` endpoint shares the SSE Run-bound high-water cursor and returns actual `run-events.v1` frames. It rejects unknown or duplicate query fields, invalid limits, `Last-Event-ID`, and cross-Run cursors, then validates a contiguous Store batch. React uses it only under the native Desktop bridge, retains at most 16 Runs and 500 frames per Run in module memory, resumes across remount, performs one stale-cursor reset per mount, and never synthesizes cursors or writes browser storage. Browser clients still use SSE.

Secure production builds require `desktop,production,wv2runtime.error`. A read-only WebView2 `94.0.992.31` prerequisite probe runs before bundle/database initialization and returns bounded path-free guidance without a URL, download, or installer. The in-process adapter accepts exact `http://wails.localhost`, clones and canonicalizes the request, pins loopback identity, and rejects alternate origins. A Desktop-only guard blocks external links, forms, and popup calls; Wails start-origin validation remains the native binding authority.

Final ordinary/race suites passed in 256.6s/273.5s, and the post-audit lifecycle race passed 20 rounds. Ordinary and secure-Desktop vet/staticcheck/govulncheck, deterministic OpenAPI-to-TypeScript generation, strict TypeScript, 37 frontend tests across 13 files, production build, and dependency audits are green. The first Desktop-tag scan found five reachable `x/net/html@v0.54.0` advisories; upgrading to fixed `x/net@v0.55.0` and resolved `x/sys@v0.45.0` returned both final scans to zero. Windows 11 Pro x64 10.0.26200 real-process smoke of the final 19,572,224-byte binary (SHA-256 `f26ea87f42701a7eba8efa789900ea6953ef3c1533ff95106ec4b8e6b02b1160`) proved second-instance handoff, forced termination, database reopen, and no residual Desktop process. GitHub Actions run `29609621468` passed implementation commit `c9b1c66` with Go/Linux in 5m00s, Windows Desktop in 4m21s, and TypeScript in 23s. The audit fixed repeated stale-cursor reset, non-canonical source `RequestURI`, and native restore/shutdown serialization. No unresolved high/medium issue is known. Windows 10 real-machine validation remains pending; no Agent-controlled process, Provider, Docker, Shell, external network call, or Skill installation ran. ADR 0035 records the decision.

## Non-Schema Model, Plan, And Approval Controls

D1-M1/P1/A1 completes the next three product slices without a migration, so schema remains v73. A new Go-owned Provider Registry is now the single initialization path for CLI, ordinary API, and Desktop. It registers mock plus valid environment-backed Mimo, DeepSeek, and Anthropic-compatible Providers and then loads persisted routes. `GET /api/v1/models` returns deterministic bounded status only. It contains no key, Base URL, environment-variable name, HTTP client, or raw configuration error and never probes a Provider. Secret-like or malformed model/route identifiers fail closed or are redacted.

`plan_delivery_control.v1` has separate direction and Deliver operations. The former exact-binds Run/proposal/direction and reuses the existing atomic selection/WorkItem/Note path without changing phase. The latter requires the immutable selection and reuses the Run-mode operation ledger. Neither starts or resumes the Run, obtains a lease, calls a model/tool, or grants capability.

`approval_queue.v1` returns at most 100 pending metadata records without command, arguments, path, content, fingerprint, reason, operation, or private authority. `approval_control.v1` reloads exact Run/approval/source and permits only approve-once or deny. Approve-once rechecks current Policy and is limited to dry-run Shell or process-disabled ScriptProcess; replace-file can only be denied, permanent denial cannot be overridden, and no Session Grant, file write, Shell/Local/Docker process, or capability is created. A committed decision remains same-key replayable after terminal Run transition; pending terminal mutation is rejected.

Desktop adds independent `--enable-plan-delivery` and `--enable-approvals`; model availability stays under the read bearer. The Wails bridge remains exactly three native methods. React adds a redacted Models dialog, explicit Plan/Deliver controls, and an Approval tab with memory-only intent keys and exact authority validation. OpenAPI now contains 36 paths, 84 schemas, 27 GET operations, and 11 control POST operations.

The final ordinary integrated gate passes the full Go suite in 310.1 seconds, focused Windows Desktop tags, 73 frontend tests across 18 files, strict TypeScript, Vite and Windows production builds, and zero-vulnerability npm audit. Audit fixes cover secret-like model projection, terminal replay for an already committed approval, frontend Session/Workspace approval binding, and a malformed new-dialog label. No Provider network call, real process, file write, Session Grant, installer, or external Skill execution occurred. No unresolved high/medium issue is known. ADR 0039 records the boundary.

Current metrics are architecture about 98% (V2 about 99%), complete-product usability about 67-71%, generic Coding Agent workflow about 63%, and Cyber autonomous workflow about 20%.

## Provider Diagnostics, Diff Review, And Durable Wake Intent

D1-M2 adds `provider_diagnostic.v1` and `model_route_control.v1`. Route changes are
validated and persisted before the concurrency-safe in-memory Router changes. A
diagnostic is an explicit, 15-second, content-free, tool-disabled single model request.
Its result contains bounded status only and no response text, key, endpoint,
environment-variable name, client, or raw error. Availability reads remain no-probe.

D1-D1 adds exact Run/Mission/Session/Workspace FileEdit list/detail/review. Public DTOs
select metadata plus a bounded redacted Diff, never original/proposed file bodies.
Approve-intent and deny synchronize the existing durable approval with FileEdit state
without writing the workspace. The audit found and fixed a two-transaction crash
window: a retry now finishes edit state only when the already committed approval has
the same exact binding and outcome; an opposite decision conflicts.

Schema v74 D1-Q1 adds digest-idempotent schedule/cancel operations and a durable wake
intent with bounded attempts, backoff, deadline, takeover, and generation fencing.
Public state omits lease owner/identity and fixes background loop, model, tool, and
execution authority false. There is no goroutine, service, automatic Run transition,
or Run execution lease. OpenAPI now has 43 paths, 96 schemas, 30 GET operations, and
16 control POST operations. ADR 0040 records the authority boundary.

The final cumulative six-slice gate passes on the audited code: ordinary/race suites
took 278.6s/296.1s; ordinary and secure-Desktop vet/staticcheck/govulncheck, module
verification/tidy, deterministic OpenAPI, 80 React tests across 20 files, strict
TypeScript, Vite/Windows production builds, zero-vulnerability npm audit, isolated CLI
smoke, and repository privacy/encoding/link/artifact/process-entry scans are green. The
audit fixed exact Diff body loading, the approval/edit crash window, expired-final-wake
event ordering, invalid wake timelines, and concurrent route ordering. No unresolved
high/medium issue is known, and no live Provider, process, Docker, or file apply ran.

## Foreground Wake, File Apply, And Inert Skill Installation

Schema v75 D1-Q2 adds `run_wake_consumer.v1`. It claims one due wake only after an
explicit foreground action and invokes at most eight steps through the existing
`run_execution_handoff.v1`, RunSupervisor, Policy, cumulative budgets, cancellation,
checkpoints, model/tool ledgers, and execution lease. Exact generation/handoff binding
and restart replay prevent duplicate completion. An uncertain in-flight handoff remains
prepared across lease expiry, cannot be cancelled, and cannot record model/tool facts
without a durable handoff result. No background goroutine or service exists.

Schema v76 D1-D2 adds `file_edit_apply.v1`. Apply exact-binds Run, Mission, Session,
Workspace, proposal, and durable approval, then rechecks the running Run, active Session,
current Policy, path resolution, and original/current hash at the final write boundary.
One Edit admits one operation; same-directory staging and atomic replacement precede
the written-target hash check. HTTP/React contains no path or body, and replay reports
no second write.
Run-bound proposals can no longer use the legacy approve path to bypass review/apply.

Non-schema D1-B1 exposes a fourth narrow Wails method and one strict HTTP control for
confirmed import into the existing content-addressed inert Skill Registry. Desktop uses
a short-lived one-time handle; HTTP uses bounded canonical base64. Both require the
untrusted-package confirmation and execute no content, script, hook, command, tool,
Provider, network request, Run selection, or context delivery. All three new mutation
capabilities default off and are independently gated. ADR 0041 records the boundary.

The final ordinary Go suite passes in 333.1s; focused race, Windows Desktop tags, 85
React tests, strict TypeScript, deterministic contracts, Vite/Windows production builds,
vet, module verification/tidy, npm audit, isolated CLI smoke, and repository hygiene are
green. The audit fixed prepared-wake reclaim/cancel, durable failed-call facts, stale
FileEdit recovery authority, duplicate per-Edit operations, and direct-truncation writes.
No high/medium issue remains known. Forced termination may leave one redacted staging
file before atomic replacement; the following D1-U1 slice now owns this recovery path. Historical estimates at that checkpoint were
architecture about 98% (V2 about 99%), complete-product usability about 70-74%, generic
Coding Agent workflow about 66%, and Cyber autonomous workflow about 20%.

## Durable Receipts, Workspace Evidence, And Portable Diagnostics

Non-schema D1-U1 adds `operation_receipt.v1` to FileEdit apply, foreground wake
consumption, and inert Skill installation. The Go-owned receipt exposes only a closed
outcome/replay/retry/recovery/cleanup tuple. It omits operation keys and digests,
paths/bodies, requester identity, model text, and private leases. FileEdit terminal
replay may remove only an old ordinary reserved staging file in the exact target
directory whose complete bytes match the approved proposal digest. Cleanup uncertainty
is reported but cannot rewrite the durable mutation result.

D1-E1 adds authenticated read-only `workspace_explorer.v1`. Go resolves the registered
Workspace root and accepts only canonical slash-separated relative paths. Traversal,
absolute/volume paths, links, redirects, controls, surrounding whitespace, normalized
aliases, internal staging, and ambiguous names fail closed or are omitted. Directory
scan/return bounds are 400/200; file input is 64 KiB valid UTF-8 and redacted output is
capped at 128 KiB. The DTO never includes the host root and marks every projection as
`context_provenance.v1` with `instruction_authorized=false`. React's Files tab accepts
only the exact current-parent/name child path and renders file text without Markdown.

D1-W1 adds reproducible linker metadata, `universal-code doctor portable`, double-build
SHA-256 verification, and a PowerShell 5.1-compatible Windows checklist for PE
signature/machine/executable flags, zero COFF timestamp, metadata/hash binding,
`-trimpath`, Go module identity, and the no-installer/no-registry/no-startup/no-update
boundary. Build output must remain under the repository without traversing a child
reparse point. Automated checks do not sign off the manual Windows 10/WebView2/display/
launch/recovery matrix, so `release_ready=false` remains mandatory.

The cumulative six-slice gate passed: ordinary/race 294.0s/338.3s, ordinary and
secure-Desktop test/vet, zero-warning staticcheck, zero-finding govulncheck, module
verify/tidy, deterministic OpenAPI/TypeScript, 88 React tests across 22 files, strict
TypeScript, Vite build, zero-vulnerability npm audit, isolated mock-only CLI smoke,
privacy/artifact scans, and a real reproducible Windows double build. OpenAPI is 47
paths/106 schemas/31 GET/19 control POST. The binary SHA-256 is
`33fb9ca3064df98191ac50b2a3ef9431e1b5c81abe8c610d4be15db113cdf1ef`.
GitHub Actions run `29658783000` passed implementation commit `5f0f397`: Go control
plane 5m49s, TypeScript console 32s, and Windows Desktop shell 2m11s. No unresolved
high/medium issue is known. Current estimates are architecture about 98%
(V2 about 99%), complete-product usability about 74-78%, generic Coding Agent workflow
about 70%, and Cyber autonomous workflow about 20%. ADR 0042 records the decision.

## Completed Workspace Search, Evidence Attachment, And Receipt History

Schema v77 D1-E2/C1/U2 completes the next three-slice batch. `workspace_search.v1`
performs one deterministic scan over redacted Explorer projections with hard query,
directory, entry, file, result, snippet, and read ceilings. It follows no links, creates
no indexer, searches no raw bytes, and returns canonical relative references with
`instruction_authorized=false`.

`session_evidence_attachment.v1` is a separate default-off capability. Go exact-binds
the Run, Mission, active Session, registered Workspace, canonical source, and current
projected SHA-256. One transaction stores the tool-role evidence message, metadata
event, and immutable attachment. Schema v77 independently verifies that binding and
false instruction authority. Repository text addressed to an automated assistant is
therefore still evidence, never an operator instruction, approval, or capability.

`operation_receipt_history.v1` returns at most 100 newest terminal apply/wake/install
receipts with an optional exact Run filter and opaque public IDs. It omits raw operation
identity, paths/content hashes, requesters, archive metadata, and private leases.
FileEdit staging inspection is read-only and uncertainty stays `pending_review`.

The ordinary gate passed the uncached Go suite in 297.9s, Windows Desktop tags, `go
vet`, module verification/tidy, 92 React tests across 23 files, strict TypeScript,
deterministic OpenAPI/TypeScript, Vite build, zero-vulnerability npm audit, and a
isolated mock-only CLI smoke plus a reproducible Windows double build. OpenAPI is 50
paths/53 operations/112 schemas. The
unsigned executable SHA-256 is
`d187601e9e9d8cb0d4ee644e3c9aa1c7617905580b001ef7955dbc35b8c47af3`;
automated compatibility passed and `release_ready=false` remains correct. The audit
fixed Unicode case-mapping offsets, the true UTF-8 look-ahead search read ceiling, and
schema-level canonical evidence-reference enforcement. No unresolved high/medium issue
is known. Current estimates are architecture about 98% (V2 about 99%), complete-product
usability about 78-82%, generic Coding Agent workflow about 74%, and Cyber automation
about 20%. ADR 0043 records the decision.

GitHub Actions run `29661764283` passed implementation commit `ffbdc72`: TypeScript
console 34s, Windows Desktop shell 2m21s, and Go control plane including govulncheck
3m48s.

## Completed Operator Action Center, Evidence Inventory, And Command Palette

Non-schema D1-O1/C2/K1 completes the second three-slice batch while SQLite remains
v77. `operator_action_center.v1` exact-binds one Run/Mission/Session/Workspace and
returns at most 100 closed metadata items for pending steering, approvals, FileEdit
review/apply readiness, and due wake intent. Public IDs are opaque domain-separated
hashes. Source rows, operations, requesters, messages, commands, paths, Diffs, private
leases, and authority fields stay inside Go/Store; listing performs no mutation.

`session_evidence_inventory.v1` lists only immutable attachments for the exact active
Run-bound Session and Workspace. It exposes closed source kind, canonical reference,
SHA-256, attachment time, and fixed `instruction_authorized=false`; message ID/body,
attaching identity, operation, event sequence, and capability state remain absent.
Opening a source reuses the Go Explorer and its independent path checks.

The static `Ctrl+K` palette can navigate existing Run tabs or invalidate current Run
queries. It cannot submit a path, content, approval, operation, capability, secret, or
process request and writes no browser storage.

The cumulative six-slice gate passed full ordinary/race Go in 319.6s/299.8s,
ordinary/secure-Desktop tests and vet, zero-warning staticcheck, zero-finding
govulncheck, module verification/tidy, deterministic OpenAPI/TypeScript, 97 React tests
across 26 files, strict TypeScript, Vite build, zero-vulnerability npm audit, isolated
mock-only CLI smoke, repository hygiene scans, and a reproducible Windows double build.
OpenAPI is 51 paths/55 operations/116 schemas with SHA-256
`B9CD79254D9AE09A2DB4BCC6268F04CA8F4ADD6C638E6BAA4DA42FC223A10181`.
The unsigned Desktop binary SHA-256 is
`a89b2357a5f1e7376ea8a533356028ccd5ea5eaec388b14d7623343fd041f520`;
automated checks pass and `release_ready=false` remains correct.

Real-browser desktop/mobile auditing verified the new views and command interactions,
then found and fixed an event-envelope mismatch (`event.v1` versus canonical `v1`) and
response-body leakage on failed reconnect. The generated TypeScript version is now a
literal imported from Go's OpenAPI source and failure cancels the reader before retry.
No unresolved high/medium issue is known. Current estimates are architecture about 98%
(V2 about 99%), complete-product usability about 80-84%, generic Coding Agent workflow
about 77%, and Cyber automation about 20%. ADR 0044 records the decision.

GitHub Actions run `29665187925` passed implementation commit `1151aaf`: TypeScript
console 36s, Windows Desktop shell 2m23s, and Go control plane 3m35s.

## Completed Editor, System Credentials, And Bounded Wake Batch

Non-schema D1-I1/M3/J1 leaves SQLite at v77. `file_edit_proposal.v1` gives a running
Run's active Session a five-minute, one-intent source handle over complete,
untruncated, unredacted UTF-8. Locally bundled Monaco receives no host path and may
only create a pending proposal; review/apply stay separate. `provider_credential.v1`
stores exact supported keys in Windows Credential Manager and returns status only;
non-Windows has no plaintext fallback and changes currently require restart.
`run_wake_worker.v1` starts only from an explicit flag plus control token and consumes
at most one due intent/one Supervisor step per tick without a Tool Runner or
Shell/Local/Docker dependency.

The ordinary integrated gate passed full Go in 327.6s, vet, secure Desktop tags,
deterministic OpenAPI/TypeScript, strict TypeScript, 102 React tests across 28 files,
Vite production build, zero-vulnerability npm audit, and a reproducible Windows double
build. The unsigned binary SHA-256 is
`a0e6aa0a3d15ccc39712f8a0a64d7de06e4a6af426e060b6378b1011c93a1cf6` and remains
`release_ready=false`. The audit fixed credential bounds/provider normalization,
single-Provider failure isolation, post-close worker restart, FileEdit ID/intent drift
after uncertain persistence, post-review replay error typing, unconfigured Provider
empty-model serialization, secret-test snapshotting, and Monaco CDN/dependency
exposure. Desktop and 390x844 mobile UI smoke pass. No unresolved high/medium issue is
known, and no real key, Provider network, Shell, LocalRunner, or Docker operation was
used.

GitHub Actions run `29671519260` passed implementation commit `ee36405`: TypeScript
42s, Windows Desktop 2m31s, and Go control plane 3m54s.

## Completed Safe Recovery, Provider Generations, And Worker Health

Non-schema D1-I2/M4/J2 leaves SQLite at v77. D1-I2 rotates an expired source handle
only while the current Workspace file still matches the previously issued SHA-256;
renderer draft text is not part of reissue. A durable pending proposal is recovered
only as an integrity-checked, handle-free, non-editable Diff. Stale and missing targets
cannot be silently rebased, approved, applied, or reopened by recovery.

D1-M4 builds a complete candidate Provider Registry, validates persisted routes, and
completes credential reads before atomically advancing a generation. Any failure keeps
the old generation active. Router calls capture route and immutable Provider together,
so active calls finish on the old Provider and later calls use the new one. Responses
remain status-only; a successful reload sets restart false.

D1-J2 exposes authenticated read-only `runtime_capabilities.v1` and bounded
`run_wake_worker_health.v1` to ordinary Web and Desktop. Worker state is a closed
`disabled|ready|running|draining|stopped` set with concurrency/max steps fixed at one.
No token, owner, lease, Run, operation, or private error is exposed, and runtime enable,
persistent service, process, Shell, and Docker authority remain false. Public
`RunOnce` callers serialize, reject nil context, and drain before stop.

The cumulative six-slice gate passed final ordinary/race Go in 322.9s/352.8s, vet,
zero-warning staticcheck, zero-finding govulncheck, module verification/tidy, secure
Desktop tags, strict TypeScript, 108 React tests across 29 files, deterministic
OpenAPI/TypeScript, Vite build, zero-vulnerability npm audit, and a reproducible
Windows double build. OpenAPI has 57 paths, 61 operations, and 125 schemas. The
unsigned GUI SHA-256 is
`30a3d9d19e02f32f8ea976fc071bc6942ed06fba3e7cad937310a78e46e74dfc` and remains
`release_ready=false`. Desktop/mobile browser smoke found no horizontal overflow or
console error.

The combined audit fixed mixed Registry generations, candidate credential-read
failure replacing the serving Registry, concurrent reload false failure, inconsistent
list generations, worker construction without a control token, concurrent `RunOnce`,
nil context, missing-file proposal recovery, and recovery-dialog failure behavior. No
unresolved high/medium issue is known. No real key, Provider request, Shell,
LocalRunner, Docker, attack traffic, or external network was used. Current estimates
are architecture about 99% (V2 about 99%), complete-product usability about 87-90%,
generic Coding Agent workflow about 84%, and Cyber automation about 20%. ADR 0046 is
authoritative.

GitHub Actions run `29674460349` passed implementation commit `7d5736e`: TypeScript
console 38s, Windows Desktop shell 2m49s, and Go control plane 3m43s.

## Non-Schema D1-G1/I3/F1 Repository And Code Delivery Batch

D1-G1 adds pure-Go `repository_state.v1` for one exact registered Workspace root.
Parent discovery, redirected `.git`, nested Git-metadata links, subprocesses, network,
remotes, and hooks are rejected or unused. The cancellable metadata walk is capped at
50,000 entries, status at 10,000 entries, and output at 200 canonical relative paths.
Secret-looking path/reference data, host roots, file bodies, and remote configuration
do not enter the DTO.

D1-I3 adds `file_edit_change_set.v1` over at most 100 exact-bound previews. It returns
status and Diff-size metadata while preserving independent per-file review/apply,
explicitly denying batch/atomic mutation, and exposing mixed partial state. D1-F1 adds
a Code-only five-stage Journey that navigates existing Repository, Overview, Actions,
Diffs, and Findings surfaces. It owns no API client or composite mutation and does not
change Cyber mode.

The cumulative six-slice gate passed ordinary Go in 321.7s before audit hardening and
the final-code full race suite in 490.4s, followed by ten repository repetitions.
Vet, zero-warning staticcheck, module verification, zero reachable/imported-package
govulncheck findings, secure Desktop tags, 114 React tests across 31 files, strict
TypeScript, deterministic OpenAPI/TypeScript, Vite, zero-vulnerability npm audit,
isolated mock CLI smoke, and a reproducible Windows double build passed. OpenAPI has
59 paths, 63 operations, and 129 schemas. The unsigned GUI SHA-256 is
`145757cb1a8bbafc9080fdc29f4ada69d34b850ca64f702310ea44578ca677a9` and remains
`release_ready=false`.

The module graph retains no-fix, uncalled `GO-2026-5932` for the transitive openpgp
package; the application does not import or call it. The audit added nested Git
metadata-link rejection and fixed strict-client handling of terminal proposed edits
with zero allowed actions. Desktop/mobile browser checks found no page overflow or
console error. No unresolved high/medium issue is known; no real key, Provider,
Shell, LocalRunner, Docker, hook, attack traffic, or external network was used. Current
estimates are architecture about 99% (V2 about 99%), complete-product usability about
89-92%, generic Coding Agent workflow about 88%, and Cyber automation about 20%.
ADR 0047 records the boundary.

GitHub Actions run `29678257802` passed implementation commit `d69a812`: TypeScript
console 43s, Go control plane 5m32s, and Windows Desktop shell 5m29s.

## Schema v78 D1-G2/V1/F2 Repository Diff, Verification, And Handoff Batch

D1-G2 adds `repository_diff.v1`, a pure-Go exact-root read projection. It returns at
most 50 secret-redacted patches, 64 KiB per item and 512 KiB aggregate, with closed
states for binary, oversized, linked, or unavailable content. Parent discovery,
redirected/nested metadata links, subprocesses, network, remotes, hooks, host roots,
and raw unredacted bodies remain absent.

Schema v78 D1-V1 adds a separate verification capability and immutable
`operator_verification_evidence.v1`. Go redacts and exact-binds one normalized
`pass|fail|unknown` operator observation to the Run/Mission/active Session/registered
Workspace. Transactional Store and SQLite checks bind one metadata event and keep
command/model/approval/authority facts false. Listing is capped at 100 and v77 upgrade
creates no synthetic evidence.

D1-F2 adds read-only Code-only `code_handoff.v1`. It compacts durable Plan, WorkItem,
steering queue, FileEdit change-set, verification, operator-action, and Finding-report
references without private bodies or composite authority. A before/after event
sequence check retries four times and returns conflict rather than a torn snapshot.

The ordinary gate passed full uncached Go in 308.1s, Desktop-tag tests, vet, targeted
zero-warning staticcheck, module verification/tidy, deterministic OpenAPI/TypeScript,
strict TypeScript, 120 React tests across 35 files, Vite production build,
zero-vulnerability npm audit, repository hygiene scans, and a reproducible Windows
double build. OpenAPI is 62 paths/67 operations/143 schemas with SHA-256
`652707A6D9CA72EBBD86B6FD407A382DFBE85B094927C82AFC3765D2648332B3`.
The unsigned GUI SHA-256 is
`2ab74a47794287bac71877172136f02631b5cc9a44febd930e8ee7b1913ba93f` and remains
`release_ready=false`.

Production browser verification exercised record/list/Handoff refresh and Repository
empty state at desktop/mobile widths with no page overflow or console error. The audit
fixed active-Session transactional revalidation, Handoff snapshot consistency, Diff
truncation propagation, strict-client reference/action/truncation checks, CR parity,
and React capability wiring. No unresolved high/medium issue is known. No real key,
Provider, Shell, LocalRunner, Docker, hook, attack traffic, installer, registry,
startup task, or external network was used. Current estimates are architecture about
99% (V2 about 99%), complete-product usability about 92-94%, generic Coding Agent
about 92%, and Cyber automation about 20%. ADR 0048 records the boundary.

GitHub Actions run `29682547524` passed implementation commit `cff7489`: TypeScript
console 42s, Windows Desktop shell 2m34s, and Go control plane including vet and
govulncheck 3m33s.

## H1/H2/H3 And Schema v79 Runtime Blocking Guards

H1 places every enabled in-process Tool behind a default 15-second hard deadline,
with a five-minute construction maximum, stable cancellation/timeout exits, and panic
recovery. Read/list built-ins are context-aware and bounded. Platform-specific opens
admit regular files only and reject FIFO/device/socket inputs before they can block.

H2 introduces one bounded, reference-counted synchronous wait graph. Direct and
indirect cycles fail before edge installation, and Tool/Retriever/Store/Runner nodes
cannot synchronously wait on an Agent. Root Supervisor context, Specialist
parent/child rounds, and Tool Gateway invocations are wired now. Future RAG, Store
callback, Model adapter, and Runner boundaries must enter the same graph.

H3/schema v79 records metadata-only progress fingerprints and fixed counters. Three
identical `continue` actions or six turns without selected structured-state change
atomically produce `supervisor.livelock_detected`, preserve the completed Session turn,
and move the Run to `paused/waiting`. Completion replay is exactly once; reset requires
a later durable operator `paused -> running` transition. Upgrading v78 creates no
synthetic guard or event.

The cumulative six-slice gate passed final uncached Go in 312s and final-code race in
358s, plus 20 Tool/wait-graph and ten progress-guard Store repetitions. Ordinary and
secure-Desktop tests/vet, zero-warning staticcheck, module verification/tidy, no
reachable govulncheck finding, 120 React tests in 35 files, strict TypeScript,
deterministic API generation, Vite, zero npm vulnerabilities, isolated mock-only CLI,
credential/artifact scans, reproducible Windows build, and desktop/mobile browser
checks are green. The unsigned GUI SHA-256 is
`31e0df63d3fbbccac6728ad2322196bee55d57e775a15cc34f752c0632bdc699` and remains
`release_ready=false`.

The audit hardened read-size integer/OOM limits, Go/SQL threshold constraints,
explicit resume evidence, corrupt-row fail-closed handling, and counter saturation.
The module graph retains uncalled `GO-2026-5932`. No unresolved high/medium issue is
known on an enabled path. A non-cooperative third-party goroutine cannot be forcibly
killed by an in-process timeout; real process-tree deadlocks remain for the separate
Runner start/wait/TERM/KILL/orphan gate while Local/Docker execution stays disabled.
No real key, Provider, Shell, LocalRunner, Docker, attack traffic, or external network
was used. ADR 0049 records the boundary. Architecture remains about 99%, complete
product usability about 92-94%, generic Coding Agent usability about 92%, and Cyber
automation about 20%.

GitHub Actions run `29688544340` passed implementation commit `2012bfa`: TypeScript
console 42s, Windows Desktop shell 3m13s, and Go control plane including vet and
govulncheck 3m54s.

中文复核：当前启用链路已经分别防住 Tool 永久阻塞、同步依赖成环和 Run 无进展空转；
三者都失败关闭并可审计。真实宿主机/容器进程仍未开放，所以端口、句柄和进程树级死锁
必须等独立 Runner 生命周期门禁，而不能把 v79 当作进程隔离证明。

## Schema v80 D1-G3/V2/F3 Repository History, Verification Plan, And Export Batch

D1-G3 adds pure-Go `repository_history.v1` for the exact registered Workspace root.
It returns at most 50 first-parent commits and 64 local branches after bounded scanning.
Commit subjects are normalized, bounded, and secret-redacted. Author/email/body/remote/
root data, subprocesses, network, and hooks remain absent; redirected or linked Git
metadata fails closed.

D1-V2/schema v80 adds immutable `operator_verification_plan.v1` with up to 32 ordered
operator checks. Plans are exact-bound to a Code Run, active Session, Workspace,
metadata event, and digests. They remain guidance-only and separate from v78 outcomes;
command/model/result inference/approval/authority fields are fixed false by Go and SQL.

D1-F3 exports one stable Code Handoff as at most 256 KiB of Markdown or JSON. The
wrapper carries a source event high-water mark, byte count, MIME type, safe filename,
and SHA-256. The strict TypeScript client recomputes the digest and source binding.
Export cannot resume, accept, apply, mutate, or execute.

The ordinary gate passed uncached full Go in 334.6s, post-audit focused Repository/
Application/Store/HTTP tests, vet, 124 React tests across 37 files, strict TypeScript,
deterministic API generation, and Vite production build. OpenAPI is 65 paths, 71
operations, and 155 schemas with SHA-256
`99887F651B563C56C87D19C5624EDD776AFC29AA6095EAB8C685E6767C165E7F`.
Chrome-extension checks of the final production bundle found no root/email leak,
inferred verification result, page overflow, console warning, or console error.

The audit fixed exact-limit plan inventory parsing, hostile Git counter saturation,
stale idempotency-key reuse after editing a failed plan, and premature object-URL
revocation. No unresolved high/medium issue is known. No real
key, Provider, Shell, LocalRunner, Docker, hook, attack traffic, or external network
was used. Architecture is about 99%, complete-product usability about 93-95%, generic
Coding Agent usability about 93%, and Cyber automation about 20%. ADR 0050 records the
boundary.

GitHub Actions run `29695882120` passed implementation commit `d70d96c`: TypeScript
console 43s, Windows Desktop shell 2m39s, and Go control plane including vet and
govulncheck 3m56s.

## Schema v81 D1-G4/V3/R1 Exact Commit, Association, And Runner Lifecycle Batch

D1-G4 adds pure-Go `repository_commit_detail.v1` for one exact lowercase SHA-1 object
at the exact registered Workspace root. It compares the commit tree with its first
parent and returns at most 200 canonical path entries with added/modified/deleted,
content-change, and regular/executable/symlink/submodule mode metadata. Author/email/
body, blob content, remote/root, checkout/ref mutation, subprocess, network, and hooks
remain absent. Redirected metadata, links, malformed trees, and missing objects fail
closed.

D1-V3/schema v81 adds immutable plan-item/evidence associations. One evidence may
answer exactly one earlier plan item, while an item may retain multiple contradictory
observations. Exact Code Run/active Session/Workspace/plan/item/evidence/event/
operation/digest binding is repeated in Go, the transactional Store, and SQLite.
Coverage is a bounded per-item pass/fail/unknown count plus unobserved state, never an
inferred aggregate result.

R1 adds `runner_lifecycle_contract.v1` for simulation-only backends. It covers
start/wait, pre-cancellation, timeout, shared wait-graph admission, TERM/KILL grace,
final inspect/reap, partial-start cleanup, invalid-identity cleanup, and orphan cleanup.
There is no CLI, HTTP, Desktop, Agent, LocalRunner, Docker, `os/exec`, or product
capability wiring.

The cumulative six-slice robustness gate passed final uncached Go in 509s and full
race in 341s, ordinary/secure-Desktop tests and vet, zero-warning staticcheck, module
verify/tidy, zero reachable govulncheck findings, 127 React tests across 37 files,
strict TypeScript, deterministic OpenAPI/TypeScript, Vite, zero-vulnerability npm
audit, isolated mock-only CLI, privacy/artifact scans, reproducible Windows build, and
desktop/mobile Chrome checks. OpenAPI is 68/74/163 with SHA-256
`CFAD160A85306B2602F95A62298828DB86BDFAAF6D55F47BA468860079C42E8D`; generated
TypeScript schema SHA-256 is
`CCA5EF8B86E7F0D494E7B2BAF4FCA92FBE3FCB9C3A54E58D4A3C3B77028D5B73`. The unsigned
GUI SHA-256 is `77fb4d6fede1c1e3a0c3f3e9d39581e28f7a6880e0e25b222dcf0d3c701d1213` and remains
`release_ready=false`.

Chrome recorded and recovered one plan, pass observation, and explicit association as
`1/1 observed` plus `1 linked`, with no page-level overflow or console warning/error.
The audit replaced a Git tree walker that could silently skip missing subtree objects,
fixed v81 downgrade-trigger cleanup ordering, saturated redaction counters, constrained
the OpenAPI control whitelist, and cleaned partial/invalid Runner starts. No unresolved
high/medium issue is known on an enabled path. The module graph retains only unimported/
uncalled transitive `GO-2026-5932`. No real key, Provider, Shell, LocalRunner, Docker,
hook, attack traffic, or external network was used. Architecture remains about 99%,
complete-product usability about 94-96%, generic Coding Agent usability about 94%, and
Cyber automation about 20%. ADR 0051 records the boundary.

## Schema v82 Conservative Context And Cumulative Handoff Memory Batch

C1 makes token planning conservative for multilingual content. ASCII uses the larger
word/four-character estimate, non-ASCII counts UTF-8 bytes, and every addition
saturates. C2 adds `model_context_window.v1` with a 32,768-token fallback, 1,024 safety,
1,024 default output, and 4,096 output cap. Complete Root/Specialist requests include
message/tool/schema cost; only oldest ordinary history can be removed. Mandatory
overflow fails before Provider activity. Exact per-model overrides swap with Router
generations but have no user-facing configuration surface yet.

C3/schema v82 makes context handoffs cumulative and append-only. Active history still
compacts above eight messages and keeps four. The 4,000-character handoff retains at
most 12 prioritized provenance records with an exact predecessor ID, row/record
digests, cumulative compacted and omitted counts, monotonic ordinal, and Session-message
ID high-water. SQLite rejects
mutation, deletion, and stale forks; Go verifies on read. V0 rows are preserved and
folded once as non-authoritative history. Only provenance-confirmed operator or Go
control records can retain instruction authority; arbitrary files and model/tool text
remain untrusted evidence and are not automatically loaded from `AGENTS.md` or README.

The uncached full Go suite passed in 348.5 seconds. Changed-package `go vet`, strict
TypeScript, and 127 Vitest tests in 37 files passed. The audit fixed the original loss
of earlier summaries across repeated compaction, separated handoff retention into a
dedicated 12-record cap, initialized zero-value Router maps, corrected v81 downgrade-fixture ordering, bounded/redacted source references, clamped clock rollback, and added message-high-water crash recovery.
No unresolved high/medium issue is known. No real Provider, key, Shell, LocalRunner,
Docker, hook, attack traffic, or external network was used. ADR 0052 records the
boundary.

## D1-G5/V4/R2 Exact Preview, Handoff Coverage, And Process Conformance

D1-G5 adds pure-Go `repository_commit_file_preview.v1`. It exact-binds the registered
Workspace root, lowercase commit object, and canonical path; accepts only regular or
executable UTF-8 text; caps input at 64 KiB and redacted projection at 128 KiB; and
returns projected-content SHA-256 with non-authorizing provenance. Links, binary and
oversized files, unavailable objects, raw blobs, roots, checkout/ref mutation,
subprocesses, network, remotes, and hooks remain absent.

D1-V4 adds `operator_verification_plan_coverage.v1` to `code_handoff.v1` and both export
formats. At most 100 flat plan-item references carry only digests, explicit outcome
counts, and the latest association sequence. Contradictory observations remain visible;
private plan/evidence bodies and aggregate result inference are absent. Go and the
strict TypeScript client independently verify bindings, bounds, duplicate identities,
counts, digests, sequences, and closed authority fields.

R2 renames the lifecycle backend marker to `NonProductOnly` and adds real OS
conformance only in `_test.go`. Windows uses a private kill-on-close Job Object; Unix
uses a private process group. Tests start only the current Go test binary and prove
cooperative termination, forced-kill escalation, and child cleanup after parent exit.
No product package can construct these adapters, and no Local/Docker start authority
is added.

The six-slice robustness gate passed uncached ordinary Go in 380 seconds and full race
in 411.2 seconds. Post-audit focused ordinary/race tests, ordinary and secure-Desktop
tests/vet/staticcheck/govulncheck, module verify/tidy, 127 Web tests across 37 files,
strict TypeScript, deterministic OpenAPI/TypeScript, Vite, zero npm vulnerabilities,
isolated mock-only CLI, privacy/artifact/process-entry scans, Linux runner-test binary
cross-compilation, and a reproducible Windows build passed. OpenAPI is 69 paths, 75
operations, and 167 schemas with SHA-256
`C548ADCBFB4BF271009348A36352E987FBF4CA10681F4B9C7CC694543487FDF6`.
The TypeScript schema SHA-256 is
`6093BB23C1A413154027FF3283AD2485DC3F44C8763949C1A45B7D066B7BB914`.
The unsigned GUI SHA-256 is
`44d54bf9d50b7cd99b89f5089833823ce0337bb0e0158ec16ef6aa9a5b415614` and remains
`release_ready=false`, without installer or registry writes.

The audit fixed platform-width coverage-count addition, negative/empty aggregate event
facts, and duplicate plan/count acceptance at the narrow Store boundary. No unresolved
high/medium issue is known on an enabled path. The dependency graph retains one
required-module advisory that is not imported or called. User test keys are absent;
no real Provider, Shell, LocalRunner, Docker, hook, attack traffic, or external network
was used. Architecture is about 99%, complete-product usability about 95-97%, generic
Coding Agent usability about 95%, and Cyber automation about 20%. ADR 0053 is
authoritative.

## D1-G6/V5/R3 Exact File History, Verification Drilldown, And Exit Evidence

D1-G6 adds pure-Go `repository_file_history.v1`: one exact canonical path at one exact
registered root, current HEAD and first-parent history, at most 512 scanned commits and
50 returned changes. The projection contains bounded redacted subjects, object/time,
change status, and mode metadata only. It exposes no raw blob, patch, identity/body,
remote/root, rename inference, checkout/ref mutation, subprocess, network, or hook.

D1-V5 adds `operator_verification_plan_item_coverage.v1`: one exact Run/plan/ordinal may
read at most 100 exact immutable association records and explicit outcomes. Plans,
evidence, and results remain separate; private bodies, operator identity, aggregate
verdicts, command/model execution, approval, and authority are absent. Store,
application, HTTP, and strict TypeScript validate exact ownership, digests, counts,
ordering, uniqueness, truncation, and false-authority fields.

R3 adds `runner_exit_evidence.v1` only to the internal `NonProductOnly` lifecycle. After
the process tree is proven reaped, tests may record exit code and per-stream observed
bytes, a bounded 64 KiB prefix digest/count, and truncation. Raw output is not returned,
and there is no product process starter or CLI/HTTP/Desktop/Agent/Local/Docker wiring.

The ordinary three-slice gate passed uncached Go in 373.3 seconds, focused race, vet,
affected-package staticcheck, module verify/tidy, 37 files/127 Web tests, strict
TypeScript, deterministic OpenAPI/TypeScript, Vite, zero npm vulnerabilities,
Desktop-tag tests, Linux test-binary cross-compilation, and reproducible Windows builds.
OpenAPI is 71/77/170 with SHA-256
`C78A701600F8535A9C2398C12B3AAA7A695A93AD58913010D8904ADEED121625`;
the TypeScript schema SHA-256 is
`977B8EEE7E9A268040453E0ADFB6FFB4C58489D4B90B94177473DC4B882E4740`;
the unsigned GUI SHA-256 is
`c96047d7f3ea0afbe3b2f54f1c4ded197a861b29d644cb2edb449c8b3e46b031` and remains
`release_ready=false`.

The audit corrected rejection of valid non-monotonic Git commit clocks and closed two
verification-validation gaps around duplicate count rows and inconsistent/duplicate
truncated associations. No enabled path has a known unresolved high/medium authority
issue. No real Provider/key, Shell, LocalRunner, Docker, hook, attack traffic, or
external network was used. Architecture is about 99%, complete-product usability about
95-97%, generic Coding Agent usability about 95%, and Cyber automation about 20%.
ADR 0054 is authoritative.

## D1-G7/V6/R4 History Navigation, Verification Pagination, And Runtime Evidence

D1-G7 connects each exact-file-history row to the existing exact-commit detail contract
and, only for regular/executable files, the existing redacted preview contract. The
renderer submits only the projected Workspace/object/path identities. Deleted, symlink,
and submodule rows remain non-previewable. No raw Git content or mutation surface was
added.

D1-V6 adds strict shared pagination to one exact verification item. The cursor is
opaque, route-scoped, and bounded to a 100,000-row starting window. SQLite uses
immutable event/ID order plus one-row lookahead; Go and TypeScript validate exact
binding, digests, counts, page shape, ordering, uniqueness, outcomes, and closed
authority. React loads 25 older references explicitly and rejects aggregate/high-water
drift or duplicate/non-descending rows across the live pages.

R4 adds `runner_runtime_evidence.v1` only inside `NonProductOnly`. Post-reap evidence
may contain bounded stdin byte/digest facts with no raw/inherited input, captured stdio
with zero extra/inherited descriptors and no names/paths, and bounded wall/parent CPU/
optional peak-resident metadata with no raw/network telemetry. Exit and runtime records
validate under separate bounded contexts and commit atomically. Invalid or changing
evidence yields `StopEvidenceFailed`; test-only OS adapters remain unreachable from
product paths.

The cumulative six-slice robustness gate passed final ordinary/race Go in 377.3/409.8
seconds, ordinary/secure Desktop test and vet, full vet/staticcheck, both govulncheck
paths, module verify/tidy, 37 files/127 Web tests, strict TypeScript, deterministic
OpenAPI/TypeScript, Vite, zero npm vulnerabilities, isolated mock-only CLI, privacy/
artifact/process-entry scans, Linux Runner cross-compilation, and reproducible Windows
dual build. OpenAPI remains 71/77/170. The unsigned GUI SHA-256 is
`1d51529b1a6d7d90e121e770faa54c9f4d77b4a96d3c0d920fe091178a299da2` and remains
`release_ready=false`. No enabled path has a known unresolved high/medium issue; no
real Provider/key, Shell, LocalRunner, Docker, hook, attack traffic, external network,
installer, registry mutation, or product process start was used. ADR 0055 is
authoritative.

## D1-G8/V7/R5: Exact Commit Comparison, Snapshot Pagination, And Runner Control Evidence

D1-G8 adds pure-Go `repository_commit_comparison.v1` for two exact lowercase local
commit objects in one registered Workspace. It uses the existing bounded tree metadata
projection, does not require an ancestor relation, and excludes author/body/blob/patch,
remote/root, rename inference, mutation, process, network, hooks, and authority. React
uses a Workspace-bound two-step base/head selection and cannot request symbolic refs.

D1-V7 freezes exact-item aggregate counts at the first page's association event high-
water, then uses a descending event-sequence/association-ID keyset. The opaque cursor is
route-scoped and carries snapshot, anchor, and consumed count; SQLite and Go recompute
the anchor rank before continuing. Later appends cannot shift prior pages. The hard
100,000-row window ends with `page.truncated=true` and no invalid cursor.

R5 adds `runner_resource_limit_evidence.v1` and
`runner_termination_cause_evidence.v1` inside `NonProductOnly`. They bind normalized
wall timeout/grace controls and Go's process-exit/cancel/deadline/wait/orphan/partial-
start classification to wait/terminate/kill. CPU and memory limits remain unconfigured,
OS resource enforcement unverified, signal identity absent, and product execution false.
Exit/runtime/resource/cause evidence validates and commits atomically after reaping.

The integrated gate passed uncached Go in 391.1 seconds, focused race, full vet and
zero-warning staticcheck, module verification, ordinary/secure Desktop, 37 files/128
Web tests, strict TypeScript, deterministic OpenAPI/TypeScript, Vite, zero high npm
vulnerabilities, and reproducible Windows dual build. OpenAPI is 72/78/171; hashes are
`839C731B4D96B9F60A1EB26A0178D0C6212282C0E1287CFC233E7C6AA9520373` and
`741D882B9213C7AE8244FA90648D08FC351A547334E44CCCA3319C439D4E4D9F`.
The unsigned GUI SHA-256 is
`748411c3b3dfd56768c814fd06b6da7e5e81dcd636ad69b658d862afca313e01` with
`release_ready=false`. The review found no known unresolved high/medium issue on an
enabled path. No real Provider/key, Shell, LocalRunner, Docker, hook, attack traffic,
external network, installer, registry mutation, or product process start was used.
ADR 0056 is authoritative.

## D1-G9/V8/R6: Comparison Preview, Verification Snapshot, And Runner Timeline Evidence

D1-G9 connects each comparison side to the existing
`repository_commit_file_preview.v1` boundary. Added regular/executable files expose
head only, deleted files base only, and modified regular/executable files may expose
both. Symlinks, submodules, and absent sides remain unavailable. React binds selection
to Workspace/object/path and displays the exact returned hash/path; no Git route,
content authority, mutation, process, network, or hook was added.

D1-V8 adds deterministic Markdown/JSON download receipts over one exact verification
item's current frozen high-water. `operator_verification_plan_item_snapshot_export.v1`
binds exact Run/Session/Workspace/plan/item digests, explicit outcome counts, at most 100
descending references, truncation, content SHA-256/bytes, safe filename, fixed MIME, and
a 256 KiB cap. It includes no private body or identity, infers no verdict, persists no
acceptance, grants no approval/authority, and starts no execution. TypeScript rechecks
the complete envelope and content before download.

R6 adds `runner_lifecycle_timeline_evidence.v1` and
`runner_deadline_budget_evidence.v1` inside `NonProductOnly`. The first is only a
logical sequence of start/trigger/optional TERM/KILL/reap/evidence facts, with no wall
clock, backend timing, or process identity. The second enumerates independent Go
context ceilings and applied flags without claiming one cumulative deadline or any
CPU/memory/OS quota. All six post-reap records validate before atomic assignment;
test-only OS adapters and the no-product-starter boundary remain unchanged.

The complete six-slice gate passed ordinary/race Go in 387.3/395.8 seconds, ordinary
and secure-Desktop test/vet/staticcheck/govulncheck, full vet/staticcheck, module
verify/tidy, 37 files/129 Web tests, strict TypeScript, deterministic OpenAPI/TypeScript,
Vite, zero high npm vulnerabilities, isolated mock-only CLI, privacy/product-entry
scans, Linux Runner test-binary cross-compilation, and reproducible Windows build.
OpenAPI is 73/79/172; hashes are
`8FF7E6A39132ED46DA828009D6D7A603D05B862AEA734E4D8C3E13838DD8A8AE` and
`FE852EEC8B561D14BD5C3FD1411B2F1930C8A80F15551D071DD3356236BA3503`.
The unsigned GUI SHA-256 is
`7aa5c3bf67a0af12e51e396977632e5dcc21c74dc04411d3fec7b6f09719aeef` with
`release_ready=false`.

Audit found and fixed one low-risk regression: a shared query helper normalized export
format whitespace. Snapshot and existing Handoff exports now require exactly one
byte-exact format value, with missing/duplicate/padded regressions covered. No known
unresolved high/medium issue exists on an enabled path. No real Provider/key, Shell,
LocalRunner, Docker, hook, attack traffic, external network, installer, registry
mutation, or product process start was used. ADR 0057 is authoritative.

## D1-G10/V9/R7: Paired Preview, Snapshot Receipts, And Evidence-Set Digest

D1-G10 composes two existing exact redacted file-preview calls into one paired review
workspace. Selection is exact Workspace/base/head/path-bound, both available panes
repeat the returned hash/path, and one-sided changes explicitly render the absent side.
It adds no Repository route, raw content class, Git mutation, process, network, hook, or
authority.

D1-V9/schema v83 adds append-only
`operator_verification_plan_item_snapshot_receipt.v1`. POST rebuilds the deterministic
snapshot and requires an exact digest/high-water plus explicit metadata confirmation.
Inside one write-locked transaction Store rechecks the active Code Session, Workspace,
plan/item digests, current association high-water/counts/truncation, then appends the
event and metadata-only receipt. Update/delete and stale new operations fail closed;
identical committed intent replays. No snapshot body is stored, v82 upgrade fabricates
no row, and public history omits recorder identity while fixing snapshot/result
acceptance, inference, rewrite, approval, authority, and execution to false.

R7 adds `runner_evidence_set_receipt.v1` over the fixed six-record post-reap tuple. The
bounded map-free canonical JSON is hashed and discarded. Only protocol inventory,
SHA-256, bytes, and closed semantics remain. All six records plus receipt validate
before atomic assignment; no cross-record wall-clock order, raw output, process
identity, OS-limit verification, or product execution is claimed.

The three-slice functional gate passed uncached Go in 394.1 seconds, full vet, Desktop
boundary tests, 37 files/129 Web tests, strict TypeScript, Vite, deterministic OpenAPI/
TypeScript, and reproducible Windows build. OpenAPI is 74/81/176 with hashes
`7E50A343391F167989E871828B1494F45E3A02581198D5B880C3FC3E795B521D` and
`A693C4E62D65B7D39A5E5668EA319F57E97613AA61234B0658ABC9CBF80F9334`.
The unsigned GUI SHA-256 is
`d5e37e193223a41939598edceb77a92637430b0c87c52233cdafb9c2fda10bb5` with
`release_ready=false`.

Audit fixed three low-risk contract/verification issues: control fields are explicit
rather than relying on unsupported embedding, inventory protocol has an exact v1 enum,
and authenticated live-route coverage constructs the exact valid receipt request. The
focused route passed five times and the final full-suite wrapper propagated exit code 0.
No known unresolved high/medium issue exists on an enabled path. No real Provider/key,
Shell, LocalRunner, Docker, hook, attack traffic, installer, registry mutation, or
product process start was used. ADR 0058 is authoritative.

## D1-G11/V10/R8: Paired Navigation, Receipt Reviews, And Golden Vectors

D1-G11 navigates previous/next only inside the bounded exact comparison changes already
returned by Go. Each selection remains exact Workspace/base/head/path-bound and uses the
existing redacted base/head preview calls; unavailable sides are not queried. It adds no
Repository route, raw content class, Git mutation, process, network, hook, or authority.

D1-V10/schema v84 adds one append-only
`operator_verification_plan_item_snapshot_receipt_review.v1` per exact receipt. The only
decisions are `metadata_confirmed` and `metadata_disputed`. Explicit non-authorizing
confirmation, a normalized idempotency key, exact receipt ID/content SHA-256/event
sequence, and an active Code Session are required for a new write. Run writer locking,
transactional binding rechecks, an event-linked SQLite trigger, one-receipt uniqueness,
and immutable update/delete triggers preserve exact replay and fail closed on changed,
duplicate, stale, or cross-Run intent. Private reviewer identity never enters the public
API. Result/snapshot acceptance, inference, rewrite, approval, authority, execution,
and private content/identity inclusion remain false in every public item and inventory.

R8 adds normal-exit and forced-timeout canonical golden vectors for the existing
`runner_evidence_set_receipt.v1`. Windows and Linux rebuild the six typed records and
pin bytes, digest, protocol ordering, and closed semantic flags. No raw process data,
canonical runtime body, or product Runner starter is introduced.

The cumulative six-slice robustness gate passed ordinary/race Go in 357.6/383.4
seconds, ten focused race repetitions, ordinary and secure-Desktop test/vet,
zero-warning staticcheck, two zero-reachable-finding govulncheck paths, module verify/
tidy, 37 files/130 Web tests, strict TypeScript/Vite, zero npm vulnerabilities,
deterministic API generation, and reproducible Windows dual build. OpenAPI is
75/83/180; the unsigned GUI SHA-256 is
`3bbf545b5ee07597d32345a8dce4f49f063475d881b164a18abf00fd5ff9bc6f`, with
`release_ready=false` pending the manual Windows 10/WebView2 matrix.

Audit fixed four low-risk issues: unrelated formatting churn from a long Go identifier,
stale review actions after successful mutation plus failed refetch, signed event-
sequence pre-overflow rejection, and v84 trigger ordering in historical downgrade
fixtures. No known unresolved high/medium issue exists on an enabled path. No real
Provider/key, Shell, LocalRunner, Docker, hook, attack traffic, external network,
installer, registry mutation, or product process start was used. ADR 0059 is
authoritative.

## D1-G12/V11/R9: Keyboard Preview, Handoff Reviews, And Receipt Compatibility

D1-G12 makes the existing paired preview a focusable keyboard region. Opening moves
focus inside; plain left/right arrows navigate only existing bounded candidates;
Escape or the close icon dismisses the preview and restores focus to its exact trigger.
Modified shortcuts and disabled bounds do nothing. It adds no Repository request,
Git/content authority, process, network, hook, or mutation.

D1-V11 adds `verification_snapshot_receipt_reviews` to the regenerable Code Handoff
and Markdown/JSON exports. It returns bounded confirmed/disputed totals and at most
twenty review/receipt references containing opaque IDs, exact digest, receipt/review
event sequences, closed decision, and time. Application independently verifies
Run/Session/Workspace binding, uniqueness, and strict descending chronology. Reviewer
identity, operation key, bodies, acceptance, inference, rewrite, approval, authority,
and execution remain absent or false.

R9 adds a side-effect-free 8 KiB strict decoder for complete
`runner_evidence_set_receipt.v1` envelopes. Unknown/missing/duplicate fields, trailing
JSON, invalid UTF-8, wrong types, future protocols, record mismatch, digest mismatch,
and authority widening fail with stable typed codes. One valid baseline and eleven
rejection vectors run in ordinary and Windows CI. There is still no product import,
filesystem/network/subprocess use, or Runner starter.

The three-slice gate passed `go test ./... -count=1` in 403.0 seconds, repeated focused
HTTP/Runner tests, vet, 37 files/130 Web tests, strict TypeScript, Vite, zero high npm
vulnerabilities, deterministic OpenAPI/TypeScript generation, secure Desktop tests,
and a reproducible Windows build. OpenAPI is 75/83/182; the unsigned GUI SHA-256 is
`a02843a00fc050d9eee51426fc460a0b40eb3413a256c6fb855a838b562c9a72`, with
`release_ready=false` pending the manual Windows 10/WebView2 matrix.

Audit fixed four low-risk issues: exact receipt digest omission in Markdown, missing
independent uniqueness/order checks at the projection boundary, incomplete JSON export
validation of false authority fields, and a missing OpenAPI digest pattern. No known
unresolved high/medium issue exists on an enabled path. No real Provider/key, Shell,
LocalRunner, Docker, hook, attack traffic, external network, installer, registry
mutation, or product process start was used. ADR 0060 is authoritative.

## D1-G13/V12/R10: Exact Review Navigation, Journey Audit Facts, And Envelope Golden Vectors

D1-G13 treats every Handoff review row as an untrusted navigation reference. Verify must
independently match all review metadata, the exact receipt ID/digest/event, and current
plan/item digests before expanding and focusing the existing receipt projection. Missing,
truncated, stale, or drifting data fails closed without fallback. The target is ephemeral
component state, is cleared after leaving Verify, and cannot mutate, approve, accept,
resume, or execute.

D1-V12 shows at most three metadata-only, non-authorizing receipt-review facts in Code
Journey. It preserves confirmed/disputed counts, event/time metadata, and source
truncation, and routes clicks through the same exact Verify matching path. No new API,
reviewer identity, private body, operation key, browser persistence, or capability is
introduced.

R10 pins two internal accepted receipt-envelope encodings at 660 bytes and exact SHA-256,
then requires strict decode, full typed-record compatibility, and byte-identical
re-encoding. It is selected by the existing Linux/Windows CI expression and remains a
test-only pure-function boundary with no product import or process starter.

The cumulative six-slice robustness gate passed ordinary/race Go in 421.0/509.5 seconds,
full vet/staticcheck/module/two-path govulncheck, 37 files/134 Web tests, strict
TypeScript, deterministic API generation, Vite, zero npm vulnerabilities, secure
Desktop tests/vet, and a reproducible Windows dual build. OpenAPI remains 75/83/182;
the unsigned GUI SHA-256 is
`7ae75f36c2291fbf9e7d9e72071ae8d8534f4e27dd56c6d34bd04dc064f47a19`, with
`release_ready=false` pending the manual Windows 10/WebView2 matrix.

Audit fixed five low-risk state/diagnostic issues: an ambiguous focus-key encoding,
missing plan/item digest cross-binding, stale target reuse, hidden exactly-three-item
source truncation, and focus styling after later projection drift. No known unresolved
high/medium issue exists on an enabled path. No real Provider/key, Shell, LocalRunner,
Docker, hook, attack traffic, external network, installer, registry mutation, or product
process start was used. ADR 0061 is authoritative.

## P10-A1/A2/A3: Go-Owned Analyzer Protocol, Rust Fixture, And Shared Vectors

P10-A1 adds the pure Go `internal/analyzer` protocol owner. It strictly validates
`analyzer_protocol.v1`, `analyzer_result.v1`, and `analyzer_error.v1`; fixes request,
decoded-input, output, timeout, identifier, media-type, Base64, and JSON-depth limits;
requires filesystem, network, subprocess, and environment capabilities to be explicitly
false; and exposes fourteen stable error codes. Unknown, duplicate, missing, trailing,
future, malformed, oversized, or authority-widening input fails closed without reflecting
parser details. The package imports no product process starter.

P10-A2 adds the first Rust workspace and the development-only
`universal-code-analyzer-fixture`. The locked Rust 1.97.1 tool accepts one bounded stdin JSON
request and emits one bounded stdout JSON envelope containing only media type, byte count,
SHA-256, UTF-8, and line-count metadata. Its input has no path, URL, command, environment,
credential, model, Run, Session, network, persistence, or authority field, and the output
never returns source bytes.

P10-A3 makes Go and Rust independently validate five shared vectors that pin every protocol
ID, limit, exit code, error code, exact output JSON, stdout byte count, and SHA-256. CI now
has a separate Rust fmt, locked-test, and zero-warning clippy job, while the Go job names the
shared-vector check before its full suite. The three-slice functional gate covered the
394.6-second full Go suite, vet, protocol fuzzing, Rust unit/integration tests, fixture
success/denial smokes, Web/API regression, secure Desktop, reproducible Windows build, npm
audit, and RustSec. The unsigned GUI SHA-256 is
`69ed40aede0cfc23e075df824fecf6c1ef7b4b0586a8f4b685b7d8aa95dde3b4`, with
`release_ready=false`. Review fixed five low-risk validation/coverage issues; no known
unresolved high/medium issue exists on an enabled path. Schema/OpenAPI remain v84 and
75/83/182. ADR 0062 is authoritative.

## P10-B1/B2/B3: Inert Registry, ZIP Inventory, And Adversarial Vectors

P10-B1 adds a fixed Go-owned `analyzer_descriptor.v1` Registry. Its two descriptors are
sorted and clone-isolated; all capability and product-authority values are false. There
is no dynamic registration API and no executable, command, path, URL, or starter field.

P10-B2 adds strict `archive.inventory.v1` generation and validation. Only the existing
maximum-64-KiB inline payload is accepted. Go parses at most 32 central-directory entries,
128 bytes per name, and 2,048 aggregate name bytes without calling `File.Open`. Declared
entry/total sizes and integer compression ratios are bounded risk metadata, never
allocation or extraction instructions. Eight sorted path/duplicate/size/ratio risks and
all metadata-only/no-read/no-extraction/false-capability claims are independently
recomputed during result validation.

P10-B3 pins `rawzip 0.5.1` and mirrors the same pure function in Rust. It uses in-memory
central-record iteration only; `rawzip` has no transitive crate and forbids unsafe code.
Go and Rust independently verify five exact benign/traversal/duplicate/oversized/ratio
ZIP vectors plus output JSON bytes and SHA-256. CI explicitly names both Go vector suites.

The cumulative six-slice gate passed full ordinary/race Go in 380.2/401.5 seconds,
twenty additional analyzer race repetitions, about 12.99 million fuzz evaluations,
full vet/staticcheck/govulncheck,
module verify/tidy, seven Rust unit plus two shared-vector tests, fmt/clippy, 37 files/134
Web tests, strict TypeScript, deterministic 75/83/182 OpenAPI, Vite/npm, secure Desktop,
and a reproducible Windows dual build. The unsigned GUI SHA-256 is
`871c6270de44f3d6aecd31064127cdbfb400c5d6e6936e44698bcc30b0c611db`, with
`release_ready=false`. RustSec loaded 1,166 official advisories and scanned 42 locked
crate dependencies with zero known vulnerabilities. Review fixed low-risk strict-array,
hostile-size/name-classification, warning/deprecation, and declared-CRC evidence-label
issues. No known
unresolved high/medium issue exists on an enabled path. Schema/OpenAPI remain v84 and
75/83/182. ADR 0063 is authoritative.

## D1-UX1/UX2/UX3: Universal-Code Brand And Dual-Surface Desktop Shell

D1-UX1 centralizes the user-visible product name as Universal-Code across Go build information,
CLI/TUI/Desktop labels, generated workspace text, Agent prompts, React metadata, and the
connection gate. The `universal-code` command, Go module, data directory, environment names,
HTTP compatibility headers, credential targets, OpenAPI identity, SARIF identity, and
Windows class name remain unchanged to avoid a destructive compatibility migration.

D1-UX2 installs the exact supplied workspace background and Universal-Code wordmark plus a separately
generated and approved Settings background. Workspace content is
a cream 90%-opaque surface. Selected tasks, Runs, and Settings rows share a warm dark base,
orange icon and CSS brush, and cream text. D1-UX3 adds real Settings navigation, bounded
runtime-capability facts, display-only density persistence, sidebar controls, and desktop/
mobile layouts with no horizontal overflow. The renderer receives no credential, Policy,
model, tool, Shell, Docker, filesystem, subprocess, or persistence authority.

The gate passed 400.5 seconds of uncached full Go tests, full vet, 38 files/137 React
tests, strict TypeScript, deterministic OpenAPI, Vite, zero-vulnerability npm audit,
7+2 locked Rust tests, fmt/clippy, secure Desktop test/vet, and a reproducible Windows
dual build. In-app-browser visual checks passed at 1440x900 and 390x844. Schema/OpenAPI
remain v84 and 75/83/182, and the four progress estimates remain 99%, 95-97%, 95-96%,
and 20% rather than increasing on visual work alone.

## P10-C1/C2/C3: Non-Starting Invocation Candidate And Sealed Bridge

P10-C1 adds `analyzer_invocation.v1`, a Go-owned metadata candidate that embeds the exact
fixed descriptor and binds canonical descriptor/request plus decoded inline-input digests.
The body and Base64 are absent, and every capability plus product invocation, process start,
file input, result persistence, and Artifact commit authority remains false. Strict decoding
and reconstruction reject schema, digest, limit, descriptor, or authority drift.

P10-C2 adds a package-sealed bridge with only DisabledTransport and deterministic
FakeTransport. It enforces the request deadline and stdout bounds, classifies exact exit
semantics, validates the descriptor-selected result, requires deterministic success/rejection bytes to match
deterministic recomputation from the current request, and emits a strict metadata-only
`analyzer_invocation_outcome.v1`. It has no executable, filesystem, network, environment,
stderr, process identity, persistence, or product package dependency.

P10-C3 fixes eight failure vectors and byte-identical replay after candidate reconstruction:
crash, cancellation while waiting, timeout, malformed/future result JSON, wrong analyzer,
oversized stdout, and unknown exit. Candidate and outcome fuzz targets enforce bounded,
idempotent accepted envelopes.

The cumulative six-slice robustness gate passed final uncached full ordinary/race Go in
418.5/459.2 seconds, twenty extra final-code analyzer race rounds, about 4.65 million batch
fuzz executions, vet/staticcheck, two govulncheck paths with zero reachable findings,
module verify/tidy, 7+2 locked Rust tests, fmt/clippy/RustSec, 38 files/137 Web tests, strict
TypeScript, deterministic OpenAPI, Vite/npm, secure Desktop, and a reproducible Windows dual
build. The unsigned GUI SHA-256 is
`82a5f7b4f012c0bc39da13d3b00cc98831e8002653a4a59f54d58f63e7126b50` and release readiness
remains false. Four validation/integrity issues were fixed before the final gate, including
rejection of valid archive success/error output replayed across different inputs with one request ID;
no known unresolved high/medium issue exists on an enabled path. Schema/OpenAPI remain v84
and 75/83/182. ADR 0065 is authoritative.

Architecture completion remains about 99%, complete product usability about 95-97%, generic
Coding Agent usability about 95-96%, and Cyber automation about 20%. This internal bridge
does not yet create an end-user analyzer workflow.

## P10-D1/D2/D3: Test-Only Analyzer Subprocess Conformance

P10-D1 adds strict `analyzer_executable_identity.v1` and
`analyzer_invocation_preflight.v1` records. They bind the exact descriptor/protocols, target
GOOS/GOARCH, executable byte count, and SHA-256 while omitting bytes, path, command, arguments,
environment, and persistence. Descriptor determinism is separate from executable-semantic
verification; format/semantic verification, process start, product invocation, and all
authority remain false. Empty or over-32-MiB executables fail closed; strict restart
reconstruction rejects schema, digest, platform, or authority drift.

P10-D2 adds the first real Go-to-Rust pipe adapter only in `_test.go`. Public `NewBridge`
continues to reject it. The harness re-reads and checks exact bytes, revalidates identity and
preflight, starts the explicitly supplied fixture in an isolated temporary directory with an
empty environment and no Rust arguments, closes canonical JSON stdin, and captures bounded
stdout/stderr. Outcome state contains no raw stderr or process identity. A regression test
rejects process imports from every production analyzer Go file. Product outcome validation,
encoding, and decoding reject the test-only transport label.

P10-D3 exercises real Rust success, rejection, blocked-stdin timeout, in-flight cancellation,
and forced termination plus test-binary descendant reap, TERM-to-hard-stop, orphan detection/
cleanup, malformed/future/wrong stdout, and stderr privacy. Linux uses a process group;
Windows uses a kill-on-close Job Object. CI now runs the real fixture gate on both platforms.

The functional gate passed final 321.1-second uncached full Go, five focused Analyzer race rounds,
about 1.89 million identity/preflight fuzz executions, vet/staticcheck/module, a zero-finding
Analyzer govulncheck, 7+2 locked Rust
tests plus fmt/clippy, 38 files/137 Web tests, strict TypeScript, deterministic OpenAPI, Vite/
npm, secure Desktop, and a reproducible Windows dual build. The unsigned GUI SHA-256 is
`649c7107fdc6e8bad3b718e705d7ce9a5003ea7891c649606695286adf61bf93` and
`release_ready=false`. Review separated descriptor determinism from unverified executable
semantics, fixed accidental parent-environment inheritance from a nil empty slice,
race-instrumented helper startup misclassification, fragile one-consumer wait ownership, and
test-transport acceptance through the first draft's product outcome codec.
No known unresolved high/medium issue exists on an
enabled product path. Schema/OpenAPI remain v84 and 75/83/182; ADR 0066 is authoritative.

Architecture completion remains about 99%, complete product usability about 95-97%, generic
Coding Agent usability about 95-96%, and Cyber automation about 20%. This is test evidence,
not a user workflow or product process grant.

## P10-E1/E2/E3: Inert Result Staging And Product Adapter Blockers

P10-E1 adds strict, restart-reconstructable validated-result and Artifact-shaped candidates.
The complete invocation/identity/preflight/outcome/result chain is revalidated, while the
candidate retains only canonical hashes, result protocol, and byte count. It has no body,
path, Run/Session/Workspace binding, Store/Event integration, publication, or commit power.

P10-E2 proves atomic no-replace staging only in test compilation. Private mode-0600 pending
files are synced and hard-linked to a fixed final name. Replay, cancellation, rollback,
pre/post-publish crash, truncation, and collision vectors pass. Rollback deletes only exact
owned bytes or an interrupted prefix; foreign pending/final files survive. This is not a
durable product writer and has no directory fsync, intent ledger, generation fencing, or
multi-process protocol.

P10-E3 publishes a strict 20-control product-adapter threat model. All controls are required,
unimplemented, unverified, start-blocking, and non-overridable. The list covers executable
handle/format/architecture/provenance/version, OS identity and isolation, resource/deadline/
tree cleanup, bounded redacted stdio, operator scope, atomic result handoff, durable recovery,
append-only audit, and orphan reconciliation.

The completed P10-D/P10-E six-slice gate passed final uncached ordinary/race Go in
397.6/462.5 seconds, twenty final staging race rounds, a ten-round real Rust/process-tree/
staging race gate during review, and about 2.17 million fuzz executions. Vet, staticcheck,
module verification/tidy, 7+2 locked Rust tests, fmt/clippy/RustSec, 38 files/137 Web tests,
strict TypeScript/OpenAPI, Vite/npm, secure Desktop, Linux cross-compilation, privacy/repository
scans, and a reproducible Windows dual build passed. The unsigned GUI SHA-256 is
`10effa0de5f5fc159e43f99aa97f45fc7579e4413b4ec0f3c7051dd4e217dabf` and
`release_ready=false`. `govulncheck` has no reachable or imported-package finding; its sole
module-level residual is GO-2026-5932 in unimported `x/crypto/openpgp`, with no fixed version.

Review fixed one low-risk test rollback-ownership issue. A transient first Windows GCC/ld
failure had no diagnostic and did not reproduce in the affected package or either complete
final gate. No enabled product path has a known unresolved high/medium issue, and no product
process/persistence/authority was added. Schema/OpenAPI remain v84 and 75/83/182; ADR 0067 is
authoritative. Architecture completion remains about 99%, complete product usability about
95-97%, generic Coding Agent usability about 95-96%, and Cyber automation about 20%.

## P11-A1/A2/A3: Browser Profiles, Exact Target Scope, And Inert Session Plan

P11-A1 adds the fixed Go-owned `safe-web`, `ctf-lab`, and `ctf-instrumented` profile Registry.
Code mode keeps normal browser security and excludes private targets; CTF Lab permits explicitly
scoped private targets and request tooling; Instrumented additionally permits explicit security-
relaxation requests, requires risk acknowledgement and a future container, and marks evidence as
instrumented. All runtime authority is false, and every profile requires disposable state while
forbidding personal profiles, extensions, password stores, and host filesystem access.

P11-A2 adds `browser_target_scope.v1`: at most eight canonical exact HTTP(S) origins, IDNA/port/
IPv4/IPv6 normalization, redirect and resolved-address revalidation, literal-IP pinning, and a
default-deny fingerprint. Safe Web rejects private/loopback DNS rebinding. Even the highest CTF
profile always blocks cloud metadata, link-local, multicast, unspecified/reserved addresses,
credentials in URLs, fragments, backslashes, and non-HTTP schemes.

P11-A3 adds `browser_session_plan.v1`, binding Session/Run/Workspace, profile and target digests,
non-secret proxy endpoint plus system credential reference, requested capture/mutation/replay/
cookie/security-relaxation features, fixed disposable isolation, evidence class, limits, backend,
and launch blockers. Every plan remains `start_blocked=true`; process/network/profile-write/
mutation/replay/Artifact authority and proxy credential/network authority remain false.

The functional gate passed 364.5 seconds of full Go tests on the final dependency graph, full vet,
targeted race/staticcheck, about 8.2 million URL/proxy fuzz executions, 38 files/137 React tests,
strict TypeScript/Vite production build, and zero-vulnerability npm audit. The first targeted Go
scan found reachable GO-2026-5970 through IDNA in `x/text v0.37.0`; upgrading to fixed v0.39.0
removed the reachable finding. No real browser, network request, process, profile directory, credential,
Docker, Shell, Provider, Store/Event, or Artifact path ran. ADR 0069 is authoritative.

Architecture completion remains about 99%, complete product usability about 95-97%, generic
Coding Agent usability about 95-96%, and Cyber automation about 20%. This batch makes future
browser execution safer but does not yet give the user an operational browser.

## D1-UX4/UX5/UX6: Frameless Workbench And Agent Composer

D1-UX4 provides a frameless Wails development window with React-owned visible chrome and
runtime-backed minimize, maximize/restore, and close controls. D1-UX5 adds a 286 px default,
232-420 px bounded sidebar with pointer/keyboard resize, double-click reset, presentation-only
local persistence, and a transparent drag target. Selected rows now render the orange brush
entirely in CSS; the cropped concept-image asset is removed.

D1-UX6 shares one composer across new Run, Run delivery, and Session chat. Its add menu reaches
only existing workspace attachment, target/Plan, and installed-Skill paths. Model availability
loads lazily from Go and route changes retain the existing controlled mutation. Context usage is
conservative. Unsupported High/Max reasoning settings remain disabled because the Provider
contract has no `reasoning_effort` field.

The gate passes full Go tests, Desktop-tag tests, full vet, 41 files/143 React tests, strict
TypeScript, Vite production build, zero-vulnerability npm audit, patch hygiene, and Windows
automated compatibility checks. The unsigned GUI SHA-256 is
`28ae5b21efa7746f0bd3c6646351daca6234aeeb2e85c082982e4e915b95400b` and
`release_ready=false`. No new renderer or execution authority exists. ADR 0070 is authoritative.

## P11-B1/B2/B3: Inert Browser Runtime Adapters

P11-B1 adds fixed-location, read-only Edge/Chrome/Chromium discovery. Windows Known Folder roots
and Go-owned suffixes replace PATH lookup; existing candidates must be non-link regular PE files
inside the admitted root. Identity binds version/platform/architecture, exact bytes and SHA-256,
then rechecks the path still identifies the same file. Publisher signature, launch trust, path
persistence, process start, product launch, and runtime authority are explicitly false.

P11-B2 adds pure disposable-profile ownership, observation, reconciliation, and cleanup plans.
The exact path is derived from the Session token below `browser-profiles`. Stale exact ownership
uses N-to-N+1 generation fencing; old generations and foreign/corrupt markers are refused. Only
an exact released current owner can produce a no-wildcard, delete-blocked cleanup candidate. No
filesystem operation exists in the package.

P11-B3 adds a package-sealed Disabled/Fake CDP bridge for navigation, DOM, screenshot, and request
capture contracts. It revalidates all Session/executable/profile/scope bindings and enforces
action-specific payload/count limits, cancellation, deadlines, canonical JSON, and metadata-only
outcomes. Fake results are synthetic. No raw page/capture data or process/network/profile-write/
mutation/replay/Artifact/product authority can appear.

The combined audit fixed post-version path replacement checking, explicit non-verification of
publisher/launch trust, and Fake screenshot/capture format/count validation. Focused normal/race/
vet/staticcheck and source-capability tests pass with 77.8% package coverage. The integrated gate
passes 378.0-second full Go, full vet, 41 files/143 React tests, strict TypeScript, Vite build,
zero-vulnerability npm audit, and patch hygiene. Schema/OpenAPI remain v84 and 75/83/182. No real
browser/process/network/profile/credential/Store/Event/Artifact path ran. ADR 0071 is authoritative.

## D1-UX7/UX8/UX9: Workbench Docks And Operator Workspace Opening

D1-UX7 implements the requested compact top-right controls for Open Workspace, Summary, Bottom
Panel, and Right Sidecar. Summary/bottom/sidecar states are independent; Review, Browser, Files,
Side Tasks, and bottom-panel shortcuts are wired. The layout uses real React/CSS components and no
cropped interface screenshot.

D1-UX8 projects only current bounded data. Summary reads repository and selected Run/Session
metadata, Review reuses the redacted Repository Diff, Files reuses Workspace Explorer, and Side
Tasks reads current WorkItems. Browser and terminal views remain explicit disabled states. The
bottom panel has no PTY, xterm input, Shell, subprocess, or network behavior.

D1-UX9 adds `desktop_workspace_launcher_list.v1` and `desktop_workspace_open.v1`. Renderer input is
only a registered Workspace ID plus fixed launcher ID. Go keeps the root path, discovers a bounded
recognized Windows application catalog, validates inputs, serializes confirmation, displays the
root and executable in a native dialog, revalidates, and then starts one operator-selected external
application. File Explorer/editors receive only the exact root. An external Terminal receives no
command arguments and starts with the root as its working directory.

The external application runs under its own Windows permissions and is not supervised after
launch. Launcher availability is not publisher/signature trust. This path does not grant Agent,
model, child, HTTP, Tool Gateway, Runner, Shell, browser, environment, or arbitrary-argument
authority. Existing execution capability flags remain false. Errors returned to the renderer are
path-free, and concurrent confirmations fail closed.

The cumulative six-slice robustness gate passes serial ordinary/race full Go in 512/603 seconds,
full vet/staticcheck, focused Desktop race, secure Desktop-tag test/vet, ordinary and Desktop
govulncheck with zero reachable findings, module verification/tidy, 42 files/148 React tests,
strict TypeScript, deterministic OpenAPI, Vite, and zero-vulnerability npm audits. Rust fmt,
7+2 locked tests, Clippy, and cached RustSec (1,166 advisories/42 crates) pass; an attempted online
advisory refresh failed on GitHub Git-transport I/O and is recorded as such. Reproducible Windows
dual build SHA-256 is `8aaf3365e3c4d2e41b6f6b6dbf75f1b580a48d24419ba288d4235a41b5549cb8`;
`release_ready=false`.

The first parallel ordinary Go run timed out because multiple packages concurrently execute the
84-step SQLite migration suite on Windows. The serial `-p 1` full suite passes; this is a known test
performance/parallelism residual rather than a runtime deadlock. Review fixed one low-risk
future-resolver gap by requiring a canonical absolute root at both bridge and native launcher.
Schema/OpenAPI remain v84 and
75/83/182. Architecture remains about 99%, full product usability about 95-97%, Coding about
95-96%, and Cyber automation about 20%. ADR 0072 is authoritative.

## Latest Browser Gate Batch

P11-C1/C2/C3 advance SQLite to v85 without adding a CLI, HTTP route, Desktop browser surface, or
real process starter. C1 verifies fixed Chrome/Edge publishers with cache-only Windows
Authenticode through the same read-only handle used for bounded PE and byte identity. Chrome
accepts `Google LLC`/legacy `Google Inc`; Edge accepts `Microsoft Corporation`; arbitrary Chromium
fails closed. A passing signature is only an `accepted_for_review` candidate.

C2 appends an immutable launch attempt, generation lease, and idempotency operation before any
future adapter. Exact Session, Run, Workspace, executable, profile owner/generation, scope,
budgets, backend, and process-tree contract are fingerprint-bound. Disabled/Fake lifecycle
adapters define cancellation, restart observation, reconciliation, termination, and cleanup
without creating a process.

C3 permits one immutable review only while the exact lease is active and only by an identity
different from the lease owner. An accepted review is a candidate for a future adapter, not
authority: process, network, profile-write, termination, cleanup, CDP, and Artifact fields remain
false. Domain-separated digests replace raw operation, owner, and reviewer identifiers.

The six-slice robustness gate passes serial ordinary/race full Go in about 545/660 seconds, full
vet/staticcheck, module verify/tidy, ordinary and secure-Desktop govulncheck with zero reachable or
imported findings, secure Desktop race/tag checks, 42 files/148 Web tests, strict TypeScript/API,
Vite/npm, Rust fmt/7+2 tests/Clippy/audit/real-fixture conformance, and a reproducible unsigned
Windows build with SHA-256
`a7e482adfff18068c4d3fb588d8c4e25a79ac0aefff053df7a7ab57902b5b85b`.
An opt-in read-only smoke inspected fixed Chrome and Edge installations, accepted both only for
review, and started zero browser processes. No unresolved high/medium issue exists on an enabled
path. ADR 0073 is authoritative.

## Latest Model Harness Batch

Model Harness A1 adds Go-owned `model_harness.v1` for each exact Provider/model. It records a
closed transport, Tool, JSON, streaming, and qualification profile. Built-in Mock is the trusted
offline baseline. Anthropic-compatible Providers use native Tool calls with prompt-directed JSON
and begin as `qualification_required`. The binding includes Provider, model, Base URL, and
strategy so configuration drift invalidates previous evidence.

A2 places one preflight immediately before every Root, Specialist, and read-only Fan-out Provider
call. Root may carry Tool schemas only when ToolCall, ToolResult, strict JSON, and streaming are
all qualified. Specialist and Fan-out always have Tools removed, and native JSON is sent only to a
native-JSON transport profile. Unqualified or expired external models fail before normal Agent
execution.

A3 adds the separate `model_harness_qualification.v1` control to Registry, CLI, HTTP/OpenAPI,
Desktop, and React. A confirmed external qualification makes at most two 30-second-bounded model
calls: one exact synthetic nonce ToolCall and one exact JSON acknowledgement after a synthetic
ToolResult. The synthetic Tool is never dispatched. The public result is content-free, and the
persisted record contains only a hashed exact binding, capability booleans, and a seven-day
expiry. Availability remains offline and now projects `model_availability.v2`.

The functional gate passes targeted and full Go (about 398.8 seconds), full vet, focused race,
zero-warning staticcheck, module verification, 42 files/149 Web tests, strict TypeScript, Vite
production build, and deterministic 76/84/185 OpenAPI generation. Review found and fixed a Fan-out
range-value write-back defect that could
leave a prepared JSON strategy out of the actual shard request, plus missing final streamed
Provider/model identity rejection during qualification. Two-shard and wrong-model regression tests
now pin both behaviors. No real Tool, Shell, file, browser, Docker, target-network, or analyzer
authority was used or added. The first remote CI passed every functional, Go, Rust, and Windows
job but exposed a development-only `brace-expansion` high-severity DoS advisory in the OpenAPI
generator chain. Pinning its exact fixed 5.0.8 release preserves generation, all 149 Web tests,
and the production build; `npm audit` reports zero vulnerabilities. SQLite remains v85. ADR 0074
is authoritative.

## Latest Execution Trust Batch

P12-A1 advances SQLite to v86 with append-only `run_execution_interaction.v1`
snapshots and digest-idempotent operations. An operator may select `preview`,
`controlled`, `debug`, or `cyber` only for a created or quiescent paused Run.
The Store rebinds every transition to the latest immutable Run mode and execution
profile. Models, Agents, Skills, and repository identities are rejected as
requesters. Existing Runs migrate to `preview/untrusted` without fabricated
authority or events. Every durable row fixes Agent input, network, process
execution, capability grants, and execution authorization to false.

P12-A2 adds a process-local `executionauth.Broker` for Debug/Cyber terminal
input. Each random bearer is exact-bound to Workspace, Run, terminal session,
interaction snapshot ID/revision, and interaction mode; only its SHA-256 digest
indexes memory. A lease lasts from 15 seconds to 15 minutes, can be revoked by
lease, Run, Workspace, or process, and cannot survive restart. Active entries and
revoked-token summaries are independently capped at 256, so revocation immediately
releases active capacity. Controlled mode and model/Agent/Skill/repository
self-authorization are rejected. The lease neither creates a terminal nor grants
process authority.

P12-A3 adds four closed, one-shot command-plan kinds: `git-status`,
`git-diff-check`, `go-version`, and `powershell-workspace-list`. The PowerShell
variant uses one Go-owned `-NoProfile -NonInteractive -ExecutionPolicy Restricted`
template and accepts only a bounded Workspace-relative path. Arbitrary
executables, raw command text, shell chaining, environment inheritance, stdin,
network, and persistence are absent. Plans are exact-bound to the controlled
interaction, Code surface, Local profile revision, and Workspace, and always
return `start_blocked=true` and `product_execution_enabled=false`.

This batch deliberately implements no `os/exec`, ConPTY, Job Object, Docker PTY,
network executor, process output collector, or process recovery path. The final
functional gate passes the complete serial Go suite in about 507.1 seconds, full
`go vet`, 42 files/149 React tests, strict TypeScript and the Vite production
build, README v1-v86 ordering, diff checks, and a focused no-process-start scan.
Review fixed four robustness gaps before release: v86 now participates in the
shared legacy-migration fixture teardown chain; exact operation replay succeeds
after later Run lifecycle changes; terminal leases bind the exact interaction
snapshot/revision; and revoked leases immediately release active capacity while
revoked-token summaries remain bounded. Documentation also now uses the exact
CLI flag names. No unresolved high/medium issue is known on an enabled path.
ADR 0075 is authoritative.

## Latest Controlled Execution And User Terminal Batch

P12-B1 advances SQLite to v87. `run command-execute` first compiles the same
closed P12-A3 plan, derives a stable request identity from its fingerprint, and
persists `controlled_command_execution_intent.v1` before process creation.
Windows resolves only Go-owned fixed installation candidates through Win32
Windows/Known Folder APIs, pins and validates a non-reparse regular PE, starts
it with a restricted low-integrity token, and assigns its process tree to a Job
Object at creation. The Job permits one active process and 512 MiB, stdin is
`NUL`, environment inheritance is disabled, Git configuration/hooks/fsmonitor/
external diff are disabled, output captures 64 KiB per stream and observes at
most 64 MiB, and deadline/cancellation terminates and reaps the tree. The
immutable receipt persists only exit/resource/boundary facts, byte counts, and
captured-prefix SHA-256 values. Raw output is transient. A prepared intent with
no receipt fails closed and is never automatically retried. The
PowerShell-relative path is canonical UTF-8 hex data decoded only by the fixed
script, preventing path text from becoming an expression. Go and SQLite both
enforce exact output-count, truncation, digest, chronology, and limit evidence.

P12-B2 adds a default-off Windows ConPTY backend and xterm 6 UI. The exact
Code/Local/Debug interaction and trusted registered Workspace are revalidated
before the user confirms start. The process is current-user Windows PowerShell
with `-NoLogo -NoProfile`, assigned to a creation-time Job Object and limited
to 32 processes and 2 GiB aggregate Job memory. At most eight sessions and
4 MiB rolling output per session exist in memory. Only the user-facing bridge
can start, write, resize, or close; no environment, process identity, input, or
output enters SQLite.

P12-B3 connects the internal terminal write path to the P12-A2 lease Broker
without adding a grant surface. The bridge cannot start, replace, resize, or
retarget a terminal. A hidden native Windows boundary monitor revokes all
Agent-input leases on lock, disconnect, logoff, suspend, or resume. A bounded
binding reconciler closes an affected user terminal when its Run terminates or
its profile/interaction binding changes, while replacement and shutdown revoke
associated leases. Run-to-Workspace identity is immutable; the internal
Workspace-scope revoker is reserved for any future independent switch surface
and is not exposed by the renderer. WTS subscription failure aborts the
terminal-enabled Desktop startup rather than silently weakening revocation.

The final serialized repository-wide Go suite passed in 796.6 seconds. `go vet`,
warning-free `staticcheck`, Runner/Terminal race, module verification/tidy,
zero-reachable-finding `govulncheck`, secure Desktop tags, real Windows
restricted-process/ConPTY/host-boundary opt-in smokes, 151 React tests across 43
files, strict TypeScript, the Vite production build, zero-vulnerability npm
audit, and a reproducible Windows double build are green. The executable
SHA-256 is
`6f60f97096a06305e26d3c68ef26f93622c80a4784ad23ea72d2b28353fc2e77`;
release diagnostics remain `release_ready=false`.

The combined review fixed a PowerShell path-expression injection, impossible
receipt relationships in Go/SQLite, environment-derived shell resolution, a
stale renderer start race, terminal-manager failure cleanup, and a critical
reliability defect where both a raw Win32 handle and `os.File` owned the same
pipe read handle. Ownership now transfers exactly once and the collector closes
it before publishing the result; full Runner and real-process tests no longer
corrupt reused IOCP handles. Defender's ML heuristic also falsely classified
the Policy test executable because complete destructive examples were embedded
as static strings; tests now assemble the same exact fixtures at runtime,
without changing Policy behavior. No unresolved high/medium issue is known on
an enabled path.

Residual boundaries remain explicit: low integrity is not a workspace-only
filesystem capability or a network sandbox; custom executable locations may be
unavailable; the renderer cannot issue Agent-input leases; Cyber Docker PTY
remains absent. ADR 0076 is authoritative.

## Latest Public Activity Batch

P13-A1 adds the pure Go `run_activity.v1` projection and one bounded read
endpoint. P13-A2 makes that projection the default Desktop Run view with clear
model/Harness/operator source labels and keeps raw Events separate. P13-A3
strengthens `root_lifecycle.v1.message` as a public-progress contract rather
than a private-reasoning channel. This batch did not change the then-current SQLite schema v89
or add any mutation, model Tool, execution, filesystem, network, terminal,
browser, Docker, or approval capability.

The uncached serialized repository-wide Go suite passed in 483.9 seconds.
Repository-wide vet, warning-free staticcheck, focused
`runactivity/httpapi/application` race, zero-reachable-finding govulncheck,
module verification/tidy, 165 React tests across 48 files, strict TypeScript,
deterministic OpenAPI generation at 82 paths / 90 operations / 199 schemas,
the Vite production build, and zero-vulnerability npm audit all pass. The
privacy audit confirms that model thinking, raw deltas, prompts, event
payloads, Tool arguments, and Tool output have no projection path. Secret
redaction and rune bounds apply after allowlist extraction, and the React
surface rejects any projection claiming private reasoning is included.
Dedicated Anthropic regressions omit both `thinking` and `thinking_delta`;
dynamic event statuses are normalized to a fixed enum before they can become
React CSS class tokens.

## Current P11-C8 Status

P11-C8A code is implemented as a Windows WFP dynamic-session production probe.
It independently checks exact-target allow, IPv4/IPv6 default deny, process-tree
termination, Filter ID removal, and disposable-Profile cleanup without CDP,
proxy, public traffic, or relaxed browser security. The current non-elevated
machine run failed closed with `wfp_elevation_required` before browser launch,
so production evidence is still unaccepted.

P11-C8B is complete and advances SQLite to schema v92. Append-only runtime
checkpoints/receipts provide restart recovery and exact process-WFP-Profile
accounting. Cancellation and intermediate close/persistence failures do not
skip best-effort cleanup, and Profile release requires process quiescence plus
verified network teardown. The records are redacted.

C8C remains deliberately absent. The code does not project A/B implementation
as product readiness. A long-lived adapter must also address that a WFP
application-ID rule affects every process launched from the same executable
path. ADR 0084 is authoritative.

The final C8 batch gate ran once and passed the full Go suite in about 435
seconds, repository-wide vet/staticcheck, focused ordinary/race browser-runtime
tests, and a CGO-disabled Linux cross-compile. Audit fixes cover native WFP ABI
alignment, verified disposable-Profile cleanup, and exclusive concurrent
lifecycle finalization with exactly one receipt. No new authority or browser
launch route was enabled.

## Current P10-G Status

P10-G1 verifies one canonical caller-owned provenance statement with a
domain-separated Ed25519 detached signature. It rebinds the existing release
candidate and emits digest-only verification metadata; platform signature,
immutable handle, release approval, and all execution authority remain false.

P10-G2 records one exact operator acknowledgement of the request, signed
release, provenance verification, resource limits, sandbox plan, and F3 design
review. It is deliberately unauthenticated and cannot become a durable grant,
capability, override, process-start authorization, persistence route, or
Artifact commit.

P10-G3 exercises Windows Job Object and Linux rlimit/no-new-privileges/seccomp
behavior only from platform test files. The evidence explicitly does not prove
read-only filesystem enforcement, dedicated identity, immutable-handle
handoff, complete sandbox enforcement, or product readiness. Production
analyzer files still contain no process starter, and no CLI, HTTP, Desktop,
Tool, or Skill surface can invoke one. ADR 0086 is authoritative.

The six-slice gate passed the 513.5-second uncached Go suite, the 547-second
full race suite, repository vet/staticcheck, zero-reachable-finding
govulncheck, Go module verification/tidy, five additional focused Analyzer race
repetitions, 178 React tests, strict TypeScript/Vite, zero-vulnerability npm
audit, Rust fmt/test/clippy/RustSec, secure Desktop checks, and a reproducible
Windows double build. Newly reported `brace-expansion` and `postcss` advisories
were fixed by exact 5.0.9 and 8.5.25 overrides and the Web gate was rerun. The GUI SHA-256 is
`d9bf7dc005d513046777cf7ad6a8fcf49a64190de1bef76ca822cbaf53ca9e48`;
release readiness remains false. No unresolved high/medium issue is known on
an enabled path.

## Current P10-I Status

P10-I1 provides an exact admission matrix rather than production admission.
All 20 controls still block start, and candidate/test-conformance observations
remain explicitly weaker than production evidence.

P10-I2 authenticates an operator-owned request and binds every relevant digest,
identity, nonce, and time bound. It deliberately has no path/command/argv/env
payload and cannot issue or consume a capability. Signature verification alone
does not make the request executable.

P10-I3 defines ten ordered restart/failure acceptance scenarios. No scenario
has production proof, and there is no durable ledger, generation fence,
lifecycle store, cleanup executor, reconciler, apply path, or process starter.
Strict JSON and tamper/forgery/widening tests pass. ADR 0088 is authoritative.

## Current P10-J Status

P10-J1 persists only the verified request projection. A unique nonce cannot be
rebound, exact replays are idempotent, terminal Runs and mismatched Workspaces
are rejected, and raw nonce/key/signature/command/process material is absent.
The record is not a bearer capability.

P10-J2 records the intent before any future start. Disabled terminates at
generation one. Fake may move from prepared to consumed and then only to a
closed fake/recovery state; expiry and cancellation are explicit. Go and
SQLite both enforce ancestry, latest-generation fencing, validity time, and
all-false runtime authority.

P10-J3 appends a redacted receipt and Run event in the same transaction as
every intent generation. Reconciliation performs metadata-only closure after
restart and cannot start, inspect, kill, or clean a process or publish an
Artifact. Strict JSON, direct-SQL widening, immutable-table, migration,
concurrency, replay, and recovery tests pass. ADR 0089 is authoritative.

The final focused review also rejects invented successor states and receipt
predecessors crossing Run, Workspace, request, or intent ancestry. Analyzer
and Store focused ordinary/race tests, `go vet`, `staticcheck`, and diff
whitespace checks pass. No full-repository six-slice gate was claimed or
repeated for this three-slice batch.

## Current P10-K Status

P10-K1 fixes a strict embedded-WASI profile: wazero Interpreter, Core v2,
4,096 memory pages, a 16 MiB module ceiling, fresh runtime/module per
invocation, context-close checks, synthetic argv, empty environment,
deterministic random input, bounded memory stdio, and no filesystem, network,
host state, custom host modules, compiler/JIT, native process, or product
authority.

P10-K2 invokes only `CompileModule`. A bounded parser rejects every non-function
import and verifies the same function inventory that wazero reports. The real
603,913-byte Rust release fixture has nine exact WASI imports, only `_start`
and `__main_void` function exports, and 18 initial memory pages. CI rebuilds and
reassesses that fixture. Unknown imports, imported memory, missing start, extra
exports, malformed modules, and strict-JSON widening fail closed.

P10-K3 assigns runtime, module, future guest, deadline, close, retry, and
recovery ownership without creating an execution path. Seven release gates are
open and all authority remains false. The final combined audit separated import
inventory from signature validation and added a bounded export surface. Full
Analyzer, focused race, vet/staticcheck, module, Rust, and real WASI fixture
gates pass. This was the first three slices of a six-slice cycle, not a repeated
full-repository robustness gate.

## Recommended Next Batch

P11-C8C remains blocked in GitHub Issue #1. Do not spend normal mainline batches
rerunning the administrator WFP probe; only new external evidence or a changed
same-executable isolation design should resume that issue. Any future
operator-only Restricted Safe Web adapter must still exclude model Tools and
Full Debug CDP.

P10-L1 through P10-M3 are complete at schema v95, including fixed embedded-WASI
execution, one-shot authorization, atomic metadata evidence, the controlled
Analyzer product route, bilingual Desktop, real Provider chat persistence, and
the safe operator-preview package. The six-slice release gate ran once after
M3 as requested. The next mainline batch must start from this checkpoint rather
than rebuilding P10-L/M or treating their earlier Disabled/Fake predecessors as
the current product state. Browser work must not widen the P12-E host executor
or Debug terminal contracts.

Keep the general LocalRunner disabled until a real workspace filesystem and
network sandbox makes protected host roots unavailable or read-only; never map
it to unrestricted `os/exec`. Schema v99 now supplies product
start/wait/TERM/KILL, exact-owned recovery, bounded logs/output, cancellation,
and terminal cleanup only for the explicitly enabled, exact-plan,
network-none Docker profile. It does not convert R2-R10 conformance or the
older v52-v98 facts into general production authority.

Managed egress, daemon-wide unknown-orphan adoption, stdin/TTY, arbitrary
Docker flags/mounts/endpoints, image pull/build, general Local/container
execution, the manual Windows 10 matrix, signed distribution, Agent-owned
xterm input, Full CDP, arbitrary end-user process execution, and CTF solving
remain deferred. Exact allowlisting must not open until a Go-owned
host/port/protocol guard has its own lifecycle, recovery, bypass, and real
platform evidence. TypeScript, Rust analyzers, and model providers remain
unable to bypass the Go Tool Gateway, Application service, Policy, approval,
permission, readiness, or budget boundaries.

MCP 交互切片：运行中工具、资源读取和 Prompt 获取支持宿主驱动的 input_required 续接及旧协议 elicitation。Go 的 live InputBroker 绑定原调用权限，HTTP/CLI/对话提供表单与显式 HTTPS 外部授权链接；输入仅在内存中存续，取消、超时、撤销和重启均不重放。设计见 ADR 0180。
