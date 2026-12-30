package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const AppVersion = "2.8.1"

var (
	// ErrUnsupportedSecretStorage is returned on operating systems without
	// supported OS-level secret encryption (Windows DPAPI).
	ErrUnsupportedSecretStorage = errors.New("secure OS secret storage (Windows DPAPI) is unavailable on this operating system; refusing to store secrets insecurely")

	// ErrMigrationRequired is returned when an existing config.json contains an
	// unmigrated legacy secret or undecryptable encrypted secret so unrelated
	// writes never silently overwrite the user's existing configuration.
	ErrMigrationRequired = errors.New("existing config.json could not be migrated or decrypted securely; refusing to silently overwrite existing configuration")
)

type AppConfig struct {
	APIKey              string `json:"-"`
	APIKeyEnc           string `json:"apiKeyEnc,omitempty"`
	LicenseKey          string `json:"-"`
	LicenseKeyEnc       string `json:"licenseKeyEnc,omitempty"`
	PlanTier            string `json:"planTier"` // "byok" | "free" | "pro" | "team"
	LicenseAccountID    string `json:"licenseAccountId,omitempty"`
	LicenseEmail        string `json:"licenseEmail,omitempty"`
	LicenseStatus       string `json:"licenseStatus,omitempty"` // "byok" | "active" | "expired" | "inactive"
	LicenseActivatedAt  string `json:"licenseActivatedAt,omitempty"`
	LicenseExpiresAt    string `json:"licenseExpiresAt,omitempty"` // optional YYYY-MM-DD
	UpdateChannel       string `json:"updateChannel,omitempty"`    // "stable" | "beta"
	AdvisorID           string `json:"advisorId"`
	Voice               string `json:"voice"`
	Language            string `json:"language"`
	VoiceSensitivity    string `json:"voiceSensitivity,omitempty"` // "balanced" | "high" | "low"
	WindowMode          string `json:"windowMode"`                 // "floating" | "mini" | "docked" | "studio"
	AlwaysOnTop         bool   `json:"alwaysOnTop"`
	FramelessFloating   bool   `json:"framelessFloating"`
	SnapCorner          string `json:"snapCorner,omitempty"` // "bottom-right" | "bottom-left" | "top-right" | "top-left" | "center"
	FloatingX           int32  `json:"floatingX,omitempty"`
	FloatingY           int32  `json:"floatingY,omitempty"`
	HasFloatingPos      bool   `json:"hasFloatingPos,omitempty"`
	StartMinimized      bool   `json:"startMinimized,omitempty"`
	ReplaceCopilot      bool   `json:"replaceCopilot"`
	AllowUIControl      bool   `json:"allowUIControl"`
	AutoAppCoach        bool   `json:"autoAppCoach"`
	BriefingEnabled     bool   `json:"briefingEnabled"`
	BriefingTime        string `json:"briefingTime"`     // "HH:MM" 24h local time
	BriefingTopics      string `json:"briefingTopics"`   // e.g. "weather, top tech news, my tasks"
	LastBriefingDate    string `json:"lastBriefingDate"` // "YYYY-MM-DD"
	SmartClipboard      bool   `json:"smartClipboard"`
	SubtitleOverlay     bool   `json:"subtitleOverlay"`
	TranslateTargetLang string `json:"translateTargetLang"` // "" = live captions, or e.g. "Persian", "Spanish"
	WellnessCoach       bool   `json:"wellnessCoach"`
	WellnessIntervalMin int    `json:"wellnessIntervalMin"`
	SystemAudioEnabled  bool   `json:"systemAudioEnabled"`
	// P0 Privacy & Explicit Consent Controls
	PrivacyOnboardingCompleted bool     `json:"privacyOnboardingCompleted"`
	ConfirmAIActions           bool     `json:"confirmAIActions"`
	PrivacyPaused              bool     `json:"privacyPaused"`
	AllowCamera                bool     `json:"allowCamera"`
	AllowMicrophone            bool     `json:"allowMicrophone"`
	AllowScreenCapture         bool     `json:"allowScreenCapture"`
	AllowClipboard             bool     `json:"allowClipboard"`
	SensitiveWindowMask        bool     `json:"sensitiveWindowMask"`
	NeverWatchApps             []string `json:"neverWatchApps,omitempty"`
	ScreenMonitorConsent       bool     `json:"screenMonitorConsent"`
	ClipboardMonitorConsent    bool     `json:"clipboardMonitorConsent"`
	AutomationConsent          bool     `json:"automationConsent"`
	Opacity                    int      `json:"opacity"` // 45..100
	AutoConnect                bool     `json:"autoConnect"`
	CameraEnabled              bool     `json:"cameraEnabled"`
	MicEnabled                 bool     `json:"micEnabled"`
	ProactiveVision            bool     `json:"proactiveVision"`
	ContinuousScreenWatch      bool     `json:"continuousScreenWatch"`
	AutoMuteMeetings           bool     `json:"autoMuteMeetings"`
	PushToTalk                 bool     `json:"pushToTalk"`
	WakeWord                   string   `json:"wakeWord"`
	StartWithWindows           bool     `json:"startWithWindows"`
	CustomName                 string   `json:"customName"`
	CustomPrompt               string   `json:"customPrompt"`
	CustomApprovedApps         string   `json:"customApprovedApps"`
	CameraDeviceID             string   `json:"cameraDeviceId"`
	MicDeviceID                string   `json:"micDeviceId"`
	SpeakerDeviceID            string   `json:"speakerDeviceId"`
	HasCustomAvatar            bool     `json:"hasCustomAvatar"`
}

type ConfigStore struct {
	mu              sync.RWMutex
	dir             string
	path            string
	avatar          string
	config          AppConfig
	protect         func(string) (string, error)
	unprotect       func(string) (string, error)
	migrationFailed bool
	decryptFailed   bool
	securityWarning string
	recoveryNotice  string
}

func defaultConfig() AppConfig {
	return AppConfig{
		PlanTier:                   "byok",
		LicenseStatus:              "byok",
		UpdateChannel:              "stable",
		AdvisorID:                  "maya",
		Voice:                      "Fola",
		Language:                   "auto",
		VoiceSensitivity:           "balanced",
		WindowMode:                 "floating",
		AlwaysOnTop:                true,
		FramelessFloating:          true,
		SnapCorner:                 "bottom-right",
		AutoAppCoach:               true,
		BriefingEnabled:            false,
		BriefingTime:               "09:00",
		BriefingTopics:             "today's weather, top headlines, and my reminders",
		LastBriefingDate:           "",
		SmartClipboard:             false, // Requires explicit user consent before clipboard monitoring
		SubtitleOverlay:            false,
		TranslateTargetLang:        "",
		WellnessCoach:              false,
		WellnessIntervalMin:        20,
		SystemAudioEnabled:         false,
		PrivacyOnboardingCompleted: false, // Show First-Run Privacy Screen before anything turns on
		ConfirmAIActions:           true,  // Ask before AI reads files, clipboard, opens links, or takes screenshots
		PrivacyPaused:              false,
		AllowCamera:                true,
		AllowMicrophone:            true,
		AllowScreenCapture:         true,
		AllowClipboard:             true,
		SensitiveWindowMask:        true,
		ScreenMonitorConsent:       false,
		ClipboardMonitorConsent:    false,
		AutomationConsent:          false,
		Opacity:                    100,
		AutoConnect:                false, // Opt-in only: never auto-connect to Google without user consent
		CameraEnabled:              false, // Opt-in only: camera stays off until user enables it
		MicEnabled:                 true,
		ProactiveVision:            true,
		ContinuousScreenWatch:      false,
		AutoMuteMeetings:           true,
		PushToTalk:                 false,
		WakeWord:                   "",
		StartWithWindows:           false,
		CustomName:                 "My Companion",
		CustomPrompt:               "",
		CustomApprovedApps:         "",
	}
}

// NormalizeNeverWatchApps cleans, deduplicates, and bounds the user's custom
// "Never watch this app" privacy exclusion list.
func NormalizeNeverWatchApps(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		clean := strings.TrimSpace(raw)
		clean = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return -1
			}
			return r
		}, clean)
		clean = strings.TrimSpace(clean)
		if clean == "" {
			continue
		}
		if len([]rune(clean)) > 64 {
			clean = string([]rune(clean)[:64])
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
		if len(out) >= 64 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// writeFileAtomic writes data to a temporary file in the same directory, syncs
// it to disk, and atomically renames it over path so partial writes never
// corrupt existing configuration files.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true
	return nil
}

// writeFileAtomicWithBackup preserves the previous valid JSON file as <path>.bak
// before atomically writing the updated file, enabling automatic crash recovery
// if a sudden power cut leaves the primary file truncated or corrupted.
func writeFileAtomicWithBackup(path string, data []byte, perm os.FileMode) error {
	if prev, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(prev)) > 0 && json.Valid(prev) {
		_ = writeFileAtomic(path+".bak", prev, perm)
	}
	return writeFileAtomic(path, data, perm)
}

// readJSONFileWithBackup reads and unmarshals JSON from path; if path is missing,
// empty, or corrupted/truncated, it automatically falls back to <path>.bak,
// restores path atomically, and reports recovered=true.
func readJSONFileWithBackup(path string, dst any) (recovered bool, err error) {
	primaryData, primaryErr := os.ReadFile(path)
	if primaryErr == nil {
		if unmarshalErr := json.Unmarshal(primaryData, dst); unmarshalErr == nil {
			return false, nil
		}
		primaryErr = errors.New("primary file is corrupted or incomplete JSON")
	}

	bakPath := path + ".bak"
	bakData, bakErr := os.ReadFile(bakPath)
	if bakErr != nil {
		return false, primaryErr
	}
	if unmarshalErr := json.Unmarshal(bakData, dst); unmarshalErr != nil {
		return false, primaryErr
	}
	_ = writeFileAtomic(path, bakData, 0o600)
	return true, nil
}

func NewConfigStore() *ConfigStore {
	baseDir, err := os.UserConfigDir()
	if err != nil || baseDir == "" {
		baseDir = "."
	}
	return NewConfigStoreAt(filepath.Join(baseDir, "LavistoDesktopAgent"))
}

// NewConfigStoreAt initializes a ConfigStore in a specific directory using the
// platform's native secret storage implementation (Windows DPAPI on Windows;
// fail-secure error on unsupported operating systems).
func NewConfigStoreAt(dir string) *ConfigStore {
	return NewConfigStoreWithCrypto(dir, protectSecret, unprotectSecret)
}

// NewConfigStoreWithCrypto initializes a ConfigStore with explicit secret
// protection hooks (used by unit tests to verify encryption, migration, and
// failure handling deterministically across platforms).
func NewConfigStoreWithCrypto(dir string, protectFn, unprotectFn func(string) (string, error)) *ConfigStore {
	_ = os.MkdirAll(dir, 0o700)
	if protectFn == nil {
		protectFn = protectSecret
	}
	if unprotectFn == nil {
		unprotectFn = unprotectSecret
	}

	cs := &ConfigStore{
		dir:       dir,
		path:      filepath.Join(dir, "config.json"),
		avatar:    filepath.Join(dir, "custom-avatar.jpg"),
		config:    defaultConfig(),
		protect:   protectFn,
		unprotect: unprotectFn,
	}
	cs.load()
	return cs
}

func (cs *ConfigStore) Dir() string {
	return cs.dir
}

// SecurityWarning returns a sanitized, user-facing warning if legacy plaintext
// secret migration or encrypted secret decryption failed on startup. Never
// contains secret values.
func (cs *ConfigStore) SecurityWarning() string {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return cs.securityWarning
}

// RecoveryNotice returns a user-facing notice when config.json was automatically
// restored from config.json.bak after a crash or interrupted save.
func (cs *ConfigStore) RecoveryNotice() string {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return cs.recoveryNotice
}

// MigrationFailed reports whether a legacy plaintext secret migration or config
// load failed and requires user intervention before overwriting config.json.
func (cs *ConfigStore) MigrationFailed() bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	return cs.migrationFailed
}

func (cs *ConfigStore) load() {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	hasLegacyPlaintext := false
	loaded := defaultConfig()
	data, err := os.ReadFile(cs.path)
	recoveredFromBak := false
	if err != nil {
		if bakData, bakErr := os.ReadFile(cs.path + ".bak"); bakErr == nil {
			if json.Unmarshal(bakData, &loaded) == nil {
				data = bakData
				err = nil
				recoveredFromBak = true
				_ = writeFileAtomic(cs.path, bakData, 0o600)
			}
		}
	} else if unmarshalErr := json.Unmarshal(data, &loaded); unmarshalErr != nil {
		bakLoaded := defaultConfig()
		if bakData, bakErr := os.ReadFile(cs.path + ".bak"); bakErr == nil && json.Unmarshal(bakData, &bakLoaded) == nil {
			loaded = bakLoaded
			data = bakData
			recoveredFromBak = true
			_ = writeFileAtomic(cs.path, bakData, 0o600)
		} else {
			cs.migrationFailed = true
			cs.securityWarning = "Configuration warning: Existing config.json could not be parsed and was left untouched. Please inspect or repair it before saving changes."
			log.Printf("config warning: failed to parse existing config.json (file preserved untouched): %v", unmarshalErr)
			err = unmarshalErr
		}
	}
	if err == nil {
		{
			if recoveredFromBak {
				cs.recoveryNotice = "Restored last good settings after an interrupted save."
				log.Printf("config recovery: restored config.json from config.json.bak")
			}
			loaded.NeverWatchApps = NormalizeNeverWatchApps(loaded.NeverWatchApps)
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
			if loaded.PlanTier == "" {
				loaded.PlanTier = "byok"
			}
			if loaded.LicenseStatus == "" {
				loaded.LicenseStatus = "byok"
			}
			if loaded.Opacity < 45 || loaded.Opacity > 100 {
				loaded.Opacity = 100
			}

			// Decrypt OS-protected API key (never log secret values)
			if loaded.APIKeyEnc != "" {
				plain, decErr := cs.unprotect(loaded.APIKeyEnc)
				if decErr != nil {
					cs.decryptFailed = true
					cs.securityWarning = fmt.Sprintf("Security warning: Could not decrypt your saved Gemini API key (%v). Your existing config.json was preserved untouched. Please re-enter your API key to re-encrypt it.", decErr)
					log.Printf("config security warning: failed to decrypt stored API key: %v", decErr)
				} else {
					loaded.APIKey = strings.TrimSpace(plain)
				}
			}
			// Decrypt OS-protected License key (never log secret values)
			if loaded.LicenseKeyEnc != "" {
				plain, decErr := cs.unprotect(loaded.LicenseKeyEnc)
				if decErr != nil {
					cs.decryptFailed = true
					if cs.securityWarning == "" {
						cs.securityWarning = fmt.Sprintf("Security warning: Could not decrypt your saved license key (%v). Your existing config.json was preserved untouched.", decErr)
					}
					log.Printf("config security warning: failed to decrypt stored license key: %v", decErr)
				} else {
					loaded.LicenseKey = strings.TrimSpace(plain)
				}
			}

			// Backward-compatible detection of legacy plaintext keys for safe one-way migration.
			var legacy struct {
				APIKey     string `json:"apiKey"`
				LicenseKey string `json:"licenseKey"`
			}
			if json.Unmarshal(data, &legacy) == nil {
				if trimmed := strings.TrimSpace(legacy.APIKey); trimmed != "" {
					if loaded.APIKey == "" {
						loaded.APIKey = trimmed
					}
					hasLegacyPlaintext = true
				}
				if trimmed := strings.TrimSpace(legacy.LicenseKey); trimmed != "" {
					if loaded.LicenseKey == "" {
						loaded.LicenseKey = trimmed
					}
					hasLegacyPlaintext = true
				}
			}
			cs.config = loaded
		}
	} else if !os.IsNotExist(err) {
		log.Printf("config warning: unable to read config.json: %v", err)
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

	if hasLegacyPlaintext {
		// Attempt one-way migration: encrypt with OS secret storage and atomically
		// replace config.json so legacy plaintext keys are removed from disk.
		if migErr := cs.persistConfigLocked(cs.config); migErr != nil {
			// Migration failed: DO NOT silently overwrite existing config.json;
			// clear unmigrated plaintext from active config and notify the user.
			cs.config.APIKey = ""
			cs.config.LicenseKey = ""
			cs.migrationFailed = true
			cs.securityWarning = fmt.Sprintf("Security warning: Found a legacy plaintext API key in config.json, but secure migration failed (%v). Your existing config.json was left untouched and not overwritten. Please run on Windows with DPAPI or re-enter your API key once secure storage is available.", migErr)
			log.Printf("config security warning: legacy plaintext secret migration failed (existing config.json preserved untouched): %v", migErr)
		} else {
			cs.migrationFailed = false
			cs.decryptFailed = false
			cs.securityWarning = ""
			log.Printf("config: migrated legacy plaintext secret to encrypted storage and removed plaintext from disk")
		}
	}
}

func validateEncryptedOutput(plain, enc string) error {
	if enc == "" {
		return errors.New("encryption produced empty ciphertext")
	}
	if enc == plain {
		return errors.New("encryption returned plaintext unchanged")
	}
	if enc == base64.StdEncoding.EncodeToString([]byte(plain)) || enc == base64.RawStdEncoding.EncodeToString([]byte(plain)) {
		return errors.New("Base64 encoding is not accepted as secret encryption")
	}
	return nil
}

func (cs *ConfigStore) persistConfigLocked(toSave AppConfig) error {
	if toSave.APIKey != "" {
		enc, err := cs.protect(toSave.APIKey)
		if err != nil {
			// P0: NEVER fall back to plaintext API key storage!
			return fmt.Errorf("secure API key encryption failed (plaintext storage is disabled): %w", err)
		}
		if err := validateEncryptedOutput(toSave.APIKey, enc); err != nil {
			return fmt.Errorf("secure API key encryption validation failed: %w", err)
		}
		toSave.APIKeyEnc = enc
	} else {
		toSave.APIKeyEnc = ""
	}
	if toSave.LicenseKey != "" {
		enc, err := cs.protect(toSave.LicenseKey)
		if err != nil {
			return fmt.Errorf("secure license key encryption failed (plaintext storage is disabled): %w", err)
		}
		if err := validateEncryptedOutput(toSave.LicenseKey, enc); err != nil {
			return fmt.Errorf("secure license key encryption validation failed: %w", err)
		}
		toSave.LicenseKeyEnc = enc
	} else {
		toSave.LicenseKeyEnc = ""
	}

	data, err := json.MarshalIndent(toSave, "", "  ")
	if err != nil {
		return err
	}
	// Defense-in-depth: guarantee plaintext secrets or legacy plaintext JSON keys
	// can never be written to disk.
	if bytes.Contains(data, []byte(`"apiKey":`)) || bytes.Contains(data, []byte(`"licenseKey":`)) {
		return errors.New("refusing to serialize legacy plaintext secret fields to config.json")
	}
	if toSave.APIKey != "" && bytes.Contains(data, []byte(toSave.APIKey)) {
		return errors.New("refusing to write plaintext API key to config.json")
	}
	if toSave.LicenseKey != "" && bytes.Contains(data, []byte(toSave.LicenseKey)) {
		return errors.New("refusing to write plaintext license key to config.json")
	}

	return writeFileAtomicWithBackup(cs.path, data, 0o600)
}

func (cs *ConfigStore) Get() AppConfig {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	c := cs.config
	c.APIKeyEnc = ""
	c.LicenseKeyEnc = ""
	if len(cs.config.NeverWatchApps) > 0 {
		c.NeverWatchApps = append([]string(nil), cs.config.NeverWatchApps...)
	}
	return c
}

func (cs *ConfigStore) Update(fn func(*AppConfig)) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	candidate := cs.config
	if len(cs.config.NeverWatchApps) > 0 {
		candidate.NeverWatchApps = append([]string(nil), cs.config.NeverWatchApps...)
	}
	fn(&candidate)
	candidate.APIKey = strings.TrimSpace(candidate.APIKey)
	candidate.LicenseKey = strings.TrimSpace(candidate.LicenseKey)
	candidate.NeverWatchApps = NormalizeNeverWatchApps(candidate.NeverWatchApps)
	if candidate.Opacity < 45 {
		candidate.Opacity = 45
	}
	if candidate.Opacity > 100 {
		candidate.Opacity = 100
	}
	if _, err := os.Stat(cs.avatar); err == nil {
		candidate.HasCustomAvatar = true
	}

	// Never silently overwrite an existing config.json whose legacy plaintext
	// migration or encrypted key decryption failed, unless the caller is
	// explicitly supplying a secret that can now be encrypted safely.
	if (cs.migrationFailed || cs.decryptFailed) && candidate.APIKey == "" && candidate.LicenseKey == "" {
		return ErrMigrationRequired
	}

	if err := cs.persistConfigLocked(candidate); err != nil {
		return err
	}
	cs.config = candidate
	cs.migrationFailed = false
	cs.decryptFailed = false
	cs.securityWarning = ""
	return nil
}

func (cs *ConfigStore) SaveCustomAvatar(dataURL string) error {
	raw := strings.TrimSpace(dataURL)
	if raw == "" {
		return errors.New("empty avatar image")
	}
	if idx := strings.Index(raw, ","); idx != -1 {
		// Never trust MIME declarations in the data URL prefix; actual image
		// format and pixel data are validated after decoding.
		raw = strings.TrimSpace(raw[idx+1:])
	}
	if raw == "" {
		return errors.New("empty avatar image")
	}
	// Reject oversized Base64 payloads before allocating the decoded buffer.
	if len(raw) > base64.StdEncoding.EncodedLen(MaxAvatarUploadBytes)+(64<<10) {
		return ErrAvatarTooLarge
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return fmt.Errorf("invalid base64 avatar image: %w", err)
	}
	return cs.SaveCustomAvatarBytes(decoded)
}

// SaveCustomAvatarBytes validates, decodes, safely re-encodes, and atomically
// writes raw uploaded image bytes to the fixed internal avatar path.
// It never accepts or trusts any user-provided filename.
func (cs *ConfigStore) SaveCustomAvatarBytes(raw []byte) error {
	sanitized, err := SanitizeAvatarImage(raw)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(cs.avatar, sanitized, 0o600); err != nil {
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
