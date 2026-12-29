# Lavisto Desktop Agent — Build, Code Signing & Release Guide

## 1. Prerequisites
- **Go `1.24+`**
- **Node.js `22+`** (for `esbuild` frontend bundling)
- **WiX Toolset (`wixl` on Linux or `candle.exe`/`light.exe` on Windows)** for native `.msi` packaging
- **NSIS (`makensis`)** for clean `.exe` fallback packaging
- **MinGW `x86_64-w64-mingw32-windres`** (Linux cross-compilation of `resource.rc` icon + `lavisto.manifest`)
- **Windows SDK `signtool.exe` + EV/OV Authenticode Certificate** (for production signed Windows releases)

## 2. Reproducible Build & Test Commands
```bash
# 1. Bundle frontend
npx --prefix frontend-build esbuild frontend-build/src/app.js \
  --bundle --format=iife --target=es2022 --minify \
  --outfile=web/app.bundle.js

# 2. Static analysis & automated race test suite
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
go test -v -race ./...

# 3. Compile Windows resource (icon + Win10/11 DPI & asInvoker manifest)
x86_64-w64-mingw32-windres -i resource.rc -o resource_windows_amd64.syso -O coff

# 4. Build UNSTRIPPED Windows binary (preserves Go symbols to avoid AV false positives)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-H=windowsgui" -o dist/LavistoAgent.exe .

# 5. Package native Windows MSI + clean zlib NSIS EXE
wixl -a x64 -o dist/Lavisto-Agent-Setup.msi installer/LavistoSetup.wxs
makensis -V2 installer/LavistoSetup.nsi
```

> **Windows Defender Cleanliness Invariants**:
> - Always ship native `.msi` as the primary installer.
> - Keep `LavistoAgent.exe` **unstripped** (no `-s -w` flags) and embed `lavisto.manifest` (`asInvoker`).
> - Never use `/SOLID lzma`, `curl.exe` temp downloaders, or `taskkill /F` inside installer scripts.

## 3. Production Authenticode Code Signing (Windows SmartScreen)
To eliminate the Windows SmartScreen "Unknown Publisher" prompt completely, sign `LavistoAgent.exe`, `Lavisto-Agent-Setup.msi`, and `Lavisto-Agent-Setup.exe` with an **OV or EV Authenticode Certificate** (or **Azure Trusted Signing**):

### Option A — Automated GitHub Actions (`.github/workflows/release-signed.yml`)
1. Add two GitHub repository secrets:
   - `WINDOWS_SIGNING_CERT_PFX_B64`: Base64-encoded `.pfx` code-signing certificate
   - `WINDOWS_SIGNING_CERT_PASSWORD`: Certificate export password
2. Tag and push a release (`git tag v2.7.0 && git push origin v2.7.0`).
3. GitHub Actions automatically runs `go test -v -race ./...`, compiles Windows x64 binaries, packages `.msi` & `.exe`, signs all 3 artifacts with SHA-256 + DigiCert RFC 3161 timestamp via `scripts/sign-release.ps1`, generates `SHA256SUMS.txt`, updates `version.json`, and uploads the verified release bundle.

### Option B — Local Windows Signing
```powershell
$env:SIGN_PFX_PATH = "C:\certs\lavisto-signing.pfx"
$env:SIGN_PFX_PASSWORD = "<secret>"
.\scripts\sign-release.ps1 -Version "2.7.0"
```

## 4. Microsoft SmartScreen & Defender Submission Checklist
After signing a new release:
1. Verify signatures: `signtool verify /pa /v dist\Lavisto-Agent-Setup.msi`
2. Verify `SHA256SUMS.txt` matches `version.json` `sha256` field.
3. Submit the signed `.msi` to Microsoft Security Intelligence (Developer Software Submission portal) if using a newly issued OV certificate to accelerate SmartScreen reputation.
