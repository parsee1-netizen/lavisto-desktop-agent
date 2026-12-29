package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type AppConfig struct {
	APIKey           string `json:"apiKey"`
	AdvisorID        string `json:"advisorId"`
	Voice            string `json:"voice"`
	Language         string `json:"language"`
	WindowMode       string `json:"windowMode"` // "floating" | "mini" | "studio"
	AlwaysOnTop      bool   `json:"alwaysOnTop"`
	AutoConnect      bool   `json:"autoConnect"`
	CameraEnabled    bool   `json:"cameraEnabled"`
	MicEnabled       bool   `json:"micEnabled"`
	ProactiveVision  bool   `json:"proactiveVision"`
	StartWithWindows bool   `json:"startWithWindows"`
	CustomName       string `json:"customName"`
	CustomPrompt     string `json:"customPrompt"`
	HasCustomAvatar  bool   `json:"hasCustomAvatar"`
}

type ConfigStore struct {
	mu       sync.RWMutex
	dir      string
	path     string
	avatar   string
	config   AppConfig
}

func defaultConfig() AppConfig {
	return AppConfig{
		AdvisorID:        "maya",
		Voice:            "Fola",
		Language:         "en-US",
		WindowMode:       "floating",
		AlwaysOnTop:      true,
		AutoConnect:      true,
		CameraEnabled:    true,
		MicEnabled:       true,
		ProactiveVision:  true,
		StartWithWindows: false,
		CustomName:       "My Companion",
		CustomPrompt:     "",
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

func (cs *ConfigStore) load() {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	data, err := os.ReadFile(cs.path)
	if err == nil {
		var loaded AppConfig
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
			cs.config = loaded
		}
	}
	if _, err := os.Stat(cs.avatar); err == nil {
		cs.config.HasCustomAvatar = true
	} else {
		cs.config.HasCustomAvatar = false
	}
	// Sync real startup registry status on Windows
	cs.config.StartWithWindows = platformGetAutoStart()
}

func (cs *ConfigStore) Get() AppConfig {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return cs.config
}

func (cs *ConfigStore) Update(fn func(*AppConfig)) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	fn(&cs.config)
	cs.config.APIKey = strings.TrimSpace(cs.config.APIKey)
	if _, err := os.Stat(cs.avatar); err == nil {
		cs.config.HasCustomAvatar = true
	}
	data, err := json.MarshalIndent(cs.config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cs.path, data, 0o600)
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
