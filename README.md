# Lavisto Desktop Agent (v2.8.0)

Native Windows 10/11 (x64) desktop AI companion that sees you continuously via webcam, speaks in real time via Gemini Live WebRTC, coaches you visually inside apps like Microsoft Paint, and runs securely inside your desktop.

## Download & Install (Windows 10 / 11)
- **Primary Native Windows Installer (Recommended)**: [`Lavisto-Agent-Setup.msi`](https://github.com/parsee1-netizen/lavisto-desktop-agent/releases/latest/download/Lavisto-Agent-Setup.msi)
- **Backup Clean Installer**: [`Lavisto-Agent-Setup.exe`](https://github.com/parsee1-netizen/lavisto-desktop-agent/releases/latest/download/Lavisto-Agent-Setup.exe)
- **All Releases & Checksums**: [GitHub Releases](https://github.com/parsee1-netizen/lavisto-desktop-agent/releases), [`SHA256SUMS.txt`](SHA256SUMS.txt), and Ed25519-signed [`version.json`](version.json)

## Highlights
- **Real-Time Camera Vision & Multilingual Voice (`gemini-live-1`)**: 3 distinct voices & real-photo companions (**Maya / Fola**, **Kael / Charon**, **Elena / Leda**) + custom photo upload with crisp 1:1 facial-landmark lip-sync, `auto` + 20 BCP-47 languages, configurable voice sensitivity, hot-unplug mic recovery, and WebRTC-fit JPEG screen deduplication.
- **Desktop Experience & Superpowers**:
  - **Multi-Monitor Companion**: Quick corner/center snap, floating position persistence, Start Minimized (`--minimized`), wake-from-tray single-instance focus, sleep/wake auto-reconnect, and `Alt+1–4` mode switching.
  - **Paint & Visual App Coach**: Click-through glowing canvas tracing guides, pulsing UI spotlight rings, and privacy-filtered Follow-Me step learning with replay reliability tracking.
  - **Snip-to-Ask (`Ctrl+Shift+S`)**: Drag a box anywhere on screen to ask Lavisto about math, errors, charts, or text.
  - **AI Art Reference Generator**: Generates painting references, pins them in a floating card, and opens in Microsoft Paint.
  - **1-Command Desktop Routines**: Paint Mode, Work Mode, Chill Mode, plus custom routines with run tracking.
  - **Local File Finder & Reader**: Multi-token relevance search & voice Q&A across `Documents`, `Downloads`, `Desktop`, and `Pictures/Lavisto Art`.
  - **Smart Clipboard Action Pills**: Opt-in 1-click Translate, Summarize, Draft Reply, and Explain on copy.
  - **Floating Desktop Subtitle & Live Translation Bar**: Click-through bottom-of-screen captions + real-time translation.
  - **WASAPI PC Speaker Listening**: Mixes YouTube, lectures, and calls with your mic.
  - **Webcam Posture & 20-20-20 Eye Coach**, **Daily Morning Voice Briefing**, **Unicode Voice Typing**, and **Windows Copilot Takeover**.
- **Production Security, Privacy & Commercial Readiness (v2.8.0)**:
  - Per-launch 256-bit `X-Lavisto-Token` local API authentication delivered solely to WebView2, loopback Host pinning, strict Origin/CSRF blocking, and per-route rate limiting.
  - Windows **DPAPI** (`CRYPTPROTECT_UI_FORBIDDEN`) encrypted secret storage with atomic `0600` writes, safe legacy migration, and **zero plaintext fallback** (fails securely on unsupported OSes).
  - **Privacy Kill-Switch (`Ctrl+Shift+P`)**, **Global Automation Emergency Stop (`Ctrl+Shift+X`)**, explicit consent gates for screen/clipboard/automation, `428` confirmation dialogs for consequential actions, sensitive window masking, and redacted `audit.json`.
  - Resilient Gemini retry/backoff, 3-state half-open circuit breaker, conversation continuity (`conversation.json`), seamless live session renewal, mandatory SHA-256 verified updates, signed licenses with expiry, enforced monthly plan quotas, local analytics, and CSV/JSON export.

## Global Shortcuts
| Shortcut | Action |
| :--- | :--- |
| `Ctrl+Shift+L` | Show / Hide Lavisto |
| `Ctrl+Shift+Space` | Mute / Unmute Microphone |
| `Ctrl+Shift+S` | Snip-to-Ask Region Capture |
| `Ctrl+Shift+P` | Instant Privacy Pause (All Sensors Off) |
| `Ctrl+Shift+X` | Global Emergency Stop for Desktop Automation |
| `Alt+1` – `Alt+4` | Switch Window Mode (Floating / Mini / Docked / Studio) |
| `ESC` | Instant Stop for Replay, Typing, or Demo Strokes |

## Plans & Licensing
- **BYOK (Free / Unlimited)**: Paste your own Google Gemini API key (stored encrypted via Windows DPAPI).
- **Lavisto Free / Pro / Team**: Activate a signed license key (`LAVISTO-PRO-...`) inside **Studio → Desktop → Usage, AI Reliability & Plan** to track quotas, active days, and account preferences.

## Documentation
- [Changelog](CHANGELOG.md)
- [Security Policy & Architecture](SECURITY.md) ([detailed notes](docs/SECURITY.md))
- [System Architecture](docs/ARCHITECTURE.md)
- [Build, Code Signing & Release Guide](docs/DEPLOYMENT_AND_SIGNING.md)
- [Investor Metrics & Unit Economics](docs/INVESTOR_METRICS.md)
