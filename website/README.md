# AgentLens 官网

官网使用静态 HTML/CSS 和原生 JavaScript，独立于 MyGo 桌面应用，部署在 Vercel。

## 部署

在 Vercel 中将 Root Directory 设为 `website`，框架选择 Other，不设置构建命令。也可以把本目录的发布文件部署到任何支持静态站点的服务器。相对资源路径支持子目录部署。GitHub Website workflow 运行校验工具测试和静态页面检查。

源码仓库：[github.com/amlun/agentlens](https://github.com/amlun/agentlens)。


## 多语言

页面文案使用稳定 key，目录在 `i18n/locales/{zh,en}.json`，运行时由 `i18n.js` 根据浏览器语言选择中文或英文；不支持的语言回退到英文。页眉提供显式语言切换，选择会写入 `localStorage`（`agentlens.lang`）。

当前产品截图仍是中文界面。在有英文截图素材之前，网站继续使用现有 WebP，不因语言切换更换图片。

## 打包

从仓库根目录运行：

```sh
make website-package
```

生成 `.work/website/AgentLens-website.zip`。也可指定输出：

```sh
python3 scripts/package-website.py --output /tmp/AgentLens-website.zip
```

ZIP 包含页面、样式、截图查看器、图标、浅深色原生截图和 `vercel.json`，不包含开发说明与测试代码。页面支持系统浅深色、移动端布局、键盘焦点、跳转主内容和减少动态效果偏好。

## 产品截图与隐私

官网使用 2× 无损 WebP。仅使用 `internal/nativeui/style_test.go` 中 `screenshotApp()` 的合成数据，不连接 bindings、不读取用户会话。首屏是一次 Codex 配置校验任务，监控页展示同一次测试的命令、输出和退出码；这不是 Cursor 的示例。禁止把原始日志、索引或截图脚本放进网站目录。

更新素材时，在独立的本地 Go test overlay 中用 MyGo `ui.NewTester`、`SetScale(2)` 和 `Advance(time.Second)` 渲染。按以下逻辑尺寸输出 PNG，再用 `cwebp -lossless -z 7 -exact input.png -o output.webp` 转码：

- `hero-dark`、`narrow-dark`：深色时间线原生面板（`renderTimeline`），526×480、400×480。
- `monitor-{light,dark}`：1152×742，左右区块间的会话栏、时间线宽度分别为 244 和 494，选择测试命令并展示消息详情。
- `analytics-{light,dark}`：1152×877，近 7 天统计；`settings-{light,dark}`：1152×742，审查规则。

手机上只展示工作台截图的重点区域，完整截图始终可打开。更新图片后核对 `styles.css` 中的窗口尺寸、放大定位和图注数字。旧版 PNG 与 `TestExportNativeScreenshots` 仍供仓库文档和旧链接使用，不会刷新网站的 WebP。

## 本地验收

在仓库根目录运行 `make website-check` 和 `make website-package`。用 `python3 -m http.server 8020 --bind 127.0.0.1 --directory website` 预览：

1. 桌面和窄屏分别检查浅、深色；所有导航、下载和源码链接可达，没有页面横向滚动。
2. 左右方向键、Home、End 切换工作台；按 Tab、Enter 打开截图，切换全图和细节，Esc 关闭后焦点回到原图。
3. 禁用 JavaScript 时，三张工作台截图都可浏览，点击仍能打开图片原文件。

## 下载入口

网站使用正式发布工作流生成的稳定文件名：

- Apple Silicon：`AgentLens-darwin-arm64.dmg`
- Intel Mac：`AgentLens-darwin-amd64.dmg`

链接从 GitHub Releases 的最新正式版本下载。同一 Release 还带有版本化 DMG、`update-darwin-arm64.json`、`update-darwin-amd64.json` 和清单指向的签名 tar.gz，供应用内更新使用；页面按钮只用上面两个稳定 DMG 名。签名、公证、校验清单与版本命名说明见 [发布指南](../.github/RELEASING.md)。
