<div align="center">
  <img src="assets/branding/traverse-board-mark.png" alt="Universal-Code Logo" width="140">
  <h1>Universal-Code</h1>
  <p><strong>面向本地项目的开源 AI 编程工作台</strong></p>
  <p>连接云端与本地大模型，在同一工作流中读写代码、运行终端命令、查阅资料并实时审阅 Diff 改动。</p>

  <p>
    <a href="README.md">简体中文</a> |
    <a href="README.en.md">English</a>
  </p>

  <p>
    <a href="https://github.com/CWNU-Open-Source-Community/Universal-Code/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/CWNU-Open-Source-Community/Universal-Code/ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white"></a>
    <a href="https://github.com/CWNU-Open-Source-Community/Universal-Code/releases"><img alt="最新版本（含预览版）" src="https://img.shields.io/github/v/release/CWNU-Open-Source-Community/Universal-Code?include_prereleases&sort=date&label=version&style=flat-square&color=blue&logo=github"></a>
    <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/CWNU-Open-Source-Community/Universal-Code?style=flat-square&color=green"></a>
    <a href="#方式一下载预编译客户端"><img alt="支持 Windows 和 macOS" src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS-64748b?style=flat-square"></a>
  </p>
</div>

---

## 核心特性

- **深度聚焦本地项目**：直接阅读、分析与修改本地代码库，内置 Diff 逐行审阅与可信撤销（Rewind / Checkpoints）能力。
- **透明可控的安全策略**：采用 Ask / Auto / Full 分级授权；操作按当前权限、实际影响和安全策略自动执行、请求审批或拒绝，Full 须在当前进程显式激活。
- **主流模型即开即用**：原生接入 OpenAI、Anthropic Claude、DeepSeek、Kimi、Ollama 本地模型与任何兼容 OpenAI 的第三方 API，支持单会话内即时热切，并支持通过系统浏览器快速完成 ChatGPT 账户授权登录。
- **真实来源的网络检索**：优先调用供应商原生搜索，支持直接抓取 GitHub PR/Issue、Hacker News 与 RSS/Atom 资讯，自动附带快照存证与引用出处。
- **界面主题**支持浅色、深色、雾透和[速写本](docs/usage.md#外观--appearance)。速写本用黑白线稿、手绘边框和铅笔排线区分输入区、选中项与主要操作。

---

## 快速开始

### 方式一：下载预编译客户端

<!-- public-downloads:start -->
当前公开预览版：[**v1.0.0-preview.20261020**](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020)（2026-10-20 发布）。

| 平台 | 下载与运行说明 |
| :--- | :--- |
| **Windows x64** | 下载 [TraverseBoard.exe](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/TraverseBoard.exe)，双击运行；需要 Edge WebView2 Runtime。详见 [Windows 下载说明](docs/windows-release.md)。 |
| **macOS Apple Silicon / Intel** | 在 [Release Assets](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020) 中选择名称含 `macos-arm64`（M 系列）或 `macos-amd64`（Intel）的 `.dmg`，将 `TraverseBoard.app` 拖入 Applications。详见 [macOS 下载说明](docs/macos-release.md)。 |

公开 Release 下载无需登录 GitHub，不受 Actions artifact 保留期限限制；可用同页的 [SHA256SUMS](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/SHA256SUMS) 核对文件。Windows EXE 未签名，Mac 包仅 ad-hoc 签名、未经 Apple 公证，首次启动可能被系统阻止。这是预览版，验证范围与已知问题以 Release 说明为准。
<!-- public-downloads:end -->

需要比公开预览更新的测试候选时，查看 [Desktop release 打包记录](https://github.com/CWNU-Open-Source-Community/Universal-Code/actions/workflows/release-desktop.yml)，核对版本与源码提交。Actions 下载需要登录 GitHub，且会过期。
文件保留历史名称，窗口中的产品名为 Universal-Code。

### 方式二：从源码构建运行

安装 **Go（版本遵循 [go.mod](go.mod)，当前为 1.26.12）** 与 **Node.js 24**（CI 使用 24.22.1），然后克隆仓库：

```bash
git clone https://github.com/CWNU-Open-Source-Community/Universal-Code.git
cd Universal-Code
```

Windows 在仓库根目录的 PowerShell 中运行：

```powershell
.\scripts\build-desktop.ps1 -Version v1.0.0-dev
.\build\desktop\TraverseBoard.exe
```

macOS 需要 Xcode Command Line Tools。在仓库根目录运行：

```sh
CGO_ENABLED=1 bash scripts/build-desktop-darwin.sh -Version v1.0.0-dev
open build/desktop/TraverseBoard.app
```

脚本会安装前端锁定依赖、检查并构建内嵌界面，再使用各平台需要的 Go 标签和链接参数生成桌面应用。
应用包含后端服务，无需另外启动后端。完整要求见 [Windows](docs/windows-release.md) / [macOS](docs/macos-release.md) 说明。

---

## 模型配置与连接

首次打开客户端或新建对话时，点击输入区上方的模型选择器进行配置：

1. **云端 API（OpenAI / Claude / DeepSeek / Kimi 等）**：
   - 选择对应提供商，填入你的 API Key、模型标识符及服务 Base URL（如适用）。
   - 点击 **保存并检查**，系统将发起一次轻量调用以验证额度与连通性。
2. **ChatGPT 账户浏览器授权（无需 API Key）**：
   - 在模型配置中选择 **ChatGPT**，点击 **Continue with ChatGPT**。
   - 系统将唤起系统浏览器完成授权，随后可直接选择账户可用模型。
3. **本地 Ollama（零门槛离线运行）**：
   - 本地启动 Ollama 服务（默认 `http://127.0.0.1:11434`）。
   - 在提供商列表选择 **Ollama**，输入模型名称（如 `qwen2.5-coder:7b`、`deepseek-r1:8b`）即可直接调用。

---

## 界面预览

| 浅色与深色对比 | 雾透磨砂玻璃 (Mist) |
| :---: | :---: |
| ![浅色与深色界面对比](docs/images/appearance/light-dark.png) | ![雾透外观](docs/images/appearance/conversation-mist.png) |

在客户端 **设置 → 外观** 中选择 **系统、浅色、深色、雾透、[速写本](docs/images/appearance/sketchbook.png)**。默认跟随系统。

打开对话里的 **执行记录** 即可查看模型办公室。图中两位代理都使用 Claude，子代理在工位处理任务，主代理在沙发旁待命。下方保留每次运行的工具调用、审批和异常记录。

![模型办公室里的 Claude 子代理正在工作，主代理正在待命](docs/images/execution-office.jpg)

---

## 详细文档导航

| 领域 | 文档链接 | 描述 |
| :--- | :--- | :--- |
| **使用指南** | [用户手册 (Usage Guide)](docs/usage.md) | 完整客户端使用、CLI 命令与常见工作流 |
| **聊天资源** | [链接、文件与剪贴板](docs/chat-resource-interactions.md) | 外链预览、资源右键菜单、文件与图片复制粘贴 |
| **搜索与取证** | [网络检索与快照 (Web Evidence)](docs/web-evidence.md) | 检索配置、快照存储、URL 溯源与失败诊断 |
| **改动审计** | [工作区检查点 (Checkpoints)](docs/workspace-checkpoints.md) | 逐行 Diff 审阅、快照保存与安全恢复 (Rewind) |
| **生态扩展** | [扩展与 MCP 协议 (Extensions)](docs/extensions.md) | 接入 Model Context Protocol (MCP) 与外部 Skill |
| **代码智能** | [LSP 语言服务器 (Code Intelligence)](docs/code-intelligence.md) | 符号跳转、类型推断与代码索引支持 |
| **系统架构** | [架构设计方案 (Architecture)](docs/architecture.md) | Go 控制面、执行状态机与安全策略实现 |
| **持续集成** | [CI 检查与合并规则](docs/ci.md) | 变更范围、PR 必需检查与发布验证 |
| **发布日志** | [版本发布说明 (Release Notes)](docs/releases/v1.0.0.md) | v1.0.0 验证范围、兼容性与更新记录 |

---

## 参与贡献

欢迎提交 Issue 与 Pull Request！在开始开发前，请先阅读我们的 [贡献指南 (CONTRIBUTING.md)](CONTRIBUTING.md)。

## 许可证与第三方素材

- 本项目的代码采用 [Apache License 2.0](LICENSE)。
- **第三方字体声明**：中文界面包含华为技术有限公司授权的 HarmonyOS Sans Fonts，完整 [字体许可文本](web/public/licenses/HarmonyOS-Sans.txt) 随软件一并分发；字体源文件与校验哈希详见 [字体出处说明](web/src/assets/fonts/PROVENANCE.md)。
- 模型办公室的角色动画仅供非商业使用。动画取自 [hunmer/aboutme-pets](https://github.com/hunmer/aboutme-pets)，其中 DeepSeek 蓝毛女仆动画原作来自 [PC2005-cloud/dsh-pet](https://github.com/PC2005-cloud/dsh-pet)。角色署名及相同方式共享条款详见[素材说明](web/src/v2/components/execution-companion-art/PROVENANCE.md)。
