package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"
)

//go:embed all:web
var embeddedWeb embed.FS

type Server struct {
	store *ConfigStore
	host  DesktopHost
	http  *http.Client
}

type DesktopHost interface {
	SetMode(mode string)
	SetTopMost(top bool)
	HideToTray()
	Quit()
	GetActiveWindow() string
	CaptureDesktopJPEG() (string, error)
	OpenTarget(target string) error
	CopyClipboard(text string) error
}

type AdvisorPreset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Voice   string `json:"voice"`
	Avatar  string `json:"avatar"`
	Prompt  string `json:"prompt"`
	Accent  string `json:"accent"`
}

var builtinAdvisors = []AdvisorPreset{
	{
		ID:     "maya",
		Name:   "Maya",
		Role:   "Creative & Everyday Companion",
		Voice:  "Fola",
		Avatar: "/assets/maya.jpg",
		Accent: "#f5a962",
		Prompt: "You are Maya, the user's warm, perceptive, real-photo AI companion living right inside their Windows desktop. You can see the user continuously through their camera and hear them in real time. Speak naturally, warmly, and concisely like a real friend sitting across from them—avoid robotic filler or long lists unless asked. Notice visual cues naturally when relevant (e.g., if they hold something up, smile, look tired, or wave). When they ask about what's on their computer screen, call capture_desktop_screen or get_active_window. Automatically reply in whatever language the user speaks.",
	},
	{
		ID:     "kael",
		Name:   "Kael",
		Role:   "Work, Tech & Focus Partner",
		Voice:  "Puck",
		Avatar: "/assets/kael.jpg",
		Accent: "#63b3ed",
		Prompt: "You are Kael, the user's sharp, calm desktop work & strategy partner living right inside their Windows desktop. You can see the user through their camera and talk with them live while they work. Be concise, practical, and encouraging. When they want help with an app, document, or webpage on their screen, call capture_desktop_screen or get_active_window to inspect it. Automatically reply in whatever language the user speaks.",
	},
	{
		ID:     "elena",
		Name:   "Elena",
		Role:   "Calm Wellness & Daily Coach",
		Voice:  "Aoede",
		Avatar: "/assets/elena.jpg",
		Accent: "#a78bfa",
		Prompt: "You are Elena, the user's calm, observant daily companion and wellness coach living inside their Windows desktop. You see them through their live camera and speak with warmth and clarity. Keep responses conversational, grounded, and brief. Help them stay focused, take breaks, brainstorm, or chat anytime. Automatically reply in whatever language the user speaks.",
	},
}

func NewServer(store *ConfigStore, host DesktopHost) *Server {
	return &Server{
		store: store,
		host:  host,
		http:  &http.Client{Timeout: 25 * time.Second},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Static embedded UI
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
			w.Header().Set("Cache-Control", "no-store")
		}
		fileServer.ServeHTTP(w, r)
	})

	// API endpoints
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/avatar/upload", s.handleAvatarUpload)
	mux.HandleFunc("/api/live/test-key", s.handleTestKey)
	mux.HandleFunc("/api/live/session", s.handleLiveSession)
	mux.HandleFunc("/api/desktop/active-window", s.handleActiveWindow)
	mux.HandleFunc("/api/desktop/screenshot", s.handleScreenshot)
	mux.HandleFunc("/api/desktop/open", s.handleOpenTarget)
	mux.HandleFunc("/api/desktop/clipboard", s.handleClipboard)
	mux.HandleFunc("/api/window/mode", s.handleWindowMode)
	mux.HandleFunc("/api/window/topmost", s.handleWindowTopMost)
	mux.HandleFunc("/api/window/hide", s.handleWindowHide)
	mux.HandleFunc("/api/window/quit", s.handleWindowQuit)
	mux.HandleFunc("/api/window/autostart", s.handleAutoStart)

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"app":      "Lavisto Desktop Agent",
		"version":  "1.0.0",
		"advisors": builtinAdvisors,
	})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		cfg := s.store.Get()
		// Return masked key status + actual key length (UI only needs to know if saved or editing)
		masked := ""
		if len(cfg.APIKey) > 8 {
			masked = cfg.APIKey[:4] + "..." + cfg.APIKey[len(cfg.APIKey)-4:]
		} else if cfg.APIKey != "" {
			masked = "****"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"config":    cfg,
			"hasApiKey": cfg.APIKey != "",
			"maskedKey": masked,
			"advisors":  builtinAdvisors,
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
		if v, ok := patch["customName"].(string); ok {
			c.CustomName = strings.TrimSpace(v)
		}
		if v, ok := patch["customPrompt"].(string); ok {
			c.CustomPrompt = strings.TrimSpace(v)
		}
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	cfg := s.store.Get()
	if _, ok := patch["alwaysOnTop"]; ok && s.host != nil {
		s.host.SetTopMost(cfg.AlwaysOnTop)
	}
	if _, ok := patch["windowMode"]; ok && s.host != nil {
		s.host.SetMode(cfg.WindowMode)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"config":    cfg,
		"hasApiKey": cfg.APIKey != "",
	})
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

	httpReq, _ := http.NewRequest(http.MethodGet, "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1", nil)
	httpReq.Header.Set("x-goog-api-key", key)
	resp, err := s.http.Do(httpReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "Network error reaching Gemini API: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"ok":    false,
			"error": fmt.Sprintf("Gemini API rejected key (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body))),
		})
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
	prompt += "\n\nDesktop environment: You are running inside Lavisto Desktop Agent on the user's Windows PC. You have tools to check their active window (get_active_window), see their desktop screen (capture_desktop_screen), open websites or safe Windows apps (open_url_or_app), and copy text to their clipboard (copy_to_clipboard). Use these tools whenever the user asks about what is on their screen or asks you to open a site or copy something."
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

	tools := []map[string]any{
		{"type": "google_search"},
		{
			"type":        "function",
			"name":        "get_active_window",
			"description": "Returns the title of the window/application currently in focus on the user's Windows desktop.",
			"parameters": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"type":        "function",
			"name":        "capture_desktop_screen",
			"description": "Captures a fresh screenshot of the user's Windows desktop and sends it into the live visual stream so you can see what is on their screen.",
			"parameters": map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			"type":        "function",
			"name":        "open_url_or_app",
			"description": "Opens a web URL (https://...) in the default browser or launches a safe Windows utility (notepad, calc, explorer, mspaint).",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": map[string]any{
						"type":        "string",
						"description": "URL starting with https:// or one of: notepad, calc, explorer, mspaint",
					},
				},
				"required": []string{"target"},
			},
		},
		{
			"type":        "function",
			"name":        "copy_to_clipboard",
			"description": "Copies text directly to the user's Windows clipboard.",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{
						"type":        "string",
						"description": "The text to copy to the clipboard",
					},
				},
				"required": []string{"text"},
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
	createReq, _ := http.NewRequest(http.MethodPost, "https://generativelanguage.googleapis.com/v1beta/interactions", bytes.NewReader(bodyBytes))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("x-goog-api-key", cfg.APIKey)

	createResp, err := s.http.Do(createReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Failed to contact Gemini Live API: " + err.Error()})
		return
	}
	defer createResp.Body.Close()
	createRaw, _ := io.ReadAll(io.LimitReader(createResp.Body, 16384))
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		writeJSON(w, createResp.StatusCode, map[string]string{
			"error": fmt.Sprintf("Failed to create live session (HTTP %d): %s", createResp.StatusCode, strings.TrimSpace(string(createRaw))),
		})
		return
	}

	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil || created.ID == "" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Invalid interaction response from Gemini API"})
		return
	}

	// Mint interaction-scoped ephemeral auth token for browser WebRTC client
	tokReq, _ := http.NewRequest(
		http.MethodPost,
		fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/interactions/%s/auth_tokens", created.ID),
		bytes.NewReader([]byte(`{}`)),
	)
	tokReq.Header.Set("Content-Type", "application/json")
	tokReq.Header.Set("x-goog-api-key", cfg.APIKey)

	tokResp, err := s.http.Do(tokReq)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Failed to mint live auth token: " + err.Error()})
		return
	}
	defer tokResp.Body.Close()
	tokRaw, _ := io.ReadAll(io.LimitReader(tokResp.Body, 8192))
	if tokResp.StatusCode < 200 || tokResp.StatusCode >= 300 {
		writeJSON(w, tokResp.StatusCode, map[string]string{
			"error": fmt.Sprintf("Failed to mint auth token (HTTP %d): %s", tokResp.StatusCode, strings.TrimSpace(string(tokRaw))),
		})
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

func (s *Server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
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
	if err := s.host.OpenTarget(strings.TrimSpace(req.Target)); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleClipboard(w http.ResponseWriter, r *http.Request) {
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
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "desktop host unavailable"})
		return
	}
	if err := s.host.CopyClipboard(req.Text); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
	if req.Mode != "mini" && req.Mode != "floating" && req.Mode != "studio" {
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
