# Universal-Code 品牌资产

[命名和接口](compatibility-matrix.md) · [迁移决策](../adr/0214-universal-code-identity.md) · [Windows 发布](../windows-release.md)

## 官方图形标志 / Official Mark

Universal-Code 的正式图标中，女孩举着放大镜观察停在笔记本电脑上的瓢虫。规范母版位于
[`assets/branding/universal-code-mark.png`](../../assets/branding/universal-code-mark.png)，
尺寸为 427×420，保留所提供 PNG 的全部原始字节。SHA-256 为
`1dcbf5eb1f6037a53d6997e6c0a3dad80eb2ff47ad399d9b31e02d25f46cb1e8`。

各平台按目标宽度等比缩放整幅图，高度取最接近的整数像素。方形画布上下按需留透明行，
保留原画四角和手绘边框。不得用字母 `T`、旧 `P` 标志或生成式重绘替代。
小尺寸界面由周围的可访问名称提供完整产品名。
在 Windows 上运行 `pwsh ./scripts/generate-brand-assets.ps1` 可重建全部平台图标和桌面资源。

The official Universal-Code icon shows a girl examining a ladybug through a magnifying glass.
All platforms use the complete 427×420 illustration, including its hand-drawn border.
Square icons center the scaled artwork with transparent padding above and below as needed.

| Surface | Derived assets |
|---|---|
| React/Web | 512px `web/src/assets/universal-code-mark.png`, 32px favicon, 180px touch icon |
| Windows | MSIX Store/44/150px PNGs, 300px Partner Center listing icon, multi-resolution ICO, amd64/arm64 executable resources |
