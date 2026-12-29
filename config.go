package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const AppVersion = "2.6.0"

type AppConfig struct {
	APIKey                string `json:"-"`
	APIKeyEnc             string `json:"apiKeyEnc,omitempty"`
	LegacyAPIKey          string `json:"apiKey,omitempty"`
	AdvisorID             string `json:"advisorId"`
	Voice                 string `json:"voice"`
	Language              string `json:"language"`
	WindowMode            string `json:"windowMode"` // "floating" | "mini" | "docked" | "studio"
	AlwaysOnTop           bool   `json:"alwaysOnTop"`
	FramelessFloating     bool   `json:"framelessFloating"`
	ReplaceCopilot        bool   `json:"replaceCopilot"`
	AllowUIControl        bool   `json:"allowUIControl"`
	AutoAppCoach          bool   `json:"autoAppCoach"`
	BriefingEnabled       bool   `json:"briefingEnabled"`
	BriefingTime          string `json:"briefingTime"`     // "HH:MM" 24h local time
	BriefingTopics        string `json:"briefingTopics"`   // e.g. "weather, top tech news, my tasks"
	LastBriefingDate      string `json:"lastBriefingDate"` // "YYYY-MM-DD"
	SmartClipboard        bool   `json:"smartClipboard"`
	SubtitleOverlay       bool   `json:"subtitleOverlay"`
	TranslateTargetLang   string `json:"translateTargetLang"` // "" = live captions, or e.g. "Persian", "Spanish"
	WellnessCoach         bool   `json:"wellnessCoach"`
	WellnessIntervalMin   int    `json:"wellnessIntervalMin"`
	SystemAudioEnabled    bool   `json:"systemAudioEnabled"`
	Opacity               int    `json:"opacity"` // 45..100
	AutoConnect           bool   `json:"autoConnect"`
	CameraEnabled         bool   `json:"cameraEnabled"`
	MicEnabled            bool   `json:"micEnabled"`
	ProactiveVision       bool   `json:"proactiveVision"`
	ContinuousScreenWatch bool   `json:"continuousScreenWatch"`
	AutoMuteMeetings      bool   `json:"autoMuteMeetings"`
	PushToTalk            bool   `json:"pushToTalk"`
	WakeWord              string `json:"wakeWord"`
	StartWithWindows      bool   `json:"startWithWindows"`
	CustomName            string `json:"customName"`
	CustomPrompt          string `json:"customPrompt"`
	CustomApprovedApps    string `json:"customApprovedApps"`
	CameraDeviceID        string `json:"cameraDeviceId"`
	MicDeviceID           string `json:"micDeviceId"`
	SpeakerDeviceID       string `json:"speakerDeviceId"`
	HasCustomAvatar       bool   `json:"hasCustomAvatar"`
}

type ConfigStore struct {
	mu     sync.RWMutex
	dir    string
	path   string
	avatar string
	config AppConfig
}

func defaultConfig() AppConfig {
	return AppConfig{
		AdvisorID:             "maya",
		Voice:                 "Fola",
		Language:              "en-US",
		WindowMode:            "floating",
		AlwaysOnTop:           true,
		FramelessFloating:     true,
		AutoAppCoach:          true,
		BriefingEnabled:       false,
		BriefingTime:          "09:00",
		BriefingTopics:        "today's weather, top headlines, and my reminders",
		LastBriefingDate:      "",
		SmartClipboard:        true,
		SubtitleOverlay:       false,
		TranslateTargetLang:   "",
		WellnessCoach:         false,
		WellnessIntervalMin:   20,
		SystemAudioEnabled:    false,
		Opacity:               100,
		AutoConnect:           true,
		CameraEnabled:         true,
		MicEnabled:            true,
		ProactiveVision:       true,
		ContinuousScreenWatch: false,
		AutoMuteMeetings:      true,
		PushToTalk:            false,
		WakeWord:              "",
		StartWithWindows:      false,
		CustomName:            "My Companion",
		CustomPrompt:          "",
		CustomApprovedApps:    "",
	}
}

func NewConfigStore() *ConfigStore {
	baseDir, err := os.UserConfigDir()
	if err != nil || baseDir == "" {
		baseDir = "."
	}
	dir := filepath.Join(baseDir, "LavistoDesktopAgent")
	_ = os.MkdirAll(dir, 0o700)

	cs := &ConfigStore{
		dir:    dir,
		path:   filepath.Join(dir, "config.json"),
		avatar: filepath.Join(dir, "custom-avatar.jpg"),
		config: defaultConfig(),
	}
	cs.load()
	return cs
}

func (cs *ConfigStore) Dir() string {
	return cs.dir
}

func (cs *ConfigStore) load() {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	migratedLegacy := false
	data, err := os.ReadFile(cs.path)
	if err == nil {
		loaded := defaultConfig()
		if json.Unmarshal(data, &loaded) == nil {
			if loaded.AdvisorID == "" {
				loaded.AdvisorID = "maya"
			}
			if loaded.Voice == "" {
				loaded.Voice = "Fola"
			}
			if loaded.Language == "" {
				loaded.Language = "en-US"
			}
			if loaded.WindowMode == "" {
				loaded.WindowMode = "floating"
			}
			if loaded.Opacity < 45 || loaded.Opacity > 100 {
				loaded.Opacity = 100
			}
			// Decrypt DPAPI-protected key, or auto-migrate legacy plaintext apiKey
			if loaded.APIKeyEnc != "" {
				if plain, err := unprotectSecret(loaded.APIKeyEnc); err == nil {
					loaded.APIKey = strings.TrimSpace(plain)
				}
			}
			if loaded.APIKey == "" && strings.TrimSpace(loaded.LegacyAPIKey) != "" {
				loaded.APIKey = strings.TrimSpace(loaded.LegacyAPIKey)
				migratedLegacy = true
			}
			loaded.LegacyAPIKey = ""
			cs.config = loaded
		}
	}
	if _, err := os.Stat(cs.avatar); err == nil {
		cs.config.HasCustomAvatar = true
	} else {
		cs.config.HasCustomAvatar = false
	}
	cs.config.StartWithWindows = platformGetAutoStart()
	if platformGetCopilotTakeover() {
		cs.config.ReplaceCopilot = true
	}
	if migratedLegacy {
		_ = cs.persistLocked()
	}
}

func (cs *ConfigStore) persistLocked() error {
	toSave := cs.config
	toSave.LegacyAPIKey = ""
	if toSave.APIKey != "" {
		if enc, err := protectSecret(toSave.APIKey); err == nil {
			toSave.APIKeyEnc = enc
		} else {
			toSave.LegacyAPIKey = toSave.APIKey
		}
	} else {
		toSave.APIKeyEnc = ""
	}
	data, err := json.MarshalIndent(toSave, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cs.path, data, 0o600)
}

func (cs *ConfigStore) Get() AppConfig {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	c := cs.config
	c.APIKeyEnc = ""
	c.LegacyAPIKey = ""
	return c
}

func (cs *ConfigStore) Update(fn func(*AppConfig)) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	fn(&cs.config)
	cs.config.APIKey = strings.TrimSpace(cs.config.APIKey)
	if cs.config.Opacity < 45 {
		cs.config.Opacity = 45
	}
	if cs.config.Opacity > 100 {
		cs.config.Opacity = 100
	}
	if _, err := os.Stat(cs.avatar); err == nil {
		cs.config.HasCustomAvatar = true
	}
	return cs.persistLocked()
}

func (cs *ConfigStore) SaveCustomAvatar(dataURL string) error {
	raw := dataURL
	if idx := strings.Index(raw, ","); idx != -1 {
		raw = raw[idx+1:]
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return err
	}
	if err := os.WriteFile(cs.avatar, decoded, 0o600); err != nil {
		return err
	}
	return cs.Update(func(c *AppConfig) {
		c.HasCustomAvatar = true
		c.AdvisorID = "custom"
	})
}

func (cs *ConfigStore) CustomAvatarPath() string {
	return cs.avatar
}
