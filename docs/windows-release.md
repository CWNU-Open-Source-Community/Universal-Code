# Windows 下载与发行说明 / Windows distribution

[首页](../README.md) | [English home](../README.en.md)

## 下载与启动 / Download and launch

<!-- public-downloads:start -->
当前公开预览版 / Current public preview: [**v1.0.0-preview.20261020**](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020)，发布于 / published on **2026-10-20**。

1. 下载 [Windows x64 EXE](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/TraverseBoard.exe)，安装好 Microsoft Edge WebView2 Evergreen Runtime 后双击运行。界面和后端均已内置，无需编译或另开服务。
2. 在 PowerShell 中按下方示例计算下载文件的 SHA-256，与同一 Release 的 [SHA256SUMS](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/SHA256SUMS) 比较。
3. 此 EXE 未作 Authenticode 签名，可能出现 SmartScreen“未知发布者”提示。已公开的检查包括 Windows 11 启动和部分界面交互；Windows 10 与完整兼容性、真实模型工作流尚未完成验收，详见 Release 说明。

Download the Windows x64 EXE above and double-click it with Edge WebView2 Evergreen Runtime installed. The UI and backend are included. Compare `Get-FileHash` output with the same release's `SHA256SUMS`. This unsigned preview may trigger SmartScreen. Windows 11 startup and selected UI interactions were checked; Windows 10, full compatibility and real-model workflows still need acceptance.

公开预览版早于本次命名统一，文件名以发布页为准。首次运行前，在 PowerShell 中输入下载文件的完整路径并验证摘要。

The public preview predates the current name. Enter the full path of the downloaded file in PowerShell and compare its hash with the release checksums before opening it.

```powershell
$exe = Read-Host "Path to the downloaded Windows EXE"
Get-FileHash -LiteralPath $exe -Algorithm SHA256
```

核对一致后，运行 `& $exe --safe-view` 可进入只读视图。After verification, use `& $exe --safe-view` to open the read-only view.
<!-- public-downloads:end -->

### 更新的测试候选 / Newer test candidates

开发测试候选见 [Desktop release 打包记录](https://github.com/CWNU-Open-Source-Community/Universal-Code/actions/workflows/release-desktop.yml)。选择成功运行，核对版本、源码 revision 和 `Universal-Code-windows-release-*` artifact。Actions 下载需要登录 GitHub，有保留期限；解开传输 ZIP 后运行根目录的 `Universal-Code.exe`。中央 CI 主干运行不上传 Windows 应用包。

For newer test candidates, select a successful Desktop release run and check its version, revision and Windows artifact. Actions downloads require login and expire; extract the transport ZIP before running the EXE. These candidates are separate from the public Release above.

### 从源码构建与启动 / Build and launch from source

在仓库根目录使用 PowerShell、[go.mod](../go.mod) 固定的 Go（当前 1.26.12）与 Node.js 24（CI 为 24.22.1）：

```powershell
.\scripts\build-desktop.ps1 -Version v1.0.0-dev
.\build\desktop\Universal-Code.exe
```

构建脚本包含 `npm ci`、前端检查与构建、Go 桌面检查，以及 `desktop,production,wv2runtime.error` 标签；生成的 EXE 内含界面和后端。若前端已单独构建，可用 `-SkipFrontend`。仅运行不带标签的 `go run ./cmd/universal-code-desktop` 会因构建约束而失败。

Run the commands above in PowerShell from the repository root using the Go version pinned in [go.mod](../go.mod) and Node.js 24. The script checks and builds the frontend and desktop application with the required tags. Use `-SkipFrontend` only when `web/dist` has already been built. The resulting EXE includes the UI and backend.

## 成品与发布合同 / Deliverables and release contract

Windows 面向普通用户只提供两个成品；某个版本实际提供哪一项，必须以该版本的 GitHub
Release 和 Microsoft Store 页面为准：

1. **Microsoft Store 包**：从 Store 安装和更新。提交候选必须使用 Partner Center
   分配的精确 identity 并声明真实处理器架构；只有 Partner Center 接收且认证通过后
   才能称为 Store 成品。仓库生成的 `Universal-Code.msix`、Actions artifact 或本地旁加载
   包都不能证明 Store 已通过，也不能证明正式签名已经取得。
2. **唯一的直发入口 `Universal-Code.exe`**：从 GitHub Release 直接下载并双击，无需
   ZIP、CMD、参数或单独后端。稳定直发版本需要可信 Authenticode 签名；未签名构建
   只能明确标记为预发布候选，并可能出现 SmartScreen“未知发布者”提示。

There are exactly two user-facing Windows deliverables. Availability for a particular version
must be read from that version's GitHub Release and Microsoft Store listing:

1. **Microsoft Store package**, installed and updated through Store. Its submission candidate
   must use the exact Partner Center identity and real processor architecture. A repository-built
   `Universal-Code.msix`, Actions artifact, or sideload package does not prove Store certification
   or production signing.
2. **The sole direct entry, `Universal-Code.exe`**, downloaded from GitHub Release and started by
   double-click, with no ZIP, CMD, flags, or separate backend. A stable direct release requires
   trusted Authenticode signing; an unsigned build remains an explicitly labelled prerelease
   candidate and may trigger SmartScreen.

两者使用同一版本、源码提交、内嵌前端和发布门证据；Authenticode 签名导致字节变化时，
证据同时保留 Store 内可复现 payload hash 与公开签名 EXE 的 artifact hash，并由 GitHub
provenance/SBOM attestation 绑定最终对象。MSIX 的设计合同将安装文件与外部用户数据目录
分开；在称为 Store 成品前，仍必须用 Windows 10/11 实机矩阵验证
升级、卸载与重装时的 Workspace、凭证及 SQLite 行为。WebView2 缺失或版本过旧时，
应用只显示有界本机指导，不隐式安装依赖。

便携 ZIP 仅供 CI、兼容性、packaged E2E 与可复现性验证，不是第三种产品，也不能上传
到 Store。`SHA256SUMS`、SBOM、NOTICE、release metadata、manifest 与 Standard Code
报告属于校验/来源 sidecar，不是可启动产品。稳定版还会公开签名 request、handoff 与
signing evidence sidecar；签名服务返回的 `Universal-Code-signed.exe` 只用于受控接收，
不会作为第二个 EXE 发布。新版本不提供启动脚本。历史 Release 的文件名和校验和保持不变。

The portable ZIP is retained only for CI, compatibility, packaged E2E, and reproducibility
checks; it is neither a third product nor a Store upload. Checksums, SBOM, NOTICE, metadata,
manifests, and Standard Code reports are verification/provenance sidecars. A stable release also
publishes the signing request, handoff, and signing evidence as public sidecars; the signer-returned
`Universal-Code-signed.exe` is intake-only and is not published as a second executable. New releases
ship no launcher scripts. Historical Release assets remain immutable.

稳定版自动化会消费受保护的外部签名 handoff，复核允许的 signer 与 RFC 3161 时间戳，
记录签名前后 hash，并由独立最小权限 job 生成 GitHub provenance/SBOM attestation。Store
完成态还要求实际安装包为 `SignatureKind=Store`，identity/version/architecture/payload 精确
匹配，并具备四条 Windows 10/11 × 100%/200% DPI × 中文 IME 生命周期 row。Partner Center
export、截图和操作者生命周期记录仍是 reviewer-attested 外部证据；hash 只能发现后续漂移，
不能把它们变成加密证明。因此
[Issue #123](https://github.com/CWNU-Open-Source-Community/Universal-Code/issues/123) 会保持开启，
直到同一真实候选补齐并通过全部证据门。

Stable automation consumes a protected external signing handoff, verifies the approved signer and
RFC 3161 timestamp, records pre/post-sign hashes, and generates permission-scoped GitHub
provenance/SBOM attestations. Store completion additionally requires a real installed package with
`SignatureKind=Store`, the exact identity/version/architecture/payload, and four hash-bound Windows
10/11 × 100%/200% DPI × Chinese-IME lifecycle rows. Partner Center exports, screenshots, and
operator lifecycle records remain reviewer-attested external evidence: hashing them detects later
drift but does not turn them into cryptographic proof. [Issue #123](https://github.com/CWNU-Open-Source-Community/Universal-Code/issues/123)
therefore remains open until one real candidate supplies and passes all of this evidence.

具体发布边界见 [ADR 0145](adr/0145-windows-two-deliverable-release-contract.md)。
The exact release boundary is defined by [ADR 0145](adr/0145-windows-two-deliverable-release-contract.md).
Partner Center 的 identity、版本、上传与 `runFullTrust` 认证步骤见
[Microsoft Store submission runbook](../packaging/windows/STORE-SUBMISSION.md)。

## CI evidence and data compatibility

The `Desktop release` workflow keeps pull-request evidence honest: its packaged bootstrap remains
`needs_full_matrix`. A non-PR candidate must obtain the independently produced #182 product report
and #181 security report from the matching Draft Release, bind both reports to the current EXE,
internal verification ZIP, source revision, fixture, and attack matrix in
`standard_code_release_gate.v1`, and reverify that aggregate before publication. Missing,
tampered, replayed, skipped, or waived evidence fails closed. Prerelease versions remain explicitly
marked. A stable release additionally consumes a protected external Authenticode handoff, verifies
the approved signer and RFC 3161 timestamp, records pre-sign payload and post-sign artifact hashes,
and requires complete Partner Center identity/version configuration. The stable public Release
retains the signing request, handoff, and verified signing result as public sidecars; the returned
`Universal-Code-signed.exe` is intake-only. A separate permission-scoped job creates GitHub
provenance and SBOM attestations. Store certification stays external until
`finalize-windows-release.ps1` verifies a real installed package with `SignatureKind=Store`, the
exact identity/version/architecture/payload, and the four Windows/DPI/IME lifecycle rows. See the
[Beta release gate](standard-code-release-gate.md),
[ADR 0144](adr/0144-standard-code-release-gate-aggregation.md), and
[ADR 0145](adr/0145-windows-two-deliverable-release-contract.md).

> [!NOTE]
> Portable means install-free application files, not directory-local data. New builds default to `%USERPROFILE%\.universal-code`. To isolate a test run, set `UNIVERSAL_CODE_HOME` to a separate directory. `v0.1.0-rc.2` cannot upgrade one exact pre-final Windows preview v97 history; schema v125 in later builds accepts that exact history and transactionally restores the canonical trigger without deleting or falsifying old data. See [ADR 0126](adr/0126-legacy-v97-docker-trigger-compatibility.md).
