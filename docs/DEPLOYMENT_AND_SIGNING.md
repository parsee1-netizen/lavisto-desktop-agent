# Lavisto Desktop Agent — Build, Code Signing & Release Guide

## 1. Prerequisites
- **Go `1.26.12+`** (matches `go.mod`)
- **Node.js `22+`** (for `esbuild` frontend bundling)
- **WiX Toolset (`wixl` on Linux or `candle.exe`/`light.exe` on Windows)** for native `.msi` packaging
- **NSIS (`makensis`)** for clean `.exe` fallback packaging
- **MinGW `x86_64-w64-mingw32-windres`** (Linux cross-compilation of `resource.rc` icon + `lavisto.manifest`)
- **Windows SDK `signtool.exe` + EV/OV Authenticode Certificate** (for production signed Windows releases)

## 2. Reproducible Build & Test Commands
Run the all-in-one local staging builder (`scripts/build-release.sh`) or execute the steps manually:

```bash
# 1. Automated test suite, vet, and vulnerability scan
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
go test -v -count=1 -race ./...
npm --prefix frontend-build audit --audit-level=high

# 2. Reproducible local Windows x64 build + MSI/EXE packaging + SHA256SUMS/version.json
bash scripts/build-release.sh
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
2. Tag and push a release (`git tag v2.8.0 && git push origin v2.8.0`).
3. GitHub Actions automatically runs `go vet`, `go test -v -count=1 -race ./...`, `govulncheck`, and `npm audit`, compiles Windows x64 binaries with embedded `VERSIONINFO`/DPI manifest, packages `.msi` & `.exe`, signs all 3 artifacts with SHA-256 + DigiCert RFC 3161 timestamp via `scripts/sign-release.ps1`, generates `SHA256SUMS.txt`, updates `version.json`, and uploads the verified release bundle.

### Option B — Local Windows Signing
```powershell
$env:SIGN_PFX_PATH = "C:\certs\lavisto-signing.pfx"
$env:SIGN_PFX_PASSWORD = "<secret>"
.\scripts\sign-release.ps1 -Version "2.8.0"
```

## 4. Pre-Release & Microsoft SmartScreen Submission Checklist
Before publishing any release tag:
1. Verify version alignment (`TestStage7ReleaseVersionAndMetadataConsistency` passes).
2. Verify `go test -count=1 -race ./...`, `go vet`, `govulncheck`, and `npm audit` all pass with 0 findings.
3. Verify signatures on Windows: `signtool verify /pa /v dist\Lavisto-Agent-Setup.msi`.
4. Verify `SHA256SUMS.txt` matches `version.json` `sha256` and `exeSha256` fields.
5. Submit the signed `.msi` to Microsoft Security Intelligence (Developer Software Submission portal) if using a newly issued OV certificate to accelerate SmartScreen reputation.
