# Lavisto Desktop Agent (Windows)

Real-photo AI desktop companion with live camera vision, real-time Gemini Live voice (`gemini-live-1` WebRTC), Always-on-Top floating modes, System Tray icon, and native Windows desktop tools — packaged as a real Windows `.exe` installer (`Lavisto-Agent-Setup.exe`).

## Features
- **Real Windows Installer (`Lavisto-Agent-Setup.exe`)**: Standard Next → Install wizard with Start Menu & Desktop shortcuts, automatic WebView2 check, and Windows Add/Remove Programs uninstaller. No `.bat` scripts.
- **Always-On Live Camera Vision & Real-Time Voice**: Uses Google Gemini Live Interactions (`gemini-live-1`, `v1beta` WebRTC) for low-latency hands-free voice + live camera awareness in 70+ languages.
- **Living Real-Photo Avatars**: Built-in DSLR-lit companions (Maya, Kael, Elena) plus custom photo upload, with natural breathing, gaze, and voice-synced motion.
- **3 Native Desktop Modes**:
  - **Floating Companion** — pinned bottom-right over your Windows apps
  - **Mini Floating Bubble** — compact discreet floating face
  - **Expanded Studio** — companion picker, custom photo upload, voice/language & startup settings
- **Windows Desktop Integration**: Always-on-Top toggle, System Tray menu, `Ctrl+Shift+L` global show/hide hotkey, Start with Windows toggle, active window awareness, desktop screen snapshot, clipboard & safe URL/app launcher.

## Build From Source (Linux or Windows)
```bash
# 1. Bundle frontend (@google/genai WebRTC client)
./frontend-build/node_modules/.bin/esbuild frontend-build/src/app.js --bundle --minify --platform=browser --format=iife --outfile=web/app.bundle.js

# 2. Embed Windows icon & version info
x86_64-w64-mingw32-windres -i resource.rc -o resource_windows_amd64.syso -O coff

# 3. Compile native Windows 64-bit GUI binary
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-H=windowsgui -s -w" -o dist/LavistoAgent.exe .

# 4. Build real Windows installer (.exe)
makensis installer/LavistoSetup.nsi
```
