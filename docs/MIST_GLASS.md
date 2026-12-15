# 雾透主题

从 **设置 → 外观 → 雾透** 进入“背景和玻璃”。调整后立即生效，离开雾透时保留偏好和本地图。

| 项目 | 初始值 | 行为 |
| --- | --- | --- |
| 玻璃背景 | 系统 | 透明模式关闭系统模糊。切回系统时沿用上次选中的材质。 |
| Windows 玻璃样式 | Accent Blur（实验性） | 可选 Acrylic、Mica、Mica Alt。原生不可用时显示实际采用的材质，保留所选偏好。 |
| 玻璃 | 20 | 只调节窗口着色层的不透明度，范围 0 到 100。 |
| 深度 | 11 | 只调节分隔线、边框和控件对比度，范围 0 到 100。 |
| 背景图片 | 无 | 图片位于着色层之上，位于界面之下。选取后可调整图片不透明度，初始值 28。 |

## 设计依据

以 Token Monitor v0.109.0 在 Windows 上的经典外观为参照，采用本机对照时的 20 / 11 组合。实现独立于 Token Monitor 的安装目录和配置文件。

- [窗口材质](https://github.com/Javis603/token-monitor/blob/v0.109.0/src/electron/windowsBackdrop.js#L65-L99)采用 Windows Accent Acrylic，策略色值为 `0x3a232323`。Universal-Code 沿用 Wails 的无边框边距，避免 Windows 重绘第二组标题栏按钮。
- [渲染参数](https://github.com/Javis603/token-monitor/blob/v0.109.0/src/electron/renderer/app.js#L10516-L10542)分别驱动窗口和控件。设 `d = 深度 / 100`，普通边框、强调边框与控件的 alpha 依次为 `0.1 + 0.09d`、`0.18 + 0.14d`、`0.03 + 0.045d`。
- [窗口和背景图](https://github.com/Javis603/token-monitor/blob/v0.109.0/src/electron/renderer/styles.css#L215-L246)分层绘制。整窗仅有一层 `rgb(48 52 56 / 玻璃%)`，标题栏、侧栏和工作区不再叠加模糊。[设置分组](https://github.com/Javis603/token-monitor/blob/v0.109.0/src/electron/renderer/styles.css#L4023-L4029)的 22% 衬底仅在局部生效。
- Wails 就绪并响应后报告所用材质。滑动玻璃、深度或图片不透明度不会重复配置 Windows 窗口。普通浏览器以静态色彩预览替代原生桌面背景。系统选择减少透明度、高对比度或强制颜色时，优先保证可读性。

## 控件与背景

新对话、接入项目、链接和键盘焦点共用珍珠银。分段选择器在烟灰色半透明底上用银白色标出当前项。待处理和失败仍有独立的状态色。强制颜色模式使用系统按钮色与高亮边框。

浅色桌面可能透过窗口。筛选栏和输入框在各自的区域内提高对比度。使用透明模式或系统材质不可用时，侧栏导航和设置、历史记录等阅读区域增加局部衬底。玻璃滑块的值越高，额外衬底越淡。自选背景图用 CSS 的 `darken` 混合模式压低亮部，保留深色细节。图片层只在用户选图后出现，原图、窗口着色和系统模糊保持不变。

## 数据边界

主题与滑块沿用原有本机偏好存储。旧版的浅色面板磨砂度不映射到整窗不透明度，首次打开采用新默认值，已保存的新值 0 和 100 均保留。读取旧记录时不改写原文。

图片只在本机 IndexedDB 保存一份。支持 PNG、JPEG、WebP，文件不超过 5 MiB，单边不超过 8192 像素，总像素不超过 16 Mi。替换失败时保留原图。移除图片会删除该记录，离开主题时释放临时 URL。

## 验收

1. 将 Windows 客户端放在分色背景上，使用系统背景和 Accent Blur。深度从 0 调至 100 时观察底图应保持一致，边框变清晰。调节玻璃时底图随值变化。
2. 切到透明再返回系统，切换其他材质、重置、重启。确认滑块值和选择正确，窗口右上角只显示一组按钮。
3. 选择本地图、替换、重新加载、切到其他主题再切回，最后移除。检查窄窗口的文字换行、键盘操作与弹窗关闭后的焦点。
4. 浏览器回归使用 `web/e2e/workbench.spec.ts` 的 Mist 用例和 `web/e2e/theme-colors.spec.ts`。后者以纯白本地图和 100% 图片不透明度检查常用按钮、筛选栏与状态数字，切换其余主题并验证键盘操作。
5. Windows 实机设置 `UNIVERSAL_CODE_TEST_MATERIAL_WEBVIEW=1` 后运行 `go test -count=1 -tags "desktop,production,wv2runtime.error" ./cmd/universal-code-desktop -run TestWindowMaterial`，覆盖真实 Wails 事件往返。桌面透视效果须在原生窗口检查。
