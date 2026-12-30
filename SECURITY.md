# Security Policy — Lavisto Desktop Agent

This document describes the security architecture, authentication model, secret storage, privacy permissions, desktop automation safeguards, vulnerability reporting process, and known limitations of **Lavisto Desktop Agent**.

---

## 1. Application Security Architecture

Lavisto Desktop Agent is a native Windows 10/11 (x64) Go application hosting an embedded Microsoft Edge **WebView2** user interface backed by a local Go HTTP server and Win32 desktop host (`main.go`, `server.go`, `security.go`, `platform_windows.go`).

### Trust Boundaries
1. **Embedded WebView2 Frontend (`web/`, `frontend-build/src/app.js`)**: Served from an embedded read-only filesystem (`embed.FS`) over loopback. Executes strictly within the pinned origin `http://127.0.0.1:<ephemeral-port>`.
2. **Local Loopback API (`server.go`, `security.go`)**: Enforces Host pinning, Origin/Referer/Fetch-Metadata validation, HTTP method restrictions, per-launch session token authentication, request body size caps, and per-route sliding-window rate limits before dispatching to handlers.
3. **Win32 Native Host (`platform_windows.go`)**: Performs privileged OS interactions (screen capture, audio loopback, window inspection, application launches, mouse/keyboard automation, global hotkeys). All high-risk operations re-validate targets and abort state in native Go code in addition to HTTP handler checks.
4. **External Network Services**: Outbound HTTPS calls are made only to Google Gemini APIs (using the user's configured key) and pinned GitHub release URLs (`https://github.com/parsee1-netizen/lavisto-desktop-agent/` and official GitHub release asset hosts) for update checks and SHA-256-verified downloads.

### HTTP & Content Hardening
- **Security Headers**: Responses include `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`, and a restrictive `Content-Security-Policy`. No permissive CORS headers (`Access-Control-Allow-Origin`) are ever emitted.
- **File Upload & Avatar Hardening (`security.go`, `config.go`, `server.go`)**:
  - Avatar uploads (`/api/avatar/upload`) enforce a strict **5 MB** cap, ignore user-provided filenames and MIME headers, validate real image signatures (JPEG, PNG, and WebP only), check dimensions via `DecodeConfig` before pixel allocation (`<= 4096×4096`, `<= 16 MP` to prevent decompression bombs), decode the full pixel stream, re-encode as a fresh JPEG (stripping EXIF metadata, comments, and trailing polyglot payloads), and write atomically to a fixed internal path (`custom-avatar.jpg`, `0600`).
  - Document and paint uploads verify file magic bytes and reject spoofed executables (`MZ`/PE, ELF, Mach-O) and NUL-injected text payloads.
- **Sandboxed Local File Access (`routines.go`, `security.go`)**:
  - Local file search and reads are confined exclusively to `Documents`, `Downloads`, `Desktop`, and `Pictures/Lavisto Art`.
  - Paths are resolved through `filepath.EvalSymlinks` to block symlink escapes, and symlinks are skipped during directory walks.
- **Verified Updates (`server.go`, `security.go`)**:
  - Update URLs and redirects are pinned to the official GitHub repository/release hosts over HTTPS.
  - Downloaded installers are verified against their SHA-256 digest before being saved, with support for build-time Ed25519 manifest signature verification (`-ldflags="-X main.releaseManifestPubKeyB64=..."`).

---

## 2. API Authentication

Because the embedded UI communicates with a local HTTP server, the API is hardened against **CSRF**, **DNS rebinding**, **cross-origin browser requests**, and **unauthorized local callers**:

- **Exclusive Loopback Binding (`main.go`)**: The server listens strictly on IPv4 `tcp4` `127.0.0.1:0` (ephemeral port) with explicit timeouts (`ReadHeaderTimeout: 10s`, `ReadTimeout: 30s`, `WriteTimeout: 60s`, `IdleTimeout: 120s`) and `MaxHeaderBytes: 64 KB`.
- **Per-Launch Session Token (`security.go`)**: At startup, Lavisto generates a 32-byte (`64` hex character) cryptographically random session token via `crypto/rand`. If CSPRNG generation fails, the application exits immediately rather than starting unauthenticated.
- **Trusted WebView2-Only Delivery (`platform_windows.go`, `frontend-build/src/app.js`)**:
  - The token is injected solely into the embedded WebView2 document via `AddScriptToExecuteOnDocumentCreated` (`chromium.Init`), gated to the exact expected origin (`http://127.0.0.1:<port>`).
  - It is exposed as a non-enumerable one-time getter (`window.__lavistoTakeToken()`), immediately consumed into the frontend IIFE closure at boot, and deleted from `window`.
  - The token is **never** placed in URLs, query parameters, served HTML, HTTP response headers, logs, or files on disk.
- **Universal Constant-Time Route Protection (`security.go`)**:
  - Every `/api/*` endpoint—including `/api/health`, `/api/config`, clipboard, screenshots, files, system controls, workflows, and routines—requires the `X-Lavisto-Token` header.
  - Token verification enforces exact length matching and uses `crypto/subtle.ConstantTimeCompare`. Tokens supplied via query strings or `Authorization: Bearer` are rejected with `401 Unauthorized`.
- **Host, Origin, Referer & Method Enforcement**:
  - Any `Host` header not exactly matching `127.0.0.1:<bound-port>` is rejected (`403 Forbidden`).
  - Any `Origin` or `Referer` not matching `http://127.0.0.1:<bound-port>` (including `null`, `localhost`, wrong port, `https://`, or external sites) or `Sec-Fetch-Site` other than `same-origin`/`none` is rejected (`403 Forbidden`).
  - Unsafe HTTP methods (`OPTIONS`, `PUT`, `PATCH`, `TRACE`, `CONNECT`) are rejected globally (`405 Method Not Allowed`).
- **Body Limits, Strict JSON Decoding & Rate Limiting**:
  - Every `/api/*` body is wrapped with `http.MaxBytesReader` (`1 MB` default; `~7 MB` JSON / `5 MB` binary for `/api/avatar/upload`; `12 MB` for `/api/image/open-paint`; `18 MB` for `/api/analyze-file`). Oversized bodies return `413 Request Entity Too Large`; malformed JSON returns `400 Bad Request`.
  - Sliding-window rate limits throttle `/api/live/*`, heavy AI analysis/generation endpoints, and desktop automation routes (`429 Too Many Requests`).

---

## 3. Secret Storage

Lavisto never stores Gemini API keys or subscription license keys in plaintext (`config.go`, `dpapi_windows.go`, `dpapi_linux.go`):

- **Windows DPAPI Encryption (`dpapi_windows.go`)**:
  - Secrets are encrypted using native Windows **Data Protection API (`CryptProtectData` / `CryptUnprotectData`)** with `CRYPTPROTECT_UI_FORBIDDEN`, binding ciphertext cryptographically to the current Windows user account.
  - Plaintext byte slices are cleared in memory (`clear(...)`) immediately after DPAPI calls.
  - Base64 is used solely to encode binary DPAPI ciphertext for JSON serialization, never as encryption; `ConfigStore` explicitly rejects plaintext or plain-Base64 outputs from secret protectors (`validateEncryptedOutput`).
- **Fail-Secure on Unsupported Platforms (`dpapi_linux.go`)**:
  - Operating systems without Windows DPAPI return `ErrUnsupportedSecretStorage`. Lavisto never falls back to plaintext files, Base64 encoding, or unencrypted local key files.
- **Zero Plaintext Fallback & Atomic Writes (`config.go`)**:
  - Configuration files are persisted atomically (`writeFileAtomic`: create temp file in the same directory with mode `0600` → write → `Sync` → `Close` → atomic `os.Rename`).
  - If encryption fails during an update, `ConfigStore.Update` rolls back in-memory changes, writes nothing to disk, and returns an error without logging or echoing secret values.
- **Safe Legacy Migration & Non-Overwrite Guard**:
  - Legacy `config.json` files containing plaintext `apiKey` or `licenseKey` fields are automatically migrated one-way into encrypted `apiKeyEnc` / `licenseKeyEnc` fields and atomically scrubbed of plaintext on disk while preserving user settings.
  - If migration or decryption fails, Lavisto preserves the existing `config.json` untouched on disk, refuses subsequent unrelated config saves (`ErrMigrationRequired`) so data is not silently lost, and surfaces a sanitized `securityWarning` (free of secret material) in `GET /api/config` and the UI.

---

## 4. Privacy Permissions

Lavisto follows explicit-consent, visible-sensor, fail-closed privacy controls across camera, microphone, screen, clipboard, and audio (`config.go`, `server.go`, `web/index.html`, `frontend-build/src/app.js`):

- **Always-Visible Activity Indicators**: A persistent status bar (`#sensor-activity-bar`) displays real-time states for **Camera** (`CAM ACTIVE / OFF / PAUSED`), **Microphone** (`MIC LIVE / MUTED / OFF / PAUSED`), **Screen Capture** (`SCREEN WATCHING / CAPTURE / OFF`), and **Desktop Automation** (`AUTOMATION · STOP`). Both continuous screen monitoring and one-shot screenshot/snip captures light up the screen indicator.
- **Global Privacy Pause (`Ctrl+Shift+P` or Topbar Shield)**:
  - Immediately terminates active live AI sessions, stops all browser `MediaStreamTrack`s (turning off the physical webcam LED), disables continuous screen watch, closes WASAPI PC audio loopback, cancels active automation/learning, clears overlays, and blocks backend screenshot, snip, clipboard, audio, routine, and automation routes with `403 Forbidden`.
- **Explicit Consent Before Continuous Monitoring**:
  - **Continuous Screen Monitoring** (`continuousScreenWatch` / `screenMonitorConsent`) and **Clipboard Monitoring** (`smartClipboard` / `clipboardMonitorConsent`) default to **OFF**.
  - Enabling either feature requires explicit confirmation through a dedicated consent modal and backend validation (`403 Forbidden` if consent is absent). Background status polling never reads the clipboard before `clipboardMonitorConsent` is granted.
  - All consents can be revoked in one click from Privacy Controls.
- **Granular Hardware Controls & Sensitive Window Auto-Masking**:
  - Independent toggles govern Camera, Microphone, Screen Capture, Clipboard (both reads and writes), and **Sensitive Window Masking**.
  - When Sensitive Window Masking is enabled, screen capture, region snips, and clipboard reads are automatically blocked (`403`) whenever password managers (`1Password`, `Bitwarden`, `KeePass`, `LastPass`, `Dashlane`, `NordPass`, `Proton Pass`, `RoboForm`, `Enpass`), private/incognito browsers, crypto wallets (`MetaMask`, `Ledger Live`, `Trezor Suite`, `Exodus`), Windows Credential Manager, or banking/2FA/seed-phrase windows are in focus.

---

## 5. Desktop Automation Safeguards

Desktop control features (`workflows.go`, `routines.go`, `platform_windows.go`, `server.go`, `audit.go`) are gated by multiple independent layers:

- **Off by Default with Explicit Permission**: Automated UI control (`allowUIControl` + `automationConsent`) defaults to `false`; enabling it requires explicit consent (`403` otherwise).
- **Mandatory User Confirmation Before Consequential Actions**:
  - High-impact actions require explicit confirmation (`confirmed: true`; `428 Precondition Required` otherwise) backed by an interactive confirmation modal in the UI:
    - System actions: `lock_screen`, `open_windows_update`
    - Windows Copilot registry takeover (`POST /api/desktop/copilot` enable)
    - Custom user-approved application launches
    - Workflow replay (`/api/workflows/replay`)
    - Automated UI clicking, demo canvas strokes, and typing into active windows
- **Launch Target Validation & Command-Injection Protection (`security.go`, `platform_windows.go`)**:
  - `ValidateLaunchTarget` and `ValidateOpenInPaintPath` enforce strict allowlists for builtin desktop apps, credential-free `https://` URLs, allowlisted `ms-settings:` URIs, and safe image files.
  - Command shells, script interpreters, and system administration binaries (`cmd`, `powershell`, `pwsh`, `mshta`, `wscript`, `cscript`, `rundll32`, `regsvr32`, `regedit`, `certutil`, `bitsadmin`, `wmic`, `schtasks`, `sc`, `net`, `netsh`, `msiexec`, `taskkill`, `shutdown`, etc.) are unconditionally blocked—even if added to `customApprovedApps`.
  - Shell metacharacters (`&`, `|`, `;`, `` ` ``, `$`, `<`, `>`, `"`, `'`, `\n`, `\r`), command arguments, UNC paths (`\\server\share`), Alternate Data Streams (`file.txt:stream`), and reserved Windows device names (`CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9`) are rejected.
- **Sensitive Folder & File Restrictions**:
  - Blocks access to hidden dot-folders (`.ssh`, `.aws`, `.gnupg`, `.kube`, `.git`, `.config`), sensitive directory names (`Passwords`, `Vault`, `Credentials`, `AppData`, `System32`), executables, scripts, databases (`.sqlite`, `.db`), remote-desktop files (`.rdp`), private keys (`.pem`, `.key`, `.pfx`, `.ppk`), `.env` files, and password vaults (`.kdbx`).
- **Safe Workflow & Routine Execution Limits**:
  - `ValidateWorkflowForReplay` enforces a **40-step** maximum, **90-second** hard execution timeout, **3-second** cooldown between replays, normalized `[0, 1]` coordinates, and rejection of dangerous shortcuts (`Win+R`, `Alt+F4`, `Ctrl+Alt+Del`, `Ctrl+Shift+Esc`, `Shift+Delete`).
  - Typing is capped at **4,000** characters, mouse strokes at **120** points, and routines at **5** apps and **240** focus minutes.
  - Automated typing, mouse strokes, and workflow replays are blocked (`403`) whenever a sensitive window or command shell is focused.
- **Global Emergency Stop (`Ctrl+Shift+X` / `ESC` / UI / API)**:
  - Pressing the OS-wide `Ctrl+Shift+X` hotkey, clicking any red **Stop** button, or calling `POST /api/automation/emergency-stop` immediately triggers native host abort (`EmergencyStopAutomation`), stops active replay/strokes/typing/learning, clears overlays, disables `allowUIControl`, and blocks further automation, routines, and system controls (`403`) until explicitly re-enabled.
- **Redacted Security Audit Log (`audit.go`, `GET /api/audit`)**:
  - Records automation, launch, system control, file access, privacy, and emergency-stop events atomically to `<configDir>/audit.json` (`0600`, capped at 500 entries).
  - Never records typed text, clipboard contents, file bodies, URL query strings/credentials, or secret patterns (regex-redacted to `[REDACTED]`).

---

## 6. Vulnerability Reporting

If you discover a security vulnerability in Lavisto Desktop Agent, please report it **privately**—do **not** open a public GitHub issue or post exploit details or credentials in public forums.

### How to Report
- **Preferred Channel**: Open a private GitHub Security Advisory at:
  `https://github.com/parsee1-netizen/lavisto-desktop-agent/security/advisories/new`

### What to Include
- Affected application version (`AppVersion` / installer checksum) and OS version (e.g., Windows 11 24H2 x64).
- Clear description of the vulnerability and potential security impact.
- Step-by-step reproduction instructions or a minimal proof of concept using dummy/test values (**never** include real API keys, tokens, or personal data).
- Any suggested remediation or patch if available.

### Response Process
- We aim to acknowledge private reports within **72 hours** and provide an initial severity assessment and remediation plan within **7 business days**.
- Please allow reasonable time to verify, patch, and publish a fixed release before public disclosure.

---

## 7. Known Limitations

To give users and security reviewers an accurate picture of current boundaries:

1. **Same-User Local Compromise**: Lavisto defends against untrusted websites, cross-origin attacks, unauthorized unauthenticated local callers, and accidental plaintext secret leaks. It cannot defend against malicious software already running with full privileges under the *same* Windows user account (which can call DPAPI as that user, attach a debugger, or read process memory).
2. **Windows-Only Encrypted Secret Storage**: Secret encryption relies on native Windows DPAPI. Non-Windows builds intentionally fail closed (`ErrUnsupportedSecretStorage`) because macOS Keychain and Linux Secret Service backends are not currently implemented.
3. **Loopback HTTP Transport**: Communication between the embedded WebView2 UI and the local Go server uses `http://127.0.0.1:<port>` (loopback-only, authenticated via `X-Lavisto-Token`) rather than local TLS.
4. **Heuristic Sensitive Window Detection**: Auto-masking relies on active process names and window titles. Custom, renamed, or localized sensitive applications that do not match known patterns may not be automatically masked—use **Privacy Pause (`Ctrl+Shift+P`)** whenever handling highly confidential material.
5. **External AI Processing**: When the user starts a live session or invokes screen/file/clipboard analysis, the selected audio, image, or text is transmitted over HTTPS directly to the configured Google Gemini API endpoint using the user's API key.
6. **Non-Secret Local Data at Rest**: While API keys and license keys are DPAPI-encrypted, non-secret local files (`audit.json`, `workflows.json`, `routines.json`, `usage.json`, local notes/memory) are stored as JSON/Markdown under the user's profile directory and rely on OS account file permissions rather than application-layer encryption.
7. **Installer Code Signing & Optional Manifest Key**: Until release artifacts are signed with a trusted Windows code-signing certificate, Windows SmartScreen may display an unknown-publisher warning. Ed25519 update manifest signature verification is enforced when a build-time public key is injected via `-ldflags="-X main.releaseManifestPubKeyB64=..."`; otherwise updates fall back to pinned-HTTPS + SHA-256 verification.

---

## 8. Security Verification

Automated security tests live in `security_test.go` and `lavisto_test.go`. To verify locally:

```bash
gofmt -w .
go test -v -race ./...
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
govulncheck ./...
npm audit --prefix frontend-build
```
