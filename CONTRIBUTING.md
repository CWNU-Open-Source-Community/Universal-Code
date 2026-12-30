# 为 Universal-Code 贡献代码 (Contributing Guide)

感谢你对 Universal-Code 的关注与支持！我们欢迎社区提交 Bug 修复、功能增强、文档优化以及用户体验改进。

为了让开发与审查流程更顺畅高效，请在提交代码前阅读本指南。

---

## 开发环境要求

在本地搭建开发环境前，请确保已安装以下基础工具：

| 工具 | 推荐版本 | 来源与用途 |
| :--- | :--- | :--- |
| **Go** | 遵循 [go.mod](go.mod)，当前 1.26.12 | 核心控制平面、CLI、TUI、HTTP API 与 SQLite 状态机 |
| **Node.js** | 24+ | 前端管理界面（`web/` 目录下的 React 19 + Vite） |
| **Git** | 2.41+ | 源码版本管理 |
| **Rust** *(可选)* | 1.97.1+ | 仅在修改或验证 `analyzers/` 目录下的 WASI 代码分析器时需要 |

> **提示**：启动 API、连接界面和运行离线测试不需要云端模型凭据。真实模型对话需要另行配置模型；测试中的 Mock Provider 不代表已验证真实模型调用。

---

## 本地开发工作流

### 1. 检出仓库与准备依赖

```bash
# 克隆代码库
git clone https://github.com/CWNU-Open-Source-Community/Universal-Code.git
cd Universal-Code

# 安装前端依赖
cd web
npm ci
cd ..

# 下载并校验锁定的 Go 模块依赖（verify 本身不会下载缺失模块）
go mod download
go mod verify
```

### 2. 在终端 A 启动 Go 后端

以下命令均从仓库根目录执行。两个 Token 必须不同，且各为 **32–512 字节**、不含空白。使用已安装的 Node.js 分别生成 32 个随机字节，编码后各为 64 字节的十六进制文本。每次执行都会生成新值。

Linux（Bash）：

<!-- dev-backend:bash -->
```bash
export UNIVERSAL_CODE_API_TOKEN="$(node -p "require('node:crypto').randomBytes(32).toString('hex')")"
export UNIVERSAL_CODE_API_CONTROL_TOKEN="$(node -p "require('node:crypto').randomBytes(32).toString('hex')")"
export UNIVERSAL_CODE_HOME="${UNIVERSAL_CODE_HOME:-$PWD/.universal-code/dev}"
node -e "console.log('Read token: ' + process.env.UNIVERSAL_CODE_API_TOKEN); console.log('Control token: ' + process.env.UNIVERSAL_CODE_API_CONTROL_TOKEN)"
go run ./cmd/universal-code api serve --listen 127.0.0.1:8765
```

Windows（PowerShell）：

<!-- dev-backend:powershell -->
```powershell
$env:UNIVERSAL_CODE_API_TOKEN = node -p "require('node:crypto').randomBytes(32).toString('hex')"
$env:UNIVERSAL_CODE_API_CONTROL_TOKEN = node -p "require('node:crypto').randomBytes(32).toString('hex')"
if (-not $env:UNIVERSAL_CODE_HOME) { $env:UNIVERSAL_CODE_HOME = Join-Path (Get-Location).Path '.universal-code/dev' }
node -e "console.log('Read token: ' + process.env.UNIVERSAL_CODE_API_TOKEN); console.log('Control token: ' + process.env.UNIVERSAL_CODE_API_CONTROL_TOKEN)"
go run ./cmd/universal-code api serve --listen 127.0.0.1:8765
```

首次编译可能需要数分钟。看到 `api_url: http://127.0.0.1:8765/api/v1` 后保持终端运行。未另设 `UNIVERSAL_CODE_HOME` 时，开发数据保存在已被 Git 忽略的 `.universal-code/dev`，不使用桌面应用的数据目录。上面打印的令牌仅用于下一步本机连接，请勿提交或粘贴到 Issue、截图、日志附件中。

### 3. 在终端 B 启动前端并连接

新开终端，从同一仓库根目录执行（Bash / PowerShell 均可）：

<!-- dev-frontend -->
```sh
cd web
npm run dev -- --host 127.0.0.1 --port 5173 --strictPort
```

1. 打开 **http://127.0.0.1:5173**，在“查看令牌 / Read access token”中填入终端 A 打印的 `Read token`。
2. 如需创建任务或操作，再在“操作令牌 / Control access token”中填入 `Control token`，点击“连接 / Connect”。不要将 Token 写入 URL、前端 `.env` 或源码。
3. 成功后进入工作台；浏览器网络面板中的 `/api/v1/health` 和 `/api/v1/capabilities` 应返回 200。前端通过同源 `/api` 代理到 `http://127.0.0.1:8765`，浏览器无需直接访问后端端口。
4. 在两个终端分别按 `Ctrl+C` 停止服务。重新生成 Token 后需要重新连接；开发数据会保留。

端口占用时先停止旧的开发进程。`--strictPort` 可防止前端悄悄改用其他端口。若自行更改后端端口，须在启动 Vite 的终端设置 `UNIVERSAL_CODE_API_TARGET` 为对应的 loopback URL。

该命令用于基本界面/API 联调。工作区导入、模型凭据写入、后台执行等功能还需要对应的显式启动开关；控制 Token 本身不会开启全部能力。按需查阅 `go run ./cmd/universal-code api serve --help` 和[使用指南](docs/usage.md)。

CI 会直接提取上述代码块，在 Linux/Bash 与 Windows/PowerShell 上启动真实 Go API、Vite 和 Chromium，验证令牌、代理与连接页。依赖准备完成后，本地可运行 `cd web`、`npx playwright install chromium`，回到根目录运行 `node scripts/check-contributor-startup.mjs`。

### 4. 可选：运行原生桌面客户端

这是独立的开发入口，使用内嵌前后端；完成上面的浏览器联调不需要构建桌面应用。

- **Windows 桌面端 (需要 Edge WebView2 Runtime)**：
  ```powershell
  # 本地构建未签名测试包
  ./scripts/build-desktop.ps1

  # 运行可复现验证构建
  ./scripts/build-desktop.ps1 -VerifyReproducible
  ```

---

## 发行下载入口维护

准备发布时，同步 `README.md`、`README.en.md`、`docs/windows-release.md` 中 `public-downloads` 标记内的版本、日期、下载与启动说明，再运行：

```sh
python -B scripts/check-download-docs.py
python -B -m unittest discover -s scripts -p test_download_docs.py -v
```

每个入口必须使用同一个明确的 Release tag；`/releases/latest` 不包含预发布，不能作为预览版入口。Windows 链接指向 `Universal-Code.exe`。

发布 tag 时，Desktop release 工作流要求三份文档的版本与待发布版本一致。上传 Draft 资产后，工作流还会核对 EXE 和校验和文件的名称与大小。

## OpenAPI 契约与 DTO 代码生成

Universal-Code 以 **Go 结构体与路由定义作为 API 的唯一真相来源 (Single Source of Truth)**。

当你修改了 Go HTTP 控制器、路由或对外 DTO 时，必须从仓库根目录重新生成接口定义并提交受测快照：

```bash
# 1. 由 Go 导出最新的 OpenAPI 3.1 规范文档
go run ./cmd/universal-code api openapi --output docs/openapi.json

# 2. 重新生成前端 TypeScript 类型定义
cd web
npm run generate:api
cd ..

# 3. 检查是否存在类型或接口漂移
cd web
npm run check:api
cd ..
```

> **注意**：请勿手动编辑 `docs/openapi.json` 或 `web/src/api/schema.d.ts`。所有 DTO 生成物在 CI 中均会通过 `npm run check:api` 严格校验一致性。

---

## 新改动应该落在哪个界面？

桌面/Web 新增一个交互，不需要在 Bubble Tea TUI 实现同款，也不以 TUI 功能对齐作为桌面功能的验收条件。按使用场景选入口：图形交互优先放在线程工作台，需要命令行自动化时使用仍在活跃维护的 CLI。普通 CLI 和 `universal-code tui` 是两个不同的入口。

TUI 继续支持已有的操作，例如重新打开 Run、用 F3 查看或撤回符合条件的待发消息、用 Ctrl+X 请求取消当前模型调用。修改这些共享行为时，仍要验证既有的[终端操作契约](docs/usage.md#tui)；不因 TUI 处于维护期而跳过相应回归测试。

[TUI 的支持记录](docs/convergence/surface-inventory.md#bubble-tea-tui)只接受安全、兼容性、数据丢失和严重缺陷修复。若确实需要增加新的 TUI 工作流，先按同一清单的[准入要求](docs/convergence/surface-inventory.md#entry-criteria)提出升级为 `active` 的决策，而不是在桌面功能 PR 里顺带实现。

## 运行测试与质量检查

在提交 Pull Request 前，请确保相关测试均能本地通过：

### 前端测试与类型检查 (web/)

```bash
cd web

# 运行 TypeScript 静态类型检查
npm run typecheck

# 运行 Vitest 单元与集成测试套件
npm test

# 验证生产打包构建
npm run build
```

### 后端单元与集成测试 (根目录)

```bash
# Go 静态分析
go vet ./...

# 运行全量单元测试
go test -count=1 ./...

# 运行桌面端专属集成测试 (Windows)
go test -tags "desktop,wv2runtime.error" -count=1 ./cmd/universal-code-desktop ./internal/desktop ./internal/webui
```

### Rust 分析器测试 (仅涉及 analyzers/ 时)

```bash
cd analyzers
cargo fmt --all -- --check
cargo test --locked
cargo clippy --locked --all-targets -- -D warnings
cd ..
```

---

## 敏感数据隔离与测试安全守则

- **严禁提交机密凭据**：绝不要将真实 API Key、Bearer/Control Token、Cookie、`.env` 文件、真实的供应商请求日志或敏感数据提交到 Git 仓库。
- **本地临时数据隔离**：请勿将本地生成的 `.universal-code/`、`universal-code.db`、SQLite WAL 文件或 `build/`、`dist/` 产物提交到版本库中。
- **测试环境纯净**：单元测试与 CI 流程默认使用 Mock Provider，切勿在自动化测试中对公网产生真实计费或未授权的网络流量。

---

## 设计哲学与工程规范

1. **安全第一与最小特权原则**：
   - 所有的代码读写、终端命令执行和网络访问都具备明确的审计边界。
   - 文件删除、覆盖式重命名或危险命令必须经过人工弹窗确认，绝不允许静默越权。
2. **前后端职责分明**：
   - **Go 控制面** 拥有完整的数据持久化、状态转换、权限门禁和执行调度能力。
   - **React 前端** 负责用户交互呈现与视觉效果，不私自推导或伪造未经后端确认的状态。
3. **纯 CSS 现代性能标准**：
   - 界面视觉效果优先使用现代纯 CSS 属性（如 `backdrop-filter`、多层 `box-shadow` 内阴影、`linear-gradient`）。
   - 涉及滚动和视觉效果的改动应在实际页面验证；性能结论应记录测量环境与结果。
4. **统一规范的产品命名**：
   - 所有面向用户的标题、文案、关于页面与文档中，产品官方名称一律统一为 **`Universal-Code`**。

---

## 提交 Pull Request (PR)

1. 从 `main` 分支切出具名分支，例如：
   ```bash
   git checkout -b fix/sidebar-docking
   # 或
   git checkout -b feat/support-deepseek-r1
   ```
2. 保持 Commit 粒度清晰，提交信息简明扼要。
3. 运行覆盖本次改动的相关测试和必需检查，在 PR 中记录验证范围与结果。
4. 在 GitHub 上发起 Pull Request，简要说明：
   - **改动背景**：解决了什么问题或增加了什么特性。
   - **关键设计**：采用了什么样的架构思路。
   - **验证方式**：在本地如何复现并验证了修复效果。

感谢你为 Universal-Code 做出的贡献。
