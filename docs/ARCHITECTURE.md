# Lavisto Desktop Agent — System Architecture (v2.7.0)

## 1. High-Level Overview
Lavisto Desktop Agent is a native, single-binary **Windows 10/11 (x64)** desktop AI companion written in **Go (`1.24+`)** and **WebView2 (Edge Chromium)** with embedded static assets (`//go:embed all:web`). It provides continuous live webcam vision, real-time bidirectional voice via WebRTC (`gemini-live-1`), native Win32 desktop overlays, and safe local automation — with zero runtime dependencies beyond the preinstalled Windows WebView2 runtime.

```
┌──────────────────────────────────────────────────────────────────────┐
│                   LavistoAgent.exe (Single Native Binary)            │
│                                                                      │
│  ┌──────────────────────────────┐   ┌─────────────────────────────┐  │
│  │ Native Win32 Shell           │   │ Local Loopback API Server   │  │
│  │ • WebView2 Frameless Host    │   │ 127.0.0.1:<ephemeral-port>  │  │
│  │ • System Tray & Hotkeys      │   │ • Per-launch Session Token  │  │
│  │   (Ctrl+Shift+L/Space/S/P)   │◄─►│ • Host / Origin CSRF Guard  │  │
│  │ • Click-Through Paint Guides │   │ • Rate Limiter & Privacy    │  │
│  │ • Crosshair Snip Overlay     │   │ • DPAPI / AES-GCM Vault     │  │
│  │ • Bottom Subtitle Bar        │   │ • Usage & Reliability Engine│  │
│  │ • WASAPI Speaker Loopback    │   └──────────────┬──────────────┘  │
│  └──────────────┬───────────────┘                  │                 │
│                 │ Embedded Web UI (JS + Canvas)    │                 │
│                 ▼                                  ▼                 │
│  ┌──────────────────────────────┐   ┌─────────────────────────────┐  │
│  │ WebRTC Live Client           │   │ Resilient Gemini REST Client│  │
│  │ • 1:1 Landmark Lip-Sync      │   │ • DoGeminiJSON Retry/Jitter │  │
│  │ • Mic + WASAPI WebAudio Mix  │   │ • Circuit Breaker (4 fails) │  │
│  │ • 6h Ephemeral Auth Token    │   │ • Flexible JSON Extractor   │  │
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
| `main.go` | Bootstraps encrypted `ConfigStore`, `AssistantStore`, `WorkflowStore`, `RoutineStore`, `UsageStore`, local HTTP listener on `127.0.0.1:0`, and OS host. |
| `security.go` | Per-session CSPRNG token auth (`X-Lavisto-Token`), loopback Host & CSRF Origin checks, per-route rate limiting, sensitive window auto-masking, upload magic-byte verification, HTTPS update pinning, SHA-256 & Ed25519 manifest checks. |
| `config.go`, `dpapi_windows.go`, `dpapi_linux.go` | OS-encrypted secret vault (Windows DPAPI `CryptProtectData` / Linux AES-256-GCM with `0600` master key). Zero plaintext fallback. |
| `ai_reliability.go` | `DoGeminiJSON` exponential backoff + jitter, `Retry-After` handling, per-capability circuit breaker, friendly error mapper, and `ParseFlexibleJSON`. |
| `usage.go` | Local daily/monthly/lifetime usage telemetry (`usage.json`), blended API cost estimation, CSV/JSON export, and HMAC-signed subscription license activation (`BYOK`, `Free`, `Pro`, `Team`). |
| `platform_windows.go`, `wasapi_windows.go` | Win32 windowing, Copilot takeover, Paint click-through canvas guide, crosshair snip capture, bottom subtitle bar, Unicode `SendInput`, and COM WASAPI speaker loopback PCM streamer. |
| `workflows.go`, `routines.go`, `memory.go` | Follow-Me visual app learning, 1-command desktop routines, symlink-hardened local file finder, AI art reference generator, Living Memory, reminders, and voice notes. |
| `frontend-build/src/app.js` | WebRTC session lifecycle, 1:1 facial-landmark lip-sync canvas engine, WASAPI WebAudio mixer, hardware webcam LED-off privacy controls, and Studio UI. |

## 3. Local Storage Footprint
All user state resides locally inside `%AppData%\LavistoDesktopAgent\` (`0700` dir, `0600` files):
- `config.json` — Preferences + DPAPI-encrypted `apiKeyEnc` / `licenseKeyEnc` (never plaintext)
- `memory.json`, `reminders.json`, `workflows.json`, `routines.json`, `usage.json`
- `Documents\Lavisto Notes\` — User-saved Markdown notes & transcripts
- `Pictures\Lavisto Art\` — Generated art references & Paint PNG exports
