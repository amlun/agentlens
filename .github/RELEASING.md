# AgentLens 发布指南

中文 | [English](RELEASING.en.md)

## CI 与正式发布

`main-macos.yml` 检查 `main` / `dev` 的 push、Pull Request 和手动运行。它取消已被新提交取代的 CI，检查 gofmt、vet、Go 测试及离线打包测试，并构建 production 可执行文件。CI 不运行 `make release`，不打包产品 ZIP，也不上传 Actions artifact。签名、公证与发布只在推送 `v*` 标签时由 `release.yml` 完成。

`release.yml` 由 `v*` 标签触发，仅接受严格的数字稳定标签，例如 `v1.2.3`。带前导零、预发布后缀或 build metadata 的标签都会拒绝。正式发布必须配置完整 Apple 签名与公证密钥，缺少时立即失败，不自动降级为 unsigned 包。正式发布不取消同一标签正在执行的运行。只有最后的 publish job 拥有 `contents: write`；其他 job 只读，checkout 不保留凭据。GitHub Release 上传两种架构的版本化 DMG、官网使用的稳定 DMG 别名、MyGo 应用内更新清单和清单指向的签名 tar.gz，以及覆盖这些文件的 `SHA256SUMS`。不上传 ZIP。

独立的 Website checks workflow 仅用 Python 3 运行校验工具测试并检查静态 `website/`，不打包、上传产物或部署；线上官网由 Vercel 部署。应用 job 使用 Node 24 是因为 MyGo 0.10 需要 Bun 或 Node 22.6+ 来读取 `mygo.config.ts`，不是应用或官网需要 JavaScript 运行时。

## 必需的 GitHub Actions Secrets

推送正式发布标签前，在仓库 Actions Secrets 中配置以下值。证书、`.p8` 密钥、更新私钥和含凭据的临时配置都不能提交到仓库。

| Secret | 内容 |
| --- | --- |
| `APPLE_CERTIFICATE_P12_BASE64` | Developer ID Application 证书及其私钥导出的 PKCS#12 文件的 Base64。Mac App Store 证书不可替代。 |
| `APPLE_CERTIFICATE_PASSWORD` | 导出 `.p12` 时使用的非空密码。 |
| `APPLE_TEAM_ID` | 与证书一致的 10 位 Apple Developer Team ID。 |
| `APPLE_API_KEY_ID` | 有公证权限的团队 App Store Connect API Key 的 10 位 ID。 |
| `APPLE_API_ISSUER_ID` | 该 API Key 对应的 issuer UUID。 |
| `APPLE_API_KEY_P8_BASE64` | `AuthKey_<KEY_ID>.p8` 私钥文件的 Base64。 |

在 macOS 上可用 `base64 -i /path/to/file.p12 | pbcopy` 将编码复制到剪贴板，再粘贴到对应 Secret。`.p8` 同理。脚本支持有或无换行的 Base64；不要将编码后的密钥文件写入仓库。

### 可选的签名自动更新

`MYGO_UPDATER_PUBLIC_KEY` 和 `MYGO_UPDATER_PRIVATE_KEY` 必须同时配置或同时留空。使用 `go tool mygo keygen -o /a/private/directory` 生成真实密钥对；Secret 分别填写 `mygo-update.pub` 和 `mygo-update.key` 的文本。这些文本已经是 Base64 密钥，不要再次编码。后续发布必须保留同一密钥对：已安装应用信任嵌入的公钥，不能直接接受更换后的签名密钥。

正式签名发布必须同时配置这一对密钥。`mygo.config.ts` 导出 MyGo 0.10 的 `updates` 字段：`publicKey`、`github: "amlun/agentlens"`、`tagPrefix: "v"` 和 `deltas: 0`。`mygo build` 在 `build/native/darwin-*` 写入该架构的更新清单和签名归档。私钥不导出到配置。`deltas: 0` 避免构建时下载历史发布。

应用内更新从最新 Release 的 `releases/latest/download/update-darwin-<arch>.json` 读取清单，再按清单里的 `url` 下载同一 Release 上的 `agentlens-<version>-darwin-<arch>.tar.gz`，校验 Ed25519 签名后替换应用。清单和 tar.gz 必须一起上传，安装才能完成。staging 在复制前用 `scripts/verify-updates.go` 检查签名、版本、URL、大小和归档内容。缺少密钥或任一更新文件时，公证 staging 失败，不会发布只有 DMG 的 Release。没有密钥对的本地 ad-hoc 构建不生成这些文件，应用内更新保持关闭。

## MyGo 0.10 构建与验证

`mygo.config.ts` 是唯一配置文件。不要生成或恢复 `mygo.json`；同时存在两份配置时 MyGo 会报错。正式构建读取以下环境变量：

- `AGENTLENS_VERSION`：标签去掉 `v` 后的数字版本。
- `AGENTLENS_SIGNING_IDENTITY`：导入的 `Developer ID Application: ... (TEAMID)`，本地默认 `-`。
- `AGENTLENS_NOTARY_PROFILE`：notarytool 凭据 profile。
- `AGENTLENS_NOTARY_KEYCHAIN`：存放该 profile 的 keychain 路径。

公证使用 `macos.notarize.keychainProfile` 与 `macos.notarize.keychain`，不是顶层自定义字段。直接 MyGo 调用的默认 `out` 为 `.work/native`；正式签名脚本显式使用 `build/native`，两种架构的输出为：

```text
build/native/darwin-arm64/AgentLens.app
build/native/darwin-arm64/agentlens-1.2.3-arm64.dmg
build/native/darwin-amd64/AgentLens.app
build/native/darwin-amd64/agentlens-1.2.3-amd64.dmg
```

签名脚本创建临时解锁 keychain，导入证书并配置 key partition，选择与 Team ID 一致的有效 Developer ID identity，在同一 keychain 保存公证凭据。退出时恢复原 keychain search list 并删除临时证书、私钥和 keychain。该脚本只构建与验证，不上传或发布。

MyGo 的 production Developer ID 签名启用 hardened runtime 和安全时间戳。DMG 流程先公证并 staple 应用，再复制到磁盘映像，最后签名、公证并 staple DMG。因此正式构建不能使用 `-skip-dmg`、`-skip-notarize` 或 `-upload`。

staging 脚本验证 bundle identifier、版本、最低系统版本、执行权限和精确 Mach-O 架构（`arm64` 或 `x86_64`）；随后执行 `codesign --verify --deep --strict`、Developer ID / Team ID、hardened runtime、时间戳、staple 与 Gatekeeper 验证。公证 DMG 会检查容器和挂载后的应用。ad-hoc ZIP 会解包后再次验证应用，只用于本地 `make release` 和 CI artifact，不进入 GitHub Release。任何失败都会在上传前停止。

离线单元测试使用合成 bundle 与明确 mock 的 Apple 命令。**离线测试通过不代表已经完成真实 Apple 签名或公证。**

## 发布资产与网站链接

例如 `v1.2.3`，GitHub Release 只有这些文件：

```text
AgentLens-darwin-arm64-v1.2.3.dmg
AgentLens-darwin-arm64.dmg
AgentLens-darwin-amd64-v1.2.3.dmg
AgentLens-darwin-amd64.dmg
agentlens-1.2.3-darwin-arm64.tar.gz
update-darwin-arm64.json
agentlens-1.2.3-darwin-amd64.tar.gz
update-darwin-amd64.json
SHA256SUMS
```

稳定别名与对应版本化 DMG 逐字节一致。`SHA256SUMS` 使用相对文件名列出上面四个 DMG 和四份更新文件，不包含自身。publish job 下载构建产物后拒绝 ZIP（含 `AgentLens-website.zip`）、其他文件名、目录或符号链接，核对两种 DMG 别名一致，再执行 `sha256sum --strict --check SHA256SUMS`。通过后才创建 draft 并上传。

官网由 Vercel 部署；Website workflow 只检查静态页面。本地 `make release` 的 ad-hoc ZIP 留在 `build/`，不是 GitHub Release 资产。

官网稳定下载入口：

- [Apple Silicon DMG](https://github.com/amlun/agentlens/releases/latest/download/AgentLens-darwin-arm64.dmg)
- [Intel Mac DMG](https://github.com/amlun/agentlens/releases/latest/download/AgentLens-darwin-amd64.dmg)
- [SHA256SUMS](https://github.com/amlun/agentlens/releases/latest/download/SHA256SUMS)

这些地址在首次成功正式发布后才有效。旧 `AgentLens-macos-arm64.zip` 文件名不再使用。

## 正式发布步骤

1. 审阅准备发布的 commit，保护 release 标签并限制推送者。带标签的代码会使用签名凭据执行，需核对 Secrets 完整且更新密钥对未改变。
2. 在 macOS 运行 `make check`、`make test`、`make build`，并验证下方的本地 ad-hoc 包。离线打包测试可单独运行 `make scripts-test`。
3. 选择未使用的数字版本。只有决定并获授权发布时，才创建和推送标签，例如 `git tag v1.2.3 <commit>`、`git push origin v1.2.3`。修改 workflow 本身不等于授权或执行标签推送。
4. 检查 Release workflow：先校验 Secrets，再签名、公证及验证双架构 DMG 和更新 feed，最后核对资产名单、创建 draft、上传这九个文件，再设为公开 latest。
5. 下载正式产物，在同一目录运行 `shasum -a 256 -c SHA256SUMS`，并在目标架构测试安装。

已发布 Release 不覆盖，上传也不使用 `--clobber`。若失败或取消留下包含部分资产的 draft，先检查原因，再明确处理该未发布 draft 或冲突资产后重跑。不要移动已发布标签到其他 commit；缺少证书或公证失败是正式发布阻塞，不能静默发布 unsigned 替代包。

## 明确的本地 ad-hoc 模式

```sh
# 默认双架构，build/ 只保留两个 ZIP；重复运行替换，不累积旧版本：
make release VERSION=0.1.0
# 可选单架构：
make release VERSION=0.1.0 PLATFORM=darwin/arm64
# 高级调试目标：保留 .app 或生成本地 DMG，输出到 .work/native/：
make native-build VERSION=0.1.0
make package-macos VERSION=0.1.0 PLATFORM=darwin/universal
# 仅高级归档需要单独 staging；输出目录仍须为空：
make macos-artifacts VERSION=0.1.0
make website-package
```

日常 `make release` 在临时目录内构建和验证，清空签名、公证与 updater 环境变量，使用 ad-hoc identity `-`，输出 `build/AgentLens-darwin-arm64.zip` 和 `build/AgentLens-darwin-amd64.zip`。两个 ZIP 都验证成功后才替换旧包；失败保留上次成功的产物。临时 `.app` 自动清理，SHA256 打印到终端，不生成第三份文件。

`native-build`、`package-macos` 和 `macos-artifacts` 是显式高级目标，不属于默认双包流程。正式签名、公证、稳定下载别名与更新 feed 仍由标签发布脚本负责，不因本地目录简化改变。不能将本地 ad-hoc 包称为已公证，也不要用绕过 Gatekeeper 的指引代替正式签名。
