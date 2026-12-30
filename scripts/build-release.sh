#!/usr/bin/env bash
# Reproducible local release builder for Lavisto Desktop Agent (Windows x64).
# Builds frontend bundle, embeds Windows icon/manifest resources, compiles the
# unstripped Windows GUI executable, packages .msi and .exe installers into dist/,
# writes SHA256SUMS.txt + GitHub Releases version.json, and cryptographically signs
# version.json with Ed25519. Does NOT commit, push, or publish.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

VERSION="$(sed -n 's/^const AppVersion = "\([^"]*\)"/\1/p' config.go)"
if [[ -z "$VERSION" ]]; then
  echo "ERROR: could not read AppVersion from config.go" >&2
  exit 1
fi
EMBEDDED_UPDATE_PUB="$(sed -n 's/^var releaseManifestPubKeyB64 = "\([^"]*\)"/\1/p' security.go)"
EMBEDDED_LICENSE_PUB="$(sed -n 's/^var licenseVerifyPubKeyB64 = "\([^"]*\)"/\1/p' usage.go)"
UPDATE_PUB="${LAVISTO_UPDATE_PUBKEY_B64:-$EMBEDDED_UPDATE_PUB}"
LICENSE_PUB="${LAVISTO_LICENSE_PUBKEY_B64:-$EMBEDDED_LICENSE_PUB}"

if [[ -z "$UPDATE_PUB" || -z "$LICENSE_PUB" ]]; then
  echo "ERROR: Ed25519 update/license public keys must be configured in security.go/usage.go or via env" >&2
  exit 1
fi

echo "==> Building Lavisto Desktop Agent v${VERSION} (local staging build)"

echo "==> 1/5 Bundling embedded WebView2 frontend..."
npx --prefix frontend-build esbuild frontend-build/src/app.js \
  --bundle --format=iife --target=es2022 --minify \
  --outfile=web/app.bundle.js

echo "==> 2/5 Compiling Windows VERSIONINFO & DPI manifest resource..."
x86_64-w64-mingw32-windres -i resource.rc -o resource_windows_amd64.syso -O coff

echo "==> 3/5 Building unstripped Windows x64 GUI executable..."
mkdir -p dist
LDFLAGS="-H=windowsgui -X main.releaseManifestPubKeyB64=${UPDATE_PUB} -X main.licenseVerifyPubKeyB64=${LICENSE_PUB}"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -ldflags="$LDFLAGS" -o dist/LavistoAgent.exe .

echo "==> 4/5 Packaging native Windows MSI (wixl) and clean NSIS EXE in dist/..."
wixl -a x64 -o dist/Lavisto-Agent-Setup.msi installer/LavistoSetup.wxs
makensis -V2 installer/LavistoSetup.nsi

echo "==> 5/5 Generating SHA256SUMS.txt, updating version.json (GitHub Releases URL), and signing manifest..."
MSI_SHA="$(sha256sum dist/Lavisto-Agent-Setup.msi | awk '{print $1}')"
EXE_SHA="$(sha256sum dist/Lavisto-Agent-Setup.exe | awk '{print $1}')"
BIN_SHA="$(sha256sum dist/LavistoAgent.exe | awk '{print $1}')"
RELEASE_URL="https://github.com/parsee1-netizen/lavisto-desktop-agent/releases/download/v${VERSION}/Lavisto-Agent-Setup.msi"

cat > SHA256SUMS.txt <<EOF
${MSI_SHA}  Lavisto-Agent-Setup.msi
${EXE_SHA}  Lavisto-Agent-Setup.exe
${BIN_SHA}  LavistoAgent.exe
EOF

jq --arg ver "$VERSION" --arg url "$RELEASE_URL" --arg msi "$MSI_SHA" --arg exe "$EXE_SHA" \
  '.version = $ver | .downloadUrl = $url | .sha256 = $msi | .exeSha256 = $exe' \
  version.json > version.json.tmp && mv version.json.tmp version.json

DEFAULT_UPDATE_KEY_FILE="${HOME}/.config/lavisto-release-keys/update-ed25519.key"
if [[ -n "${LAVISTO_UPDATE_PRIVATE_KEY_B64:-}" ]]; then
  go run ./tools/release-sign sign-manifest -manifest version.json -key-env LAVISTO_UPDATE_PRIVATE_KEY_B64 -expected-pubkey "$UPDATE_PUB"
elif [[ -f "$DEFAULT_UPDATE_KEY_FILE" ]]; then
  go run ./tools/release-sign sign-manifest -manifest version.json -key-file "$DEFAULT_UPDATE_KEY_FILE" -expected-pubkey "$UPDATE_PUB"
else
  echo "ERROR: update signing private key not found (set LAVISTO_UPDATE_PRIVATE_KEY_B64 or place key at $DEFAULT_UPDATE_KEY_FILE)" >&2
  exit 1
fi
go run ./tools/release-sign verify-manifest -manifest version.json -pubkey "$UPDATE_PUB"

echo "==> Done! Local release artifacts ready in dist/ (uncommitted, not published):"
ls -lh dist/LavistoAgent.exe dist/Lavisto-Agent-Setup.msi dist/Lavisto-Agent-Setup.exe
cat SHA256SUMS.txt
