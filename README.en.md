<div align="center">
  <img src="assets/branding/traverse-board-mark.png" alt="Universal-Code Logo" width="140">
  <h1>Universal-Code</h1>
  <p><strong>Open-source AI coding workbench for local projects</strong></p>
  <p>Connect cloud or local LLMs to read and edit code, run terminal commands, research docs, and review diffs with safety controls.</p>

  <p>
    <a href="README.md">简体中文</a> |
    <a href="README.en.md">English</a>
  </p>

  <p>
    <a href="https://github.com/CWNU-Open-Source-Community/Universal-Code/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/CWNU-Open-Source-Community/Universal-Code/ci.yml?branch=main&style=flat-square&logo=githubactions&logoColor=white"></a>
    <a href="https://github.com/CWNU-Open-Source-Community/Universal-Code/releases"><img alt="Latest version (including previews)" src="https://img.shields.io/github/v/release/CWNU-Open-Source-Community/Universal-Code?include_prereleases&sort=date&label=version&style=flat-square&color=blue&logo=github"></a>
    <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/CWNU-Open-Source-Community/Universal-Code?style=flat-square&color=green"></a>
    <a href="#option-1-download-pre-built-binaries"><img alt="Windows and macOS support" src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS-64748b?style=flat-square"></a>
  </p>
</div>

---

## Highlights

- **Built for Local Repositories**: Read, inspect, and edit local codebases with built-in line-by-line diff inspection and auditable checkpoints (Rewind).
- **Transparent Permission Control**: Ask / Auto / Full authorization allows, requests approval for, or denies operations according to current permissions, verified effects, and safety policy. Full requires explicit activation in the current process.
- **Ready for Any Model**: Native support for OpenAI, Anthropic Claude, DeepSeek, Kimi, local Ollama models, and custom OpenAI-compatible endpoints with on-the-fly model switching. Also supports quick browser-based ChatGPT account sign-in.
- **Traceable Web Research**: Prioritizes provider-hosted native search, fetches GitHub Issues/PRs, Hacker News, and RSS/Atom feeds, and keeps source snapshots and citations.
- **Interface themes** include Dark, Light, Mist, and [Sketchbook](docs/usage.md#外观--appearance). Sketchbook uses black ink, hand-drawn borders, and pencil hatching to highlight the composer, selections, and primary actions.

---

## Quick Start

### Option 1: Download Pre-built Binaries

<!-- public-downloads:start -->
Current public preview: [**v1.0.0-preview.20261020**](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020), published on 2026-10-20.

| OS | Download and launch |
| :--- | :--- |
| **Windows x64** | Download [TraverseBoard.exe](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/TraverseBoard.exe) and double-click it. Edge WebView2 Runtime is required. See the [Windows download guide](docs/windows-release.md). |
| **macOS Apple Silicon / Intel** | In [Release Assets](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/tag/v1.0.0-preview.20261020), choose the `.dmg` containing `macos-arm64` (Apple Silicon) or `macos-amd64` (Intel), then drag `TraverseBoard.app` into Applications. See the [macOS download guide](docs/macos-release.md). |

Public Release downloads require no GitHub login and are not subject to Actions artifact retention limits. Verify downloads against [SHA256SUMS](https://github.com/CWNU-Open-Source-Community/Universal-Code/releases/download/v1.0.0-preview.20261020/SHA256SUMS) on the same release. The Windows EXE is unsigned; Mac apps are ad-hoc signed and unnotarized, so the OS may block the first launch. This is a preview; see the release notes for verified scope and known issues.
<!-- public-downloads:end -->

For test candidates newer than the public preview, use the [Desktop release run list](https://github.com/CWNU-Open-Source-Community/Universal-Code/actions/workflows/release-desktop.yml) and check the version and source revision. Actions downloads require a GitHub login and expire.
Packages retain their historical filenames; the product name shown in the application is Universal-Code.

### Option 2: Build from Source

Install **Go as pinned in [go.mod](go.mod), currently 1.26.12**, and **Node.js 24** (CI uses 24.22.1), then clone the repository:

```bash
git clone https://github.com/CWNU-Open-Source-Community/Universal-Code.git
cd Universal-Code
```

On Windows, run in PowerShell from the repository root:

```powershell
.\scripts\build-desktop.ps1 -Version v1.0.0-dev
.\build\desktop\TraverseBoard.exe
```

On macOS, install Xcode Command Line Tools, then run from the repository root:

```sh
CGO_ENABLED=1 bash scripts/build-desktop-darwin.sh -Version v1.0.0-dev
open build/desktop/TraverseBoard.app
```

The scripts install locked frontend dependencies, check and build the embedded UI, and use the platform's required Go tags and linker options.
The desktop application includes its backend. See the [Windows](docs/windows-release.md) / [macOS](docs/macos-release.md) guides for the full requirements.

---

## Connecting Models

When opening the app or starting a new thread, click the model selector above the composer:

1. **Cloud Providers (OpenAI, Claude, DeepSeek, Kimi, etc.)**:
   - Pick your provider, enter your API Key, model identifier, and service Base URL if needed.
   - Click **Save and Check** to verify credentials and quota.
2. **ChatGPT Account Sign-in (No API Key Required)**:
   - Select **ChatGPT** in model settings and click **Continue with ChatGPT**.
   - Authorize in your default system browser to use your account's available models.
3. **Local Ollama (Offline / Private)**:
   - Ensure Ollama is running locally (default: `http://127.0.0.1:11434`).
   - Select **Ollama** in the provider list, enter the model name (e.g. `qwen2.5-coder:7b`, `deepseek-r1:8b`), and start querying.

---

## Interface Preview

| Light & Dark Split | Mist Frosted Glass |
| :---: | :---: |
| ![Light and Dark comparison](docs/images/appearance/light-dark.png) | ![Mist appearance](docs/images/appearance/conversation-mist.png) |

Choose **System, Light, Dark, Mist, or [Sketchbook](docs/images/appearance/sketchbook.png)** under **Settings → Appearance**. The default follows your system.

Open **Execution records** in a conversation to see its model office. Both agents shown here use Claude. The specialist is at work while the main agent waits by the sofa. The log below lists tool calls, approvals, and exceptions for each run.

![A Claude specialist at the desk and the main agent by the sofa](docs/images/execution-office.jpg)

---

## Documentation Index

| Topic | Document | Description |
| :--- | :--- | :--- |
| **User Guide** | [Usage Guide](docs/usage.md) | Client walkthrough, CLI commands, and typical workflows |
| **Web Research** | [Search & Citations](docs/web-evidence.md) | Search setup, snapshot storage, URL provenance, and diagnostics |
| **Chat Resources** | [Links, Files & Clipboard](docs/chat-resource-interactions.md) | Link previews, resource context menus, and file/image copy and paste |
| **Code Auditing** | [Workspace Checkpoints](docs/workspace-checkpoints.md) | Line-by-line diff review, snapshots, and safe Rewind |
| **Extensions** | [Extensions & MCP](docs/extensions.md) | Integrating Model Context Protocol (MCP) and custom skills |
| **Code Intelligence** | [LSP Support](docs/code-intelligence.md) | Symbol jump, type inference, and repository index |
| **Architecture** | [Architecture Specs](docs/architecture.md) | Go control plane, execution state machines, and security policies |
| **Changelog** | [Release Notes](docs/releases/v1.0.0.md) | v1.0.0 verified scope, compatibility, and milestone records |

---

## Contributing

Contributions, issues, and feature requests are welcome! Check out our [Contributing Guide](CONTRIBUTING.md) to get started.

## License and third-party assets

- The application code is distributed under the [Apache License 2.0](LICENSE).
- **Third-party Font Notice**: The Chinese UI bundles HarmonyOS Sans Fonts licensed by Huawei Device Co., Ltd. The complete [font license](web/public/licenses/HarmonyOS-Sans.txt) is shipped with the app; see [font provenance and hashes](web/src/assets/fonts/PROVENANCE.md) for details.
- The Model Office character animations are available for noncommercial use. The collection comes from [hunmer/aboutme-pets](https://github.com/hunmer/aboutme-pets), including the original DeepSeek blue maid animations by [PC2005-cloud/dsh-pet](https://github.com/PC2005-cloud/dsh-pet). See the [artwork credits and share-alike terms](web/src/v2/components/execution-companion-art/PROVENANCE.md).
