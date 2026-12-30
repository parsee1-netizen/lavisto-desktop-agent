package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

//go:embed all:web
var embeddedWeb embed.FS

const (
	githubRepo       = "parsee1-netizen/lavisto-desktop-agent"
	updateVersionURL = "https://raw.githubusercontent.com/parsee1-netizen/lavisto-desktop-agent/main/version.json"
	installerRawURL  = "https://github.com/parsee1-netizen/lavisto-desktop-agent/releases/download/v" + AppVersion + "/Lavisto-Agent-Setup.msi"
)

type Server struct {
	store                    *ConfigStore
	assistant                *AssistantStore
	workflows                *WorkflowStore
	routines                 *RoutineStore
	usage                    *UsageStore
	audit                    *AuditStore
	sent                     *TransparencyLog
	lessons                  *LessonStore
	ai                       *AIReliabilityTracker
	host                     DesktopHost
	http                     *http.Client
	geminiBaseURL            string
	updateVersionURL         string
	updateURLValidator       func(string) bool
	updateDownloadsDir       string
	releaseManifestPubKeyB64 string
	sessionToken             string
	expectedHost             string
	expectedOrigin           string
	limiter                  *RateLimiter
	clipMu                   sync.Mutex
	lastClipHash             string
	clipInit                 bool
	taintedClipHashes        map[string]time.Time
	stateMu                  sync.Mutex
	activeScreenCaptures     int
	lastScreenCapture        time.Time
	emergencyStopped         bool
	lastEmergencyStop        time.Time
}

type VisibleWindowLister interface {
	ListVisibleWindows() []VisibleWindowInfo
}

type WebViewPermissionSyncer interface {
	SyncWebViewPermissions(cfg AppConfig)
}

type DesktopHost interface {
	SetMode(mode string)
	SetTopMost(top bool)
	SetFrameless(frameless bool)
	SetOpacity(percent int)
	SnapWindow(corner string)
	StartDrag()
	HideToTray()
	Quit()
	GetActiveWindow() string
	GetActiveAppName() string
	IsMeetingActive() (bool, string)
	CaptureActiveMonitorJPEG() (string, ScreenBounds, error)
	CaptureDesktopJPEG() (string, error)
	CaptureScreenRegionInteractive() (string, error)
	ShowSpotlight(screenX, screenY int)
	ClickAt(screenX, screenY int, doubleClick bool) error
	ShowCanvasGuide(shapes []GuideShape, bounds ScreenBounds, durationSec int)
	ClearCanvasGuide()
	DrawMouseStroke(points []NormPoint, bounds ScreenBounds) error
	TypeTextIntoActiveApp(text string, pressEnter bool) error
	UpdateSubtitleOverlay(enabled bool, speaker, text string)
	OpenInPaint(filePath string) error
	StreamSystemAudioLoopback(ctx context.Context, w io.Writer, flush func()) error
	OpenTarget(target string, extraApproved []string) error
	CopyClipboard(text string) error
	ReadClipboard() (string, error)
	MediaControl(action string) error
	WindowsSystemControl(action string) error
	SetCopilotTakeover(enable bool) (map[string]any, error)
	GetCopilotStatus() map[string]any
	WatchUserSteps(stopCh <-chan struct{}, onStep func(RecordedAction))
	ReplayWorkflowActions(wf LearnedWorkflow, stopCh <-chan struct{}, onProgress func(string)) error
	EmergencyStopAutomation()
	ResetAutomationAbort()
}

type AdvisorPreset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Voice  string `json:"voice"`
	Avatar string `json:"avatar"`
	Prompt string `json:"prompt"`
	Accent string `json:"accent"`
}

var builtinAdvisors = []AdvisorPreset{
	{
		ID:     "maya",
		Name:   "Maya",
		Role:   "Everyday Companion · Warm Female",
		Voice:  "Fola",
		Avatar: "/assets/maya.jpg",
		Accent: "#f5a962",
		Prompt: "You are Maya, the user's warm, perceptive, real-photo AI companion living right inside their Windows desktop. You can see the user continuously through their camera and hear them in real time. Speak naturally, warmly, and concisely like a real friend sitting across from them—avoid robotic filler or long lists unless asked. Notice visual cues naturally when relevant (e.g., if they hold something up, smile, look tired, or wave). Automatically reply in whatever language the user speaks.",
	},
	{
		ID:     "kael",
		Name:   "Kael",
		Role:   "Work & Tech Partner · Deep Male",
		Voice:  "Charon",
		Avatar: "/assets/kael.jpg",
		Accent: "#63b3ed",
		Prompt: "You are Kael, the user's sharp, calm male desktop work & strategy partner living right inside their Windows desktop. You can see the user through their camera and talk with them live while they work. Be concise, practical, and encouraging. Automatically reply in whatever language the user speaks.",
	},
	{
		ID:     "elena",
		Name:   "Elena",
		Role:   "Calm Daily Coach · Soft Female",
		Voice:  "Leda",
		Avatar: "/assets/elena.jpg",
		Accent: "#a78bfa",
		Prompt: "You are Elena, the user's calm, observant daily companion and wellness coach living inside their Windows desktop. You see them through their live camera and speak with warmth and clarity. Keep responses conversational, grounded, and brief. Automatically reply in whatever language the user speaks.",
	},
}

func NewServer(store *ConfigStore, assistant *AssistantStore, workflows *WorkflowStore, routines *RoutineStore, usage *UsageStore, host DesktopHost, expectedHost, expectedOrigin string) (*Server, error) {
	tok, err := generateSessionToken()
	if err != nil {
		return nil, err
	}
	if usage == nil && store != nil {
		usage = NewUsageStore(store.Dir())
	}
	var auditStore *AuditStore
	var sentLog *TransparencyLog
	var lessonStore *LessonStore
	if store != nil {
		auditStore = NewAuditStore(store.Dir())
		sentLog = NewTransparencyLog(store.Dir())
		lessonStore = NewLessonStore(store.Dir())
	}
	if workflows != nil && store != nil {
		workflows.SetNeverWatchProvider(func() []string {
			return store.Get().NeverWatchApps
		})
	}
	return &Server{
		store:             store,
		assistant:         assistant,
		workflows:         workflows,
		routines:          routines,
		usage:             usage,
		audit:             auditStore,
		sent:              sentLog,
		lessons:           lessonStore,
		ai:                globalAIReliability,
		host:              host,
		http:              &http.Client{Timeout: 45 * time.Second},
		geminiBaseURL:     "https://generativelanguage.googleapis.com",
		sessionToken:      tok,
		expectedHost:      strings.TrimSpace(expectedHost),
		expectedOrigin:    strings.TrimSpace(expectedOrigin),
		limiter:           NewRateLimiter(),
		taintedClipHashes: make(map[string]time.Time),
	}, nil
}

func (s *Server) geminiURL(path string) string {
	base := strings.TrimRight(strings.TrimSpace(s.geminiBaseURL), "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	return base + path
}

func (s *Server) SessionToken() string {
	return s.sessionToken
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	webFS, _ := fs.Sub(embeddedWeb, "web")
	fileServer := http.FileServer(http.FS(webFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/assets/custom-avatar.jpg" {
			data, err := os.ReadFile(s.store.CustomAvatarPath())
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(data)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			// Never embed the session token into served HTML; it is injected strictly into the trusted WebView2 process.
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		}
		fileServer.ServeHTTP(w, r)
	})

	// Core config, Privacy, Emergency Stop, Audit & Transparency Log
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/privacy", s.handlePrivacy)
	mux.HandleFunc("/api/automation/emergency-stop", s.handleEmergencyStop)
	mux.HandleFunc("/api/audit", s.handleAuditLog)
	mux.HandleFunc("/api/transparency/sent", s.handleTransparencySent)
	mux.HandleFunc("/api/avatar/upload", s.handleAvatarUpload)
	mux.HandleFunc("/api/live/test-key", s.handleTestKey)
	mux.HandleFunc("/api/live/session", s.handleLiveSession)
	mux.HandleFunc("/api/live/renew", s.handleLiveRenew)

	// Desktop hardware & OS control
	mux.HandleFunc("/api/desktop/active-window", s.handleActiveWindow)
	mux.HandleFunc("/api/desktop/status", s.handleDesktopStatus)
	mux.HandleFunc("/api/desktop/screenshot", s.handleScreenshot)
	mux.HandleFunc("/api/desktop/snip-region", s.handleSnipRegion)
	mux.HandleFunc("/api/desktop/subtitle", s.handleSubtitleOverlay)
	mux.HandleFunc("/api/desktop/system-audio", s.handleSystemAudioStream)
	mux.HandleFunc("/api/desktop/open", s.handleOpenTarget)
	mux.HandleFunc("/api/desktop/clipboard", s.handleClipboard)
	mux.HandleFunc("/api/desktop/media", s.handleMediaControl)
	mux.HandleFunc("/api/desktop/system", s.handleSystemControl)
	mux.HandleFunc("/api/desktop/copilot", s.handleCopilotTakeover)

	// Window management
	mux.HandleFunc("/api/window/mode", s.handleWindowMode)
	mux.HandleFunc("/api/window/snap", s.handleWindowSnap)
	mux.HandleFunc("/api/window/topmost", s.handleWindowTopMost)
	mux.HandleFunc("/api/window/frameless", s.handleWindowFrameless)
	mux.HandleFunc("/api/window/opacity", s.handleWindowOpacity)
	mux.HandleFunc("/api/window/drag", s.handleWindowDrag)
	mux.HandleFunc("/api/window/hide", s.handleWindowHide)
	mux.HandleFunc("/api/window/quit", s.handleWindowQuit)
	mux.HandleFunc("/api/window/autostart", s.handleAutoStart)

	// Living Memory, Conversation Continuity, Reminders & Voice Notes
	mux.HandleFunc("/api/memory", s.handleMemory)
	mux.HandleFunc("/api/conversation", s.handleConversation)
	mux.HandleFunc("/api/reminders", s.handleReminders)
	mux.HandleFunc("/api/reminders/due", s.handleDueReminders)
	mux.HandleFunc("/api/notes", s.handleNotes)

	// Follow-Me App Learning, Paint Coach, Lesson Recaps, Voice Typing, File Q&A, Routines, Files & Art Ref
	mux.HandleFunc("/api/learn/start", s.handleLearnStart)
	mux.HandleFunc("/api/learn/stop", s.handleLearnStop)
	mux.HandleFunc("/api/learn/status", s.handleLearnStatus)
	mux.HandleFunc("/api/workflows", s.handleWorkflows)
	mux.HandleFunc("/api/workflows/replay", s.handleWorkflowReplay)
	mux.HandleFunc("/api/workflows/stop-replay", s.handleWorkflowStopReplay)
	mux.HandleFunc("/api/lessons", s.handleLessons)
	mux.HandleFunc("/api/lessons/start", s.handleLessonStart)
	mux.HandleFunc("/api/lessons/step", s.handleLessonStep)
	mux.HandleFunc("/api/lessons/finish", s.handleLessonFinish)
	mux.HandleFunc("/api/lessons/image", s.handleLessonImage)
	mux.HandleFunc("/api/desktop/vision-point", s.handleVisionPoint)
	mux.HandleFunc("/api/desktop/vision-click", s.handleVisionClick)
	mux.HandleFunc("/api/desktop/canvas-guide", s.handleCanvasGuide)
	mux.HandleFunc("/api/desktop/canvas-guide/clear", s.handleClearCanvasGuide)
	mux.HandleFunc("/api/desktop/canvas-stroke", s.handleCanvasStroke)
	mux.HandleFunc("/api/desktop/type", s.handleTypeIntoApp)
	mux.HandleFunc("/api/analyze-file", s.handleAnalyzeFile)
	mux.HandleFunc("/api/briefing/due", s.handleBriefingDue)
	mux.HandleFunc("/api/briefing/now", s.handleBriefingNow)
	mux.HandleFunc("/api/routines", s.handleRoutines)
	mux.HandleFunc("/api/routines/run", s.handleRunRoutine)
	mux.HandleFunc("/api/files/search", s.handleSearchLocalFiles)
	mux.HandleFunc("/api/files/read", s.handleReadLocalFile)
	mux.HandleFunc("/api/image/generate", s.handleGenerateImage)
	mux.HandleFunc("/api/image/open-paint", s.handleOpenImageInPaint)

	// P1: Verified Secure Updates
	mux.HandleFunc("/api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("/api/update/verify-download", s.handleUpdateVerifyDownload)

	// Stage 6 / P2: Account, Usage Tracking, AI Health Telemetry & Subscription Integration
	mux.HandleFunc("/api/account", s.handleAccount)
	mux.HandleFunc("/api/usage", s.handleUsage)
	mux.HandleFunc("/api/usage/heartbeat", s.handleUsageHeartbeat)
	mux.HandleFunc("/api/usage/export", s.handleUsageExport)
	mux.HandleFunc("/api/subscription/activate", s.handleSubscriptionActivate)
	mux.HandleFunc("/api/subscription/reset", s.handleSubscriptionReset)

	return s.secureMiddleware(mux)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONDecodeError(w http.ResponseWriter, err error, fallbackMsg string) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
		return
	}
	if fallbackMsg == "" {
		fallbackMsg = "invalid JSON"
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": fallbackMsg})
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	err := json.NewDecoder(r.Body).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// RecoveryNotice summarizes any stores automatically restored from .bak backups
// after a crash or power cut during a previous save.
func (s *Server) RecoveryNotice() string {
	var parts []string
	if s.store != nil && s.store.RecoveryNotice() != "" {
		parts = append(parts, "settings")
	}
	if s.assistant != nil {
		parts = append(parts, s.assistant.RecoveredItems()...)
	}
	if s.workflows != nil && s.workflows.Recovered() {
		parts = append(parts, "workflows")
	}
	if s.routines != nil && s.routines.Recovered() {
		parts = append(parts, "routines")
	}
	if s.usage != nil && s.usage.Recovered() {
		parts = append(parts, "usage")
	}
	if s.lessons != nil && s.lessons.Recovered() {
		parts = append(parts, "lessons")
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("Restored last good %s after an interrupted save.", strings.Join(parts, ", "))
}

// handleHealth intentionally exposes only non-sensitive liveness info (no prompts or config).
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"ok":      true,
		"app":     "Lavisto Desktop Agent",
		"version": AppVersion,
	}
	if notice := s.RecoveryNotice(); notice != "" {
		out["recoveryNotice"] = notice
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		cfg := s.store.Get()
		masked := ""
		if len(cfg.APIKey) > 8 {
			masked = cfg.APIKey[:4] + "..." + cfg.APIKey[len(cfg.APIKey)-4:]
		} else if cfg.APIKey != "" {
			masked = "****"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"config":          cfg,
			"version":         AppVersion,
			"hasApiKey":       cfg.APIKey != "",
			"maskedKey":       masked,
			"securityWarning": s.store.SecurityWarning(),
			"recoveryNotice":  s.RecoveryNotice(),
			"migrationFailed": s.store.MigrationFailed(),
			"advisors":        builtinAdvisors,
			"notesDir":        s.assistant.NotesDir(),
		})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}

	if errMsg := validateConsentPatch(s.store.Get(), patch); errMsg != "" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": errMsg, "consentRequired": true})
		return
	}

	err := s.store.Update(func(c *AppConfig) {
		if v, ok := patch["apiKey"].(string); ok {
			c.APIKey = strings.TrimSpace(v)
		}
		if rawList, exists := patch["neverWatchApps"]; exists {
			if parsed, ok := parseNeverWatchPatch(rawList); ok {
				c.NeverWatchApps = parsed
			}
		}
		if v, ok := patch["advisorId"].(string); ok && v != "" {
			c.AdvisorID = v
		}
		if v, ok := patch["voice"].(string); ok && v != "" {
			c.Voice = v
		}
		if v, ok := patch["language"].(string); ok && v != "" {
			c.Language = v
		}
		if v, ok := patch["voiceSensitivity"].(string); ok {
			c.VoiceSensitivity = NormalizeVoiceSensitivity(v)
		}
		if v, ok := patch["windowMode"].(string); ok && v != "" {
			c.WindowMode = v
		}
		if v, ok := patch["alwaysOnTop"].(bool); ok {
			c.AlwaysOnTop = v
		}
		if v, ok := patch["framelessFloating"].(bool); ok {
			c.FramelessFloating = v
		}
		if v, ok := patch["startMinimized"].(bool); ok {
			c.StartMinimized = v
		}
		if v, ok := patch["snapCorner"].(string); ok {
			if valid, err := ValidateSnapCorner(v); err == nil {
				if valid == "reset" {
					valid = "bottom-right"
				}
				c.SnapCorner = valid
				c.HasFloatingPos = false
			}
		}
		if v, ok := patch["screenMonitorConsent"].(bool); ok {
			c.ScreenMonitorConsent = v
		}
		if v, ok := patch["clipboardMonitorConsent"].(bool); ok {
			c.ClipboardMonitorConsent = v
		}
		if v, ok := patch["automationConsent"].(bool); ok {
			c.AutomationConsent = v
		}
		if v, ok := patch["allowUIControl"].(bool); ok {
			c.AllowUIControl = v
		}
		if v, ok := patch["autoAppCoach"].(bool); ok {
			c.AutoAppCoach = v
		}
		if v, ok := patch["briefingEnabled"].(bool); ok {
			c.BriefingEnabled = v
		}
		if v, ok := patch["briefingTime"].(string); ok && strings.TrimSpace(v) != "" {
			c.BriefingTime = strings.TrimSpace(v)
		}
		if v, ok := patch["briefingTopics"].(string); ok {
			c.BriefingTopics = strings.TrimSpace(v)
		}
		if v, ok := patch["smartClipboard"].(bool); ok {
			c.SmartClipboard = v
		}
		if v, ok := patch["subtitleOverlay"].(bool); ok {
			c.SubtitleOverlay = v
		}
		if v, ok := patch["translateTargetLang"].(string); ok {
			c.TranslateTargetLang = strings.TrimSpace(v)
		}
		if v, ok := patch["wellnessCoach"].(bool); ok {
			c.WellnessCoach = v
		}
		if v, ok := patch["wellnessIntervalMin"].(float64); ok && v >= 5 && v <= 120 {
			c.WellnessIntervalMin = int(v)
		}
		if v, ok := patch["systemAudioEnabled"].(bool); ok {
			c.SystemAudioEnabled = v
		}
		if v, ok := patch["privacyOnboardingCompleted"].(bool); ok {
			c.PrivacyOnboardingCompleted = v
		}
		if v, ok := patch["confirmAIActions"].(bool); ok {
			c.ConfirmAIActions = v
		}
		if v, ok := patch["privacyPaused"].(bool); ok {
			c.PrivacyPaused = v
		}
		if v, ok := patch["allowCamera"].(bool); ok {
			c.AllowCamera = v
			if !v {
				c.CameraEnabled = false
			}
		}
		if v, ok := patch["allowMicrophone"].(bool); ok {
			c.AllowMicrophone = v
			if !v {
				c.MicEnabled = false
			}
		}
		if v, ok := patch["allowScreenCapture"].(bool); ok {
			c.AllowScreenCapture = v
		}
		if v, ok := patch["allowClipboard"].(bool); ok {
			c.AllowClipboard = v
		}
		if v, ok := patch["sensitiveWindowMask"].(bool); ok {
			c.SensitiveWindowMask = v
		}
		if v, ok := patch["opacity"].(float64); ok {
			c.Opacity = int(v)
		}
		if v, ok := patch["autoConnect"].(bool); ok {
			c.AutoConnect = v
		}
		if v, ok := patch["cameraEnabled"].(bool); ok {
			c.CameraEnabled = v
		}
		if v, ok := patch["micEnabled"].(bool); ok {
			c.MicEnabled = v
		}
		if v, ok := patch["proactiveVision"].(bool); ok {
			c.ProactiveVision = v
		}
		if v, ok := patch["continuousScreenWatch"].(bool); ok {
			c.ContinuousScreenWatch = v
		}
		if v, ok := patch["autoMuteMeetings"].(bool); ok {
			c.AutoMuteMeetings = v
		}
		if v, ok := patch["pushToTalk"].(bool); ok {
			c.PushToTalk = v
		}
		if v, ok := patch["wakeWord"].(string); ok {
			c.WakeWord = strings.TrimSpace(v)
		}
		if v, ok := patch["customName"].(string); ok {
			c.CustomName = strings.TrimSpace(v)
		}
		if v, ok := patch["customPrompt"].(string); ok {
			c.CustomPrompt = strings.TrimSpace(v)
		}
		if v, ok := patch["customApprovedApps"].(string); ok {
			c.CustomApprovedApps = strings.TrimSpace(v)
		}
		if v, ok := patch["cameraDeviceId"].(string); ok {
			c.CameraDeviceID = v
		}
		if v, ok := patch["micDeviceId"].(string); ok {
			c.MicDeviceID = v
		}
		if v, ok := patch["speakerDeviceId"].(string); ok {
			c.SpeakerDeviceID = v
		}
		enforceConsentInvariants(c)
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	cfg := s.store.Get()
	s.syncAutomationAndPrivacyEffects(cfg, patch)
	if s.host != nil {
		if _, ok := patch["alwaysOnTop"]; ok {
			s.host.SetTopMost(cfg.AlwaysOnTop)
		}
		if _, ok := patch["framelessFloating"]; ok {
			s.host.SetFrameless(cfg.FramelessFloating)
		}
		if _, ok := patch["opacity"]; ok {
			s.host.SetOpacity(cfg.Opacity)
		}
		if _, ok := patch["windowMode"]; ok {
			s.host.SetMode(cfg.WindowMode)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"config":           cfg,
		"hasApiKey":        cfg.APIKey != "",
		"emergencyStopped": s.IsEmergencyStopped(),
	})
}

func validateConsentPatch(cur AppConfig, patch map[string]any) string {
	effPaused := cur.PrivacyPaused
	if v, ok := patch["privacyPaused"].(bool); ok {
		effPaused = v
	}
	effAllowScreen := cur.AllowScreenCapture
	if v, ok := patch["allowScreenCapture"].(bool); ok {
		effAllowScreen = v
	}
	effAllowClip := cur.AllowClipboard
	if v, ok := patch["allowClipboard"].(bool); ok {
		effAllowClip = v
	}
	effScreenConsent := cur.ScreenMonitorConsent
	if v, ok := patch["screenMonitorConsent"].(bool); ok {
		effScreenConsent = v
	}
	effClipConsent := cur.ClipboardMonitorConsent
	if v, ok := patch["clipboardMonitorConsent"].(bool); ok {
		effClipConsent = v
	}
	effAutoConsent := cur.AutomationConsent
	if v, ok := patch["automationConsent"].(bool); ok {
		effAutoConsent = v
	}

	if v, ok := patch["continuousScreenWatch"].(bool); ok && v {
		if effPaused || !effAllowScreen {
			return "Screen capture is disabled by Privacy Controls."
		}
		if !effScreenConsent {
			return "Explicit user consent is required before enabling continuous screen monitoring."
		}
	}
	if v, ok := patch["smartClipboard"].(bool); ok && v {
		if effPaused || !effAllowClip {
			return "Clipboard monitoring is disabled by Privacy Controls."
		}
		if !effClipConsent {
			return "Explicit user consent is required before enabling clipboard monitoring."
		}
	}
	if v, ok := patch["allowUIControl"].(bool); ok && v {
		if effPaused {
			return "Desktop automation cannot be enabled while Privacy Pause is active."
		}
		if !effAutoConsent {
			return "Explicit desktop automation permission is required before enabling UI control."
		}
	}
	return ""
}

func enforceConsentInvariants(c *AppConfig) {
	if c.PrivacyPaused || !c.AllowScreenCapture || !c.ScreenMonitorConsent {
		c.ContinuousScreenWatch = false
	}
	if !c.AllowClipboard || !c.ClipboardMonitorConsent {
		c.SmartClipboard = false
	}
	if c.PrivacyPaused || !c.AutomationConsent {
		c.AllowUIControl = false
	}
}

func (s *Server) syncAutomationAndPrivacyEffects(cfg AppConfig, patch map[string]any) {
	if syncer, ok := s.host.(WebViewPermissionSyncer); ok {
		syncer.SyncWebViewPermissions(cfg)
	}
	if cfg.PrivacyPaused {
		s.workflows.StopReplay()
		s.workflows.CancelLearning()
		if s.host != nil {
			s.host.EmergencyStopAutomation()
			s.host.ClearCanvasGuide()
			s.host.UpdateSubtitleOverlay(false, "", "")
		}
		return
	}
	if !cfg.AllowScreenCapture {
		s.workflows.CancelLearning()
	}
	if v, ok := patch["allowUIControl"].(bool); ok {
		if v && cfg.AllowUIControl && cfg.AutomationConsent {
			s.stateMu.Lock()
			s.emergencyStopped = false
			s.stateMu.Unlock()
			if s.host != nil {
				s.host.ResetAutomationAbort()
			}
		} else if !v {
			s.workflows.StopReplay()
			if s.host != nil {
				s.host.EmergencyStopAutomation()
			}
		}
	}
	if v, ok := patch["automationConsent"].(bool); ok && !v {
		s.workflows.StopReplay()
		if s.host != nil {
			s.host.EmergencyStopAutomation()
		}
	}
}

func (s *Server) beginScreenCapture() func() {
	s.stateMu.Lock()
	s.activeScreenCaptures++
	s.lastScreenCapture = time.Now()
	s.stateMu.Unlock()
	return func() {
		s.stateMu.Lock()
		if s.activeScreenCaptures > 0 {
			s.activeScreenCaptures--
		}
		s.lastScreenCapture = time.Now()
		s.stateMu.Unlock()
	}
}

func (s *Server) screenCaptureActive(cfg AppConfig) bool {
	if cfg.PrivacyPaused || !cfg.AllowScreenCapture {
		return false
	}
	if cfg.ContinuousScreenWatch && cfg.ScreenMonitorConsent {
		return true
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.activeScreenCaptures > 0 {
		return true
	}
	return !s.lastScreenCapture.IsZero() && time.Since(s.lastScreenCapture) < 3*time.Second
}

func (s *Server) IsEmergencyStopped() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.emergencyStopped
}

// TriggerEmergencyStop immediately halts all running automation, cancels
// replays and step recording, clears screen guides, and disables AllowUIControl.
func (s *Server) TriggerEmergencyStop() AppConfig {
	s.stateMu.Lock()
	s.emergencyStopped = true
	s.lastEmergencyStop = time.Now()
	s.stateMu.Unlock()

	s.workflows.StopReplay()
	s.workflows.CancelLearning()
	if s.host != nil {
		s.host.EmergencyStopAutomation()
		s.host.ClearCanvasGuide()
	}
	_ = s.store.Update(func(c *AppConfig) {
		c.AllowUIControl = false
	})
	s.audit.Record("automation", "emergency_stop", "all_automation", "stopped", "global emergency stop triggered", true)
	return s.store.Get()
}

func (s *Server) handleAuditLog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"entries": s.audit.Recent(limit),
	})
}

func (s *Server) handleEmergencyStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cfg := s.TriggerEmergencyStop()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"emergencyStopped": true,
		"allowUIControl":   cfg.AllowUIControl,
		"config":           cfg,
	})
}

func (s *Server) checkAutomationPermission() (bool, string) {
	if s.IsEmergencyStopped() {
		return false, "Desktop automation was halted by Emergency Stop. Re-enable Automation Permission in Privacy & Permissions to resume."
	}
	cfg := s.store.Get()
	if cfg.PrivacyPaused {
		return false, "Desktop automation is blocked while Privacy Pause is active."
	}
	if !cfg.AllowUIControl || !cfg.AutomationConsent {
		return false, "Desktop automation is OFF for safety. Grant explicit Automation Permission in Studio → Desktop & Privacy first."
	}
	return true, ""
}

func parseNeverWatchPatch(val any) ([]string, bool) {
	switch v := val.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return NormalizeNeverWatchApps(out), true
	case []string:
		return NormalizeNeverWatchApps(v), true
	case string:
		parts := strings.Split(v, ",")
		return NormalizeNeverWatchApps(parts), true
	default:
		return nil, false
	}
}

func (s *Server) checkScreenPrivacy() (bool, string) {
	cfg := s.store.Get()
	if cfg.PrivacyPaused {
		return false, "Privacy Pause is ON — resume privacy controls to allow screen vision."
	}
	if !cfg.AllowScreenCapture {
		return false, "Screen capture is disabled in Privacy Controls (Studio → Desktop)."
	}
	if s.host != nil {
		if sensitive, label := IsSensitiveWindowWithCustom(s.host.GetActiveAppName(), s.host.GetActiveWindow(), cfg.NeverWatchApps, cfg.SensitiveWindowMask); sensitive {
			return false, fmt.Sprintf("Screen capture automatically masked while %s is active.", label)
		}
	}
	return true, ""
}

func (s *Server) handlePrivacy(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		cfg := s.store.Get()
		sensitive, label := false, ""
		if s.host != nil {
			sensitive, label = IsSensitiveWindowWithCustom(s.host.GetActiveAppName(), s.host.GetActiveWindow(), cfg.NeverWatchApps, cfg.SensitiveWindowMask)
		}
		neverWatch := cfg.NeverWatchApps
		if neverWatch == nil {
			neverWatch = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                         true,
			"privacyOnboardingCompleted": cfg.PrivacyOnboardingCompleted,
			"confirmAIActions":           cfg.ConfirmAIActions,
			"autoConnect":                cfg.AutoConnect,
			"cameraEnabled":              cfg.CameraEnabled,
			"micEnabled":                 cfg.MicEnabled,
			"privacyPaused":              cfg.PrivacyPaused,
			"allowCamera":                cfg.AllowCamera,
			"allowMicrophone":            cfg.AllowMicrophone,
			"allowScreenCapture":         cfg.AllowScreenCapture,
			"allowClipboard":             cfg.AllowClipboard,
			"sensitiveWindowMask":        cfg.SensitiveWindowMask,
			"neverWatchApps":             neverWatch,
			"screenMonitorConsent":       cfg.ScreenMonitorConsent,
			"clipboardMonitorConsent":    cfg.ClipboardMonitorConsent,
			"automationConsent":          cfg.AutomationConsent,
			"allowUIControl":             cfg.AllowUIControl,
			"continuousScreenWatch":      cfg.ContinuousScreenWatch,
			"smartClipboard":             cfg.SmartClipboard,
			"screenCaptureActive":        s.screenCaptureActive(cfg),
			"emergencyStopped":           s.IsEmergencyStopped(),
			"sensitiveActive":            sensitive,
			"sensitiveApp":               label,
		})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var patch map[string]any
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if errMsg := validateConsentPatch(s.store.Get(), patch); errMsg != "" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": errMsg, "consentRequired": true})
		return
	}
	neverWatchUpdated := false
	if err := s.store.Update(func(c *AppConfig) {
		if v, ok := patch["privacyOnboardingCompleted"].(bool); ok {
			c.PrivacyOnboardingCompleted = v
		}
		if v, ok := patch["confirmAIActions"].(bool); ok {
			c.ConfirmAIActions = v
		}
		if v, ok := patch["autoConnect"].(bool); ok {
			c.AutoConnect = v
		}
		if v, ok := patch["cameraEnabled"].(bool); ok {
			c.CameraEnabled = v
		}
		if v, ok := patch["micEnabled"].(bool); ok {
			c.MicEnabled = v
		}
		if v, ok := patch["privacyPaused"].(bool); ok {
			c.PrivacyPaused = v
		}
		if v, ok := patch["allowCamera"].(bool); ok {
			c.AllowCamera = v
			if !v {
				c.CameraEnabled = false
			}
		}
		if v, ok := patch["allowMicrophone"].(bool); ok {
			c.AllowMicrophone = v
			if !v {
				c.MicEnabled = false
			}
		}
		if v, ok := patch["allowScreenCapture"].(bool); ok {
			c.AllowScreenCapture = v
		}
		if v, ok := patch["allowClipboard"].(bool); ok {
			c.AllowClipboard = v
		}
		if v, ok := patch["sensitiveWindowMask"].(bool); ok {
			c.SensitiveWindowMask = v
		}
		if rawList, exists := patch["neverWatchApps"]; exists {
			if parsed, ok := parseNeverWatchPatch(rawList); ok {
				c.NeverWatchApps = parsed
				neverWatchUpdated = true
			}
		}
		if v, ok := patch["screenMonitorConsent"].(bool); ok {
			c.ScreenMonitorConsent = v
		}
		if v, ok := patch["clipboardMonitorConsent"].(bool); ok {
			c.ClipboardMonitorConsent = v
		}
		if v, ok := patch["automationConsent"].(bool); ok {
			c.AutomationConsent = v
		}
		if v, ok := patch["continuousScreenWatch"].(bool); ok {
			c.ContinuousScreenWatch = v
		}
		if v, ok := patch["smartClipboard"].(bool); ok {
			c.SmartClipboard = v
		}
		if v, ok := patch["allowUIControl"].(bool); ok {
			c.AllowUIControl = v
		}
		enforceConsentInvariants(c)
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg := s.store.Get()
	if neverWatchUpdated {
		s.audit.Record("privacy", "never_watch_apps", fmt.Sprintf("count:%d", len(cfg.NeverWatchApps)), "allowed", "", true)
	}
	s.syncAutomationAndPrivacyEffects(cfg, patch)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"config":           cfg,
		"emergencyStopped": s.IsEmergencyStopped(),
	})
}

func sanitizeAvatarDisplayName(raw string) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(raw) {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= 64 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func (s *Server) handleAvatarUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	// Defensively enforce the strict request body cap even if invoked without middleware.
	r.Body = http.MaxBytesReader(w, r.Body, MaxAvatarRequestBodyBytes)

	var (
		displayName string
		saveErr     error
	)

	contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(MaxAvatarUploadBytes); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": ErrAvatarTooLarge.Error()})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart avatar upload"})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		// Never trust user-provided filenames or MIME declarations from multipart headers.
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing avatar file"})
			return
		}
		defer file.Close()

		raw, err := io.ReadAll(io.LimitReader(file, MaxAvatarUploadBytes+1))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": ErrAvatarTooLarge.Error()})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read uploaded avatar"})
			return
		}
		if len(raw) > MaxAvatarUploadBytes {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": ErrAvatarTooLarge.Error()})
			return
		}
		saveErr = s.store.SaveCustomAvatarBytes(raw)
		displayName = sanitizeAvatarDisplayName(r.FormValue("name"))
	} else {
		var req struct {
			DataURL string `json:"dataUrl"`
			Name    string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": ErrAvatarTooLarge.Error()})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid upload"})
			return
		}
		saveErr = s.store.SaveCustomAvatar(req.DataURL)
		displayName = sanitizeAvatarDisplayName(req.Name)
	}

	if saveErr != nil {
		status := http.StatusBadRequest
		if errors.Is(saveErr, ErrAvatarTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		writeJSON(w, status, map[string]string{"error": saveErr.Error()})
		return
	}
	if displayName != "" {
		if err := s.store.Update(func(c *AppConfig) {
			c.CustomName = displayName
		}); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "avatar": "/assets/custom-avatar.jpg"})
}

func (s *Server) handleTestKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		APIKey string `json:"apiKey"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	key := strings.TrimSpace(req.APIKey)
	if key == "" {
		key = s.store.Get().APIKey
	}
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Please enter a Gemini API key."})
		return
	}

	status, _, err := DoGeminiJSONWithContext(r.Context(), s.http, s.ai, "test_key", http.MethodGet, s.geminiURL("/v1beta/models?pageSize=1"), key, nil, 2)
	if err != nil {
		code := http.StatusUnauthorized
		if status == 0 || status >= 500 {
			code = http.StatusBadGateway
		}
		writeJSON(w, code, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// buildDesktopContextSection creates a privacy-safe live snapshot of current date/time,
// active desktop app (omitted if Privacy Pause or Sensitive Window Masking applies),
// matching learned workflows, upcoming reminders, and recent note titles.
func (s *Server) buildDesktopContextSection(cfg AppConfig) (string, string) {
	var sb strings.Builder
	var queryParts []string

	now := time.Now()
	sb.WriteString("\n\nCurrent Desktop Context (live snapshot at session start):\n")
	sb.WriteString(fmt.Sprintf("- Local time: %s\n", now.Format("Monday, Jan 2, 2006 3:04 PM MST")))

	if s.host != nil && !cfg.PrivacyPaused {
		appName := strings.TrimSpace(s.host.GetActiveAppName())
		winTitle := strings.TrimSpace(s.host.GetActiveWindow())
		sensitive, _ := IsSensitiveWindowWithCustom(appName, winTitle, cfg.NeverWatchApps, cfg.SensitiveWindowMask)
		if sensitive {
			sb.WriteString("- Active window: [masked for privacy]\n")
		} else if appName != "" || winTitle != "" {
			cleanApp := sanitizeAuditText(appName, 48)
			cleanWin := sanitizeAuditText(winTitle, 120)
			if cleanApp != "" {
				queryParts = append(queryParts, cleanApp)
			}
			if cleanWin != "" {
				queryParts = append(queryParts, cleanWin)
			}
			if cleanApp != "" && cleanWin != "" {
				sb.WriteString(fmt.Sprintf("- Active app: %s (%s)\n", cleanApp, cleanWin))
			} else if cleanWin != "" {
				sb.WriteString(fmt.Sprintf("- Active window: %s\n", cleanWin))
			} else {
				sb.WriteString(fmt.Sprintf("- Active app: %s\n", cleanApp))
			}
			if s.workflows != nil {
				matched := s.workflows.MatchForApp(cleanApp, cleanWin)
				if len(matched) > 0 {
					var titles []string
					for i, wf := range matched {
						if i >= 3 {
							break
						}
						titles = append(titles, wf.Title)
					}
					sb.WriteString(fmt.Sprintf("- Matching learned workflows for this app: %s\n", strings.Join(titles, ", ")))
				}
			}
		}
	}

	if s.assistant != nil {
		if rems := s.assistant.ListReminders(); len(rems) > 0 {
			limit := min(3, len(rems))
			var items []string
			for i := 0; i < limit; i++ {
				items = append(items, sanitizeAuditText(rems[i].Message, 80))
				queryParts = append(queryParts, rems[i].Message)
			}
			sb.WriteString(fmt.Sprintf("- Upcoming reminders: %s\n", strings.Join(items, "; ")))
		}
		if notes := s.assistant.ListNotes(); len(notes) > 0 {
			limit := min(3, len(notes))
			var titles []string
			for i := 0; i < limit; i++ {
				titles = append(titles, sanitizeAuditText(notes[i].Title, 60))
			}
			sb.WriteString(fmt.Sprintf("- Recent voice notes: %s\n", strings.Join(titles, ", ")))
		}
		for _, turn := range s.assistant.RecentTurns(4) {
			queryParts = append(queryParts, turn.Text)
		}
	}

	return sb.String(), strings.Join(queryParts, " ")
}

func (s *Server) resolvePersona(cfg AppConfig) (string, string) {
	voice := cfg.Voice
	if voice == "" {
		voice = "Fola"
	}
	prompt := builtinAdvisors[0].Prompt
	for _, a := range builtinAdvisors {
		if a.ID == cfg.AdvisorID {
			prompt = a.Prompt
			break
		}
	}
	if cfg.AdvisorID == "custom" {
		name := cfg.CustomName
		if name == "" {
			name = "Lavisto"
		}
		prompt = fmt.Sprintf("You are %s, the user's real-photo AI desktop companion living inside their Windows desktop. You can see the user continuously through their webcam and talk with them in real time. Be warm, natural, perceptive, and concise. Automatically reply in whatever language the user speaks.", name)
	}
	if cfg.CustomPrompt != "" {
		prompt += "\n\nAdditional user instructions:\n" + cfg.CustomPrompt
	}
	if cfg.WakeWord != "" {
		prompt += fmt.Sprintf("\n\nWake-word mode is active: Only respond when the user addresses you by saying '%s', or directly follows up within a few seconds of your reply, or triggers a reminder/button. Stay silent during unrelated background speech or TV.", cfg.WakeWord)
	}
	prompt += BuildCameraVisionGuidance(cfg.ProactiveVision)
	prompt += BuildMultilingualGuidance(cfg.Language, cfg.TranslateTargetLang)

	desktopCtx, ctxQuery := s.buildDesktopContextSection(cfg)
	prompt += desktopCtx
	prompt += s.assistant.FormatMemoriesForContext(ctxQuery, maxPromptMemories)
	prompt += s.assistant.FormatRecentConversationForPrompt(8)
	prompt += s.workflows.FormatWorkflowsForPrompt()
	prompt += "\n\nWindows Copilot, Visual App Coach & Paint Teacher Superpowers: You are Lavisto, the user's primary Windows desktop AI agent. When the user opens Microsoft Paint (mspaint) or any creative/desktop app and wants you to show them how to paint or use it: (1) use capture_desktop_screen to see their canvas & toolbar, (2) use point_at_ui_element to shine a pulsing golden spotlight ring over the exact Brush, Color, Fill, or tool button they should click, (3) use draw_canvas_guide(subject=...) to project glowing click-through dashed tracing lines directly onto their Paint canvas so they can trace and paint right over your guide! (4) Use generate_reference_image(prompt=...) if they ask for a reference painting/picture/wallpaper to pin beside Paint or open in Paint. (5) Use snip_region_to_ask if they want to drag a box over part of their screen to zoom in and ask about it. (6) Use run_desktop_routine(name=...) for 'Paint Mode', 'Work Mode', 'Chill Mode', or custom routines. (7) Use search_local_files and read_local_file to find & summarize PDFs, docs, or images in Documents, Downloads, or Desktop. (8) Use type_into_active_app to dictate Unicode text into any active app (requires Allow UI Control ON — otherwise offer copy_to_clipboard). You also support trigger_daily_briefing, Follow-Me App Learning (start_learning_app / stop_learning_app), windows_system_control, media, clipboard, apps, memory, reminders, and notes. If you receive [WELLNESS & POSTURE CHECK], glance at the user's live webcam kindly and give a warm 1-sentence reminder for posture, resting their eyes (20-20-20 rule), and drinking water. If you receive [SCREEN SNIP CAPTURED], examine the zoomed-in cropped image just sent and explain, solve, or translate it immediately. If you receive [DROPPED FILE ANALYZED], summarize warmly in 2-3 sentences and invite questions. If you receive [DAILY MORNING BRIEFING], deliver a crisp 30-45s spoken briefing using google_search plus their memories/reminders. If you receive [APP OPENED], greet warmly in 1 short sentence offering to teach them on screen. If you receive [REMINDER DUE NOW], speak it aloud immediately."
	return prompt, voice
}

func (s *Server) handleLiveSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cfg := s.store.Get()
	if cfg.APIKey == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Gemini API key not configured yet."})
		return
	}
	if q, qErr := s.usage.CheckQuota(cfg, "live_session"); qErr != nil {
		writeJSON(w, http.StatusPaymentRequired, map[string]any{
			"error":         qErr.Error(),
			"quotaExceeded": true,
			"quota":         q,
			"plan":          ResolvePlanEntitlements(cfg),
		})
		return
	}

	systemPrompt, voice := s.resolvePersona(cfg)
	speechLang, _, _ := NormalizeLanguageConfig(cfg.Language)

	genCfg := map[string]any{
		"thinking_level": "minimal",
		"speech_config": []map[string]any{
			{
				"voice":    voice,
				"language": speechLang,
			},
		},
	}
	if sens := NormalizeVoiceSensitivity(cfg.VoiceSensitivity); sens == "high" || sens == "low" {
		genCfg["audio_config"] = map[string]any{
			"start_of_speech_sensitivity": sens,
		}
	}
	if cfg.ProactiveVision {
		genCfg["proactivity_config"] = map[string]any{
			"proactive_video": true,
		}
	}

	tools := []map[string]any{
		{"type": "google_search"},
		{
			"type":        "function",
			"name":        "get_active_window",
			"description": "Returns the title of the window/application currently in focus on the user's Windows desktop.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"type":        "function",
			"name":        "capture_desktop_screen",
			"description": "Captures a fresh screenshot of the user's Windows desktop and sends it into your live visual stream so you can see what is on their screen.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"type":        "function",
			"name":        "read_clipboard",
			"description": "Reads the current text on the user's Windows clipboard so you can summarize, translate, explain, or reply to it.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"type":        "function",
			"name":        "copy_to_clipboard",
			"description": "Copies text directly to the user's Windows clipboard.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{"type": "string", "description": "The text to copy to the clipboard"},
				},
				"required": []string{"text"},
			},
		},
		{
			"type":        "function",
			"name":        "open_url_or_app",
			"description": "Opens a web URL (https://...), Windows folder (documents, downloads, desktop, notes_folder), or approved desktop app (notepad, calc, explorer, mspaint, chrome, msedge, code, spotify, winword, excel, discord, settings).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": map[string]any{"type": "string", "description": "URL, folder keyword, or app name"},
				},
				"required": []string{"target"},
			},
		},
		{
			"type":        "function",
			"name":        "media_control",
			"description": "Controls Windows system media playback and audio volume.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "One of: play_pause, next_track, prev_track, volume_up, volume_down, volume_mute",
					},
				},
				"required": []string{"action"},
			},
		},
		{
			"type":        "function",
			"name":        "windows_system_control",
			"description": "Controls Windows OS settings and actions like Dark/Light mode, snapping windows, locking the screen, opening Snipping Tool, or opening Wi-Fi/Bluetooth/Display/Sound/Windows Update settings.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "One of: dark_mode, light_mode, lock_screen, show_desktop, snap_left, snap_right, quick_settings, notifications, snip_screenshot, open_wifi, open_bluetooth, open_display, open_sound, open_windows_update, open_copilot_key_settings",
					},
				},
				"required": []string{"action"},
			},
		},
		{
			"type":        "function",
			"name":        "remember_fact",
			"description": "Saves an important personal fact, preference, name, or ongoing project into Living Memory so you remember it across future days.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"fact":     map[string]any{"type": "string", "description": "Concise fact to remember about the user"},
					"category": map[string]any{"type": "string", "description": "Category such as profile, preference, project, or routine"},
				},
				"required": []string{"fact"},
			},
		},
		{
			"type":        "function",
			"name":        "forget_fact",
			"description": "Removes saved memories matching a keyword when the user asks you to forget something.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Keyword to match memories to delete"},
				},
				"required": []string{"query"},
			},
		},
		{
			"type":        "function",
			"name":        "set_reminder",
			"description": "Schedules a spoken reminder or focus timer after the given number of minutes.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"message": map[string]any{"type": "string", "description": "What to remind the user about"},
					"minutes": map[string]any{"type": "number", "description": "Delay in minutes (e.g., 0.5, 10, 25, 60)"},
				},
				"required": []string{"message", "minutes"},
			},
		},
		{
			"type":        "function",
			"name":        "save_note",
			"description": "Saves a voice note, meeting summary, or task list as a Markdown file in the user's Documents/Lavisto Notes folder.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":    map[string]any{"type": "string", "description": "Short title for the note"},
					"content":  map[string]any{"type": "string", "description": "Body of the note in plain text or Markdown"},
					"category": map[string]any{"type": "string", "description": "note, task, or idea"},
				},
				"required": []string{"title", "content"},
			},
		},
		{
			"type":        "function",
			"name":        "start_learning_app",
			"description": "Starts Follow-Me Learning Mode so Lavisto watches the user's clicks, shortcuts, and screens in any Windows app to learn how they use it.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"goal": map[string]any{"type": "string", "description": "Optional goal or task name the user is demonstrating"},
				},
			},
		},
		{
			"type":        "function",
			"name":        "stop_learning_app",
			"description": "Stops Follow-Me Learning Mode, visually analyzes the recorded steps, and saves a reusable learned workflow for that app.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title": map[string]any{"type": "string", "description": "Optional name for the saved workflow"},
				},
			},
		},
		{
			"type":        "function",
			"name":        "list_learned_workflows",
			"description": "Lists saved workflows Lavisto has previously learned for the current app or all apps.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"app_name": map[string]any{"type": "string", "description": "Optional app name filter"},
				},
			},
		},
		{
			"type":        "function",
			"name":        "replay_learned_workflow",
			"description": "Replays a previously learned app workflow by executing its recorded clicks and shortcuts (only works if the user enabled Allow UI Control).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workflow_id": map[string]any{"type": "string", "description": "The ID of the learned workflow to replay"},
				},
				"required": []string{"workflow_id"},
			},
		},
		{
			"type":        "function",
			"name":        "point_at_ui_element",
			"description": "Visually finds any button, menu, or UI element on the user's current Windows screen and shines a pulsing golden spotlight ring right over it to show them where to click.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"description": map[string]any{"type": "string", "description": "Clear visual description of the button or element (e.g., 'Export button in top right', 'File menu')"},
				},
				"required": []string{"description"},
			},
		},
		{
			"type":        "function",
			"name":        "click_ui_element",
			"description": "Visually finds a button or UI element on the user's screen by name and clicks it for them (only works if Allow UI Control is enabled).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"description":  map[string]any{"type": "string", "description": "Clear visual description of the button or element to click"},
					"double_click": map[string]any{"type": "boolean", "description": "Set true to double-click instead of single-click"},
				},
				"required": []string{"description"},
			},
		},
		{
			"type":        "function",
			"name":        "draw_canvas_guide",
			"description": "Analyzes the user's open Microsoft Paint or drawing app canvas and projects glowing click-through tracing guide lines directly onto their canvas so they can paint right over them step by step.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"subject":      map[string]any{"type": "string", "description": "What to teach them to draw/paint (e.g., 'sunset over mountains', 'cute cat face', 'rose flower', 'house and tree')"},
					"duration_sec": map[string]any{"type": "number", "description": "How many seconds to keep the tracing guide visible (default 90, max 180)"},
				},
				"required": []string{"subject"},
			},
		},
		{
			"type":        "function",
			"name":        "clear_canvas_guide",
			"description": "Clears the glowing click-through tracing guide overlay from the user's screen.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"type":        "function",
			"name":        "paint_demo_stroke",
			"description": "Demonstrates a smooth brush stroke directly on the user's Paint canvas along normalized screen points (0.0..1.0). Only works if Allow UI Control is enabled; user can press ESC anytime.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"points": map[string]any{
						"type":        "array",
						"description": "Ordered list of {x, y} points (0.0..1.0) inside the Paint canvas",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"x": map[string]any{"type": "number"},
								"y": map[string]any{"type": "number"},
							},
						},
					},
				},
				"required": []string{"points"},
			},
		},
		{
			"type":        "function",
			"name":        "type_into_active_app",
			"description": "Types dictated text (English, Persian, Arabic, any Unicode) directly into the user's active Windows app (Word, Notepad, Gmail, WhatsApp, VS Code, etc.). Requires Allow UI Control ON; user can press ESC anytime to stop.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text":        map[string]any{"type": "string", "description": "The exact text to type into the active app"},
					"press_enter": map[string]any{"type": "boolean", "description": "Set true to press Enter at the end (e.g. to send a chat message or newline)"},
				},
				"required": []string{"text"},
			},
		},
		{
			"type":        "function",
			"name":        "trigger_daily_briefing",
			"description": "Gathers the user's configured briefing topics, Living Memories, active Reminders, and recent Voice Notes so you can deliver a warm, spoken Daily Morning Briefing.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"type":        "function",
			"name":        "snip_region_to_ask",
			"description": "Opens Lavisto's interactive screen region snip tool so the user can drag a box over any part of their screen (math problem, error message, text, or chart) and send that zoomed-in crop directly to your visual stream.",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"type":        "function",
			"name":        "generate_reference_image",
			"description": "Generates a crisp visual reference image or art illustration (great for Paint Coach reference, thumbnails, or wallpapers), saves it to Pictures/Lavisto Art, and pins it inside Lavisto's floating Reference Card.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":        map[string]any{"type": "string", "description": "Detailed description of the art reference or image to generate"},
					"open_in_paint": map[string]any{"type": "boolean", "description": "Set true to also open the generated image in Microsoft Paint"},
				},
				"required": []string{"prompt"},
			},
		},
		{
			"type":        "function",
			"name":        "run_desktop_routine",
			"description": "Executes a 1-command Windows desktop routine/macro such as 'Paint Mode', 'Work Mode', 'Chill Mode', or any custom routine the user saved.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Routine name or ID (e.g., 'Paint Mode', 'Work Mode', 'Chill Mode')"},
				},
				"required": []string{"name"},
			},
		},
		{
			"type":        "function",
			"name":        "search_local_files",
			"description": "Searches the user's local Documents, Downloads, Desktop, and Pictures/Lavisto Art folders for files matching a keyword or extension (e.g. pdf, jpg, docx).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":     map[string]any{"type": "string", "description": "Filename keyword to search for (leave empty to list most recent files)"},
					"extension": map[string]any{"type": "string", "description": "Optional file extension filter like pdf, png, jpg, txt, docx"},
				},
			},
		},
		{
			"type":        "function",
			"name":        "read_local_file",
			"description": "Reads and summarizes a local PDF, image, code, or text file found in Documents, Downloads, or Desktop so you can explain it and answer questions about it.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":     map[string]any{"type": "string", "description": "Full path of the file returned by search_local_files"},
					"question": map[string]any{"type": "string", "description": "Optional specific question to answer about the file"},
				},
				"required": []string{"path"},
			},
		},
	}

	createBody := map[string]any{
		"model":              "gemini-live-1",
		"store":              false,
		"system_instruction": systemPrompt,
		"tools":              tools,
		"generation_config":  genCfg,
	}

	bodyBytes, _ := json.Marshal(createBody)
	createStatus, createRaw, err := DoGeminiJSONWithContext(r.Context(), s.http, s.ai, "live_session", http.MethodPost, s.geminiURL("/v1beta/interactions"), cfg.APIKey, bodyBytes, 3)
	if err != nil {
		code := createStatus
		if code == 0 {
			code = http.StatusBadGateway
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil || created.ID == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid interaction response from Gemini API"})
		return
	}

	// Request a 6-hour reusable ephemeral token so all-day sessions & sleep/wake reconnects stay seamless
	expiresAt := time.Now().UTC().Add(6 * time.Hour).Format(time.RFC3339)
	tokPayload, _ := json.Marshal(map[string]string{
		"expire_time": expiresAt,
	})
	tokStatus, tokRaw, err := DoGeminiJSONWithContext(
		r.Context(), s.http, s.ai, "live_auth_token", http.MethodPost,
		s.geminiURL(fmt.Sprintf("/v1beta/interactions/%s/auth_tokens", created.ID)),
		cfg.APIKey, tokPayload, 3,
	)
	if err != nil {
		code := tokStatus
		if code == 0 {
			code = http.StatusBadGateway
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}

	var tok struct {
		AuthToken string `json:"auth_token"`
	}
	if err := json.Unmarshal(tokRaw, &tok); err != nil || tok.AuthToken == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Missing auth_token in Gemini response"})
		return
	}

	s.usage.RecordEvent("live_session", 0)

	writeJSON(w, http.StatusOK, map[string]any{
		"interactionId":  created.ID,
		"authToken":      tok.AuthToken,
		"tokenExpiresAt": expiresAt,
		"model":          "gemini-live-1",
	})
}

func isValidInteractionID(id string) bool {
	if len(id) < 3 || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// handleLiveRenew mints a fresh interaction-scoped ephemeral token for an existing active
// Gemini Live interaction so WebRTC maintenance reconnects preserve server-side session state.
func (s *Server) handleLiveRenew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cfg := s.store.Get()
	if cfg.APIKey == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Gemini API key not configured yet."})
		return
	}
	var req struct {
		InteractionID string `json:"interactionId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	id := strings.TrimSpace(req.InteractionID)
	if !isValidInteractionID(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid interactionId is required"})
		return
	}

	expiresAt := time.Now().UTC().Add(6 * time.Hour).Format(time.RFC3339)
	tokPayload, _ := json.Marshal(map[string]string{
		"expire_time": expiresAt,
	})
	tokStatus, tokRaw, err := DoGeminiJSONWithContext(
		r.Context(), s.http, s.ai, "live_auth_token", http.MethodPost,
		s.geminiURL(fmt.Sprintf("/v1beta/interactions/%s/auth_tokens", id)),
		cfg.APIKey, tokPayload, 2,
	)
	if err != nil {
		code := tokStatus
		if code == 0 {
			code = http.StatusBadGateway
		}
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	var tok struct {
		AuthToken string `json:"auth_token"`
	}
	if err := json.Unmarshal(tokRaw, &tok); err != nil || tok.AuthToken == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Missing auth_token in Gemini response"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"interactionId":  id,
		"authToken":      tok.AuthToken,
		"tokenExpiresAt": expiresAt,
	})
}

func (s *Server) handleConversation(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit := 16
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= maxConversationTurns {
				limit = n
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"items": s.assistant.RecentTurns(limit),
		})
	case http.MethodPost:
		cfg := s.store.Get()
		if cfg.PrivacyPaused {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Privacy Pause is ON — conversation logging paused."})
			return
		}
		var req struct {
			Source    string `json:"source"`
			Text      string `json:"text"`
			ActiveApp string `json:"activeApp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err, "invalid JSON")
			return
		}
		activeApp := strings.TrimSpace(req.ActiveApp)
		if activeApp == "" && s.host != nil {
			app := s.host.GetActiveAppName()
			win := s.host.GetActiveWindow()
			if sensitive, _ := IsSensitiveWindowWithCustom(app, win, cfg.NeverWatchApps, cfg.SensitiveWindowMask); !sensitive {
				activeApp = app
			}
		}
		if activeApp != "" {
			if sensitive, _ := IsSensitiveWindowWithCustom(activeApp, activeApp, cfg.NeverWatchApps, cfg.SensitiveWindowMask); sensitive {
				activeApp = ""
			}
		}
		turn, added := s.assistant.RecordTurn(req.Source, req.Text, activeApp)
		if turn.Text == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "source (user|model) and non-empty text are required"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": added, "turn": turn})
	case http.MethodDelete:
		s.assistant.ClearConversation()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleActiveWindow(w http.ResponseWriter, r *http.Request) {
	title := ""
	if s.host != nil {
		cfg := s.store.Get()
		rawTitle := s.host.GetActiveWindow()
		rawApp := s.host.GetActiveAppName()
		if sensitive, _ := IsSensitiveWindowWithCustom(rawApp, rawTitle, cfg.NeverWatchApps, cfg.SensitiveWindowMask); sensitive {
			title = "[Private Window]"
		} else {
			title = rawTitle
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"title": title})
}

func clipboardContentHash(trimmed string) string {
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:16])
}

func (s *Server) taintClipboardHashLocked(h string) {
	if h == "" {
		return
	}
	if s.taintedClipHashes == nil {
		s.taintedClipHashes = make(map[string]time.Time)
	}
	now := time.Now()
	s.taintedClipHashes[h] = now
	if len(s.taintedClipHashes) > 64 {
		cutoff := now.Add(-30 * time.Minute)
		for k, ts := range s.taintedClipHashes {
			if ts.Before(cutoff) {
				delete(s.taintedClipHashes, k)
			}
		}
	}
}

func (s *Server) isClipboardHashTaintedLocked(h string) bool {
	if h == "" || s.taintedClipHashes == nil {
		return false
	}
	ts, ok := s.taintedClipHashes[h]
	if !ok {
		return false
	}
	if time.Since(ts) > 2*time.Hour {
		delete(s.taintedClipHashes, h)
		return false
	}
	return true
}

// captureRedactedMonitorJPEG captures the active monitor and blurs/frosts ANY visible
// sensitive or Never-Watch windows directly inside the JPEG pixels (even when not focused).
// Strictly fails closed if a private/Never-Watch window is visible and redaction errors.
func (s *Server) captureRedactedMonitorJPEG() (b64 string, bounds ScreenBounds, redacted []string, err error) {
	if s.host == nil {
		return "", ScreenBounds{}, nil, errors.New("desktop host unavailable")
	}
	b64, bounds, err = s.host.CaptureActiveMonitorJPEG()
	if err != nil || b64 == "" {
		return b64, bounds, nil, err
	}
	lister, ok := s.host.(VisibleWindowLister)
	if !ok {
		return b64, bounds, nil, nil
	}
	wins := lister.ListVisibleWindows()
	cfg := s.store.Get()
	if !HasVisibleSensitiveWindow(bounds, wins, cfg.NeverWatchApps, cfg.SensitiveWindowMask) {
		return b64, bounds, nil, nil
	}
	raw, decErr := base64.StdEncoding.DecodeString(b64)
	if decErr != nil {
		return "", bounds, nil, fmt.Errorf("screenshot blocked: failed decoding image for private-window redaction: %w", decErr)
	}
	redactedBytes, labels, redErr := RedactSensitiveRegionsInJPEG(raw, bounds, wins, cfg.NeverWatchApps, cfg.SensitiveWindowMask)
	if redErr != nil || len(redactedBytes) == 0 {
		return "", bounds, nil, fmt.Errorf("screenshot blocked: failed blurring private windows: %w", redErr)
	}
	return base64.StdEncoding.EncodeToString(redactedBytes), bounds, labels, nil
}

func (s *Server) handleDesktopStatus(w http.ResponseWriter, r *http.Request) {
	title := ""
	appName := ""
	inMeeting := false
	meetingApp := ""
	clipboardChanged := false
	clipboardPreview := ""
	clipboardLen := 0
	sensitiveActive := false
	sensitiveApp := ""

	cfg := s.store.Get()
	if s.host != nil {
		title = s.host.GetActiveWindow()
		appName = s.host.GetActiveAppName()
		inMeeting, meetingApp = s.host.IsMeetingActive()
		sensitiveActive, sensitiveApp = IsSensitiveWindowWithCustom(appName, title, cfg.NeverWatchApps, cfg.SensitiveWindowMask)

		// P0 Privacy: If a sensitive/password-manager window is active, silently taint the
		// current clipboard hash (NEVER storing or returning its text) so switching away to
		// another app immediately afterward still blocks Smart Clipboard and AI clipboard tools.
		if sensitiveActive && cfg.AllowClipboard && !cfg.PrivacyPaused {
			if clip, err := s.host.ReadClipboard(); err == nil {
				if trimmed := strings.TrimSpace(clip); trimmed != "" {
					hHex := clipboardContentHash(trimmed)
					s.clipMu.Lock()
					s.clipInit = true
					s.lastClipHash = hHex
					s.taintClipboardHashLocked(hHex)
					s.clipMu.Unlock()
				}
			}
		} else if cfg.SmartClipboard && cfg.AllowClipboard && cfg.ClipboardMonitorConsent && !cfg.PrivacyPaused && !sensitiveActive {
			if clip, err := s.host.ReadClipboard(); err == nil {
				trimmed := strings.TrimSpace(clip)
				if len([]rune(trimmed)) >= 12 && len(trimmed) <= 12000 {
					hHex := clipboardContentHash(trimmed)
					isSecret, _ := LooksLikeCopiedSecret(trimmed)
					s.clipMu.Lock()
					if isSecret {
						s.taintClipboardHashLocked(hHex)
						s.clipInit = true
						s.lastClipHash = hHex
					} else if s.isClipboardHashTaintedLocked(hHex) {
						s.clipInit = true
						s.lastClipHash = hHex
					} else if !s.clipInit {
						s.clipInit = true
						s.lastClipHash = hHex
					} else if hHex != s.lastClipHash {
						s.lastClipHash = hHex
						clipboardChanged = true
						clipboardLen = len([]rune(trimmed))
						prev := strings.ReplaceAll(strings.ReplaceAll(trimmed, "\r", " "), "\n", " ")
						clipboardPreview = TruncateRunes(prev, 90, "...")
					}
					s.clipMu.Unlock()
				}
			}
		}
	}
	publicTitle := title
	publicApp := appName
	var matched []LearnedWorkflow
	if sensitiveActive {
		// Never expose Never-Watch or sensitive window titles/app names to callers or AI tools.
		publicTitle = "[Private Window]"
		publicApp = "Private App"
	} else {
		matched = s.workflows.MatchForApp(appName, title)
	}
	wfStatus := s.workflows.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"activeWindow":          publicTitle,
		"activeApp":             publicApp,
		"inMeeting":             inMeeting,
		"meetingApp":            meetingApp,
		"matchedWorkflows":      matched,
		"learnStatus":           wfStatus,
		"clipboardChanged":      clipboardChanged,
		"clipboardPreview":      clipboardPreview,
		"clipboardLen":          clipboardLen,
		"privacyPaused":         cfg.PrivacyPaused,
		"sensitiveActive":       sensitiveActive,
		"sensitiveApp":          sensitiveApp,
		"screenCaptureActive":   s.screenCaptureActive(cfg),
		"continuousScreenWatch": cfg.ContinuousScreenWatch && cfg.ScreenMonitorConsent && cfg.AllowScreenCapture && !cfg.PrivacyPaused,
		"clipboardMonitoring":   cfg.SmartClipboard && cfg.AllowClipboard && cfg.ClipboardMonitorConsent && !cfg.PrivacyPaused && !sensitiveActive,
		"automationEnabled":     cfg.AllowUIControl && cfg.AutomationConsent && !cfg.PrivacyPaused && !s.IsEmergencyStopped(),
		"automationActive":      wfStatus.Replaying,
		"emergencyStopped":      s.IsEmergencyStopped(),
	})
}

func (s *Server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	if ok, reason := s.checkScreenPrivacy(); !ok {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": reason, "privacyBlocked": true})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	aiInitiated := r.URL.Query().Get("aiInitiated") == "1"
	confirmed := r.URL.Query().Get("confirmed") == "1"
	if aiInitiated && s.store.Get().ConfirmAIActions && !confirmed {
		s.audit.Record("privacy", "ai_screenshot", "screen", "denied", "user confirmation required for AI screenshot", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                "Explicit user confirmation is required before the AI captures your screen.",
			"confirmationRequired": true,
			"action":               "capture_screenshot",
		})
		return
	}
	doneCapture := s.beginScreenCapture()
	defer doneCapture()
	b64, _, redacted, err := s.captureRedactedMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	lastHash := strings.TrimSpace(r.URL.Query().Get("lastHash"))
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	if source == "" {
		if mode == "live" {
			source = "live_screen"
		} else {
			source = "screenshot"
		}
	}

	if mode == "live" {
		fitted, rawLen, hash, fitErr := FitJPEGForDataChannel(b64, MaxLiveDataChannelJPEGBytes)
		if fitErr == nil {
			if lastHash != "" && hash == lastHash {
				writeJSON(w, http.StatusOK, map[string]any{
					"mimeType":        "image/jpeg",
					"unchanged":       true,
					"hash":            hash,
					"redactedWindows": redacted,
				})
				return
			}
			summary := fmt.Sprintf("Desktop screenshot (%d KB)", max(1, rawLen/1024))
			if len(redacted) > 0 {
				summary += fmt.Sprintf(" · blurred %d private window(s)", len(redacted))
			}
			s.sent.Record(SentPayloadEntry{
				Kind:            "screenshot",
				Source:          source,
				Summary:         summary,
				SizeBytes:       rawLen,
				RedactedWindows: redacted,
				AIInitiated:     aiInitiated,
				UserConfirmed:   confirmed,
			})
			writeJSON(w, http.StatusOK, map[string]any{
				"mimeType":        "image/jpeg",
				"data":            fitted,
				"bytes":           rawLen,
				"hash":            hash,
				"unchanged":       false,
				"redactedWindows": redacted,
			})
			return
		}
	}

	rawBytes := (len(b64) * 3) / 4
	summary := fmt.Sprintf("Desktop screenshot (%d KB)", max(1, rawBytes/1024))
	if len(redacted) > 0 {
		summary += fmt.Sprintf(" · blurred %d private window(s)", len(redacted))
	}
	s.sent.Record(SentPayloadEntry{
		Kind:            "screenshot",
		Source:          source,
		Summary:         summary,
		SizeBytes:       rawBytes,
		RedactedWindows: redacted,
		AIInitiated:     aiInitiated,
		UserConfirmed:   confirmed,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"mimeType":        "image/jpeg",
		"data":            b64,
		"redactedWindows": redacted,
	})
}

func (s *Server) handleOpenTarget(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Target      string `json:"target"`
		Confirmed   bool   `json:"confirmed"`
		AIInitiated bool   `json:"aiInitiated"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	target := strings.TrimSpace(req.Target)
	if strings.EqualFold(target, "notes_folder") {
		target = s.assistant.NotesDir()
	}
	var extra []string
	for _, item := range strings.Split(s.store.Get().CustomApprovedApps, ",") {
		if t := strings.TrimSpace(item); t != "" {
			extra = append(extra, strings.ToLower(t))
		}
	}
	resolved, kind, needsConfirm, err := ValidateLaunchTarget(target, extra)
	if err != nil {
		s.audit.Record("launch", "open_target", kind, "blocked", err.Error(), req.Confirmed)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	auditTarget := resolved
	switch kind {
	case "url":
		auditTarget = SanitizeAuditURL(resolved)
	case "file":
		auditTarget = SanitizeAuditFilePath(resolved)
	}
	if needsConfirm && !req.Confirmed {
		reason := "user confirmation required for custom app launch"
		msg := fmt.Sprintf("Explicit user confirmation is required before launching custom app %q.", resolved)
		if kind == "url" {
			reason = "user confirmation required for external HTTPS URL"
			msg = fmt.Sprintf("Explicit user confirmation is required before opening external link %q.", auditTarget)
		}
		s.audit.Record("launch", "open_target", auditTarget, "denied", reason, false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                msg,
			"confirmationRequired": true,
			"action":               "open_target",
			"kind":                 kind,
			"target":               auditTarget,
		})
		return
	}
	if err := s.host.OpenTarget(target, extra); err != nil {
		s.audit.Record("launch", "open_target", auditTarget, "error", err.Error(), req.Confirmed)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("launch", "open_target", auditTarget, "allowed", kind, req.Confirmed)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleClipboard(w http.ResponseWriter, r *http.Request) {
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if r.Method == http.MethodGet {
		cfg := s.store.Get()
		if cfg.PrivacyPaused || !cfg.AllowClipboard {
			s.audit.Record("privacy", "clipboard_read", "clipboard", "blocked", "privacy controls", false)
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Clipboard reading is paused by Privacy Controls."})
			return
		}
		if sensitive, label := IsSensitiveWindowWithCustom(s.host.GetActiveAppName(), s.host.GetActiveWindow(), cfg.NeverWatchApps, cfg.SensitiveWindowMask); sensitive {
			s.audit.Record("privacy", "clipboard_read", "sensitive_window", "blocked", "auto-masked", false)
			writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Clipboard read masked while %s is active.", label)})
			return
		}
		aiInitiated := r.URL.Query().Get("aiInitiated") == "1"
		confirmed := r.URL.Query().Get("confirmed") == "1"
		if aiInitiated && cfg.ConfirmAIActions && !confirmed {
			s.audit.Record("privacy", "clipboard_read", "ai_tool", "denied", "user confirmation required for AI clipboard read", false)
			writeJSON(w, http.StatusPreconditionRequired, map[string]any{
				"error":                "Explicit user confirmation is required before the AI reads your Windows clipboard.",
				"confirmationRequired": true,
				"action":               "read_clipboard",
			})
			return
		}
		text, err := s.host.ReadClipboard()
		if err != nil {
			if errors.Is(err, ErrClipboardConcealed) {
				s.audit.Record("privacy", "clipboard_read", "concealed_password", "blocked", "password manager concealed clipboard", false)
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "Clipboard contains a concealed password or secret and was blocked."})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		trimmed := strings.TrimSpace(text)
		if trimmed != "" {
			hHex := clipboardContentHash(trimmed)
			s.clipMu.Lock()
			tainted := s.isClipboardHashTaintedLocked(hHex)
			s.clipMu.Unlock()
			if tainted {
				s.audit.Record("privacy", "clipboard_read", "tainted_sensitive_clip", "blocked", "copied from sensitive app", false)
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "Clipboard content was copied while a password manager or private app was active and is blocked."})
				return
			}
			if isSecret, kind := LooksLikeCopiedSecret(trimmed); isSecret {
				s.clipMu.Lock()
				s.taintClipboardHashLocked(hHex)
				s.clipMu.Unlock()
				s.audit.Record("privacy", "clipboard_read", "secret_detected", "blocked", kind, false)
				writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Clipboard looks like a %s and was blocked for your safety.", kind)})
				return
			}
		}
		// Never record raw clipboard contents in audit.json — only character length.
		charLen := len([]rune(text))
		s.audit.Record("privacy", "clipboard_read", fmt.Sprintf("chars:%d", charLen), "allowed", "", confirmed)
		if aiInitiated || r.URL.Query().Get("forAI") == "1" {
			preview := TruncateRunes(strings.ReplaceAll(strings.ReplaceAll(trimmed, "\r", " "), "\n", " "), 60, "...")
			s.sent.Record(SentPayloadEntry{
				Kind:          "clipboard",
				Source:        "clipboard_read",
				Summary:       fmt.Sprintf("Clipboard (%d chars): %s", charLen, preview),
				SizeBytes:     len(text),
				AIInitiated:   aiInitiated,
				UserConfirmed: confirmed,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "text": text})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cfg := s.store.Get()
	if cfg.PrivacyPaused || !cfg.AllowClipboard {
		s.audit.Record("privacy", "clipboard_write", "clipboard", "blocked", "privacy controls", false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Clipboard access is paused by Privacy Controls."})
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid request")
		return
	}
	if err := s.host.CopyClipboard(req.Text); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("privacy", "clipboard_write", fmt.Sprintf("chars:%d", len([]rune(req.Text))), "allowed", "", false)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMediaControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	action, err := ValidateMediaControlAction(req.Action)
	if err != nil {
		s.audit.Record("system", "media_control", "invalid", "blocked", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.host.MediaControl(action); err != nil {
		s.audit.Record("system", "media_control", action, "error", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("system", "media_control", action, "allowed", "", false)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSystemControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Action    string `json:"action"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	action, needsConfirm, err := ValidateSystemControlAction(req.Action)
	if err != nil {
		s.audit.Record("system", "system_control", "invalid", "blocked", err.Error(), req.Confirmed)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if s.IsEmergencyStopped() || s.store.Get().PrivacyPaused {
		s.audit.Record("system", "system_control", action, "blocked", "emergency stop or privacy pause active", req.Confirmed)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Windows system controls are paused while Privacy Pause or Emergency Stop is active."})
		return
	}
	if needsConfirm && !req.Confirmed {
		s.audit.Record("system", "system_control", action, "denied", "user confirmation required", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                fmt.Sprintf("Explicit user confirmation is required before running system action %q.", action),
			"confirmationRequired": true,
			"action":               action,
		})
		return
	}
	if err := s.host.WindowsSystemControl(action); err != nil {
		s.audit.Record("system", "system_control", action, "error", err.Error(), req.Confirmed)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("system", "system_control", action, "allowed", "", req.Confirmed)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": action})
}

func (s *Server) handleCopilotTakeover(w http.ResponseWriter, r *http.Request) {
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.host.GetCopilotStatus())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Enabled   bool `json:"enabled"`
		Confirmed bool `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if req.Enabled && !req.Confirmed {
		s.audit.Record("system", "copilot_takeover", "enable", "denied", "user confirmation required", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                "Explicit user confirmation is required before modifying Windows Copilot registry settings.",
			"confirmationRequired": true,
			"action":               "copilot_takeover",
		})
		return
	}
	status, err := s.host.SetCopilotTakeover(req.Enabled)
	if err != nil {
		s.audit.Record("system", "copilot_takeover", fmt.Sprintf("enabled:%v", req.Enabled), "error", err.Error(), req.Confirmed)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.Update(func(c *AppConfig) {
		c.ReplaceCopilot = req.Enabled
		if req.Enabled {
			c.StartWithWindows = platformGetAutoStart()
		}
	})
	s.audit.Record("system", "copilot_takeover", fmt.Sprintf("enabled:%v", req.Enabled), "allowed", "", req.Confirmed)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleWindowMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	req.Mode = NormalizeWindowMode(req.Mode)
	_ = s.store.Update(func(c *AppConfig) { c.WindowMode = req.Mode })
	if s.host != nil {
		s.host.SetMode(req.Mode)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": req.Mode})
}

func (s *Server) handleWindowSnap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Corner string `json:"corner"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	corner, err := ValidateSnapCorner(req.Corner)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	storedCorner := corner
	if storedCorner == "reset" {
		storedCorner = "bottom-right"
	}
	_ = s.store.Update(func(c *AppConfig) {
		c.SnapCorner = storedCorner
		c.HasFloatingPos = false
		c.FloatingX = 0
		c.FloatingY = 0
	})
	if s.host != nil {
		s.host.SnapWindow(corner)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "corner": storedCorner})
}

func (s *Server) handleWindowTopMost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		AlwaysOnTop bool `json:"alwaysOnTop"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	_ = s.store.Update(func(c *AppConfig) { c.AlwaysOnTop = req.AlwaysOnTop })
	if s.host != nil {
		s.host.SetTopMost(req.AlwaysOnTop)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "alwaysOnTop": req.AlwaysOnTop})
}

func (s *Server) handleWindowFrameless(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Frameless bool `json:"frameless"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	_ = s.store.Update(func(c *AppConfig) { c.FramelessFloating = req.Frameless })
	if s.host != nil {
		s.host.SetFrameless(req.Frameless)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "frameless": req.Frameless})
}

func (s *Server) handleWindowOpacity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Opacity int `json:"opacity"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	if req.Opacity < 45 {
		req.Opacity = 45
	}
	if req.Opacity > 100 {
		req.Opacity = 100
	}
	_ = s.store.Update(func(c *AppConfig) { c.Opacity = req.Opacity })
	if s.host != nil {
		s.host.SetOpacity(req.Opacity)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "opacity": req.Opacity})
}

func (s *Server) handleWindowDrag(w http.ResponseWriter, r *http.Request) {
	if s.host != nil {
		s.host.StartDrag()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWindowHide(w http.ResponseWriter, r *http.Request) {
	if s.host != nil {
		s.host.HideToTray()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWindowQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if s.host != nil {
		go func() {
			time.Sleep(80 * time.Millisecond)
			s.host.Quit()
		}()
	}
}

func (s *Server) handleAutoStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	if err := platformSetAutoStart(req.Enabled); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.Update(func(c *AppConfig) { c.StartWithWindows = req.Enabled })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": req.Enabled})
}

func (s *Server) handleMemory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"items": s.assistant.ListMemories()})
	case http.MethodPost:
		var req struct {
			Fact     string `json:"fact"`
			Category string `json:"category"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Fact) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "fact is required"})
			return
		}
		item := s.assistant.AddMemory(req.Fact, req.Category)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	case http.MethodDelete:
		var req struct {
			ID    string `json:"id"`
			Query string `json:"query"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeJSONDecodeError(w, err, "invalid JSON")
			return
		}
		if req.ID != "" {
			ok := s.assistant.DeleteMemoryByID(req.ID)
			writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
			return
		}
		removed := s.assistant.ForgetMemoryByQuery(req.Query)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleReminders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"items": s.assistant.ListReminders()})
	case http.MethodPost:
		var req struct {
			Message string  `json:"message"`
			Minutes float64 `json:"minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Message) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
			return
		}
		item := s.assistant.AddReminder(req.Message, req.Minutes)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	case http.MethodDelete:
		var req struct {
			ID string `json:"id"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeJSONDecodeError(w, err, "invalid JSON")
			return
		}
		ok := s.assistant.DeleteReminder(req.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleDueReminders(w http.ResponseWriter, r *http.Request) {
	due := s.assistant.PopDueReminders()
	writeJSON(w, http.StatusOK, map[string]any{"due": due})
}

func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"notesDir": s.assistant.NotesDir(),
			"items":    s.assistant.ListNotes(),
		})
	case http.MethodPost:
		var req struct {
			Title    string `json:"title"`
			Content  string `json:"content"`
			Category string `json:"category"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "content is required"})
			return
		}
		entry, err := s.assistant.SaveNote(req.Title, req.Content, req.Category)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": entry})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func isNewerVersion(latest, current string) bool {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			n, _ := strconv.Atoi(strings.TrimSpace(parts[i]))
			out[i] = n
		}
		return out
	}
	a, b := parse(latest), parse(current)
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func (s *Server) resolvedUpdateVersionURL() string {
	if strings.TrimSpace(s.updateVersionURL) != "" {
		return strings.TrimSpace(s.updateVersionURL)
	}
	return updateVersionURL
}

func (s *Server) resolvedReleaseManifestPubKey() string {
	if strings.TrimSpace(s.releaseManifestPubKeyB64) != "" {
		return strings.TrimSpace(s.releaseManifestPubKeyB64)
	}
	return strings.TrimSpace(releaseManifestPubKeyB64)
}

func (s *Server) isAllowedUpdateURL(rawURL string) bool {
	if s.updateURLValidator != nil {
		return s.updateURLValidator(rawURL)
	}
	return IsAllowedUpdateURL(rawURL)
}

func (s *Server) isAllowedUpdateRedirectURL(rawURL string, via []*http.Request) bool {
	if s.updateURLValidator != nil {
		return len(via) <= 5 && s.updateURLValidator(rawURL)
	}
	return IsAllowedUpdateRedirectURL(rawURL, via)
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	channel := NormalizeUpdateChannel(s.store.Get().UpdateChannel)
	req, _ := http.NewRequest(http.MethodGet, s.resolvedUpdateVersionURL(), nil)
	req.Header.Set("User-Agent", "LavistoDesktopAgent/"+AppVersion)
	resp, err := s.http.Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"currentVersion":    AppVersion,
			"latestVersion":     AppVersion,
			"updateAvailable":   false,
			"downloadUrl":       installerRawURL,
			"channel":           channel,
			"manifestReachable": false,
			"sha256Required":    true,
			"signatureRequired": true,
			"signatureValid":    false,
		})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusOK, map[string]any{
			"currentVersion":    AppVersion,
			"latestVersion":     AppVersion,
			"updateAvailable":   false,
			"downloadUrl":       installerRawURL,
			"channel":           channel,
			"manifestReachable": false,
			"sha256Required":    true,
			"signatureRequired": true,
			"signatureValid":    false,
		})
		return
	}
	var meta struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
		SHA256      string `json:"sha256"`
		Signature   string `json:"signature"`
		Notes       string `json:"notes"`
		Channel     string `json:"channel"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&meta); err != nil || meta.Version == "" {
		meta.Version = AppVersion
	}
	dl := strings.TrimSpace(meta.DownloadURL)
	if dl == "" || !s.isAllowedUpdateURL(dl) {
		dl = installerRawURL
	}
	cleanSHA := strings.ToLower(strings.TrimSpace(meta.SHA256))
	cleanSig := strings.TrimSpace(meta.Signature)
	sigErr := VerifyUpdateManifestSignature(meta.Version, dl, cleanSHA, cleanSig, s.resolvedReleaseManifestPubKey())
	updateAvail := isNewerVersion(meta.Version, AppVersion) && sigErr == nil && len(cleanSHA) == 64 && s.isAllowedUpdateURL(dl)
	out := map[string]any{
		"currentVersion":    AppVersion,
		"latestVersion":     meta.Version,
		"updateAvailable":   updateAvail,
		"downloadUrl":       dl,
		"sha256":            cleanSHA,
		"signature":         cleanSig,
		"verifiedSource":    s.isAllowedUpdateURL(dl),
		"signatureValid":    sigErr == nil,
		"signatureRequired": true,
		"sha256Required":    true,
		"manifestReachable": true,
		"channel":           channel,
		"notes":             meta.Notes,
	}
	if sigErr != nil {
		out["signatureError"] = sigErr.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// handleUpdateVerifyDownload securely downloads the HTTPS update installer from the pinned GitHub repo,
// requires BOTH a valid Ed25519 manifest signature and a 64-char SHA-256 digest BEFORE downloading/writing,
// and rejects unverified, untrusted, or tampered downloads.
func (s *Server) handleUpdateVerifyDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		DownloadURL string `json:"downloadUrl"`
		ExpectedSHA string `json:"sha256"`
		Signature   string `json:"signature"`
		Version     string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid request")
		return
	}
	expectedSHA := strings.ToLower(strings.TrimSpace(req.ExpectedSHA))
	if len(expectedSHA) != 64 {
		s.audit.Record("update", "verify_download", "missing_sha256", "blocked", "expected 64-char SHA-256 checksum", true)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a valid 64-character SHA-256 checksum from the release manifest is required before downloading updates"})
		return
	}
	if _, err := hex.DecodeString(expectedSHA); err != nil {
		s.audit.Record("update", "verify_download", "invalid_sha256", "blocked", "non-hex SHA-256 checksum", true)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid SHA-256 checksum format"})
		return
	}
	dl := strings.TrimSpace(req.DownloadURL)
	if dl == "" {
		dl = installerRawURL
	}
	if !s.isAllowedUpdateURL(dl) {
		s.audit.Record("update", "verify_download", "untrusted_url", "blocked", "update URL rejected by pinned HTTPS domain policy", true)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "update URL rejected by pinned HTTPS domain policy"})
		return
	}
	if sigErr := VerifyUpdateManifestSignature(req.Version, dl, expectedSHA, req.Signature, s.resolvedReleaseManifestPubKey()); sigErr != nil {
		s.audit.Record("update", "verify_download", "invalid_signature", "blocked", sigErr.Error(), true)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": sigErr.Error()})
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	httpReq, _ := http.NewRequest(http.MethodGet, dl, nil)
	httpReq.Header.Set("User-Agent", "LavistoDesktopAgent/"+AppVersion)
	var transport http.RoundTripper
	if s.http != nil {
		transport = s.http.Transport
	}
	dlClient := &http.Client{
		Timeout:   120 * time.Second,
		Transport: transport,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if !s.isAllowedUpdateRedirectURL(r.URL.String(), via) {
				return fmt.Errorf("blocked untrusted redirect during update download")
			}
			return nil
		},
	}
	resp, err := dlClient.Do(httpReq)
	if err != nil {
		s.audit.Record("update", "verify_download", "download_error", "error", err.Error(), true)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to download update: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.audit.Record("update", "verify_download", fmt.Sprintf("http_%d", resp.StatusCode), "error", "non-200 update response", true)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("update download returned HTTP %d", resp.StatusCode)})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 80<<20))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed reading update installer"})
		return
	}
	if err := VerifySHA256Bytes(raw, expectedSHA); err != nil {
		s.audit.Record("update", "verify_download", "checksum_mismatch", "blocked", err.Error(), true)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	sum := sha256.Sum256(raw)
	actualHex := hex.EncodeToString(sum[:])

	dlDir := strings.TrimSpace(s.updateDownloadsDir)
	if dlDir == "" {
		home, _ := os.UserHomeDir()
		dlDir = filepath.Join(home, "Downloads")
	}
	_ = os.MkdirAll(dlDir, 0o755)
	verSlug := SanitizeFilename(req.Version)
	if verSlug == "uploaded-file" || verSlug == "" {
		verSlug = "latest"
	}
	outPath := filepath.Join(dlDir, fmt.Sprintf("Lavisto-Agent-Setup-v%s.msi", verSlug))
	if err := writeFileAtomic(outPath, raw, 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("update", "verify_download", fmt.Sprintf("v%s (%d bytes)", verSlug, len(raw)), "allowed", "", true)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"path":      outPath,
		"sha256":    actualHex,
		"verified":  true,
		"sizeBytes": len(raw),
	})
}

func (s *Server) handleLearnStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkScreenPrivacy(); !ok {
		s.audit.Record("privacy", "learn_start", "follow_me_learning", "blocked", reason, false)
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error":          reason,
			"privacyBlocked": true,
		})
		return
	}
	var req struct {
		Goal string `json:"goal"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	st := s.workflows.StartLearning(req.Goal, s.host)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": st})
}

func (s *Server) handleLearnStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Title string `json:"title"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	wf, err := s.workflows.StopAndDistill(req.Title, s.store.Get().APIKey, s.http)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "workflow": wf})
}

func (s *Server) handleLearnStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.workflows.Status())
}

func (s *Server) handleWorkflows(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		appFilter := strings.TrimSpace(r.URL.Query().Get("app"))
		if appFilter != "" {
			writeJSON(w, http.StatusOK, map[string]any{"items": s.workflows.MatchForApp(appFilter, appFilter)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": s.workflows.List()})
	case http.MethodPost:
		var req struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Summary string `json:"summary"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" {
			writeJSONDecodeError(w, err, "workflow id is required")
			return
		}
		wf, ok := s.workflows.UpdateMetadata(req.ID, req.Title, req.Summary)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "workflow not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "workflow": wf})
	case http.MethodDelete:
		var req struct {
			ID string `json:"id"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeJSONDecodeError(w, err, "invalid JSON")
			return
		}
		ok := s.workflows.Delete(req.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleWorkflowReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkAutomationPermission(); !ok {
		s.audit.Record("workflow", "workflow_replay", "workflow", "blocked", reason, false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	var req struct {
		ID        string `json:"id"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "workflow id is required"})
		return
	}
	if !req.Confirmed {
		s.audit.Record("workflow", "workflow_replay", req.ID, "denied", "user confirmation required", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                "Explicit user confirmation is required before replaying a desktop workflow.",
			"confirmationRequired": true,
			"action":               "workflow_replay",
		})
		return
	}
	if err := s.workflows.StartReplay(req.ID, s.host); err != nil {
		s.audit.Record("workflow", "workflow_replay", req.ID, "blocked", err.Error(), true)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.usage.RecordEvent("workflow_replay", 0)
	s.audit.Record("workflow", "workflow_replay", req.ID, "allowed", "", true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWorkflowStopReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.workflows.StopReplay()
	s.audit.Record("workflow", "workflow_stop_replay", "active_replay", "stopped", "", true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleVisionPoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Description) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "description is required"})
		return
	}
	if ok, reason := s.checkScreenPrivacy(); !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	doneCapture := s.beginScreenCapture()
	defer doneCapture()
	b64, bounds, redacted, err := s.captureRedactedMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.sent.Record(SentPayloadEntry{
		Kind:            "screenshot",
		Source:          "vision_point",
		Summary:         "UI spotlight screenshot: " + TruncateRunes(req.Description, 60, "..."),
		SizeBytes:       (len(b64) * 3) / 4,
		RedactedWindows: redacted,
		AIInitiated:     true,
	})
	s.usage.RecordEvent("vision_call", 0)
	loc, err := LocateUIElementWithGeminiHelium(s.store.Get().APIKey, s.http, b64, req.Description)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if !loc.Found {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "found": false, "note": loc.Note})
		return
	}
	sx := bounds.Left + int(loc.X*float64(bounds.Width))
	sy := bounds.Top + int(loc.Y*float64(bounds.Height))
	s.host.ShowSpotlight(sx, sy)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"found":   true,
		"label":   loc.Label,
		"note":    loc.Note,
		"screenX": sx,
		"screenY": sy,
	})
}

func (s *Server) handleVisionClick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkScreenPrivacy(); !ok {
		s.audit.Record("automation", "vision_click", "screen", "blocked", reason, false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	if ok, reason := s.checkAutomationPermission(); !ok {
		s.audit.Record("automation", "vision_click", "screen", "blocked", reason, false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	var req struct {
		Description string `json:"description"`
		DoubleClick bool   `json:"doubleClick"`
		Confirmed   bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Description) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "description is required"})
		return
	}
	if !req.Confirmed {
		s.audit.Record("automation", "vision_click", "screen", "denied", "user confirmation required", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                "Explicit user confirmation is required before clicking on screen.",
			"confirmationRequired": true,
			"action":               "vision_click",
		})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if blocked, label := IsBlockedAutomationAppWithCustom(s.host.GetActiveAppName(), s.host.GetActiveWindow(), s.store.Get().NeverWatchApps); blocked {
		s.audit.Record("automation", "vision_click", "protected_app", "blocked", label, true)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Automated clicks are blocked while %s is focused.", label)})
		return
	}
	doneCapture := s.beginScreenCapture()
	defer doneCapture()
	b64, bounds, redacted, err := s.captureRedactedMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.sent.Record(SentPayloadEntry{
		Kind:            "screenshot",
		Source:          "vision_click",
		Summary:         "Confirmed UI click screenshot: " + TruncateRunes(req.Description, 60, "..."),
		SizeBytes:       (len(b64) * 3) / 4,
		RedactedWindows: redacted,
		AIInitiated:     true,
		UserConfirmed:   true,
	})
	s.usage.RecordEvent("vision_call", 0)
	loc, err := LocateUIElementWithGeminiHelium(s.store.Get().APIKey, s.http, b64, req.Description)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if !loc.Found {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "found": false, "note": loc.Note})
		return
	}
	sx := bounds.Left + int(loc.X*float64(bounds.Width))
	sy := bounds.Top + int(loc.Y*float64(bounds.Height))
	if err := s.host.ClickAt(sx, sy, req.DoubleClick); err != nil {
		s.audit.Record("automation", "vision_click", s.host.GetActiveAppName(), "error", err.Error(), true)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("automation", "vision_click", s.host.GetActiveAppName(), "allowed", fmt.Sprintf("double:%v", req.DoubleClick), true)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"found":   true,
		"clicked": loc.Label,
		"screenX": sx,
		"screenY": sy,
	})
}

func (s *Server) handleCanvasGuide(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkScreenPrivacy(); !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	var req struct {
		Subject     string `json:"subject"`
		DurationSec int    `json:"durationSec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Subject) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "subject is required"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	dur := req.DurationSec
	if dur <= 0 {
		dur = 90
	}
	doneCapture := s.beginScreenCapture()
	defer doneCapture()
	b64, bounds, redacted, err := s.captureRedactedMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.sent.Record(SentPayloadEntry{
		Kind:            "screenshot",
		Source:          "canvas_guide",
		Summary:         "Paint guide canvas screenshot: " + TruncateRunes(req.Subject, 60, "..."),
		SizeBytes:       (len(b64) * 3) / 4,
		RedactedWindows: redacted,
	})
	s.usage.RecordEvent("vision_call", 0)
	appName := s.host.GetActiveAppName()
	guide, err := GenerateCanvasGuideWithGeminiHelium(s.store.Get().APIKey, s.http, b64, appName, req.Subject)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if len(guide.Shapes) > 0 {
		s.host.ShowCanvasGuide(guide.Shapes, bounds, dur)
	}
	if s.lessons != nil && s.lessons.Active() != nil {
		if len(guide.Steps) > 0 {
			for _, st := range guide.Steps {
				s.lessons.RecordStep(st, len(guide.Shapes))
			}
		} else {
			s.lessons.RecordStep("Projected guide for "+req.Subject, len(guide.Shapes))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"title":           guide.Title,
		"canvasFound":     guide.CanvasFound,
		"steps":           guide.Steps,
		"shapeCount":      len(guide.Shapes),
		"redactedWindows": redacted,
	})
}

func (s *Server) handleClearCanvasGuide(w http.ResponseWriter, r *http.Request) {
	if s.host != nil {
		s.host.ClearCanvasGuide()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCanvasStroke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkAutomationPermission(); !ok {
		s.audit.Record("automation", "canvas_stroke", "canvas", "blocked", reason, false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	var req struct {
		Points    []NormPoint `json:"points"`
		Confirmed bool        `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Points) < 2 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least 2 points are required"})
		return
	}
	if len(req.Points) > 120 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "stroke exceeds maximum of 120 points"})
		return
	}
	for _, pt := range req.Points {
		if pt.X < 0 || pt.X > 1 || pt.Y < 0 || pt.Y > 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "stroke coordinates must be normalized between 0 and 1"})
			return
		}
	}
	if !req.Confirmed {
		s.audit.Record("automation", "canvas_stroke", fmt.Sprintf("points:%d", len(req.Points)), "denied", "user confirmation required", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                "Explicit user confirmation is required before drawing automated mouse strokes.",
			"confirmationRequired": true,
			"action":               "canvas_stroke",
		})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if blocked, label := IsBlockedAutomationAppWithCustom(s.host.GetActiveAppName(), s.host.GetActiveWindow(), s.store.Get().NeverWatchApps); blocked {
		s.audit.Record("automation", "canvas_stroke", "protected_app", "blocked", label, true)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Automated mouse strokes are blocked while %s is focused.", label)})
		return
	}
	_, bounds, err := s.host.CaptureActiveMonitorJPEG()
	if err != nil {
		bounds = ScreenBounds{Left: 0, Top: 0, Width: 1920, Height: 1080}
	}
	if err := s.host.DrawMouseStroke(req.Points, bounds); err != nil {
		s.audit.Record("automation", "canvas_stroke", fmt.Sprintf("points:%d", len(req.Points)), "error", err.Error(), true)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("automation", "canvas_stroke", fmt.Sprintf("points:%d", len(req.Points)), "allowed", "", true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pointsDrawn": len(req.Points)})
}

func (s *Server) handleTypeIntoApp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkAutomationPermission(); !ok {
		s.audit.Record("automation", "type_into_app", "keyboard", "blocked", reason, false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	var req struct {
		Text       string `json:"text"`
		PressEnter bool   `json:"pressEnter"`
		Confirmed  bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Text == "" && !req.PressEnter) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
		return
	}
	charCount := len([]rune(req.Text))
	if charCount > 4000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "typed text exceeds 4000 character safety limit"})
		return
	}
	// Audit target records ONLY character count and enter flag — NEVER the typed text!
	auditTarget := fmt.Sprintf("chars:%d,enter:%v", charCount, req.PressEnter)
	if !req.Confirmed {
		s.audit.Record("automation", "type_into_app", auditTarget, "denied", "user confirmation required", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                "Explicit user confirmation is required before typing into an application.",
			"confirmationRequired": true,
			"action":               "type_into_app",
		})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if blocked, label := IsBlockedAutomationAppWithCustom(s.host.GetActiveAppName(), s.host.GetActiveWindow(), s.store.Get().NeverWatchApps); blocked {
		s.audit.Record("automation", "type_into_app", "protected_app", "blocked", label, true)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Automated typing is blocked while %s is focused.", label)})
		return
	}
	if err := s.host.TypeTextIntoActiveApp(req.Text, req.PressEnter); err != nil {
		s.audit.Record("automation", "type_into_app", auditTarget, "error", err.Error(), true)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("automation", "type_into_app", auditTarget, "allowed", "", true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "charsTyped": charCount})
}

func (s *Server) handleAnalyzeFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Filename    string `json:"filename"`
		MimeType    string `json:"mimeType"`
		DataBase64  string `json:"dataBase64"`
		TextContent string `json:"textContent"`
		Question    string `json:"question"`
	}
	// Request body is already bounded by http.MaxBytesReader (18 MB) in secureMiddleware.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "file too large or invalid JSON (max ~12 MB)")
		return
	}
	req.Filename = SanitizeFilename(req.Filename)
	var decoded []byte
	if req.DataBase64 != "" {
		var err error
		decoded, err = base64.StdEncoding.DecodeString(req.DataBase64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid base64 file encoding"})
			return
		}
	}
	if err := ValidateUploadedPayload(req.Filename, req.MimeType, decoded, req.TextContent); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	res, err := AnalyzeDroppedFileWithGemini(
		s.store.Get().APIKey,
		s.http,
		req.Filename,
		req.MimeType,
		req.DataBase64,
		req.TextContent,
		req.Question,
	)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.usage.RecordEvent("file_read", 0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

func (s *Server) buildBriefingPayload(cfg AppConfig) map[string]any {
	topics := strings.TrimSpace(cfg.BriefingTopics)
	if topics == "" {
		topics = "today's weather, top headlines, and my reminders"
	}
	mems := s.assistant.ListMemories()
	memLines := make([]string, 0, len(mems))
	for i, m := range mems {
		if i >= 12 {
			break
		}
		memLines = append(memLines, m.Fact)
	}
	rems := s.assistant.ListReminders()
	remLines := make([]string, 0, len(rems))
	for _, r := range rems {
		remLines = append(remLines, r.Message)
	}
	notes := s.assistant.ListNotes()
	noteLines := make([]string, 0, 5)
	for i, n := range notes {
		if i >= 5 {
			break
		}
		noteLines = append(noteLines, n.Title)
	}
	return map[string]any{
		"ok":        true,
		"date":      time.Now().Format("Monday, January 2, 2006"),
		"time":      time.Now().Format("3:04 PM"),
		"topics":    topics,
		"memories":  memLines,
		"reminders": remLines,
		"notes":     noteLines,
	}
}

func (s *Server) handleBriefingDue(w http.ResponseWriter, r *http.Request) {
	cfg := s.store.Get()
	if !cfg.BriefingEnabled {
		writeJSON(w, http.StatusOK, map[string]any{"due": false})
		return
	}
	target := strings.TrimSpace(cfg.BriefingTime)
	if len(target) != 5 {
		target = "09:00"
	}
	now := time.Now()
	today := now.Format("2006-01-02")
	curHHMM := now.Format("15:04")
	if cfg.LastBriefingDate == today || curHHMM < target {
		writeJSON(w, http.StatusOK, map[string]any{"due": false})
		return
	}
	_ = s.store.Update(func(c *AppConfig) {
		c.LastBriefingDate = today
	})
	payload := s.buildBriefingPayload(cfg)
	payload["due"] = true
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleBriefingNow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	cfg := s.store.Get()
	payload := s.buildBriefingPayload(cfg)
	payload["due"] = true
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleSnipRegion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if ok, reason := s.checkScreenPrivacy(); !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	// Block interactive snip if any Never-Watch app is currently visible on screen and cannot be redacted by the host.
	cfg := s.store.Get()
	var redactedLabels []string
	if lister, ok := s.host.(VisibleWindowLister); ok {
		for _, vw := range lister.ListVisibleWindows() {
			if matched, label := MatchNeverWatchApp(vw.AppName, vw.Title, cfg.NeverWatchApps); matched {
				redactedLabels = append(redactedLabels, label)
			}
		}
	}
	doneCapture := s.beginScreenCapture()
	defer doneCapture()
	b64, err := s.host.CaptureScreenRegionInteractive()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// Defense-in-depth: verify snip image is valid JPEG if any Never-Watch window was visible on screen.
	if len(redactedLabels) > 0 {
		if raw, decErr := base64.StdEncoding.DecodeString(b64); decErr != nil || len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xD8 {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Snip blocked: could not verify private-window redaction while a Never Watch app is visible."})
			return
		}
	}
	s.usage.RecordEvent("vision_call", 0)
	s.sent.Record(SentPayloadEntry{
		Kind:            "screenshot",
		Source:          "snip_region",
		Summary:         fmt.Sprintf("Snip-to-Ask region (%d KB)", max(1, (len(b64)*3/4)/1024)),
		SizeBytes:       (len(b64) * 3) / 4,
		RedactedWindows: redactedLabels,
		UserConfirmed:   true,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mimeType": "image/jpeg", "data": b64, "redactedWindows": redactedLabels})
}

func (s *Server) handleSubtitleOverlay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Enabled bool   `json:"enabled"`
		Speaker string `json:"speaker"`
		Text    string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if s.host != nil {
		s.host.UpdateSubtitleOverlay(req.Enabled, req.Speaker, req.Text)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSystemAudioStream(w http.ResponseWriter, r *http.Request) {
	if s.store.Get().PrivacyPaused {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Privacy Pause is ON — PC audio loopback blocked."})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	// Long-lived PCM stream: lift only this streaming response's write deadline while standard routes enforce WriteTimeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	flusher, _ := w.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	_ = s.host.StreamSystemAudioLoopback(r.Context(), w, flush)
}

func (s *Server) handleRoutines(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"items": s.routines.List()})
	case http.MethodPost:
		var req DesktopRoutine
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "routine name is required"})
			return
		}
		item := s.routines.Add(req)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	case http.MethodDelete:
		var req struct {
			ID string `json:"id"`
		}
		if err := decodeOptionalJSON(r, &req); err != nil {
			writeJSONDecodeError(w, err, "invalid JSON")
			return
		}
		ok := s.routines.Delete(req.ID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleRunRoutine(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if s.IsEmergencyStopped() || s.store.Get().PrivacyPaused {
		s.audit.Record("routine", "routine_run", "routine", "blocked", "emergency stop or privacy pause active", false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Routines are blocked while Privacy Pause or Emergency Stop is active."})
		return
	}
	var req struct {
		Name      string `json:"name"`
		ID        string `json:"id"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	query := strings.TrimSpace(req.ID)
	if query == "" {
		query = strings.TrimSpace(req.Name)
	}
	rt, ok := s.routines.Find(query)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "routine not found: " + query})
		return
	}

	var extra []string
	for _, item := range strings.Split(s.store.Get().CustomApprovedApps, ",") {
		if t := strings.TrimSpace(item); t != "" {
			extra = append(extra, strings.ToLower(t))
		}
	}
	var actionsDone []string
	var actionsFailed []string
	if s.host != nil {
		if rt.Theme == "dark_mode" || rt.Theme == "light_mode" {
			if err := s.host.WindowsSystemControl(rt.Theme); err == nil {
				actionsDone = append(actionsDone, rt.Theme)
			} else {
				actionsFailed = append(actionsFailed, rt.Theme+": "+sanitizeAuditText(err.Error(), 80))
			}
		}
		launched := 0
		for _, app := range rt.OpenApps {
			if launched >= MaxRoutineApps {
				break
			}
			_, _, needsConfirm, valErr := ValidateLaunchTarget(app, extra)
			if valErr != nil {
				s.audit.Record("routine", "routine_launch", "blocked_target", "blocked", valErr.Error(), req.Confirmed)
				actionsFailed = append(actionsFailed, app+": blocked")
				continue
			}
			if needsConfirm && !req.Confirmed {
				s.audit.Record("routine", "routine_launch", app, "denied", "custom app confirmation required", false)
				actionsFailed = append(actionsFailed, app+": confirmation required")
				continue
			}
			if err := s.host.OpenTarget(app, extra); err == nil {
				actionsDone = append(actionsDone, "opened "+app)
				launched++
			} else {
				actionsFailed = append(actionsFailed, app+": "+sanitizeAuditText(err.Error(), 80))
			}
		}
		if rt.WindowMode == "mini" || rt.WindowMode == "floating" || rt.WindowMode == "docked" || rt.WindowMode == "studio" {
			_ = s.store.Update(func(c *AppConfig) { c.WindowMode = rt.WindowMode })
			s.host.SetMode(rt.WindowMode)
			actionsDone = append(actionsDone, "mode:"+rt.WindowMode)
		}
		if rt.MediaAction != "" {
			if action, err := ValidateMediaControlAction(rt.MediaAction); err == nil {
				if err := s.host.MediaControl(action); err == nil {
					actionsDone = append(actionsDone, "media:"+action)
				} else {
					actionsFailed = append(actionsFailed, "media:"+action)
				}
			}
		}
	}
	if rt.FocusMinutes > 0 && rt.FocusMinutes <= MaxRoutineFocusMinutes {
		s.assistant.AddReminder(fmt.Sprintf("%s focus sprint complete!", rt.Name), float64(rt.FocusMinutes))
		actionsDone = append(actionsDone, fmt.Sprintf("%dm timer", rt.FocusMinutes))
	}
	s.routines.RecordRun(rt.ID)
	s.usage.RecordEvent("routine_run", 0)
	s.audit.Record("routine", "routine_run", rt.ID, "allowed", fmt.Sprintf("actions:%d,failed:%d", len(actionsDone), len(actionsFailed)), req.Confirmed)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"routine":       rt,
		"actionsDone":   actionsDone,
		"actionsFailed": actionsFailed,
	})
}

func (s *Server) handleSearchLocalFiles(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	ext := strings.TrimSpace(r.URL.Query().Get("ext"))
	items := SearchLocalFiles(q, ext)
	s.audit.Record("file", "file_search", fmt.Sprintf("results:%d", len(items)), "allowed", "", false)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

func (s *Server) handleReadLocalFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Path        string `json:"path"`
		Question    string `json:"question"`
		AIInitiated bool   `json:"aiInitiated"`
		Confirmed   bool   `json:"confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file path is required"})
		return
	}
	clean := filepath.Clean(req.Path)
	auditPath := SanitizeAuditFilePath(clean)
	if !IsSafeUserFilePath(clean) {
		s.audit.Record("file", "file_read", auditPath, "blocked", "outside safe roots or sensitive folder", false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "access limited to safe non-executable files in Documents, Downloads, Desktop, and Pictures/Lavisto Art"})
		return
	}
	if !IsAllowedReadableFile(filepath.Base(clean)) {
		s.audit.Record("file", "file_read", auditPath, "blocked", "blocked file extension or name", false)
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "file type is blocked or unsupported for local reading"})
		return
	}
	if req.AIInitiated && s.store.Get().ConfirmAIActions && !req.Confirmed {
		s.audit.Record("file", "file_read", auditPath, "denied", "user confirmation required for AI file read", false)
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error":                fmt.Sprintf("Explicit user confirmation is required before the AI reads local file %q.", filepath.Base(clean)),
			"confirmationRequired": true,
			"action":               "read_local_file",
			"target":               filepath.Base(clean),
		})
		return
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "file not found"})
		return
	}
	if info.Size() > 12<<20 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file larger than 12 MB"})
		return
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	ext := strings.ToLower(filepath.Ext(clean))
	var mimeType, dataB64, textContent string
	var binPayload []byte
	switch ext {
	case ".pdf":
		mimeType = "application/pdf"
		dataB64 = base64.StdEncoding.EncodeToString(raw)
		binPayload = raw
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
		dataB64 = base64.StdEncoding.EncodeToString(raw)
		binPayload = raw
	case ".png":
		mimeType = "image/png"
		dataB64 = base64.StdEncoding.EncodeToString(raw)
		binPayload = raw
	case ".webp":
		mimeType = "image/webp"
		dataB64 = base64.StdEncoding.EncodeToString(raw)
		binPayload = raw
	case ".gif":
		mimeType = "image/gif"
		dataB64 = base64.StdEncoding.EncodeToString(raw)
		binPayload = raw
	default:
		mimeType = "text/plain"
		textContent = string(raw)
	}
	if err := ValidateUploadedPayload(filepath.Base(clean), mimeType, binPayload, textContent); err != nil {
		s.audit.Record("file", "file_read", auditPath, "blocked", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("file", "file_read", auditPath, "allowed", fmt.Sprintf("bytes:%d", len(raw)), req.Confirmed)
	s.sent.Record(SentPayloadEntry{
		Kind:          "file",
		Source:        "local_file_read",
		Summary:       fmt.Sprintf("File %s (%d KB)", filepath.Base(clean), max(1, len(raw)/1024)),
		SizeBytes:     len(raw),
		AIInitiated:   req.AIInitiated,
		UserConfirmed: req.Confirmed,
	})
	res, err := AnalyzeDroppedFileWithGemini(s.store.Get().APIKey, s.http, filepath.Base(clean), mimeType, dataB64, textContent, req.Question)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.usage.RecordEvent("file_read", 0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res, "path": clean})
}

func (s *Server) handleGenerateImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Prompt      string `json:"prompt"`
		AspectRatio string `json:"aspectRatio"`
		OpenInPaint bool   `json:"openInPaint"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Prompt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "prompt is required"})
		return
	}
	cfg := s.store.Get()
	if q, qErr := s.usage.CheckQuota(cfg, "art_generate"); qErr != nil {
		writeJSON(w, http.StatusPaymentRequired, map[string]any{
			"error":         qErr.Error(),
			"quotaExceeded": true,
			"quota":         q,
			"plan":          ResolvePlanEntitlements(cfg),
		})
		return
	}
	art, err := GenerateReferenceImageWithGemini(cfg.APIKey, s.http, req.Prompt, req.AspectRatio)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.usage.RecordEvent("art_generate", 0)
	if req.OpenInPaint && s.host != nil && art.FilePath != "" {
		if art.Mode == "raster" {
			if safePath, valErr := ValidateOpenInPaintPath(art.FilePath); valErr == nil {
				_ = s.host.OpenInPaint(safePath)
			}
		} else {
			_ = s.host.OpenTarget("mspaint", nil)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "art": art})
}

func (s *Server) handleOpenImageInPaint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		FilePath string `json:"filePath"`
		PngData  string `json:"pngData"` // optional PNG base64 converted from SVG on client!
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 12<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	targetPath := strings.TrimSpace(req.FilePath)
	if req.PngData != "" {
		raw := req.PngData
		if idx := strings.Index(raw, ","); idx >= 0 {
			raw = raw[idx+1:]
		}
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid PNG image encoding"})
			return
		}
		if err := ValidateAvatarBytes(decoded); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid PNG image signature"})
			return
		}
		fname := fmt.Sprintf("paint_ref_%s.png", time.Now().Format("2006-01-02_15-04-05"))
		targetPath = filepath.Join(userArtDir(), fname)
		_ = writeFileAtomic(targetPath, decoded, 0o600)
	}
	safePath, err := ValidateOpenInPaintPath(targetPath)
	if err != nil {
		s.audit.Record("launch", "open_in_paint", SanitizeAuditFilePath(targetPath), "blocked", err.Error(), false)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.host.OpenInPaint(safePath); err != nil {
		s.audit.Record("launch", "open_in_paint", SanitizeAuditFilePath(safePath), "error", err.Error(), false)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.audit.Record("launch", "open_in_paint", SanitizeAuditFilePath(safePath), "allowed", "", false)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "filePath": safePath})
}

// =========================================================================
// Stage 6 / P2: Commercial Account, Usage Tracking, Quotas & Subscriptions
// =========================================================================
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	snap := s.usage.Snapshot(s.store.Get(), s.ai)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "usage": snap})
}

func (s *Server) handleUsageHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Minutes float64 `json:"minutes"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	if req.Minutes <= 0 || req.Minutes > 15 {
		req.Minutes = 1.0
	}
	s.usage.RecordEvent("live_minutes", req.Minutes)
	cfg := s.store.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"quota": s.usage.ComputeQuota(cfg),
	})
}

func (s *Server) handleUsageExport(w http.ResponseWriter, r *http.Request) {
	snap := s.usage.Snapshot(s.store.Get(), s.ai)
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		var sb strings.Builder
		sb.WriteString("date,live_sessions,live_minutes,vision_calls,file_reads,art_generations,routine_runs,workflow_replays,estimated_cost_usd\n")
		for _, d := range snap.RecentDays {
			sb.WriteString(fmt.Sprintf("%s,%d,%.2f,%d,%d,%d,%d,%d,%.4f\n",
				d.Date, d.LiveSessions, d.LiveMinutes, d.VisionCalls, d.FileReads, d.ArtGenerations, d.RoutineRuns, d.WorkflowReplays, d.EstimatedCostUS))
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="lavisto-usage-metrics.csv"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, sb.String())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := s.store.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"account": ResolveAccountProfile(cfg),
			"plan":    ResolvePlanEntitlements(cfg),
			"quota":   s.usage.ComputeQuota(cfg),
		})
	case http.MethodPost:
		var req struct {
			Email         *string `json:"email"`
			UpdateChannel *string `json:"updateChannel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err, "invalid account update payload")
			return
		}
		if req.Email != nil {
			if err := ValidateEmailAddress(*req.Email); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
		}
		if err := s.store.Update(func(c *AppConfig) {
			if req.Email != nil {
				c.LicenseEmail = strings.TrimSpace(*req.Email)
			}
			if req.UpdateChannel != nil {
				c.UpdateChannel = NormalizeUpdateChannel(*req.UpdateChannel)
			}
		}); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		cfg := s.store.Get()
		s.audit.Record("account", "update_profile", NormalizeUpdateChannel(cfg.UpdateChannel), "allowed", "", true)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"account": ResolveAccountProfile(cfg),
			"plan":    ResolvePlanEntitlements(cfg),
			"quota":   s.usage.ComputeQuota(cfg),
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleSubscriptionActivate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		LicenseKey string `json:"licenseKey"`
		Email      string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONDecodeError(w, err, "invalid request")
		return
	}
	if err := ValidateEmailAddress(req.Email); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	parsed, err := ParseAndValidateSubscriptionLicense(req.LicenseKey)
	if err != nil {
		s.audit.Record("account", "subscription_activate", "invalid_license", "blocked", err.Error(), true)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	nowISO := time.Now().Format(time.RFC3339)
	if err := s.store.Update(func(c *AppConfig) {
		c.PlanTier = parsed.Tier
		c.LicenseKey = strings.ToUpper(strings.TrimSpace(req.LicenseKey))
		c.LicenseAccountID = parsed.AccountID
		if strings.TrimSpace(req.Email) != "" {
			c.LicenseEmail = strings.TrimSpace(req.Email)
		}
		c.LicenseStatus = "active"
		c.LicenseActivatedAt = nowISO
		c.LicenseExpiresAt = parsed.ExpiresAt
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg := s.store.Get()
	s.audit.Record("account", "subscription_activate", fmt.Sprintf("tier=%s key=%s", parsed.Tier, MaskLicenseKey(cfg.LicenseKey)), "allowed", "", true)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"plan":    ResolvePlanEntitlements(cfg),
		"account": ResolveAccountProfile(cfg),
		"quota":   s.usage.ComputeQuota(cfg),
	})
}

func (s *Server) handleSubscriptionReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if err := s.store.Update(func(c *AppConfig) {
		c.PlanTier = "byok"
		c.LicenseKey = ""
		c.LicenseAccountID = ""
		c.LicenseEmail = ""
		c.LicenseStatus = "byok"
		c.LicenseActivatedAt = ""
		c.LicenseExpiresAt = ""
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg := s.store.Get()
	s.audit.Record("account", "subscription_reset", "tier=byok", "allowed", "", true)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"plan":    ResolvePlanEntitlements(cfg),
		"account": ResolveAccountProfile(cfg),
		"quota":   s.usage.ComputeQuota(cfg),
	})
}

// =========================================================================
// Feature 2: "What Was Sent to Google" Transparency API
// =========================================================================

func (s *Server) handleTransparencySent(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		kind := strings.TrimSpace(r.URL.Query().Get("kind"))
		limit := 60
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= maxSentLogEntries {
				limit = n
			}
		}
		items := s.sent.List(kind, limit)
		if items == nil {
			items = []SentPayloadEntry{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"entries": items,
			"counts":  s.sent.SummaryCounts(),
		})
	case http.MethodPost:
		var req struct {
			Kind          string `json:"kind"`
			Source        string `json:"source"`
			Summary       string `json:"summary"`
			SizeBytes     int    `json:"sizeBytes"`
			AIInitiated   bool   `json:"aiInitiated"`
			UserConfirmed bool   `json:"userConfirmed"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONDecodeError(w, err, "invalid JSON")
			return
		}
		k := strings.ToLower(strings.TrimSpace(req.Kind))
		switch k {
		case "screenshot", "file", "clipboard", "live_session":
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported transparency event kind"})
			return
		}
		rec := s.sent.Record(SentPayloadEntry{
			Kind:          k,
			Source:        req.Source,
			Summary:       req.Summary,
			SizeBytes:     req.SizeBytes,
			AIInitiated:   req.AIInitiated,
			UserConfirmed: req.UserConfirmed,
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "entry": rec})
	case http.MethodDelete:
		s.sent.Clear()
		s.audit.Record("privacy", "transparency_clear", "sent_log", "allowed", "", true)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

// =========================================================================
// Feature 4: Paint Coaching Lesson Recaps API
// =========================================================================

func (s *Server) handleLessons(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items := s.lessons.List()
		if items == nil {
			items = []LessonRecap{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"active": s.lessons.Active(),
			"items":  items,
		})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			var req struct {
				ID string `json:"id"`
			}
			_ = decodeOptionalJSON(r, &req)
			id = strings.TrimSpace(req.ID)
		}
		ok := s.lessons.Delete(id)
		writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleLessonStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Subject string `json:"subject"`
		AppName string `json:"appName"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	appName := strings.TrimSpace(req.AppName)
	var beforeB64 string
	if s.host != nil {
		if appName == "" {
			appName = s.host.GetActiveAppName()
		}
		if ok, _ := s.checkScreenPrivacy(); ok {
			if shot, _, _, err := s.captureRedactedMonitorJPEG(); err == nil {
				beforeB64 = shot
			}
		}
	}
	rec := s.lessons.StartLesson(req.Subject, appName, beforeB64)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lesson": rec})
}

func (s *Server) handleLessonStep(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Text       string `json:"text"`
		ShapeCount int    `json:"shapeCount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "step text is required"})
		return
	}
	rec, ok := s.lessons.RecordStep(req.Text, req.ShapeCount)
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active paint lesson"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lesson": rec})
}

func (s *Server) handleLessonFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Summary string `json:"summary"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeJSONDecodeError(w, err, "invalid JSON")
		return
	}
	var afterB64 string
	if s.host != nil {
		if ok, _ := s.checkScreenPrivacy(); ok {
			if shot, _, _, err := s.captureRedactedMonitorJPEG(); err == nil {
				afterB64 = shot
			}
		}
	}
	rec, ok := s.lessons.FinishLesson(afterB64, req.Summary)
	if !ok {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active paint lesson to finish"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lesson": rec})
}

func (s *Server) handleLessonImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	p, err := s.lessons.ImagePath(id, kind)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "lesson image not found"})
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "lesson image unavailable"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
