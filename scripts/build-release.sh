#!/usr/bin/env bash
# Reproducible local release builder for Lavisto Desktop Agent (Windows x64).
# Builds frontend bundle, embeds Windows icon/manifest resources, compiles the
# unstripped Windows GUI executable, packages .msi and .exe installers, and
# writes verified SHA256SUMS.txt + version.json. Does NOT commit, push, or publish.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

VERSION="$(sed -n 's/^const AppVersion = "\([^"]*\)"/\1/p' config.go)"
if [[ -z "$VERSION" ]]; then
  echo "ERROR: could not read AppVersion from config.go" >&2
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
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -ldflags="-H=windowsgui" -o dist/LavistoAgent.exe .

echo "==> 4/5 Packaging native Windows MSI (wixl) and clean NSIS EXE..."
wixl -a x64 -o dist/Lavisto-Agent-Setup.msi installer/LavistoSetup.wxs
makensis -V2 installer/LavistoSetup.nsi

cp -f dist/Lavisto-Agent-Setup.msi Lavisto-Agent-Setup.msi
cp -f dist/Lavisto-Agent-Setup.exe Lavisto-Agent-Setup.exe

echo "==> 5/5 Generating SHA256SUMS.txt and updating version.json..."
MSI_SHA="$(sha256sum dist/Lavisto-Agent-Setup.msi | awk '{print $1}')"
EXE_SHA="$(sha256sum dist/Lavisto-Agent-Setup.exe | awk '{print $1}')"
BIN_SHA="$(sha256sum dist/LavistoAgent.exe | awk '{print $1}')"

cat > SHA256SUMS.txt <<EOF
${MSI_SHA}  Lavisto-Agent-Setup.msi
${EXE_SHA}  Lavisto-Agent-Setup.exe
${BIN_SHA}  LavistoAgent.exe
EOF

jq --arg ver "$VERSION" --arg msi "$MSI_SHA" --arg exe "$EXE_SHA" \
  '.version = $ver | .sha256 = $msi | .exeSha256 = $exe' \
  version.json > version.json.tmp && mv version.json.tmp version.json

echo "==> Done! Local release artifacts ready (uncommitted, not published):"
ls -lh dist/LavistoAgent.exe dist/Lavisto-Agent-Setup.msi dist/Lavisto-Agent-Setup.exe
cat SHA256SUMS.txt
