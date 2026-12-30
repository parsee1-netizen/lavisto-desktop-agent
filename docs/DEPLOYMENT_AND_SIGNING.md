# Lavisto Desktop Agent — Build, Code Signing & Release Guide

## 1. Prerequisites
- **Go `1.26.12+`** (matches `go.mod`)
- **Node.js `22+`** (for `esbuild` frontend bundling)
- **WiX Toolset (`wixl` on Linux or `candle.exe`/`light.exe` on Windows)** for native `.msi` packaging
- **NSIS (`makensis`)** for clean `.exe` fallback packaging
- **MinGW `x86_64-w64-mingw32-windres`** (Linux cross-compilation of `resource.rc` icon + `lavisto.manifest`)
- **Windows Authenticode Code Signing** (Azure Trusted Signing or OV/EV `.pfx` + `signtool.exe`) to eliminate Windows SmartScreen warnings

## 2. Cryptographic Keys (Ed25519 Updates & Licenses)
Lavisto uses **asymmetric Ed25519 cryptography** with compile-time pinned public keys — **no private signing key is ever stored in git or the binary**, and runtime environment variables cannot override license verification.

- **Pinned Public Keys**:
  - Update manifest public key: `releaseManifestPubKeyB64` in `security.go`
  - Subscription license public key: `licenseVerifyPubKeyB64` in `usage.go`
- **Private Keys (keep strictly OUTSIDE git)**:
  - Default local path: `~/.config/lavisto-release-keys/update-ed25519.key` and `license-ed25519.key` (`chmod 600`)
  - CI secret for automatic `version.json` signing: `LAVISTO_UPDATE_PRIVATE_KEY_B64`

### Helper CLI (`tools/release-sign`)
```bash
# Rotate / generate a new keypair outside the repository (prints base64 public key)
go run ./tools/release-sign keygen -out ~/.config/lavisto-release-keys/update-ed25519.key

# Sign and verify version.json
go run ./tools/release-sign sign-manifest -manifest version.json -key-file ~/.config/lavisto-release-keys/update-ed25519.key
go run ./tools/release-sign verify-manifest -manifest version.json -pubkey "<BASE64_PUBKEY>"

# Issue an offline Ed25519-signed Pro/Team subscription license
go run ./tools/release-sign issue-license -tier pro -account ACC998811 -expires 20271231 \
  -key-file ~/.config/lavisto-release-keys/license-ed25519.key
```

## 3. Reproducible Build & Test Commands
Installers are built into `dist/` (ignored by `.gitignore` — **never committed to git**) and distributed via **GitHub Releases**:

```bash
# 1. Automated test suite, vet, and vulnerability scan
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
go test -v -count=1 -race ./...
npm --prefix frontend-build audit --audit-level=high

# 2. Reproducible local Windows x64 build + dist/ MSI/EXE + signed version.json
bash scripts/build-release.sh
```

> **Windows Defender Cleanliness Invariants**:
> - Ship native `.msi` as the primary installer.
> - Keep `LavistoAgent.exe` **unstripped** (no `-s -w` flags) and embed `lavisto.manifest` (`asInvoker`).
> - Never use `/SOLID lzma`, `curl.exe` temp downloaders, or `taskkill /F` inside installer scripts.

## 4. Windows Authenticode Code Signing (Eliminating SmartScreen Warnings)
Windows SmartScreen warns on unsigned downloads. To produce trusted Authenticode-signed installers automatically in `.github/workflows/release-signed.yml`, configure **either** Option A or Option B in **GitHub Repository Settings → Secrets and variables → Actions**:

### Option A — Microsoft Azure Trusted Signing (Recommended for Indie / Small Teams)
Add these GitHub Actions secrets:
- `AZURE_TENANT_ID`
- `AZURE_CLIENT_ID`
- `AZURE_CLIENT_SECRET`
- `AZURE_TRUSTED_SIGNING_ENDPOINT` (e.g. `https://eus.codesigning.azure.net/`)
- `AZURE_TRUSTED_SIGNING_ACCOUNT`
- `AZURE_TRUSTED_SIGNING_CERT_PROFILE`
- `LAVISTO_UPDATE_PRIVATE_KEY_B64` (Ed25519 private key for signing `version.json`)

### Option B — Traditional OV/EV `.pfx` Code Signing Certificate
Add these GitHub Actions secrets:
- `WINDOWS_SIGNING_CERT_PFX_B64` (Base64-encoded `.pfx` certificate)
- `WINDOWS_SIGNING_CERT_PASSWORD` (Certificate password)
- `LAVISTO_UPDATE_PRIVATE_KEY_B64` (Ed25519 private key for signing `version.json`)

### Publishing a Release
```bash
git tag v2.8.0
git push origin v2.8.0
```
GitHub Actions builds, tests (`-race`, `govulncheck`, `npm audit`), Authenticode-signs `LavistoAgent.exe`, `Lavisto-Agent-Setup.msi`, and `Lavisto-Agent-Setup.exe`, generates `SHA256SUMS.txt`, signs `version.json` with Ed25519, and attaches all assets directly to the **GitHub Release** (`v2.8.0`).
