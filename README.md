<div align="center">
  <img src="assets/branding/universal-code-mark.png" width="88" alt="">
  <h1>Universal-Code</h1>
  <p>面向本地项目的开源 AI 编程工作台。在同一个窗口里读代码、运行命令、审阅改动。</p>
  <p>
    <a href="README.en.md">English</a> ·
    <a href="#快速开始">快速开始</a> ·
    <a href="docs/branding/compatibility-matrix.md">升级指南</a> ·
    <a href="docs/README.md">全部文档</a>
  </p>
</div>

![Universal-Code 速写本主题，新对话页左侧是项目和任务，输入区可选择模型、权限与项目](docs/images/appearance/sketchbook.png)

## 快速开始

桌面端已内置后端，运行时需要 Microsoft Edge WebView2 Runtime。想体验上图的速写本主题或使用新版命令行，请[从源码构建](#从源码构建)。

### Windows x64 预览版

<!-- public-downloads:start -->
[**下载 Windows x64 EXE**](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/TraverseBoard.exe) · [SHA256SUMS](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/SHA256SUMS) · [v1.0.0-preview.20261020 发布说明](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020)

这是 2026 年 10 月 20 日发布的预览版，早于本页展示的界面和命令行更新。文件未经签名，Windows 可能提示未知发布者。请先按 [Windows 下载说明](docs/windows-release.md) 核对 SHA-256，再双击运行。
<!-- public-downloads:end -->

### 从源码构建

在 Windows 上准备 Git、[Go 1.26.12](go.mod)、Node.js 24 和支持 CGO 的 C 编译器（如 MinGW-w64 GCC）。在 PowerShell 中运行以下命令，构建脚本会安装前端依赖、执行检查并打包桌面应用。

```powershell
git clone https://github.com/CWNU-Open-Source-Community/Universal-Code.git
Set-Location Universal-Code
.\scripts\build-desktop.ps1 -Version v1.0.0-dev
```

**首次启动新版前**，已有用户请退出旧版并备份完整数据目录和项目设置。新版会自动迁移默认数据目录。如果你使用自定义目录，或原数据目录里有受管 Git 工作树或保存了检查点的工作区，请在启动前将 `UNIVERSAL_CODE_HOME` 设为原目录的绝对路径，以便原地升级。

- 运行 `.\build\desktop\Universal-Code.exe` 启动桌面端。
- 需要命令行时，在仓库根目录运行 `go install ./cmd/universal-code`，确认 Go 安装命令行程序的目录（通常为 `$HOME\go\bin`）已加入 `PATH`。打开旧项目前，请在每个含旧项目设置的目录执行 `universal-code project-config migrate .`。权限限制、凭据和接口变更见[升级指南](docs/branding/compatibility-matrix.md)。

## 第一次对话

桌面端首次使用默认打开[雾透工作台](docs/MIST_GLASS.md)。点击悬浮栏的 **项目与对话**，或用左上角按钮展开侧栏。已经保存的主题会继续生效。

1. 在侧栏点击 **接入模型**。使用 OpenAI、Claude、DeepSeek 或 Kimi 时，填写 API 密钥和模型名，点击 **保存并检查**。也可以选择 **Continue with ChatGPT** 在浏览器中授权，或连接本机的 Ollama。
2. 点击 **新对话**，通过 **接入项目** 选择本地仓库。确认当前模型和项目，首次使用建议选择 **请求批准**。
3. 发送一个只读任务，试着根据回答里的路径和行号检查源码。

> 找到项目的启动入口，沿调用链说明它最先读取了哪些配置。标出文件路径和行号。只读文件，不运行命令，也不修改代码。

进入 **执行记录** 可核对工具调用、审批和异常。完成修改后，可以逐行审阅差异，用[工作区检查点](docs/workspace-checkpoints.md)恢复可回退的文件。完全访问权限需要在当前进程中显式激活。

## 继续探索

| 想做什么 | 从这里开始 |
| --- | --- |
| 切换外观 | **设置 → 外观** 支持跟随系统、[浅色与深色](docs/images/appearance/light-dark.png)、[雾透](docs/images/appearance/mist-workbench.webp)和[速写本](docs/usage.md#外观--appearance) |
| 跟进任务 | [使用手册](docs/usage.md) · [中断后继续](docs/AGENT_LOOP.md#中断后继续) · [模型办公室预览](docs/images/execution-office.jpg) · [链接、文件与剪贴板](docs/chat-resource-interactions.md) |
| 查代码和资料 | [代码导航与 LSP](docs/code-intelligence.md) · [网络搜索、快照与引用](docs/web-evidence.md) |
| 接入工具 | [扩展与 MCP](docs/extensions.md) · [OpenAPI](docs/openapi.json) |
| 参与开发 | [贡献指南](CONTRIBUTING.md) · [架构](docs/architecture.md) · [CI 与合并规则](docs/ci.md) · [首版记录](docs/releases/v1.0.0.md) |

## 许可证与第三方素材

- 代码采用 [Apache License 2.0](LICENSE)。
- **第三方字体声明**　中文界面使用 Huawei Device Co., Ltd. 的 HarmonyOS Sans Fonts。完整[字体许可](web/public/licenses/HarmonyOS-Sans.txt)随软件分发，另见[字体来源和校验值](web/src/assets/fonts/PROVENANCE.md)。
- 模型办公室的角色动画仅供非商业使用，取自 [hunmer/aboutme-pets](https://github.com/hunmer/aboutme-pets)。其中 DeepSeek 蓝毛女仆动画由 [PC2005-cloud/dsh-pet](https://github.com/PC2005-cloud/dsh-pet) 创作。请遵守[署名与相同方式共享条款](web/src/v2/components/execution-companion-art/PROVENANCE.md)。
