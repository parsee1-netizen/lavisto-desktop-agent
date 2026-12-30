# Lavisto Desktop Agent — System Architecture (v2.8.0)

## 1. High-Level Overview
Lavisto Desktop Agent is a native, single-binary **Windows 10/11 (x64)** desktop AI companion written in **Go (`1.26.12+`)** and **WebView2 (Edge Chromium)** with embedded static assets (`//go:embed all:web`). It provides continuous live webcam vision, real-time bidirectional voice via WebRTC (`gemini-live-1`), native Win32 desktop overlays, and safe local automation — with zero runtime dependencies beyond the preinstalled Windows WebView2 runtime.

```
┌──────────────────────────────────────────────────────────────────────┐
│                   LavistoAgent.exe (Single Native Binary)            │
│                                                                      │
│  ┌──────────────────────────────┐   ┌─────────────────────────────┐  │
│  │ Native Win32 Shell           │   │ Local Loopback API Server   │  │
│  │ • WebView2 Frameless Host    │   │ 127.0.0.1:<ephemeral-port>  │  │
│  │ • Multi-Monitor & Snap Layout│   │ • Per-launch Session Token  │  │
│  │ • System Tray & Hotkeys      │◄─►│ • Host / Origin CSRF Guard  │  │
│  │   (Ctrl+Shift+L/Space/S/P/X) │   │ • Rate Limiter & Consent    │  │
│  │ • Click-Through Paint Guides │   │ • Windows DPAPI Secret Vault│  │
│  │ • Crosshair Snip & Subtitles │   │ • Quotas, Account & Audit   │  │
│  │ • WASAPI Speaker Loopback    │   └──────────────┬──────────────┘  │
│  └──────────────┬───────────────┘                  │                 │
│                 │ Embedded Web UI (JS + Canvas)    │                 │
│                 ▼                                  ▼                 │
│  ┌──────────────────────────────┐   ┌─────────────────────────────┐  │
│  │ WebRTC Live Client           │   │ Resilient Gemini REST Client│  │
│  │ • 1:1 Landmark Lip-Sync      │   │ • Context Retry / Backoff   │  │
│  │ • Mic + WASAPI WebAudio Mix  │   │ • 3-State Circuit Breaker   │  │
│  │ • Proactive Session Renewal  │   │ • Flexible JSON Extractor   │  │
│  │ • 44 KiB Frame Fit & Dedup   │   │ • Redacted Error Mapping    │  │
│  └──────────────┬───────────────┘   └──────────────┬──────────────┘  │
└─────────────────┼──────────────────────────────────┼─────────────────┘
                  ▼                                  ▼
        Gemini Live WebRTC                 Gemini Interactions REST
        (gemini-live-1)                    (gemini-3.5-flash-lite /
                                            gemini-3.1-flash-lite-image)
```

## 2. Core Modules
| File | Responsibility |
| :--- | :--- |
| `main.go` | Bootstraps encrypted `ConfigStore`, `AssistantStore`, `WorkflowStore`, `RoutineStore`, `UsageStore`, startup flags (`--minimized`/`--show`), graceful 3s shutdown, local HTTP listener on `127.0.0.1:0`, and OS host. |
| `security.go`, `audit.go` | Per-session CSPRNG token auth (`X-Lavisto-Token`), loopback Host & CSRF Origin checks, per-route rate limiting, sensitive window auto-masking, avatar decode/re-encode sanitization, HTTPS update pinning, SHA-256 & Ed25519 manifest checks, and atomic redacted `audit.json`. |
| `config.go`, `dpapi_windows.go`, `dpapi_linux.go` | Windows DPAPI (`CryptProtectData` with `CRYPTPROTECT_UI_FORBIDDEN`) secret vault with atomic `0600` persistence and safe legacy migration. Fails securely (`ErrUnsupportedSecretStorage`) on unsupported OSes with zero plaintext fallback. |
| `ai_reliability.go` | `DoGeminiJSONWithContext` exponential backoff + jitter, numeric/HTTP-date `Retry-After` handling, 3-state half-open circuit breaker, secret-redacted error mapper, and `ParseFlexibleJSON`. |
| `voice_vision.go` | WebRTC DataChannel `44 KiB` JPEG fitting + SHA-256 frame deduplication, `auto` + 20 BCP-47 language normalization, voice activity sensitivity config, and camera vision guidance. |
| `window_layout.go` | Cross-platform multi-monitor work-area clamping, corner/center snap geometry, and window mode normalization. |
| `usage.go` | Atomic local usage telemetry (`usage.json`), monthly quota enforcement (`CheckQuota`), constant-time HMAC signed license verification with optional expiry, account profiles, active-day & session metrics, and CSV/JSON export. |
| `platform_windows.go`, `wasapi_windows.go` | Win32 windowing, multi-monitor DPI/display reclamping, sleep/wake & taskbar recovery, Copilot takeover, Paint click-through canvas guide, crosshair snip capture, bottom subtitle bar, Unicode `SendInput`, and COM WASAPI speaker loopback PCM streamer. |
| `workflows.go`, `routines.go`, `memory.go` | Privacy-filtered Follow-Me learning with action compaction & replay outcome tracking, 1-command routines with partial-failure reporting, multi-token symlink-hardened local file finder, AI art reference generator, Living Memory, rolling `conversation.json`, reminders, and voice notes. |
| `frontend-build/src/app.js` | WebRTC session lifecycle & proactive renewal, 1:1 facial-landmark lip-sync canvas engine, WASAPI WebAudio mixer, mic hot-unplug recovery, hardware webcam LED-off privacy controls, consent dialogs, and Studio UI. |

## 3. Local Storage Footprint
All user state resides locally inside `%AppData%\LavistoDesktopAgent\` (`0700` dir, `0600` atomic files):
- `config.json` — Preferences + DPAPI-encrypted `apiKeyEnc` / `licenseKeyEnc` (never plaintext)
- `memory.json`, `conversation.json`, `reminders.json`, `workflows.json`, `routines.json`, `usage.json`, `audit.json`
- `Documents\Lavisto Notes\` — User-saved Markdown notes & transcripts
- `Pictures\Lavisto Art\` — Generated art references & Paint PNG exports
