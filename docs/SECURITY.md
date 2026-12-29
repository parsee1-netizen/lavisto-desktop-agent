# Lavisto Desktop Agent — Security & Privacy Architecture (v2.7.0)

## 1. Threat Model & P0 Mitigations

### 1.1 Local API Hardening (`security.go`)
Because Lavisto exposes a localhost HTTP server for its embedded WebView2 UI, malicious websites or untrusted local processes might attempt **CSRF**, **DNS rebinding**, or **unauthorized local API invocation**.
- **Per-Launch CSPRNG Session Token**: Every startup generates a fresh 256-bit (`64` hex char) token via `crypto/rand`, injected exclusively into the root HTML `<meta name="lavisto-token">` with `Cache-Control: no-store`.
- **Mandatory Header Enforcement**: Every `/api/*` endpoint (except minimal liveness `GET /api/health`, which exposes only `{ok, app, version}`) enforces constant-time matching of `X-Lavisto-Token` (`401 Unauthorized` otherwise).
- **DNS Rebinding & CSRF Protection**: Requests with non-loopback `Host` headers, untrusted `Origin` headers, or `Sec-Fetch-Site: cross-site` are rejected with `403 Forbidden`.
- **Security Headers**: All responses enforce `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and `Cross-Origin-Resource-Policy: same-origin`.
- **Per-Route Rate Limiting**: Expensive AI endpoints (`/api/live/session`, `/api/image/generate`, `/api/analyze-file`, `/api/desktop/vision-*`, `/api/desktop/type`) enforce sliding-window rate quotas (`429 Too Many Requests`).

### 1.2 Zero Plaintext Secret Storage (`config.go`, `dpapi_windows.go`, `dpapi_linux.go`)
- **Windows**: Gemini API keys and subscription license keys are encrypted with Windows **DPAPI (`CryptProtectData` with `CRYPTPROTECT_UI_FORBIDDEN`)**, cryptographically bound to the current Windows user account.
- **Linux/Dev**: Encrypted with **AES-256-GCM** using a random 32-byte key stored in `.master.key` (`0600`).
- **No Plaintext Fallback**: If OS encryption fails, `ConfigStore.Update` returns an error and refuses to persist plaintext secrets to `config.json`.
- **Legacy Auto-Migration**: Any legacy plaintext `apiKey` field discovered during load is immediately encrypted and scrubbed from disk.

### 1.3 Camera, Microphone, Screen & Clipboard Privacy Controls
- **Global Privacy Kill-Switch (`Ctrl+Shift+P` or Topbar Shield)**: Immediately terminates the live session, calls `.stop()` on all hardware `MediaStreamTrack`s (turning OFF the laptop webcam hardware LED), disables continuous screen watch, closes WASAPI audio loopback, clears canvas/subtitle overlays, and blocks backend capture endpoints with `403 Forbidden`.
- **Granular Hardware Permissions**: Independent toggles for **Allow Camera**, **Allow Microphone**, **Allow Screen Capture**, **Allow Clipboard**, and **Auto-Mask Sensitive Windows**.
- **Sensitive Window Auto-Mask (`IsSensitiveWindow`)**: Automatically blocks screenshots, Snip-to-Ask, vision tools, and clipboard reading/previews whenever a password manager (`1Password`, `Bitwarden`, `KeePass`, `LastPass`, `Dashlane`, `NordPass`, `Proton Pass`), private browser (`InPrivate`, `Incognito`), crypto wallet (`MetaMask`, `Ledger Live`), or banking/2FA window is focused.
- **Opt-In Desktop Automation**: `AllowUIControl` (clicking, typing, workflow replay, demo brush strokes) defaults to **OFF** and supports instant hardware `ESC` abort.

### 1.4 File Upload & Local File Access Validation (`routines.go`, `security.go`)
- **Strict User-Folder Sandbox**: Local file search and reading are restricted exclusively to `Documents`, `Downloads`, `Desktop`, and `Pictures/Lavisto Art`.
- **Symlink Escape Prevention**: `IsSafeUserFilePath` resolves symlinks via `filepath.EvalSymlinks` before verifying root containment; `SearchLocalFiles` ignores symlinks.
- **Executable & Secret Denylist**: Blocks `.exe`, `.dll`, `.bat`, `.cmd`, `.ps1`, `.msi`, `.vbs`, `.sh`, `.pem`, `.key`, `.pfx`, `.kdbx`, `.env`, `id_rsa`, `credentials.json`, and `config.json`.
- **Magic-Byte Signature Verification**: `/api/analyze-file`, `/api/files/read`, `/api/avatar/upload`, and `/api/image/open-paint` verify actual file headers (`%PDF-`, JPEG `FF D8 FF`, PNG `89 50 4E 47`, WebP, GIF) and reject spoofed Windows PE (`MZ`), ELF, or Mach-O binaries.

### 1.5 Verified Secure Updates (`server.go`, `security.go`)
- **Pinned HTTPS Origin**: Update manifests and downloads are pinned exclusively to `https://github.com/parsee1-netizen/lavisto-desktop-agent/` and official GitHub release asset hosts (including redirect validation).
- **SHA-256 Integrity Verification**: `/api/update/verify-download` verifies the downloaded `.msi` SHA-256 checksum against `version.json` before saving and rejects tampered binaries.
- **Ed25519 Manifest Signature Support**: Supports build-time embedded Ed25519 public keys (`-ldflags="-X main.releaseManifestPubKeyB64=..."`) for cryptographic manifest verification.

## 2. Automated Verification
Run the full security & regression test suite with the Go race detector:
```bash
go test -v -race ./...
```
