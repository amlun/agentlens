#!/bin/bash
# Build only. Publishing is a separate GitHub Actions job with contents:write.
set -euo pipefail
set +x
umask 077
cd "$(dirname "$0")/.."
version="$(python3 scripts/validate-release.py --require-apple)"
[[ "$(uname -s)" = Darwin ]] || { echo "Signed packaging requires macOS" >&2; exit 1; }

work="$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/agentlens-signing.XXXXXX")"
keychain_path="$work/signing.keychain-db"
keychain_password="$(uuidgen)"
certificate_path="$work/developer-id.p12"
api_key_path="$work/AuthKey_${APPLE_API_KEY_ID}.p8"
previous_keychains=()
while IFS= read -r keychain; do
  previous_keychains+=("$keychain")
done < <(security list-keychains -d user | sed -E 's/^[[:space:]]*"(.*)"[[:space:]]*$/\1/')
cleanup() {
  security list-keychains -d user -s "${previous_keychains[@]}" >/dev/null 2>&1 || true
  security delete-keychain "$keychain_path" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
python3 - "$certificate_path" "$api_key_path" <<'PY'
import base64
import os
import sys
from pathlib import Path
for target, secret in zip(sys.argv[1:], ("APPLE_CERTIFICATE_P12_BASE64", "APPLE_API_KEY_P8_BASE64")):
    Path(target).write_bytes(base64.b64decode("".join(os.environ[secret].split()), validate=True))
PY
security create-keychain -p "$keychain_password" "$keychain_path"
security set-keychain-settings -lut 21600 "$keychain_path"
security unlock-keychain -p "$keychain_password" "$keychain_path"
security list-keychains -d user -s "$keychain_path" "${previous_keychains[@]}"
security import "$certificate_path" -k "$keychain_path" -P "$APPLE_CERTIFICATE_PASSWORD" \
  -T /usr/bin/codesign -T /usr/bin/security >/dev/null
security set-key-partition-list -S apple-tool:,apple:,codesign: -s \
  -k "$keychain_password" "$keychain_path" >/dev/null
identity="$(security find-identity -v -p codesigning "$keychain_path" | python3 -c '
import os, re, sys
identities = re.findall(r"\"(Developer ID Application:[^\"]+)\"", sys.stdin.read())
identities = [name for name in identities if name.endswith("(" + os.environ["APPLE_TEAM_ID"] + ")")]
if len(identities) != 1:
    sys.exit("Expected exactly one valid Developer ID Application identity for APPLE_TEAM_ID")
print(identities[0])
')"
# Credentials and config share the explicit temporary keychain, not the login keychain.
xcrun notarytool store-credentials agentlens-notary \
  --key "$api_key_path" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID" \
  --keychain "$keychain_path" >/dev/null
export AGENTLENS_VERSION="$version"
export AGENTLENS_SIGNING_IDENTITY="$identity"
export AGENTLENS_NOTARY_PROFILE=agentlens-notary
export AGENTLENS_NOTARY_KEYCHAIN="$keychain_path"
export CGO_ENABLED=0
# MyGo notarizes/staples the app before building and notarizing/stapling its DMG.
# Do not pass -skip-dmg, -skip-notarize or -upload for official releases.
# Updater keys make MyGo write update-darwin-*.json and the tar.gz each manifest
# names. package-macos.py verifies that feed and stages it with the DMGs.
# ZIP installers are not staged.
if [[ -z "${MYGO_UPDATER_PUBLIC_KEY:-}" || -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then
  echo "Signed releases publish the MyGo update feed and require both updater keys" >&2
  exit 1
fi
go tool mygo build -platform darwin/arm64,darwin/amd64 -o build/native
python3 scripts/package-macos.py --input build/native --output build/release-assets \
  --architectures arm64 amd64 --version "$version" --mode notarized
