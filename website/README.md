# AgentLens 官网

官网是独立的 HTML/CSS 静态页面，不需要 Node、前端框架或构建步骤，也不参与 MyGo 桌面构建。保留现有 GitHub 仓库与部署方式，不使用 Manus 托管。

## 部署

在 Vercel 中将 Root Directory 设为 `website`，框架选择 Other，不设置构建命令。也可以把本目录的发布文件部署到任何支持静态站点的服务器。相对资源路径支持子目录部署。GitHub Website workflow 仅运行校验工具测试和静态页面检查，不打包、上传产物或部署。

源码仓库：[github.com/amlun/agentlens](https://github.com/amlun/agentlens)。

## 打包

从仓库根目录运行：

```sh
make website-package
```

生成 `.work/website/AgentLens-website.zip`。也可指定输出：

```sh
python3 scripts/package-website.py --output /tmp/AgentLens-website.zip
```

ZIP 包含页面、样式、图标、浅深色原生截图和 `vercel.json`，不包含开发说明与测试代码。主站不需要 JavaScript，支持系统浅深色、移动端布局、键盘焦点、跳转主内容和减少动态效果偏好。

## 产品截图与隐私

`assets/monitor-{light,dark}.png`、`analytics-{light,dark}.png` 和 `settings-{light,dark}.png` 由实际 MyGo 页面通过 headless tester 渲染。数据由 `internal/nativeui/style_test.go` 的 `screenshotApp` 完全构造，使用 `/demo/` 示例路径，不读取本机日志、用户索引或账号数据。

重新生成截图：

```sh
AGENTLENS_SCREENSHOT_DIR="$PWD/website/assets" go test ./internal/nativeui -run '^TestExportNativeScreenshots$' -count=1
```

截图沿用“光学检视台”原生主题：暖雾白／深石墨与信号青绿。导出测试推进有限动画时钟后才保存，确保每日活动图不是零高度的入场首帧。品牌图标来自 `assets/brand/agentlens-icon.svg`。

不要用真实会话截图替换这些资源。页面明确标注示例数据，费用和验证覆盖都不代表实际账单或磁盘核验。

## 下载入口

网站使用正式发布工作流生成的稳定文件名：

- Apple Silicon：`AgentLens-darwin-arm64.dmg`
- Intel Mac：`AgentLens-darwin-amd64.dmg`

链接从 GitHub Releases 的最新正式版本下载。同一 Release 还带有版本化 DMG、`update-darwin-arm64.json`、`update-darwin-amd64.json` 和清单指向的签名 tar.gz，供应用内更新使用；页面按钮只用上面两个稳定 DMG 名。对应正式版本上传完成之前，稳定资产链接可能不可用；此时可以通过“所有版本”入口查看已有发布。签名、公证、校验清单与版本命名说明见 [发布指南](../.github/RELEASING.md)。
