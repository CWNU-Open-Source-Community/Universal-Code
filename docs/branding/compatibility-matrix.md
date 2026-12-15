# Universal-Code 升级指南 · Upgrade guide

本次升级会更换命令、环境变量、接口和数据路径。已发布的安装包和历史记录保持原值。操作前关闭桌面端、CLI、API 服务及其子进程，备份完整数据目录和项目设置。完成迁移后再启动其他实例。

## 新版名称

| 用途 | 当前约定 |
| --- | --- |
| 产品和桌面程序 | Universal-Code · `Universal-Code.exe` |
| 命令和源码 | `universal-code` · `./cmd/universal-code` · `./cmd/universal-code-desktop` |
| Go 模块 | `github.com/CWNU-Open-Source-Community/Universal-Code` |
| 用户目录和数据库 | `~/.universal-code/` · `universal-code.db` |
| 项目配置 | `.universal-code/config.yaml`、`instructions.md`、`instructions.ignore`、`rules/` |
| 进程变量 | `UNIVERSAL_CODE_HOME`、`UNIVERSAL_CODE_*` |
| HTTP | `X-Universal-Code-API-Version`、`X-Universal-Code-Content-SHA256`、`X-Universal-Code-Evidence-Untrusted` |
| MCP | `universal-code://run/summary`、`universal-code://run/activity` |
| 内置模拟模型 | `mock/mock-universal-code`，已保存的默认路由会自动迁移，历史任务保留执行时的模型记录 |
| Web | `universal-code-web`、`universal-code.*` |

## 迁移现有项目

1. **先备份**。在旧版本中结束活动任务，关闭工具和沙箱。保留数据库及其日志、工作区、附件、浏览器数据和加密配置。旧沙箱仍有未完成的权限恢复记录时，用旧版完成清理。
2. **选择用户目录**。首次启动自动迁移默认目录。如果目录内的工作区保存过检查点，应用会在原位置升级数据库，后续启动继续使用该目录，以保留撤销与重做。外部工作区的检查点不影响迁移。使用自定义目录，或目录内有受管 Git 工作树时，先将 `UNIVERSAL_CODE_HOME` 指向原数据目录的绝对路径，原地升级。更新脚本、环境变量和服务配置。
3. **迁移项目设置**。在可信的本地终端中进入项目根目录，执行下方命令。存在嵌套设置时，分别在对应目录执行。命令只移动所选目录的配置文件夹，重复执行安全。只读配置预览不会代为写入。
4. **检查结果**。打开已有任务，核对工作区、附件、模型连接和主题。遇到两个目录或数据库同时存在时停止。备份双方后显式选择要使用的目录，避免把空库覆盖到旧库上。

```sh
universal-code project-config migrate .
universal-code project-config validate .universal-code/config.yaml
```

只有存在配置文件时才需要第二条命令。升级前后都不要把数据目录、密钥或浏览器资料提交到 Git。Windows 凭据由当前用户的系统凭据管理器处理，复制数据库不会把它们带到其他设备。

如果旧数据中已登记的自定义模型供应商在两个版本中保存了不同密钥，Windows 桌面端会显示供应商 ID 和服务来源。确认后继续使用 Universal-Code 已保存的密钥，旧密钥原样保留。取消会退出升级。内置供应商、未登记供应商及其他凭据发生冲突时，升级会停止。命令行遇到密钥冲突时也会停止。

## 旧记录的处理

- **项目限制**　迁移只移动目录，保留 YAML、注释和已固定的任务配置。检查 `exclude_paths` 和 `instructions.ignore` 时，旧目录名和原有通配规则继续保护新位置，包含嵌套项目。已经迁移过的项目也会生效，无需再次移动。
- **检查点**　恢复时会核对工作区路径和文件系统身份。如果已经用之前的构建移动了工作区，遇到根路径冲突时先备份现状，再从升级前的完整备份恢复原位置，按原地升级步骤重试。不要手动改库中的指纹。
- **中断的操作**　旧 Git 提交、GitHub 审阅及草稿可以按原标记核对。历史 pnpm 准备任务保留原始路径和指纹。新版只读取已清理或确认未使用的旧沙箱记录。旧记录本身不能授权再次执行。
- **运行时和导出**　新浏览器会话使用独立的临时配置，旧所有权标记不授予接管或清理权限。需要重新提交分析器请求时，用新版生成并签署请求。SARIF 规则和自动化标识已经更换，首次上传前请核对平台的告警分组。

## Integrations and recovery

Stop all writers and back up the complete data directory before switching builds.
Set `UNIVERSAL_CODE_HOME` to the absolute path of the existing data directory for an in-place upgrade if you use a custom directory or it contains managed Git worktrees or workspaces with checkpoints.
Checkpoints bind the path and filesystem identity of the workspace. External workspaces can stay where they are.
If an earlier build already moved a protected workspace, back up the current state and restore the complete pre-upgrade backup at its original location before upgrading in place.
Run `universal-code project-config migrate .` in each directory with existing project settings.
Exclusion and instruction-ignore rules still apply to renamed directories, including nested projects and settings already moved. Configuration files and pinned task fingerprints stay intact.

Previous Git commits, GitHub reviews and draft pull requests can be reconciled by their original markers. Historical pnpm receipts keep their paths. Only confirmed terminal sandbox records are accepted from the retired runtime.
Start a fresh disposable browser profile and sign any new analyzer requests with the current build. Check alert grouping before uploading SARIF with the new rule and automation IDs.

Update scripts, provider variables, clients and the [MCP configuration](../../configs/mcp-client.example.json).
HTTP resource routes remain under `/api/v1`. Regenerate clients from the [OpenAPI document](../openapi.json).

If conversion stops, preserve both copies and inspect the reported conflict. A migration lock can indicate a running instance or an interrupted upgrade. Check the files and make a backup before recovering an interrupted operation.
For rollback, restore the pre-upgrade build and matching backup together. Reconnect providers through the system credential manager if needed.
