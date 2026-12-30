# Lavisto Desktop Agent — Security & Privacy Architecture (v2.8.0)

> See the root [`SECURITY.md`](../SECURITY.md) for the complete security policy, vulnerability reporting process, and known limitations.

## 1. Threat Model & P0 Mitigations

### 1.1 Local API Hardening (`security.go`, `main.go`, `platform_windows.go`)
Because Lavisto exposes a localhost HTTP server for its embedded WebView2 UI, malicious websites or untrusted local processes might attempt **CSRF**, **DNS rebinding**, or **unauthorized local API invocation**.
- **Exclusive Loopback Binding**: Binds strictly to IPv4 `127.0.0.1:0` (`tcp4`) with explicit `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, `IdleTimeout`, and `MaxHeaderBytes`.
- **Per-Launch CSPRNG Session Token (Fail-Fast)**: Every startup generates a fresh 32-byte (`64` hex char) token via `crypto/rand` (fails startup if CSPRNG fails).
- **Trusted WebView2-Only Delivery**: Delivered exclusively inside the embedded WebView2 document context via `AddScriptToExecuteOnDocumentCreated` (`chromium.Init`), origin-pinned to `http://127.0.0.1:<port>`, exposed via a one-time non-enumerable getter consumed into the frontend IIFE closure and immediately deleted — never placed in URLs, HTML, HTTP headers, logs, or disk.
- **Mandatory Universal `/api/` Authentication**: Every `/api/*` endpoint (including `/api/health`, clipboard, screenshots, files, system controls, and workflow execution) enforces constant-time matching of `X-Lavisto-Token` (`401 Unauthorized` otherwise).
- **Exact Host, Origin, Referer & Method Enforcement**: Rejects any unexpected `Host` header, untrusted `Origin` or `Referer`, `Sec-Fetch-Site` other than `same-origin`/`none`, and unsafe HTTP methods (`OPTIONS`, `PUT`, `PATCH`, `TRACE`, `CONNECT`) with zero permissive CORS headers.
- **Request Body Limits & Rate Limiting**: Enforces per-route `http.MaxBytesReader` limits (`1 MB` default, `10–18 MB` on validated upload endpoints) and sliding-window rate quotas on expensive AI and desktop-control routes.

### 1.2 Zero Plaintext Secret Storage (`config.go`, `dpapi_windows.go`, `dpapi_linux.go`)
- **Windows DPAPI**: Gemini API keys and subscription license keys are encrypted with native Windows **DPAPI (`CryptProtectData` / `CryptUnprotectData` with `CRYPTPROTECT_UI_FORBIDDEN`)**, cryptographically bound to the current Windows user account. Plaintext byte buffers are cleared from memory after DPAPI calls. Base64 is used solely to serialize the binary DPAPI ciphertext blob in JSON, never as encryption.
- **Fail-Secure on Unsupported OSes**: Non-Windows operating systems without Windows DPAPI return `ErrUnsupportedSecretStorage` instead of falling back to plaintext, Base64, or a local key file.
- **Zero Plaintext Fallback & Atomic Writes**: If secret encryption fails or returns plaintext/plain Base64, `ConfigStore` refuses to persist secrets, rolls back in-memory mutations, and never writes plaintext keys to disk. All `config.json` and avatar writes use same-directory temp file + `Sync` + atomic `Rename` (`0600`).
- **Safe Legacy Migration & Non-Overwrite Guard**: Legacy plaintext `apiKey` / `licenseKey` fields are migrated one-way into DPAPI ciphertext and atomically scrubbed from disk. If migration or decryption fails, the existing `config.json` is preserved byte-for-byte untouched, unrelated config saves refuse to overwrite it (`ErrMigrationRequired`), and a sanitized warning (never containing secret values) is surfaced to the user via `GET /api/config` and the UI.

### 1.3 Camera, Microphone, Screen, Clipboard Privacy & Automation Controls
- **Always-Visible Hardware & Capture Activity Indicators**: Dedicated live status bar (`CAM ACTIVE/OFF/PAUSED`, `MIC LIVE/MUTED/OFF/PAUSED`, `SCREEN WATCHING/CAPTURE/OFF`, and `AUTOMATION · STOP`) visibly lights up whenever camera, microphone, or screen capture (continuous or one-shot) is active.
- **Global Privacy Kill-Switch (`Ctrl+Shift+P` or Topbar Shield)**: Immediately terminates the live session, calls `.stop()` on all hardware `MediaStreamTrack`s (turning OFF the laptop webcam hardware LED), disables continuous screen watch, closes WASAPI audio loopback, halts running automation, clears canvas/subtitle overlays, and blocks backend capture and automation endpoints with `403 Forbidden`.
- **Explicit Consent Before Continuous Monitoring**: Both **Continuous Screen Monitoring** (`screenMonitorConsent`) and **Clipboard Monitoring** (`clipboardMonitorConsent`, `smartClipboard` OFF by default) require explicit user consent via a dedicated confirmation modal AND backend enforcement (`403` without consent), and can be revoked in one click.
- **Granular Hardware & Sensitive Window Masking**: Independent toggles for **Allow Camera**, **Allow Microphone**, **Allow Screen Capture**, **Allow Clipboard**, and **Auto-Mask Sensitive Windows** (automatically blocking screen & clipboard on `1Password`, `Bitwarden`, `KeePass`, `LastPass`, `Dashlane`, `NordPass`, `Proton Pass`, `InPrivate`, `Incognito`, `MetaMask`, `Ledger Live`, and banking/2FA windows).
- **Explicit Desktop Automation Permissions & Global Emergency Stop (`Ctrl+Shift+X` / `ESC`)**: Desktop automation (`allowUIControl` + `automationConsent` — clicking, typing, workflow replay, demo brush strokes) defaults to **OFF** and requires explicit confirmation. Triggering the **Global Emergency Stop** (`Ctrl+Shift+X` OS-wide hotkey, topbar red Stop button, Studio Stop button, or `POST /api/automation/emergency-stop`) immediately cancels active replays/strokes/typing/learning, clears overlays, and switches `allowUIControl` to `false`.

### 1.4 File Upload & Local File Access Validation (`routines.go`, `security.go`)
- **Strict User-Folder Sandbox**: Local file search and reading are restricted exclusively to `Documents`, `Downloads`, `Desktop`, and `Pictures/Lavisto Art`.
- **Symlink Escape Prevention**: `IsSafeUserFilePath` resolves symlinks via `filepath.EvalSymlinks` before verifying root containment; `SearchLocalFiles` ignores symlinks.
- **Executable & Secret Denylist**: Blocks `.exe`, `.dll`, `.bat`, `.cmd`, `.ps1`, `.msi`, `.vbs`, `.sh`, `.pem`, `.key`, `.pfx`, `.kdbx`, `.env`, `id_rsa`, `credentials.json`, and `config.json`.
- **Magic-Byte Signature Verification & Safe Avatar Re-Encoding**: `/api/analyze-file`, `/api/files/read`, and `/api/image/open-paint` verify actual file headers and reject spoofed PE (`MZ`), ELF, or Mach-O binaries. `/api/avatar/upload` (`SaveCustomAvatar` / `SanitizeAvatarImage`) enforces a strict **5 MB** upload limit, accepts **only** genuine JPEG, PNG, and WebP contents (ignoring user-provided filenames, extensions, and MIME headers), checks `DecodeConfig` dimensions (`<= 4096×4096`, `<= 16 MP`) before pixel allocation to block decompression bombs, fully decodes and safely re-encodes as clean JPEG (stripping EXIF/comments/polyglots), and atomically replaces the fixed internal avatar path (`0600`).

### 1.5 Verified Secure Updates (`server.go`, `security.go`)
- **Pinned HTTPS Origin**: Update manifests and downloads are pinned exclusively to `https://github.com/parsee1-netizen/lavisto-desktop-agent/` and official GitHub release asset hosts (including redirect validation).
- **SHA-256 Integrity Verification**: `/api/update/verify-download` verifies the downloaded `.msi` SHA-256 checksum against `version.json` before saving and rejects tampered binaries.
- **Ed25519 Manifest Signature Support**: Supports build-time embedded Ed25519 public keys (`-ldflags="-X main.releaseManifestPubKeyB64=..."`) for cryptographic manifest verification.

### 1.6 Desktop Automation Security & Redacted Audit Log (`workflows.go`, `routines.go`, `audit.go`, `platform_windows.go`, `server.go`)
- **User Confirmation Before Consequential Actions**: Consequential desktop actions (`lock_screen`, `open_windows_update`, Windows Copilot registry takeover, custom app launches, workflow replay, UI clicking, canvas strokes, and automated typing) require explicit confirmation (`confirmed: true`; `428 Precondition Required` otherwise) backed by an interactive approval modal.
- **Launch Target Validation & Command-Injection Protection**: `ValidateLaunchTarget` and `ValidateOpenInPaintPath` enforce strict allowlists for builtin apps, `https://` URLs (no credentials), allowlisted `ms-settings:` URIs, and safe image files; block shells/script interpreters/admin tools (`cmd`, `powershell`, `pwsh`, `mshta`, `wscript`, `rundll32`, `regedit`, etc.) even if added to custom apps; and reject shell metacharacters, arguments, UNC paths, Alternate Data Streams, and reserved Windows device names.
- **Sensitive Folder & File Restrictions**: `IsSafeUserFilePath`, `HasSensitivePathSegment`, and `SearchLocalFiles` block hidden dot-folders and sensitive directories (`.ssh`, `.aws`, `.gnupg`, `.kube`, `.git`, `Passwords`, `Vault`, `Credentials`, `AppData`) as well as executables, scripts, databases, keys, and password vaults.
- **Safe Workflow & Routine Execution Limits**: `ValidateWorkflowForReplay` enforces a 40-step cap, 90-second hard timeout, 3-second replay cooldown, normalized coordinate checks, dangerous shortcut rejection (`Win+R`, `Alt+F4`, `Ctrl+Alt+Del`, `Shift+Delete`), and active-window protection against sensitive windows and shells. Routines cap launched apps at 5 and focus timers at 240 minutes.
- **Redacted Security Audit Log (`audit.go`, `GET /api/audit`)**: Records automation, launch, system, file, privacy, and emergency-stop events atomically (`0600`, max 500 entries) without ever storing typed text, clipboard contents, file bodies, URL query strings/credentials, or secret patterns.

## 2. Automated Verification
Run the full security & regression test suite with the Go race detector:
```bash
go test -v -race ./...
```
