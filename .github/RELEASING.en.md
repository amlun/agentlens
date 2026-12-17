# AgentLens release guide

[中文](RELEASING.md) | English

## CI and formal releases

`main-macos.yml` checks pushes, pull requests, and manual runs on `main` / `dev`. It cancels CI that a newer commit has superseded, checks gofmt, vet, Go tests, and offline packaging tests, and builds the production executable. CI does not run `make release`, does not package product ZIPs, and does not upload Actions artifacts. Signing, notarization, and publishing happen only when a `v*` tag is pushed, through `release.yml`.

`release.yml` is triggered by `v*` tags and accepts only strict numeric stable tags, for example `v1.2.3`. Tags with leading zeros, prerelease suffixes, or build metadata are rejected. A formal release must have the full Apple signing and notarization keys configured; if they are missing it fails immediately and does not automatically fall back to unsigned packages. A formal release does not cancel a run that is already executing for the same tag. Only the final publish job has `contents: write`; the other jobs are read-only, and checkout does not keep credentials. The GitHub Release uploads versioned DMGs for both architectures, the stable DMG aliases used by the website, the MyGo in-app update manifests and the signed tar.gz archives they point to, and a `SHA256SUMS` covering these files. ZIPs are not uploaded.

The separate Website checks workflow uses only Python 3 to run validator tests and check the static `website/`; it does not package, upload artifacts, or deploy. The live website is deployed by Vercel. The app job uses Node 24 because MyGo 0.10 needs Bun or Node 22.6+ to read `mygo.config.ts`, not because the app or the website needs a JavaScript runtime.

## Required GitHub Actions Secrets

Before pushing a formal release tag, configure the following values in the repository's Actions Secrets. Certificates, `.p8` keys, update private keys, and temporary configurations containing credentials must not be committed to the repository.

| Secret | Content |
| --- | --- |
| `APPLE_CERTIFICATE_P12_BASE64` | Base64 of the PKCS#12 file exported from the Developer ID Application certificate and its private key. A Mac App Store certificate cannot be substituted. |
| `APPLE_CERTIFICATE_PASSWORD` | The non-empty password used when exporting the `.p12`. |
| `APPLE_TEAM_ID` | The 10-character Apple Developer Team ID that matches the certificate. |
| `APPLE_API_KEY_ID` | The 10-character ID of a team App Store Connect API Key with notarization permission. |
| `APPLE_API_ISSUER_ID` | The issuer UUID for that API Key. |
| `APPLE_API_KEY_P8_BASE64` | Base64 of the `AuthKey_<KEY_ID>.p8` private key file. |

On macOS you can copy the encoding to the clipboard with `base64 -i /path/to/file.p12 | pbcopy` and paste it into the corresponding Secret. The same applies to `.p8`. The scripts accept Base64 with or without line breaks; do not write encoded key files into the repository.

### Optional signed automatic updates

`MYGO_UPDATER_PUBLIC_KEY` and `MYGO_UPDATER_PRIVATE_KEY` must both be configured or both be left empty. Generate a real key pair with `go tool mygo keygen -o /a/private/directory`; fill the Secrets with the text of `mygo-update.pub` and `mygo-update.key` respectively. That text is already a Base64 key; do not encode it again. Later releases must keep the same key pair: installed apps trust the embedded public key and cannot directly accept a replaced signing key.

A formally signed release must configure this key pair. `mygo.config.ts` exports the MyGo 0.10 `updates` fields: `publicKey`, `github: "amlun/agentlens"`, `tagPrefix: "v"`, and `deltas: 0`. `mygo build` writes the update manifest and signed archive for that architecture to `build/native/darwin-*`. The private key is not exported to the configuration. `deltas: 0` avoids downloading past releases at build time.

In-app updates read the manifest from `releases/latest/download/update-darwin-<arch>.json` of the latest Release, then download `agentlens-<version>-darwin-<arch>.tar.gz` from the same Release according to the `url` in the manifest, verify the Ed25519 signature, and replace the app. The manifest and the tar.gz must be uploaded together for installation to complete. Before copying, staging uses `scripts/verify-updates.go` to check the signature, version, URL, size, and archive contents. If the keys or any update file are missing, notarized staging fails and a Release with only DMGs is not published. Local ad-hoc builds without a key pair do not generate these files, and in-app updates stay disabled.

## MyGo 0.10 build and verification

`mygo.config.ts` is the only configuration file. Do not generate or restore `mygo.json`; MyGo reports an error when both configurations exist. Formal builds read these environment variables:

- `AGENTLENS_VERSION`: the numeric version of the tag with `v` removed.
- `AGENTLENS_SIGNING_IDENTITY`: the imported `Developer ID Application: ... (TEAMID)`; locally the default is `-`.
- `AGENTLENS_NOTARY_PROFILE`: the notarytool credential profile.
- `AGENTLENS_NOTARY_KEYCHAIN`: the keychain path that stores that profile.

Notarization uses `macos.notarize.keychainProfile` and `macos.notarize.keychain`, not top-level custom fields. The default `out` of a direct MyGo call is `.work/native`; the formal signing script explicitly uses `build/native`, and the outputs for the two architectures are:

```text
build/native/darwin-arm64/AgentLens.app
build/native/darwin-arm64/agentlens-1.2.3-arm64.dmg
build/native/darwin-amd64/AgentLens.app
build/native/darwin-amd64/agentlens-1.2.3-amd64.dmg
```

The signing script creates a temporary unlocked keychain, imports the certificate and configures the key partition, selects a valid Developer ID identity that matches the Team ID, and stores the notarization credentials in the same keychain. On exit it restores the original keychain search list and deletes the temporary certificate, private key, and keychain. This script only builds and verifies; it does not upload or publish.

MyGo's production Developer ID signing enables the hardened runtime and a secure timestamp. The DMG flow first notarizes and staples the app, then copies it into the disk image, and finally signs, notarizes, and staples the DMG. Therefore formal builds cannot use `-skip-dmg`, `-skip-notarize`, or `-upload`.

The staging script verifies the bundle identifier, version, minimum system version, execute permission, and exact Mach-O architecture (`arm64` or `x86_64`); then it runs `codesign --verify --deep --strict`, Developer ID / Team ID, hardened runtime, timestamp, staple, and Gatekeeper verification. For a notarized DMG it checks the container and the app after mounting. Ad-hoc ZIPs are unpacked and the app is verified again; they are only for local `make release` and CI artifacts and do not go into a GitHub Release. Any failure stops before upload.

Offline unit tests use synthetic bundles and explicitly mocked Apple commands. **Passing offline tests does not mean real Apple signing or notarization has been completed.**

## Release assets and website links

For example, for `v1.2.3`, the GitHub Release has only these files:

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

A stable alias is byte-for-byte identical to its versioned DMG. `SHA256SUMS` lists the four DMGs and four update files above with relative file names and does not include itself. After downloading the build artifacts, the publish job rejects ZIPs (including `AgentLens-website.zip`), other file names, directories, or symbolic links, checks that the two DMG aliases match, and then runs `sha256sum --strict --check SHA256SUMS`. Only after that does it create a draft and upload.

The website is deployed by Vercel; the Website workflow only checks the static pages. The ad-hoc ZIPs from local `make release` stay in `build/` and are not GitHub Release assets.

Stable website download links:

- [Apple Silicon DMG](https://github.com/amlun/agentlens/releases/latest/download/AgentLens-darwin-arm64.dmg)
- [Intel Mac DMG](https://github.com/amlun/agentlens/releases/latest/download/AgentLens-darwin-amd64.dmg)
- [SHA256SUMS](https://github.com/amlun/agentlens/releases/latest/download/SHA256SUMS)

These addresses become valid only after the first successful formal release. The old `AgentLens-macos-arm64.zip` file name is no longer used.

## Formal release steps

1. Review the commit to be released, protect release tags, and restrict who can push them. Tagged code runs with the signing credentials, so check that the Secrets are complete and the update key pair has not changed.
2. On macOS run `make check`, `make test`, and `make build`, and verify the local ad-hoc packages below. Offline packaging tests can be run separately with `make scripts-test`.
3. Choose an unused numeric version. Create and push a tag only when a release has been decided and authorized, for example `git tag v1.2.3 <commit>` and `git push origin v1.2.3`. Changing the workflow itself is neither authorization nor a tag push.
4. Check the Release workflow: it first validates the Secrets, then signs, notarizes, and verifies the DMGs for both architectures and the update feed, and finally checks the asset list, creates a draft, uploads these nine files, and marks it as the public latest.
5. Download the formal artifacts, run `shasum -a 256 -c SHA256SUMS` in the same directory, and test installation on the target architecture.

Published releases are not overwritten, and uploads do not use `--clobber`. If a failure or cancellation leaves a draft containing partial assets, first check the cause, then explicitly handle that unpublished draft or the conflicting assets before rerunning. Do not move a published tag to another commit; a missing certificate or failed notarization blocks a formal release, and an unsigned replacement package must not be published silently.

## Explicit local ad-hoc mode

```sh
# Default for both architectures; build/ keeps only the two ZIPs; rerunning replaces them and does not accumulate old versions:
make release VERSION=0.1.0
# Optional single architecture:
make release VERSION=0.1.0 PLATFORM=darwin/arm64
# Advanced debug targets: keep the .app or produce a local DMG, output to .work/native/:
make native-build VERSION=0.1.0
make package-macos VERSION=0.1.0 PLATFORM=darwin/universal
# Only advanced archiving needs separate staging; the output directory must still be empty:
make macos-artifacts VERSION=0.1.0
make website-package
```

Daily `make release` builds and verifies in a temporary directory, clears the signing, notarization, and updater environment variables, uses the ad-hoc identity `-`, and outputs `build/AgentLens-darwin-arm64.zip` and `build/AgentLens-darwin-amd64.zip`. The old packages are replaced only after both ZIPs verify successfully; on failure the last successful artifacts are kept. The temporary `.app` is cleaned up automatically, and the SHA256 is printed to the terminal without generating a third file.

`native-build`, `package-macos`, and `macos-artifacts` are explicit advanced targets and are not part of the default two-package flow. Formal signing, notarization, stable download aliases, and the update feed are still handled by the tag release scripts and do not change because of the local directory simplification. A local ad-hoc package must not be called notarized, and instructions for bypassing Gatekeeper must not replace formal signing.
