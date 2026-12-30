# Lavisto Desktop Agent — Investor Metrics, Telemetry & Unit Economics

## 1. Product Positioning
**Lavisto Desktop Agent** is a native Windows 10/11 ambient AI companion that sees the user continuously via webcam, hears them in real time via WebRTC, coaches them visually across desktop apps (including click-through Paint tracing guides and Follow-Me workflow learning), and executes safe local routines — replacing generic text-box copilots with a human-presence desktop partner.

## 2. North-Star KPI Framework
Lavisto ships with built-in local usage & AI reliability telemetry (`usage.json`, `GET /api/usage`, and 1-click CSV/JSON export at `GET /api/usage/export?format=csv`) designed to measure real engagement without invasive surveillance:

| Category | Metric | Source / Endpoint | Target Benchmark (Seed → Series A) |
| :--- | :--- | :--- | :--- |
| **Activation** | Time-to-First-Live-Voice | `firstSeenAt` → first `live_session` | < 90 seconds from `.msi` install |
| **Engagement** | Daily Active Live Minutes / DAU | `today.liveMinutes` (60s heartbeats) | 18–35 min / active user / day |
| **Retention** | D1 / D7 / D30 Desktop Retention | `recentDays` active buckets | D1 > 55% · D7 > 35% · D30 > 22% |
| **Feature Depth** | Weekly Power-Tool Actions / WAU | `visionCalls + fileReads + artGenerations + routineRuns` | ≥ 12 desktop tool actions / week |
| **Reliability** | AI Pipeline Success Rate & P50 Latency | `aiHealth` (`aiSuccessRate`, `avgLatencyMs`) | ≥ 99.2% success · < 2.2s vision P50 |
| **Monetization** | Free/BYOK → Pro Conversion Rate | `plan.tier` (`byok`/`free` → `pro`/`team`) | 6%–10% Pro conversion |

## 3. Pricing & Unit Economics Model

### Tier Structure (Built into `usage.go`)
| Plan Tier | Pricing | Included Entitlements | Target Customer |
| :--- | :--- | :--- | :--- |
| **BYOK (Developer / Free)** | \$0 / mo | Unlimited usage with user's own Gemini API key | Builders, hobbyists, viral organic growth |
| **Lavisto Pro** | \$19 / mo | Managed zero-setup key, 1,500 Live min/mo, 300 AI Art refs/mo, cloud backup | Everyday Windows creators, students, solo operators |
| **Lavisto Team** | \$49 / seat / mo | Unlimited Live min, shared app workflows & routines, signed MSI MDM deployment | Agencies, support teams, enterprise desktops |

### Estimated Variable COGS per Active Pro User (Blended Monthly)
- **Live Voice + 1 FPS Vision (`gemini-live-1`)**: ~300 active min/mo × ~\$0.012/min = **\$3.60/mo**
- **Desktop Vision, File Q&A & Workflow Distillation (`gemini-3.5-flash-lite`)**: ~150 calls/mo × ~\$0.0015 = **\$0.23/mo**
- **AI Art Reference Generations (`gemini-3.1-flash-lite-image` / SVG)**: ~40 images/mo × ~\$0.015 = **\$0.60/mo**
- **Infrastructure & Stripe Fees**: ~\$0.85/mo (2.9% + \$0.30 + edge auth proxy)
- **Total Blended COGS**: **~\$5.28 / active Pro user / month**
- **Target Gross Margin (Pro @ \$19/mo)**: **~72.2%** (expanding to **~80%+** with prompt caching & dynamic FPS throttling during idle frames)

## 4. Production Readiness & Risk Mitigation Scorecard (v2.8.0)
| Area | Status | Evidence |
| :--- | :--- | :--- |
| **Local API Security (CSRF / Token / DNS Rebinding)** | Complete | `security.go` + `TestLocalAPISecurityMiddleware` + `security_test.go` |
| **Encrypted Secret Vault (Zero Plaintext Fallback)** | Complete | Windows DPAPI (`dpapi_windows.go`), fail-secure non-Windows (`dpapi_linux.go`), atomic writes & migration tests |
| **Hardware Privacy Kill-Switch, Consent & Emergency Stop** | Complete | `Ctrl+Shift+P` LED-off camera release, `Ctrl+Shift+X` Emergency Stop, `428` confirmation gates, `audit.json` |
| **File Upload & Local File Sandbox** | Complete | Real JPEG/PNG/WebP decode+re-encode, decompression caps, symlink resolution & denylist |
| **Signed Installers & Mandatory SHA-256 Verified Updates** | Ready for Cert | Native `.msi` + `.exe`, mandatory SHA-256 verifier, `scripts/build-release.sh`, `scripts/sign-release.ps1`, CI |
| **AI Intelligence, Continuity & Circuit Breaker** | Complete | `ai_reliability.go`, `memory.go` (`conversation.json`), proactive session renewal (`ai_intelligence_test.go`) |
| **Desktop, Voice/Vision & Workflow Reliability** | Complete | `window_layout.go`, `voice_vision.go`, privacy-filtered Follow-Me learning & replay tracking |
| **Commercial Accounts, Quotas & Local Analytics** | Complete | `usage.go`, `/api/account`, constant-time HMAC keys with expiry, `402` monthly quota caps, CSV/JSON export (`commercial_test.go`) |
| **Automated Test Coverage & Vulnerability Audit** | Complete | `go test -count=1 -race ./...` (37 suites, 0 races), Go `1.26.12`, 0 `govulncheck` / `npm audit` findings |

## 5. Exporting Live Telemetry for Board & Investor Decks
From inside Lavisto (**Studio → Desktop → Usage, AI Reliability & Plan**):
- Click **Export CSV** to download `lavisto-usage-metrics.csv` (ready for Sheets/Excel cohort charts).
- Click **Export JSON** to download the full `UsageSnapshot` including per-capability AI uptime and latency telemetry.
