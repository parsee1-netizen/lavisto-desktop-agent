# Changelog — Lavisto Desktop Agent

All notable changes to **Lavisto Desktop Agent** are documented in this file.

## [2.8.1] — 2026-12-30

### Bug Fixes & Release Infrastructure
- **Windows Local File Sandbox Fix**: Fixed a false-positive path block in `IsSafeUserFilePath`, `SearchLocalFiles`, and `/api/desktop/read-file` where ancestor directories above the user's allowed root (`Documents`, `Downloads`, `Desktop`, `Pictures/Lavisto Art`) matching a blocked segment (such as `AppData` or custom Windows profile paths) could reject valid user files. Sensitive-segment and filename checks now evaluate strictly relative to the verified user root.
- **Native Windows CI Verification**: Added native `windows-latest` `go vet` and full 51-test Go test execution (`go test -v -count=1 ./...`) to `.github/workflows/release-signed.yml`, plus Windows `USERPROFILE` and file-mode compatibility fixes across the test suite.
- **Automated Release Metadata Sync**: Verified automated syncing of published Windows installer `SHA256SUMS.txt` and Ed25519-signed `version.json` back to `main` on every `v*` release tag.

## [2.8.0] — 2026-12-30

### Stage 1 — Security & Privacy Hardening
- **Local API Authentication & Origin Guard**: Loopback-only (`127.0.0.1:0`) server with per-launch 256-bit CSPRNG `X-Lavisto-Token` delivered exclusively to the embedded WebView2 instance via `chromium.Init` (`window.__lavistoTakeToken()`), constant-time token comparison, Host/Origin/Referer/`Sec-Fetch-Site` enforcement, zero CORS, per-route rate limits, and request body/timeout caps.
- **Zero-Plaintext Secret Vault**: Windows DPAPI (`CRYPTPROTECT_UI_FORBIDDEN`) encryption with atomic `0600` writes, anti-Base64 guard, fail-secure `ErrUnsupportedSecretStorage` on unsupported OSes, and safe one-way legacy plaintext migration (`ErrMigrationRequired` prevents silent config overwrites).
- **Avatar & Upload Hardening**: 5 MB upload cap, real JPEG/PNG/WebP decoding and safe re-encoding (`golang.org/x/image`), decompression bomb limits (`4096×4096`, `16 MP`), and untrusted filename discarding.
- **Privacy & Automation Safeguards**: Always-visible sensor bar, `Ctrl+Shift+P` Privacy Pause, explicit consent gates for continuous screen/clipboard monitoring and automation, `428 Precondition Required` user confirmation gates for consequential desktop actions, sensitive folder/launch/injection blocks, `Ctrl+Shift+X` Global Emergency Stop, and redacted atomic `audit.json`.
- **Vulnerability Audit**: Upgraded Go toolchain to `go 1.26.12` (0 reachable vulnerabilities across `govulncheck` source + binary scans and `npm audit`).
- **Documentation**: Added root [`SECURITY.md`](SECURITY.md) cross-linked from [`docs/SECURITY.md`](docs/SECURITY.md).

### Stage 2 — AI Intelligence
- **Resilient Gemini Client**: Context-aware `DoGeminiJSONWithContext`, 3-state half-open circuit breaker, numeric + HTTP-date `Retry-After` parsing, deterministic capability health snapshots, secret-redacted errors, and flexible JSON array/object extraction.
- **Conversation Continuity & Context Awareness**: Atomic rolling `conversation.json` (`GET`/`POST`/`DELETE /api/conversation`), relevance-ranked Living Memory retrieval, privacy-masked desktop context prompts, same-interaction token renewal (`POST /api/live/renew`) and seamless reconnection, `output.interrupted` barge-in handling, and idempotent tool calls with timeouts.

### Stage 3 — Desktop Experience
- **Multi-Monitor & Window Layout**: Cross-platform `window_layout.go` work-area clamping, Quick Companion Snap (`POST /api/window/snap` for 4 corners + center), floating position persistence across restarts, `WM_DISPLAYCHANGE` / `WM_DPICHANGED` auto-reclamping, and `Alt+1–4` mode shortcuts + double-click header mini-toggle.
- **Startup & OS Integration**: `--minimized` / `--background` / `--show` CLI flags, Start Minimized in System Tray preference, wake-from-tray single-instance fix (`SW_SHOW` + `SW_RESTORE`), `WM_POWERBROADCAST` sleep/wake recovery, graceful 3-second HTTP shutdown on `WM_ENDSESSION`, and `TaskbarCreated` tray auto-recovery.

### Stage 4 — Voice & Vision
- **WebRTC DataChannel Frame Fit & Deduplication**: Automatic JPEG compression within the `44 KiB` SCTP DataChannel budget (`FitJPEGForDataChannel`) and SHA-256 screen-change deduplication (`mode=live&lastHash=...`).
- **Multilingual & Low-Latency Audio**: `auto` + 20 BCP-47 languages, configurable voice activity sensitivity (`balanced` / `high` / `low` mapped to `audio_config.start_of_speech_sensitivity`), low-latency mono 16 kHz mic constraints with fallback, and `track.onended` / `devicechange` hot-unplug recovery.

### Stage 5 — Workflow Automation
- **Safer Follow-Me Learning & Compaction**: Real-time sensitive window, shell, and dangerous shortcut filtering during recording, keystroke/click compaction in `StopAndDistill`, metadata editing (`POST /api/workflows`), and per-workflow replay reliability metrics (`SuccessCount`, `FailCount`, `LastReplayOutcome`).
- **Routines & File Discovery**: Fixed empty-name `RoutineStore.Find` bug, added routine run counters and partial-failure reporting (`actionsFailed`), and upgraded local file search with multi-token relevance scoring.

### Stage 6 — Commercial Readiness
- **Licensing & Accounts**: Asymmetric Ed25519 public-key license verification (fail-closed when unconfigured, zero hardcoded secrets) supporting 4-part and 5-part expiry-enforced keys, key masking, email validation, expired-license fallback to Free caps, and authenticated `GET`/`POST /api/account`.
- **Enforced Quotas & Local Analytics**: Monthly live-minute and reference-art caps enforced with `402 Payment Required` on capped tiers (`free`, `pro`, expired) while keeping `byok` and `team` unlimited; atomic `usage.json`, `QuotaStatus`, `ActiveDaysLast30`, `AvgSessionMinutes`, `WorkflowReplays`, and expanded CSV/JSON export.
- **Verified Updates**: Mandatory 64-character SHA-256 checksum enforcement, strict pinned `parsee1-netizen/lavisto-desktop-agent` HTTPS URL & redirect validation, fail-closed manifest signature verification, atomic installer staging, and update channel selector (`stable` / `beta`).

### Privacy, Reliability & Post-Audit Hardening
- **"Never Watch This App" Exclusion List**: User-configurable `NeverWatchApps` list (with `+ Block Current App` 1-click button and removable chips in Privacy Controls) that blocks screenshots, clipboard access/monitoring, Follow-Me Learning, desktop context prompts, and desktop automation whenever any listed app or window is in front—even if built-in sensitive window masking is disabled.
- **Crash-Safe Saves & Automatic `.bak` Recovery**: All JSON stores (`config.json`, `memory.json`, `conversation.json`, `reminders.json`, `workflows.json`, `routines.json`, `usage.json`) maintain last-known-good `.bak` backups written atomically before primary replacement (`0600` for encrypted config/secrets) and automatically restore from `.bak` on interrupted/corrupt writes, surfacing a `"Restored last good ... after an interrupted save."` banner on startup.
- **Hardware Media & Desktop Reliability**: Physically releases mic hardware when Allow Microphone is turned off and releases both camera & mic on **End Live**; fixes Win32 `GetDIBits` screenshot capture, multi-run workflow replay Stop, rune-safe Persian/Arabic voice typing & UTF-16 surrogate-pair `SendInput`, immediate `413` pre-checks, and native `notes_folder` / `art_folder` launching.

### Stage 7 — Release Preparation
- Synchronized `2.8.0` across `config.go`, `web/index.html`, `resource.rc`, `lavisto.manifest`, `installer/LavistoSetup.wxs`, `installer/LavistoSetup.nsi`, `version.json`, and `SHA256SUMS.txt`.
- Aligned `.github/workflows/release-signed.yml` with `go-version-file: go.mod`, added CI `govulncheck` + `npm audit` gates, and added reproducible local build script `scripts/build-release.sh`.
- Added automated release metadata, security regression, and feature test suites (`44` Go test suites).

---

## [2.7.0] — Baseline Security & Reliability Release
- Initial local API token auth, DPAPI encrypted config store, Privacy Pause, file sandbox, resilient Gemini client, usage dashboard, and WiX MSI / NSIS EXE installers.
