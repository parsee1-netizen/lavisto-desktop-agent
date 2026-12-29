package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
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
)

//go:embed all:web
var embeddedWeb embed.FS

const (
	githubRepo       = "parsee1-netizen/lavisto-desktop-agent"
	updateVersionURL = "https://raw.githubusercontent.com/parsee1-netizen/lavisto-desktop-agent/main/version.json"
	installerRawURL  = "https://github.com/parsee1-netizen/lavisto-desktop-agent/raw/main/Lavisto-Agent-Setup.msi"
)

type Server struct {
	store        *ConfigStore
	assistant    *AssistantStore
	workflows    *WorkflowStore
	routines     *RoutineStore
	usage        *UsageStore
	ai           *AIReliabilityTracker
	host         DesktopHost
	http         *http.Client
	sessionToken string
	limiter      *RateLimiter
	clipMu       sync.Mutex
	lastClipHash string
	clipInit     bool
}

type DesktopHost interface {
	SetMode(mode string)
	SetTopMost(top bool)
	SetFrameless(frameless bool)
	SetOpacity(percent int)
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

func NewServer(store *ConfigStore, assistant *AssistantStore, workflows *WorkflowStore, routines *RoutineStore, usage *UsageStore, host DesktopHost) *Server {
	if usage == nil && store != nil {
		usage = NewUsageStore(store.Dir())
	}
	return &Server{
		store:        store,
		assistant:    assistant,
		workflows:    workflows,
		routines:     routines,
		usage:        usage,
		ai:           globalAIReliability,
		host:         host,
		http:         &http.Client{Timeout: 45 * time.Second},
		sessionToken: generateSessionToken(),
		limiter:      NewRateLimiter(),
	}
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
			rawHTML, err := fs.ReadFile(webFS, "index.html")
			if err != nil {
				http.Error(w, "UI asset missing", http.StatusInternalServerError)
				return
			}
			// Inject per-launch CSRF/API session token into served HTML head (never cached)
			metaTag := fmt.Sprintf(`<meta name="lavisto-token" content="%s" />`, s.sessionToken)
			rendered := strings.Replace(string(rawHTML), "</head>", "  "+metaTag+"\n</head>", 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
			_, _ = io.WriteString(w, rendered)
			return
		}
		fileServer.ServeHTTP(w, r)
	})

	// Core config, Privacy & Live API
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/privacy", s.handlePrivacy)
	mux.HandleFunc("/api/avatar/upload", s.handleAvatarUpload)
	mux.HandleFunc("/api/live/test-key", s.handleTestKey)
	mux.HandleFunc("/api/live/session", s.handleLiveSession)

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
	mux.HandleFunc("/api/window/topmost", s.handleWindowTopMost)
	mux.HandleFunc("/api/window/frameless", s.handleWindowFrameless)
	mux.HandleFunc("/api/window/opacity", s.handleWindowOpacity)
	mux.HandleFunc("/api/window/drag", s.handleWindowDrag)
	mux.HandleFunc("/api/window/hide", s.handleWindowHide)
	mux.HandleFunc("/api/window/quit", s.handleWindowQuit)
	mux.HandleFunc("/api/window/autostart", s.handleAutoStart)

	// Living Memory, Reminders & Voice Notes
	mux.HandleFunc("/api/memory", s.handleMemory)
	mux.HandleFunc("/api/reminders", s.handleReminders)
	mux.HandleFunc("/api/reminders/due", s.handleDueReminders)
	mux.HandleFunc("/api/notes", s.handleNotes)

	// Follow-Me App Learning, Paint Coach, Voice Typing, File Q&A, Routines, Files & Art Ref
	mux.HandleFunc("/api/learn/start", s.handleLearnStart)
	mux.HandleFunc("/api/learn/stop", s.handleLearnStop)
	mux.HandleFunc("/api/learn/status", s.handleLearnStatus)
	mux.HandleFunc("/api/workflows", s.handleWorkflows)
	mux.HandleFunc("/api/workflows/replay", s.handleWorkflowReplay)
	mux.HandleFunc("/api/workflows/stop-replay", s.handleWorkflowStopReplay)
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

	// P2: Usage Tracking, AI Health Telemetry & Subscription Integration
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

// handleHealth intentionally exposes only non-sensitive liveness info (no prompts or config).
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"app":     "Lavisto Desktop Agent",
		"version": AppVersion,
	})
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
			"config":    cfg,
			"version":   AppVersion,
			"hasApiKey": cfg.APIKey != "",
			"maskedKey": masked,
			"advisors":  builtinAdvisors,
			"notesDir":  s.assistant.NotesDir(),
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

	err := s.store.Update(func(c *AppConfig) {
		if v, ok := patch["apiKey"].(string); ok {
			c.APIKey = strings.TrimSpace(v)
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
		if v, ok := patch["windowMode"].(string); ok && v != "" {
			c.WindowMode = v
		}
		if v, ok := patch["alwaysOnTop"].(bool); ok {
			c.AlwaysOnTop = v
		}
		if v, ok := patch["framelessFloating"].(bool); ok {
			c.FramelessFloating = v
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
		if v, ok := patch["privacyPaused"].(bool); ok {
			c.PrivacyPaused = v
		}
		if v, ok := patch["allowCamera"].(bool); ok {
			c.AllowCamera = v
		}
		if v, ok := patch["allowMicrophone"].(bool); ok {
			c.AllowMicrophone = v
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
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	cfg := s.store.Get()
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
		"ok":        true,
		"config":    cfg,
		"hasApiKey": cfg.APIKey != "",
	})
}

func (s *Server) checkScreenPrivacy() (bool, string) {
	cfg := s.store.Get()
	if cfg.PrivacyPaused {
		return false, "Privacy Pause is ON — resume privacy controls to allow screen vision."
	}
	if !cfg.AllowScreenCapture {
		return false, "Screen capture is disabled in Privacy Controls (Studio → Desktop)."
	}
	if cfg.SensitiveWindowMask && s.host != nil {
		if sensitive, label := IsSensitiveWindow(s.host.GetActiveAppName(), s.host.GetActiveWindow()); sensitive {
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
			sensitive, label = IsSensitiveWindow(s.host.GetActiveAppName(), s.host.GetActiveWindow())
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                  true,
			"privacyPaused":       cfg.PrivacyPaused,
			"allowCamera":         cfg.AllowCamera,
			"allowMicrophone":     cfg.AllowMicrophone,
			"allowScreenCapture":  cfg.AllowScreenCapture,
			"allowClipboard":      cfg.AllowClipboard,
			"sensitiveWindowMask": cfg.SensitiveWindowMask,
			"sensitiveActive":     sensitive,
			"sensitiveApp":        label,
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
	if err := s.store.Update(func(c *AppConfig) {
		if v, ok := patch["privacyPaused"].(bool); ok {
			c.PrivacyPaused = v
			if v {
				c.ContinuousScreenWatch = false
			}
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
			if !v {
				c.ContinuousScreenWatch = false
			}
		}
		if v, ok := patch["allowClipboard"].(bool); ok {
			c.AllowClipboard = v
		}
		if v, ok := patch["sensitiveWindowMask"].(bool); ok {
			c.SensitiveWindowMask = v
		}
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	cfg := s.store.Get()
	if cfg.PrivacyPaused && s.host != nil {
		s.host.ClearCanvasGuide()
		s.host.UpdateSubtitleOverlay(false, "", "")
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
}

func (s *Server) handleAvatarUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		DataURL string `json:"dataUrl"`
		Name    string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 10<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid upload"})
		return
	}
	if err := s.store.SaveCustomAvatar(req.DataURL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		_ = s.store.Update(func(c *AppConfig) {
			c.CustomName = strings.TrimSpace(req.Name)
		})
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
	_ = json.NewDecoder(r.Body).Decode(&req)
	key := strings.TrimSpace(req.APIKey)
	if key == "" {
		key = s.store.Get().APIKey
	}
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Please enter a Gemini API key."})
		return
	}

	status, _, err := DoGeminiJSON(s.http, s.ai, "test_key", http.MethodGet, "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1", key, nil, 2)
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
	if cfg.ProactiveVision {
		prompt += "\n\nProactive Vision is ON: If you clearly see the user wave at you, hold an object up to the camera to show you, or return to their desk after being away, greet them or comment briefly and naturally."
	}
	prompt += s.assistant.FormatMemoriesForPrompt()
	prompt += s.workflows.FormatWorkflowsForPrompt()
	if cfg.TranslateTargetLang != "" {
		prompt += fmt.Sprintf("\n\nLIVE TRANSLATION MODE ACTIVE (%s): Whenever you hear speech in another language (from the user or their PC speakers), immediately translate it concisely and naturally into %s.", cfg.TranslateTargetLang, cfg.TranslateTargetLang)
	}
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

	systemPrompt, voice := s.resolvePersona(cfg)
	lang := cfg.Language
	if lang == "" {
		lang = "en-US"
	}

	genCfg := map[string]any{
		"thinking_level": "minimal",
		"speech_config": []map[string]any{
			{
				"voice":    voice,
				"language": lang,
			},
		},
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
	createStatus, createRaw, err := DoGeminiJSON(s.http, s.ai, "live_session", http.MethodPost, "https://generativelanguage.googleapis.com/v1beta/interactions", cfg.APIKey, bodyBytes, 3)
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
	tokPayload, _ := json.Marshal(map[string]string{
		"expire_time": time.Now().UTC().Add(6 * time.Hour).Format(time.RFC3339),
	})
	tokStatus, tokRaw, err := DoGeminiJSON(
		s.http, s.ai, "live_auth_token", http.MethodPost,
		fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/interactions/%s/auth_tokens", created.ID),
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
		"interactionId": created.ID,
		"authToken":     tok.AuthToken,
		"model":         "gemini-live-1",
	})
}

func (s *Server) handleActiveWindow(w http.ResponseWriter, r *http.Request) {
	title := ""
	if s.host != nil {
		title = s.host.GetActiveWindow()
	}
	writeJSON(w, http.StatusOK, map[string]string{"title": title})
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
		if cfg.SensitiveWindowMask {
			sensitiveActive, sensitiveApp = IsSensitiveWindow(appName, title)
		}

		// P0 Privacy: Never watch or preview clipboard when Privacy Pause, AllowClipboard=false, or a Sensitive Window is active
		if cfg.SmartClipboard && cfg.AllowClipboard && !cfg.PrivacyPaused && !sensitiveActive {
			if clip, err := s.host.ReadClipboard(); err == nil {
				trimmed := strings.TrimSpace(clip)
				if len(trimmed) >= 12 && len(trimmed) <= 12000 {
					sum := sha256.Sum256([]byte(trimmed))
					hHex := hex.EncodeToString(sum[:8])
					s.clipMu.Lock()
					if !s.clipInit {
						s.clipInit = true
						s.lastClipHash = hHex
					} else if hHex != s.lastClipHash {
						s.lastClipHash = hHex
						clipboardChanged = true
						clipboardLen = len(trimmed)
						prev := strings.ReplaceAll(strings.ReplaceAll(trimmed, "\r", " "), "\n", " ")
						if len(prev) > 90 {
							prev = prev[:90] + "..."
						}
						clipboardPreview = prev
					}
					s.clipMu.Unlock()
				}
			}
		}
	}
	matched := s.workflows.MatchForApp(appName, title)
	writeJSON(w, http.StatusOK, map[string]any{
		"activeWindow":     title,
		"activeApp":        appName,
		"inMeeting":        inMeeting,
		"meetingApp":       meetingApp,
		"matchedWorkflows": matched,
		"learnStatus":      s.workflows.Status(),
		"clipboardChanged": clipboardChanged,
		"clipboardPreview": clipboardPreview,
		"clipboardLen":     clipboardLen,
		"privacyPaused":    cfg.PrivacyPaused,
		"sensitiveActive":  sensitiveActive,
		"sensitiveApp":     sensitiveApp,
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
	b64, err := s.host.CaptureDesktopJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"mimeType": "image/jpeg", "data": b64})
}

func (s *Server) handleOpenTarget(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Target string `json:"target"`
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
	if err := s.host.OpenTarget(target, extra); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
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
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Clipboard reading is paused by Privacy Controls."})
			return
		}
		if cfg.SensitiveWindowMask {
			if sensitive, label := IsSensitiveWindow(s.host.GetActiveAppName(), s.host.GetActiveWindow()); sensitive {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("Clipboard read masked while %s is active.", label)})
				return
			}
		}
		text, err := s.host.ReadClipboard()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "text": text})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if err := s.host.CopyClipboard(req.Text); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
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
	if err := s.host.MediaControl(strings.TrimSpace(req.Action)); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSystemControl(w http.ResponseWriter, r *http.Request) {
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
	if err := s.host.WindowsSystemControl(strings.TrimSpace(req.Action)); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": req.Action})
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
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	status, err := s.host.SetCopilotTakeover(req.Enabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_ = s.store.Update(func(c *AppConfig) {
		c.ReplaceCopilot = req.Enabled
		if req.Enabled {
			c.StartWithWindows = platformGetAutoStart()
		}
	})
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
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Mode != "mini" && req.Mode != "floating" && req.Mode != "docked" && req.Mode != "studio" {
		req.Mode = "floating"
	}
	_ = s.store.Update(func(c *AppConfig) { c.WindowMode = req.Mode })
	if s.host != nil {
		s.host.SetMode(req.Mode)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": req.Mode})
}

func (s *Server) handleWindowTopMost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		AlwaysOnTop bool `json:"alwaysOnTop"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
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
	_ = json.NewDecoder(r.Body).Decode(&req)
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
	_ = json.NewDecoder(r.Body).Decode(&req)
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
	_ = json.NewDecoder(r.Body).Decode(&req)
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
		_ = json.NewDecoder(r.Body).Decode(&req)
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
		_ = json.NewDecoder(r.Body).Decode(&req)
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

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	req, _ := http.NewRequest(http.MethodGet, updateVersionURL, nil)
	req.Header.Set("User-Agent", "LavistoDesktopAgent/"+AppVersion)
	resp, err := s.http.Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"currentVersion":  AppVersion,
			"latestVersion":   AppVersion,
			"updateAvailable": false,
			"downloadUrl":     installerRawURL,
		})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusOK, map[string]any{
			"currentVersion":  AppVersion,
			"latestVersion":   AppVersion,
			"updateAvailable": false,
			"downloadUrl":     installerRawURL,
		})
		return
	}
	var meta struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
		SHA256      string `json:"sha256"`
		Signature   string `json:"signature"`
		Notes       string `json:"notes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&meta); err != nil || meta.Version == "" {
		meta.Version = AppVersion
	}
	dl := strings.TrimSpace(meta.DownloadURL)
	if dl == "" || !IsAllowedUpdateURL(dl) {
		dl = installerRawURL
	}
	sigErr := VerifyUpdateManifestSignature(meta.Version, dl, meta.SHA256, meta.Signature, releaseManifestPubKeyB64)
	updateAvail := isNewerVersion(meta.Version, AppVersion) && sigErr == nil
	writeJSON(w, http.StatusOK, map[string]any{
		"currentVersion":  AppVersion,
		"latestVersion":   meta.Version,
		"updateAvailable": updateAvail,
		"downloadUrl":     dl,
		"sha256":          strings.ToLower(strings.TrimSpace(meta.SHA256)),
		"verifiedSource":  IsAllowedUpdateURL(dl),
		"signatureValid":  sigErr == nil,
		"notes":           meta.Notes,
	})
}

// handleUpdateVerifyDownload securely downloads the HTTPS update installer from the pinned GitHub repo,
// verifies its SHA-256 digest against the manifest BEFORE launching, and rejects tampered downloads.
func (s *Server) handleUpdateVerifyDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		DownloadURL string `json:"downloadUrl"`
		ExpectedSHA string `json:"sha256"`
		Version     string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	dl := strings.TrimSpace(req.DownloadURL)
	if dl == "" {
		dl = installerRawURL
	}
	if !IsAllowedUpdateURL(dl) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "update URL rejected by pinned HTTPS domain policy"})
		return
	}
	httpReq, _ := http.NewRequest(http.MethodGet, dl, nil)
	httpReq.Header.Set("User-Agent", "LavistoDesktopAgent/"+AppVersion)
	dlClient := &http.Client{
		Timeout: 120 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 5 || !IsAllowedUpdateURL(r.URL.String()) {
				return fmt.Errorf("blocked untrusted redirect during update download")
			}
			return nil
		},
	}
	resp, err := dlClient.Do(httpReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to download update: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("update download returned HTTP %d", resp.StatusCode)})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 80<<20))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed reading update installer"})
		return
	}
	if strings.TrimSpace(req.ExpectedSHA) != "" {
		if err := VerifySHA256Bytes(raw, req.ExpectedSHA); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
	}
	sum := sha256.Sum256(raw)
	actualHex := hex.EncodeToString(sum[:])

	home, _ := os.UserHomeDir()
	dlDir := filepath.Join(home, "Downloads")
	_ = os.MkdirAll(dlDir, 0o755)
	verSlug := SanitizeFilename(req.Version)
	if verSlug == "uploaded-file" || verSlug == "" {
		verSlug = "latest"
	}
	outPath := filepath.Join(dlDir, fmt.Sprintf("Lavisto-Agent-Setup-v%s.msi", verSlug))
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"path":     outPath,
		"sha256":   actualHex,
		"verified": strings.TrimSpace(req.ExpectedSHA) != "",
		"sizeBytes": len(raw),
	})
}

func (s *Server) handleLearnStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Goal string `json:"goal"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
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
	_ = json.NewDecoder(r.Body).Decode(&req)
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
	case http.MethodDelete:
		var req struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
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
	if !s.store.Get().AllowUIControl {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "UI Control is currently OFF for safety. Turn ON 'Allow Lavisto to Click & Replay Steps' in Studio → Learn & Skills first.",
		})
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "workflow id is required"})
		return
	}
	if err := s.workflows.StartReplay(req.ID, s.host); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWorkflowStopReplay(w http.ResponseWriter, r *http.Request) {
	s.workflows.StopReplay()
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
	b64, bounds, err := s.host.CaptureActiveMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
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
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	if !s.store.Get().AllowUIControl {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "UI Control is currently OFF for safety. Turn ON 'Allow Lavisto to Click & Replay Steps' in Studio → Skills & Mem first (or ask me to point at it with a spotlight instead).",
		})
		return
	}
	var req struct {
		Description string `json:"description"`
		DoubleClick bool   `json:"doubleClick"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Description) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "description is required"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	b64, bounds, err := s.host.CaptureActiveMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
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
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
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
	b64, bounds, err := s.host.CaptureActiveMonitorJPEG()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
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
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"title":       guide.Title,
		"canvasFound": guide.CanvasFound,
		"steps":       guide.Steps,
		"shapeCount":  len(guide.Shapes),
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
	if !s.store.Get().AllowUIControl {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "UI Control is OFF for safety. Turn ON 'Allow Lavisto to Click & Replay Steps' in Studio → Skills & Mem to let Lavisto paint demo strokes (or let Lavisto project tracing guide lines for you to paint!).",
		})
		return
	}
	var req struct {
		Points []NormPoint `json:"points"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Points) < 2 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least 2 points are required"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	_, bounds, err := s.host.CaptureActiveMonitorJPEG()
	if err != nil {
		bounds = ScreenBounds{Left: 0, Top: 0, Width: 1920, Height: 1080}
	}
	if err := s.host.DrawMouseStroke(req.Points, bounds); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pointsDrawn": len(req.Points)})
}

func (s *Server) handleTypeIntoApp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if !s.store.Get().AllowUIControl {
		writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "UI Control is OFF for safety. Turn ON 'Allow Lavisto to Click, Type & Replay' in Studio → Skills & Mem to type directly into apps (or ask me to copy it to your clipboard instead).",
		})
		return
	}
	var req struct {
		Text       string `json:"text"`
		PressEnter bool   `json:"pressEnter"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Text == "" && !req.PressEnter) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if err := s.host.TypeTextIntoActiveApp(req.Text, req.PressEnter); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "charsTyped": len([]rune(req.Text))})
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
	// Allow up to 18 MB JSON payload (~12 MB PDF base64)
	if err := json.NewDecoder(io.LimitReader(r.Body, 18<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file too large or invalid JSON (max ~12 MB)"})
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
	b64, err := s.host.CaptureScreenRegionInteractive()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.usage.RecordEvent("vision_call", 0)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mimeType": "image/jpeg", "data": b64})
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
		_ = json.NewDecoder(r.Body).Decode(&req)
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
	var req struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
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
	if s.host != nil {
		if rt.Theme == "dark_mode" || rt.Theme == "light_mode" {
			if err := s.host.WindowsSystemControl(rt.Theme); err == nil {
				actionsDone = append(actionsDone, rt.Theme)
			}
		}
		for _, app := range rt.OpenApps {
			if err := s.host.OpenTarget(app, extra); err == nil {
				actionsDone = append(actionsDone, "opened "+app)
			}
		}
		if rt.WindowMode == "mini" || rt.WindowMode == "floating" || rt.WindowMode == "docked" || rt.WindowMode == "studio" {
			_ = s.store.Update(func(c *AppConfig) { c.WindowMode = rt.WindowMode })
			s.host.SetMode(rt.WindowMode)
			actionsDone = append(actionsDone, "mode:"+rt.WindowMode)
		}
		if rt.MediaAction != "" {
			if err := s.host.MediaControl(rt.MediaAction); err == nil {
				actionsDone = append(actionsDone, "media:"+rt.MediaAction)
			}
		}
	}
	if rt.FocusMinutes > 0 {
		s.assistant.AddReminder(fmt.Sprintf("%s focus sprint complete!", rt.Name), float64(rt.FocusMinutes))
		actionsDone = append(actionsDone, fmt.Sprintf("%dm timer", rt.FocusMinutes))
	}
	s.usage.RecordEvent("routine_run", 0)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"routine":     rt,
		"actionsDone": actionsDone,
	})
}

func (s *Server) handleSearchLocalFiles(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	ext := strings.TrimSpace(r.URL.Query().Get("ext"))
	items := SearchLocalFiles(q, ext)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

func (s *Server) handleReadLocalFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Path     string `json:"path"`
		Question string `json:"question"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file path is required"})
		return
	}
	clean := filepath.Clean(req.Path)
	if !IsSafeUserFilePath(clean) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "access limited to safe non-executable files in Documents, Downloads, Desktop, and Pictures/Lavisto Art"})
		return
	}
	if !IsAllowedReadableFile(clean) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "file type is blocked or unsupported for local reading"})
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
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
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
	art, err := GenerateReferenceImageWithGemini(s.store.Get().APIKey, s.http, req.Prompt, req.AspectRatio)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	s.usage.RecordEvent("art_generate", 0)
	if req.OpenInPaint && s.host != nil && art.FilePath != "" {
		if art.Mode == "raster" {
			_ = s.host.OpenInPaint(art.FilePath)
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
		_ = os.WriteFile(targetPath, decoded, 0o644)
	}
	if targetPath == "" || !IsSafeUserFilePath(targetPath) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid art image path required"})
		return
	}
	if err := s.host.OpenInPaint(targetPath); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "filePath": targetPath})
}

// =========================================================================
// P2: Usage Tracking, AI Reliability Metrics & Subscription Management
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
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Minutes <= 0 || req.Minutes > 15 {
		req.Minutes = 1.0
	}
	s.usage.RecordEvent("live_minutes", req.Minutes)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUsageExport(w http.ResponseWriter, r *http.Request) {
	snap := s.usage.Snapshot(s.store.Get(), s.ai)
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		var sb strings.Builder
		sb.WriteString("date,live_sessions,live_minutes,vision_calls,file_reads,art_generations,routine_runs,estimated_cost_usd\n")
		for _, d := range snap.RecentDays {
			sb.WriteString(fmt.Sprintf("%s,%d,%.2f,%d,%d,%d,%d,%.4f\n",
				d.Date, d.LiveSessions, d.LiveMinutes, d.VisionCalls, d.FileReads, d.ArtGenerations, d.RoutineRuns, d.EstimatedCostUS))
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="lavisto-usage-metrics.csv"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, sb.String())
		return
	}
	writeJSON(w, http.StatusOK, snap)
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
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	tier, err := ValidateSubscriptionLicense(req.LicenseKey)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.Update(func(c *AppConfig) {
		c.PlanTier = tier
		c.LicenseKey = strings.TrimSpace(req.LicenseKey)
		c.LicenseEmail = strings.TrimSpace(req.Email)
		c.LicenseStatus = "active"
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"plan": ResolvePlanEntitlements(s.store.Get()),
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
		c.LicenseEmail = ""
		c.LicenseStatus = "byok"
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"plan": ResolvePlanEntitlements(s.store.Get()),
	})
}




