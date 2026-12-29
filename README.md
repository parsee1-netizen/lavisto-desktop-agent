# Lavisto Desktop Agent (v2.7.0)

Native Windows 10/11 (x64) desktop AI companion that sees you continuously via webcam, speaks in real time via Gemini Live WebRTC, coaches you visually inside apps like Microsoft Paint, and runs securely inside your desktop.

## Download & Install (Windows 10 / 11)
- **Primary Native Windows Installer (Recommended)**: [`Lavisto-Agent-Setup.msi`](https://github.com/parsee1-netizen/lavisto-desktop-agent/raw/main/Lavisto-Agent-Setup.msi)
- **Backup Clean Installer**: [`Lavisto-Agent-Setup.exe`](https://github.com/parsee1-netizen/lavisto-desktop-agent/raw/main/Lavisto-Agent-Setup.exe)
- **Checksums**: See [`SHA256SUMS.txt`](SHA256SUMS.txt) and [`version.json`](version.json)

## Highlights
- **Real-Time Camera Vision & Natural Voice (`gemini-live-1`)**: 3 distinct voices & real-photo companions (**Maya / Fola**, **Kael / Charon**, **Elena / Leda**) + custom photo upload with crisp 1:1 facial-landmark lip-sync.
- **Desktop Superpowers**:
  - **Paint & Visual App Coach**: Click-through glowing canvas tracing guides, pulsing UI spotlight rings, and Follow-Me step learning.
  - **Snip-to-Ask (`Ctrl+Shift+S`)**: Drag a box anywhere on screen to ask Lavisto about math, errors, charts, or text.
  - **AI Art Reference Generator**: Generates painting references, pins them in a floating card, and opens in Microsoft Paint.
  - **1-Command Desktop Routines**: Paint Mode, Work Mode, Chill Mode, plus custom routines.
  - **Local File Finder & Reader**: Safe sandboxed search & voice Q&A across `Documents`, `Downloads`, `Desktop`, and `Pictures/Lavisto Art`.
  - **Smart Clipboard Action Pills**: 1-click Translate, Summarize, Draft Reply, and Explain on copy.
  - **Floating Desktop Subtitle & Live Translation Bar**: Click-through bottom-of-screen captions + real-time translation.
  - **WASAPI PC Speaker Listening**: Mixes YouTube, lectures, and calls with your mic.
  - **Webcam Posture & 20-20-20 Eye Coach**, **Daily Morning Voice Briefing**, **Unicode Voice Typing**, and **Windows Copilot Takeover**.
- **Production Security, Privacy & Reliability (v2.7.0)**:
  - Per-launch 256-bit `X-Lavisto-Token` local API authentication, loopback Host pinning, CSRF Origin blocking, and per-route rate limiting.
  - Windows **DPAPI** / **AES-256-GCM** encrypted secret storage with **zero plaintext fallback**.
  - **Privacy Kill-Switch (`Ctrl+Shift+P`)** that releases hardware webcam tracks (LED off) + granular Camera/Mic/Screen/Clipboard toggles + automatic masking of password managers & banking windows.
  - Symlink-safe file sandbox, executable/secret denylist, and magic-byte upload validation.
  - Resilient Gemini retry/backoff, circuit breaker, SHA-256 verified updates, local usage telemetry, CSV/JSON metrics export, and subscription license integration.

## Global Shortcuts
| Shortcut | Action |
| :--- | :--- |
| `Ctrl+Shift+L` | Show / Hide Lavisto |
| `Ctrl+Shift+Space` | Mute / Unmute Microphone |
| `Ctrl+Shift+S` | Snip-to-Ask Region Capture |
| `Ctrl+Shift+P` | Instant Privacy Pause (All Sensors Off) |
| `ESC` | Instant Stop for Replay, Typing, or Demo Strokes |

## Plans & Licensing
- **BYOK (Free / Unlimited)**: Paste your own Google Gemini API key (stored encrypted via Windows DPAPI).
- **Lavisto Pro & Team**: Activate a signed license key (`LAVISTO-PRO-...`) inside **Studio → Desktop → Usage, AI Reliability & Plan**.

## Documentation
- [System Architecture](docs/ARCHITECTURE.md)
- [Security & Privacy Model](docs/SECURITY.md)
- [Build, Code Signing & Release Guide](docs/DEPLOYMENT_AND_SIGNING.md)
- [Investor Metrics & Unit Economics](docs/INVESTOR_METRICS.md)
