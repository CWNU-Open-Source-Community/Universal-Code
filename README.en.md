<div align="center">
  <img src="assets/branding/universal-code-mark.png" width="88" alt="">
  <h1>Universal-Code</h1>
  <p>An open-source AI coding workbench for local projects. Read code, run commands and review changes in one window.</p>
  <p>
    <a href="README.md">简体中文</a> ·
    <a href="#quick-start">Quick start</a> ·
    <a href="docs/branding/compatibility-matrix.md">Upgrade guide</a> ·
    <a href="docs/README.md">Documentation</a>
  </p>
</div>

![Universal-Code in Sketchbook mode with the project sidebar and controls for the model, approvals and workspace](docs/images/appearance/sketchbook.png)

## Quick start

The desktop app includes its backend and requires Microsoft Edge WebView2 Runtime. [Build from source](#build-from-source) to try the Sketchbook theme shown above or use the current CLI.

### Windows x64 preview

<!-- public-downloads:start -->
[**Download Windows x64 EXE**](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/TraverseBoard.exe) · [SHA256SUMS](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/SHA256SUMS) · [v1.0.0-preview.20261020 release notes](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020)

This October 20, 2026 preview predates the interface and CLI updates described here. The executable is unsigned, so Windows may warn about an unknown publisher. Follow the [Windows download guide](docs/windows-release.md) to verify its SHA-256 hash before you double-click it.
<!-- public-downloads:end -->

### Build from source

On Windows, install Git, [Go 1.26.12](go.mod), Node.js 24 and a C compiler that supports CGO, such as MinGW-w64 GCC. Run these commands in PowerShell. The build script installs frontend dependencies, runs checks and packages the app.

```powershell
git clone https://github.com/CWNU-Open-Source-Community/Universal-Code.git
Set-Location Universal-Code
.\scripts\build-desktop.ps1 -Version v1.0.0-dev
```

**Before your first launch after upgrading**, close older versions and back up the entire data directory and project settings. The app migrates the default data directory automatically. If you use a custom data directory or your existing data directory contains managed Git worktrees or workspaces with saved checkpoints, set `UNIVERSAL_CODE_HOME` to its absolute path before launching the app to upgrade in place.

- Run `.\build\desktop\Universal-Code.exe` to start the desktop app.
- To install the CLI, run `go install ./cmd/universal-code` at the repository root and put Go's binary output directory (usually `$HOME\go\bin`) on `PATH`. Before opening an existing project, run `universal-code project-config migrate .` in each directory with previous project settings. See the [upgrade guide](docs/branding/compatibility-matrix.md) for permissions, credentials and API changes.

## Your first conversation

The desktop app opens in [Mist](docs/images/appearance/mist-workbench.webp) if you have no saved theme. Select **Projects and chats** on the floating toolbar or use the top-left button to open the sidebar.

1. Select **Connect models** in the sidebar. For OpenAI, Claude, DeepSeek or Kimi, enter your API key and model name, then select **Save and check**. You can also use **Continue with ChatGPT** to sign in through your browser or connect to a local Ollama server.
2. Select **New conversation**, then **Connect project**. Choose a local repository and check the selected project and model. Start with **Request approval**.
3. Try a read-only task. Use the paths and line numbers in the response to check the answer against the source.

> Find the project entry point. Follow the call chain and explain which configuration it reads first. Include file paths and line numbers. Only read files. Do not run commands or edit code.

Open **Execution records** to inspect tool calls, approvals and errors. After an edit, review the diff line by line and use [workspace checkpoints](docs/workspace-checkpoints.md) to restore eligible files. Full access requires explicit activation in the current process.

## Explore further

| Goal | Where to start |
| --- | --- |
| Change the theme | **Settings → Appearance** offers System, [Light and Dark](docs/images/appearance/light-dark.png), [Mist](docs/images/appearance/mist-workbench.webp) and [Sketchbook](docs/usage.md#外观--appearance) |
| Follow a task | [Usage guide](docs/usage.md) · [Model Office preview](docs/images/execution-office.jpg) · [Links, files and clipboard](docs/chat-resource-interactions.md) |
| Research code and sources | [Code navigation and LSP](docs/code-intelligence.md) · [Web search, snapshots and citations](docs/web-evidence.md) |
| Connect tools | [Extensions and MCP](docs/extensions.md) · [OpenAPI](docs/openapi.json) |
| Contribute | [Contributing guide](CONTRIBUTING.md) · [Architecture](docs/architecture.md) · [CI and merge rules](docs/ci.md) · [First release history](docs/releases/v1.0.0.md) |

## License and third-party assets

- The code is available under the [Apache License 2.0](LICENSE).
- **Third-party Font Notice** · The Chinese interface includes HarmonyOS Sans Fonts from Huawei Device Co., Ltd. The app ships with the full [font license](web/public/licenses/HarmonyOS-Sans.txt). See [font sources and checksums](web/src/assets/fonts/PROVENANCE.md).
- Model Office character animations are for noncommercial use only. They come from [hunmer/aboutme-pets](https://github.com/hunmer/aboutme-pets), including the DeepSeek blue maid animations by [PC2005-cloud/dsh-pet](https://github.com/PC2005-cloud/dsh-pet). See the [attribution and share-alike terms](web/src/v2/components/execution-companion-art/PROVENANCE.md).
