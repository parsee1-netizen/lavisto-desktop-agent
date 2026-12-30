package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/webp"
)

// Official Ed25519 public key (base64 raw 32 bytes) for verifying signed update manifests.
// Public key only — the matching private key is kept offline / in CI secrets, never in git.
// Override at compile time via: -ldflags="-X main.releaseManifestPubKeyB64=<base64>"
var releaseManifestPubKeyB64 = "nAicD0uDRHLjIE2aaEmnRyONn9+H/aquJpio8878QQI="

func generateSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto/rand failed to generate session token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func constantTimeTokenMatch(expected, provided string) bool {
	if len(expected) == 0 || len(provided) == 0 || len(expected) != len(provided) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

// isAllowedLocalHost strictly verifies the Host header matches the bound 127.0.0.1:<port>
// (or loopback host:port in unit tests where expectedHost is unset).
func isAllowedLocalHost(host, expectedHost string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if expectedHost != "" {
		return strings.EqualFold(h, expectedHost)
	}
	parsedHost, port, err := net.SplitHostPort(h)
	if err != nil || port == "" {
		return false
	}
	parsedHost = strings.ToLower(strings.Trim(parsedHost, "[]"))
	return parsedHost == "127.0.0.1" || parsedHost == "localhost"
}

// isAllowedLocalOrigin strictly validates the exact expected Origin (scheme + host + port).
func isAllowedLocalOrigin(origin, reqHost, expectedOrigin string) bool {
	o := strings.TrimSpace(origin)
	if o == "" {
		return true
	}
	if strings.EqualFold(o, "null") {
		return false
	}
	if expectedOrigin != "" {
		return strings.EqualFold(o, expectedOrigin)
	}
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "http" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if !isAllowedLocalHost(u.Host, "") {
		return false
	}
	return strings.EqualFold(u.Host, reqHost)
}

// isAllowedLocalReferer ensures that if a browser sends a Referer header, it comes from the exact expected origin.
func isAllowedLocalReferer(referer, reqHost, expectedOrigin string) bool {
	ref := strings.TrimSpace(referer)
	if ref == "" {
		return true
	}
	u, err := url.Parse(ref)
	if err != nil || u.Scheme != "http" {
		return false
	}
	refOrigin := u.Scheme + "://" + u.Host
	return isAllowedLocalOrigin(refOrigin, reqHost, expectedOrigin)
}

func isAllowedHTTPMethod(path, method string) bool {
	if strings.HasPrefix(path, "/api/") {
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodDelete:
			return true
		default:
			return false
		}
	}
	return method == http.MethodGet || method == http.MethodHead
}

func maxRequestBodyBytes(path string) int64 {
	switch path {
	case "/api/analyze-file":
		return 18 << 20 // ~12 MB binary file base64 + JSON envelope
	case "/api/image/open-paint":
		return 12 << 20
	case "/api/avatar/upload":
		return MaxAvatarRequestBodyBytes
	default:
		return 1 << 20 // 1 MB strict cap on all standard API requests
	}
}

// RateLimiter enforces per-bucket fixed/sliding window request quotas to prevent local API abuse.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string][]time.Time),
	}
}

func (rl *RateLimiter) Allow(bucket string, maxRequests int, window time.Duration) bool {
	if rl == nil || maxRequests <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	hits := rl.buckets[bucket]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxRequests {
		rl.buckets[bucket] = kept
		return false
	}
	kept = append(kept, now)
	rl.buckets[bucket] = kept
	return true
}

// IsSensitiveWindow detects password managers, private browsing, crypto wallets, and banking windows
// so Lavisto automatically masks screen capture and clipboard monitoring.
func IsSensitiveWindow(appName, windowTitle string) (bool, string) {
	appLow := strings.ToLower(strings.TrimSpace(appName))
	titleLow := strings.ToLower(strings.TrimSpace(windowTitle))
	if appLow == "" && titleLow == "" {
		return false, ""
	}
	sensitiveApps := []struct {
		needle string
		label  string
	}{
		{"1password", "1Password"},
		{"bitwarden", "Bitwarden"},
		{"keepass", "KeePass"},
		{"lastpass", "LastPass"},
		{"dashlane", "Dashlane"},
		{"nordpass", "NordPass"},
		{"protonpass", "Proton Pass"},
		{"roboform", "RoboForm"},
		{"enpass", "Enpass"},
		{"ledger live", "Ledger Live"},
		{"trezor", "Trezor Suite"},
		{"exodus", "Exodus Wallet"},
	}
	for _, s := range sensitiveApps {
		if strings.Contains(appLow, s.needle) || strings.Contains(titleLow, s.needle) {
			return true, s.label
		}
	}
	sensitiveTitleHints := []struct {
		needle string
		label  string
	}{
		{"inprivate", "InPrivate Browsing"},
		{"incognito", "Incognito Window"},
		{"private browsing", "Private Browsing"},
		{"password manager", "Password Manager"},
		{"credential manager", "Windows Credential Manager"},
		{"online banking", "Online Banking"},
		{"sign in to", "Sign-In Page"},
		{"two-factor", "2FA Verification"},
		{"recovery phrase", "Recovery Phrase"},
		{"seed phrase", "Seed Phrase"},
		{"metamask", "MetaMask"},
	}
	for _, s := range sensitiveTitleHints {
		if strings.Contains(titleLow, s.needle) {
			return true, s.label
		}
	}
	return false, ""
}

// MatchNeverWatchApp checks whether appName or windowTitle matches any entry in
// the user's custom "Never watch this app" exclusion list.
func MatchNeverWatchApp(appName, windowTitle string, neverWatch []string) (bool, string) {
	if len(neverWatch) == 0 {
		return false, ""
	}
	appLow := strings.ToLower(strings.TrimSpace(appName))
	appStem := strings.TrimSuffix(appLow, ".exe")
	titleLow := strings.ToLower(strings.TrimSpace(windowTitle))
	if appLow == "" && titleLow == "" {
		return false, ""
	}
	for _, raw := range neverWatch {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		needle := strings.ToLower(entry)
		needleStem := strings.TrimSuffix(needle, ".exe")
		if needleStem == "" {
			continue
		}
		if (appLow != "" && (strings.Contains(appLow, needle) || strings.Contains(appStem, needleStem))) ||
			(titleLow != "" && (strings.Contains(titleLow, needle) || strings.Contains(titleLow, needleStem))) {
			return true, entry
		}
	}
	return false, ""
}

// IsSensitiveWindowWithCustom checks both the user's explicit "Never watch this app"
// list (always enforced) and the built-in password-manager/banking detector (when maskBuiltins is true).
func IsSensitiveWindowWithCustom(appName, windowTitle string, neverWatch []string, maskBuiltins bool) (bool, string) {
	if blocked, label := MatchNeverWatchApp(appName, windowTitle, neverWatch); blocked {
		return true, label + " (Never Watch)"
	}
	if maskBuiltins {
		return IsSensitiveWindow(appName, windowTitle)
	}
	return false, ""
}

// =========================================================================
// P1: File Upload & Local File Access Hardening
// =========================================================================
var blockedExtensions = map[string]bool{
	".exe": true, ".dll": true, ".sys": true, ".bat": true, ".cmd": true,
	".ps1": true, ".psm1": true, ".vbs": true, ".vbe": true, ".scr": true,
	".msi": true, ".msp": true, ".com": true, ".cpl": true, ".jar": true,
	".pif": true, ".reg": true, ".lnk": true, ".hta": true, ".wsf": true,
	".wsh": true, ".jse": true, ".sh": true, ".so": true, ".dylib": true,
	".rdp": true, ".url": true, ".scf": true, ".iso": true, ".chm": true, ".inf": true,
	// Private keys, credentials, databases & password vaults
	".pem": true, ".key": true, ".pfx": true, ".p12": true, ".jks": true,
	".kdbx": true, ".kdb": true, ".ppk": true, ".ovpn": true, ".env": true,
	".gpg": true, ".keystore": true, ".wallet": true, ".sqlite": true, ".sqlite3": true, ".db": true,
}

var blockedBasenames = map[string]bool{
	".env": true, ".env.local": true, ".env.production": true, ".env.development": true,
	"id_rsa": true, "id_ed25519": true, "id_ecdsa": true, "id_dsa": true,
	"known_hosts": true, "authorized_keys": true,
	".netrc": true, ".npmrc": true, ".pypirc": true, ".git-credentials": true,
	"credentials": true, "credentials.json": true, "secrets.json": true, "config.json": true,
	"audit.json": true, "passwords.csv": true, "passwords.txt": true, "wallet.dat": true,
	"ntuser.dat": true, "sam": true, "system": true, "security": true,
	".master.key": true,
}

var blockedFolderSegments = map[string]bool{
	".ssh": true, ".aws": true, ".gnupg": true, ".gpg": true, ".kube": true,
	".azure": true, ".gcp": true, ".config": true, ".git": true,
	"appdata": true, "application data": true, "programdata": true,
	"system32": true, "syswow64": true,
	"passwords": true, "password vault": true, "vault": true,
	"credentials": true, "keychain": true, "private keys": true,
	"secrets": true, "wallet": true, "wallets": true,
	"1password": true, "bitwarden": true, "keepass": true, "metamask": true,
}

var windowsReservedDeviceNames = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
}

var allowedReadableExtensions = map[string]bool{
	".pdf": true, ".txt": true, ".md": true, ".csv": true, ".json": true,
	".yaml": true, ".yml": true, ".xml": true, ".html": true, ".htm": true,
	".css": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
	".py": true, ".go": true, ".rs": true, ".java": true, ".c": true,
	".cpp": true, ".h": true, ".cs": true, ".sql": true, ".log": true,
	".ini": true, ".toml": true, ".rtf": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".svg": true,
}

func HasSensitivePathSegment(path string) bool {
	norm := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		s := strings.ToLower(strings.TrimSpace(seg))
		if s == "" || s == "." {
			continue
		}
		if blockedFolderSegments[s] {
			return true
		}
		// Reject any hidden dot-folder or dot-file segment (e.g. .ssh, .aws, .env)
		if strings.HasPrefix(s, ".") && s != ".." {
			return true
		}
	}
	return false
}

func HasUnsafeWindowsPathSyntax(path string) bool {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return true
	}
	// Block UNC paths (\\server\share or //server/share)
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, `//`) {
		return true
	}
	// Block Windows Alternate Data Streams (colon anywhere after drive prefix "C:")
	colonIdx := strings.IndexByte(trimmed, ':')
	if colonIdx != -1 {
		if colonIdx != 1 || strings.IndexByte(trimmed[2:], ':') != -1 {
			return true
		}
	}
	// Block reserved Windows device names (CON, PRN, AUX, NUL, COM1..9, LPT1..9)
	norm := strings.ReplaceAll(trimmed, "\\", "/")
	for _, seg := range strings.Split(norm, "/") {
		s := strings.ToLower(strings.TrimSpace(seg))
		if s == "" {
			continue
		}
		stem := strings.TrimSuffix(s, filepath.Ext(s))
		if windowsReservedDeviceNames[s] || windowsReservedDeviceNames[stem] {
			return true
		}
	}
	return false
}

func IsBlockedFilename(path string) bool {
	if HasUnsafeWindowsPathSyntax(path) || HasSensitivePathSegment(path) {
		return true
	}
	base := strings.ToLower(strings.TrimSpace(filepath.Base(path)))
	if base == "" || base == "." || base == ".." {
		return true
	}
	if blockedBasenames[base] {
		return true
	}
	if strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(base))
	if blockedExtensions[ext] {
		return true
	}
	return false
}

func IsAllowedReadableFile(path string) bool {
	if IsBlockedFilename(path) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(path))
	return allowedReadableExtensions[ext]
}

// =========================================================================
// TASK 5: Launch Target Validation, Command-Injection Guards & Automation Policy
// =========================================================================

var blockedLaunchExecutables = map[string]bool{
	"cmd": true, "powershell": true, "pwsh": true, "wscript": true, "cscript": true,
	"mshta": true, "rundll32": true, "regsvr32": true, "certutil": true, "bitsadmin": true,
	"msiexec": true, "reg": true, "regedit": true, "schtasks": true, "sc": true,
	"net": true, "net1": true, "netsh": true, "wmic": true, "taskkill": true,
	"shutdown": true, "format": true, "diskpart": true, "bcdedit": true, "vssadmin": true,
	"wbadmin": true, "cipher": true, "icacls": true, "takeown": true, "cacls": true,
	"bash": true, "sh": true, "zsh": true, "wsl": true, "wslg": true,
	"conhost": true, "wt": true, "windowsterminal": true,
	"python": true, "python3": true, "py": true, "node": true, "npm": true, "npx": true,
	"perl": true, "ruby": true, "php": true, "java": true, "javaw": true,
	"curl": true, "wget": true, "ftp": true, "tftp": true,
	"ssh": true, "scp": true, "sftp": true, "telnet": true, "nc": true, "ncat": true,
	"mmc": true, "secpol": true, "gpedit": true, "lusrmgr": true, "services": true,
	"eventvwr": true, "compmgmt": true, "control": true, "psexec": true, "taskmgr": true,
}

var builtinSafeLaunchApps = map[string]string{
	"notepad": "notepad.exe", "notepad.exe": "notepad.exe",
	"calc": "calc.exe", "calc.exe": "calc.exe",
	"explorer": "explorer.exe", "explorer.exe": "explorer.exe",
	"mspaint": "mspaint.exe", "mspaint.exe": "mspaint.exe",
	"chrome": "chrome", "msedge": "msedge", "edge": "msedge",
	"code": "code", "vscode": "code",
	"spotify": "spotify",
	"winword": "winword", "word": "winword",
	"excel": "excel", "powerpnt": "powerpnt", "powerpoint": "powerpnt",
	"discord": "discord",
}

var allowedSettingsURIs = map[string]bool{
	"ms-settings:":                          true,
	"ms-settings:network-wifi":              true,
	"ms-settings:bluetooth":                 true,
	"ms-settings:display":                   true,
	"ms-settings:sound":                     true,
	"ms-settings:windowsupdate":             true,
	"ms-settings:personalization-textinput": true,
	"ms-screenclip:":                        true,
}

func ContainsShellMetachars(s string) bool {
	if strings.ContainsAny(s, "&|;><`$%!\r\n\t\"'(){}") || strings.ContainsRune(s, 0) {
		return true
	}
	return false
}

func isValidSingleAppToken(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	if ContainsShellMetachars(s) || strings.ContainsAny(s, " /\\:") {
		return false
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !ok {
			return false
		}
	}
	stem := strings.TrimSuffix(strings.ToLower(s), ".exe")
	if blockedLaunchExecutables[strings.ToLower(s)] || blockedLaunchExecutables[stem] {
		return false
	}
	return true
}

// ValidateLaunchTarget strictly validates an application, HTTPS URL, allowlisted
// Windows Settings URI, or safe user file path before launch. It protects against
// command injection, shell/interpreter execution, UNC paths, and unsafe URIs.
func ValidateLaunchTarget(target string, extraApproved []string) (resolved string, kind string, requiresConfirmation bool, err error) {
	t := strings.TrimSpace(target)
	if t == "" {
		return "", "", false, errors.New("empty launch target")
	}
	if len(t) > 512 {
		return "", "", false, errors.New("launch target too long")
	}
	if strings.ContainsRune(t, 0) || strings.ContainsAny(t, "\r\n") {
		return "", "", false, errors.New("control characters are not allowed in launch targets")
	}

	lower := strings.ToLower(t)

	// 1. Safe user folder shortcuts
	switch lower {
	case "documents", "downloads", "desktop", "notes_folder", "art_folder":
		return lower, "folder", false, nil
	case "settings":
		return "ms-settings:", "settings_uri", false, nil
	}

	// 2. Allowlisted Windows settings/snip URIs only
	if strings.HasPrefix(lower, "ms-settings:") || strings.HasPrefix(lower, "ms-screenclip:") {
		if !allowedSettingsURIs[lower] || ContainsShellMetachars(t) {
			return "", "", false, errors.New("Windows URI is not in the approved allowlist")
		}
		return lower, "settings_uri", false, nil
	}

	// 3. HTTPS URLs only (strictly reject file://, javascript:, vbscript:, http://, shell:, ms-msdt:, etc.)
	if strings.Contains(t, "://") || strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "vbscript:") || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "shell:") || strings.HasPrefix(lower, "search-ms:") || strings.HasPrefix(lower, "ms-msdt:") {
		if strings.ContainsAny(t, " \t\r\n\"'<>`") {
			return "", "", false, errors.New("invalid characters in launch URL")
		}
		u, parseErr := url.Parse(t)
		if parseErr != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
			return "", "", false, errors.New("only valid HTTPS URLs without embedded credentials are permitted")
		}
		return u.String(), "url", true, nil
	}

	// 4. Builtin safe desktop app allowlist
	if mapped, ok := builtinSafeLaunchApps[lower]; ok {
		return mapped, "app", false, nil
	}

	// 5. Reject explicitly blocked shells, scripting engines & admin utilities even if listed in custom apps
	stem := strings.TrimSuffix(lower, ".exe")
	if blockedLaunchExecutables[lower] || blockedLaunchExecutables[stem] {
		return "", "", false, errors.New("launching shells, script interpreters, or administrative tools is blocked for security")
	}

	// 6. User-approved custom apps (strict single-token validation + requires explicit confirmation)
	for _, rawApp := range extraApproved {
		app := strings.ToLower(strings.TrimSpace(rawApp))
		if app != "" && lower == app {
			if !isValidSingleAppToken(app) {
				return "", "", false, errors.New("custom app name contains unsafe characters or is a blocked executable")
			}
			return app, "custom_app", true, nil
		}
	}

	// 7. Safe local user files/folders inside Documents, Downloads, Desktop, or Pictures/Lavisto Art
	if !ContainsShellMetachars(t) && IsSafeUserFilePath(t) {
		return filepath.Clean(t), "file", false, nil
	}

	return "", "", false, errors.New("target not in approved apps list (shells, arguments, and unsafe paths are blocked)")
}

// ValidateOpenInPaintPath validates that filePath is a safe image inside allowed
// user folders and contains no ShellExecuteW argument-injection characters.
func ValidateOpenInPaintPath(filePath string) (string, error) {
	p := strings.TrimSpace(filePath)
	if p == "" || ContainsShellMetachars(p) || HasUnsafeWindowsPathSyntax(p) {
		return "", errors.New("unsafe file path for Paint launch")
	}
	if !IsSafeUserFilePath(p) {
		return "", errors.New("file path outside allowed user folders")
	}
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".bmp", ".webp":
		return filepath.Clean(p), nil
	default:
		return "", errors.New("only safe image files (.png, .jpg, .jpeg, .bmp, .webp) can be opened in Paint")
	}
}

func ValidateSystemControlAction(action string) (normalized string, requiresConfirmation bool, err error) {
	a := strings.ToLower(strings.TrimSpace(action))
	switch a {
	case "lock_screen", "open_windows_update":
		return a, true, nil
	case "dark_mode", "light_mode", "show_desktop", "minimize_all",
		"snap_left", "snap_right", "quick_settings", "notifications",
		"snip_screenshot", "open_wifi", "open_bluetooth", "open_display",
		"open_sound", "open_copilot_key_settings":
		return a, false, nil
	default:
		return "", false, errors.New("unsupported Windows system action")
	}
}

func ValidateMediaControlAction(action string) (string, error) {
	a := strings.ToLower(strings.TrimSpace(action))
	switch a {
	case "play_pause", "next", "prev", "volume_up", "volume_down", "mute":
		return a, nil
	default:
		return "", errors.New("unsupported media action")
	}
}

// IsDangerousShortcut rejects OS-level destructive or command-execution shortcuts during workflow replay.
func IsDangerousShortcut(shortcut string) bool {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(shortcut)), "+")
	if len(parts) == 0 {
		return false
	}
	hasCtrl, hasAlt, hasShift, hasWin := false, false, false, false
	key := ""
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch p {
		case "ctrl", "control":
			hasCtrl = true
		case "alt":
			hasAlt = true
		case "shift":
			hasShift = true
		case "win", "meta", "super":
			hasWin = true
		default:
			key = p
		}
	}
	if hasWin && (key == "r" || key == "x" || key == "l") {
		return true
	}
	if hasAlt && (key == "f4" || key == "space") {
		return true
	}
	if hasCtrl && hasAlt && (key == "del" || key == "delete") {
		return true
	}
	if hasCtrl && hasShift && (key == "esc" || key == "escape") {
		return true
	}
	if hasShift && (key == "del" || key == "delete") {
		return true
	}
	return false
}

// IsBlockedAutomationApp prevents automated clicks, typing, or workflow replays
// against sensitive windows (password managers, banking) or admin shells.
func IsBlockedAutomationApp(appName, windowTitle string) (bool, string) {
	return IsBlockedAutomationAppWithCustom(appName, windowTitle, nil)
}

// IsBlockedAutomationAppWithCustom blocks automation, screenshots, and Follow-Me Learning
// against user-configured "Never watch this app" entries, sensitive windows, and admin shells.
func IsBlockedAutomationAppWithCustom(appName, windowTitle string, neverWatch []string) (bool, string) {
	if sensitive, label := IsSensitiveWindowWithCustom(appName, windowTitle, neverWatch, true); sensitive {
		return true, label
	}
	appLow := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(appName), ".exe"))
	if blockedLaunchExecutables[appLow] {
		return true, appLow
	}
	return false, ""
}

// TruncateRunes safely truncates a UTF-8 string by Unicode code points (runes),
// never splitting multi-byte Persian, Arabic, CJK, or emoji sequences.
func TruncateRunes(s string, maxRunes int, suffix string) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + suffix
}

func SanitizeFilename(name string) string {
	clean := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	clean = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, clean)
	clean = TruncateRunes(clean, 120, "")
	if clean == "" || clean == "." || clean == ".." {
		return "uploaded-file"
	}
	return clean
}

// ErrClipboardConcealed is returned when the OS clipboard carries a password-manager
// concealment marker (e.g. ExcludeClipboardContentFromMonitorProcessing, CanIncludeInClipboardHistory=0).
var ErrClipboardConcealed = errors.New("clipboard content is marked private/concealed by a password manager")

func luhnValid(digits string) bool {
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		c := digits[i]
		if c < '0' || c > '9' {
			return false
		}
		n := int(c - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

// LooksLikeCopiedSecret detects passwords, API keys, private keys, JWTs, credit cards,
// and SSNs so copied secrets are never displayed in Smart Clipboard pills or sent to the AI
// even after the user switches away from their password manager.
func LooksLikeCopiedSecret(text string) (bool, string) {
	t := strings.TrimSpace(text)
	if t == "" {
		return false, ""
	}
	upper := strings.ToUpper(t)
	if strings.Contains(upper, "-----BEGIN ") && strings.Contains(upper, "PRIVATE KEY-----") {
		return true, "private key"
	}
	if strings.Contains(t, "AIzaSy") || strings.Contains(t, "sk_live_") || strings.Contains(t, "sk_test_") ||
		strings.Contains(t, "ghp_") || strings.Contains(t, "github_pat_") || strings.Contains(t, "glpat-") ||
		strings.Contains(t, "xoxb-") || strings.Contains(t, "xoxp-") || strings.Contains(t, "AKIA") {
		// Verify token-like neighborhood for AKIA or prefixes
		if !strings.Contains(t, "AKIA") || len(t) <= 128 {
			return true, "API key or access token"
		}
	}
	if strings.HasPrefix(t, "sk-") && len(t) >= 24 && !strings.ContainsAny(t, " \t\r\n") {
		return true, "API key"
	}
	// JWT: 3 base64url segments starting with eyJ
	if strings.HasPrefix(t, "eyJ") && !strings.ContainsAny(t, " \t\r\n") && strings.Count(t, ".") == 2 && len(t) >= 40 {
		return true, "JWT token"
	}
	// Payment card number (13-19 digits, optionally separated by spaces or dashes, Luhn valid)
	if len(t) >= 13 && len(t) <= 25 {
		onlyCardChars := true
		var digits strings.Builder
		for _, r := range t {
			if r >= '0' && r <= '9' {
				digits.WriteRune(r)
			} else if r != ' ' && r != '-' {
				onlyCardChars = false
				break
			}
		}
		if onlyCardChars && luhnValid(digits.String()) {
			return true, "payment card number"
		}
	}
	// US SSN format: XXX-XX-XXXX
	if len(t) == 11 && t[3] == '-' && t[6] == '-' {
		allDigits := true
		for i, ch := range []byte(t) {
			if i == 3 || i == 6 {
				continue
			}
			if ch < '0' || ch > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return true, "government ID number"
		}
	}
	// Single-token high-entropy password heuristic (e.g., 1Password/Bitwarden generated passwords):
	// no whitespace, 10..64 ASCII chars, not a URL or file path, containing >= 3 of (upper, lower, digit, symbol).
	if len(t) >= 10 && len(t) <= 64 && !strings.ContainsAny(t, " \t\r\n") {
		low := strings.ToLower(t)
		isURL := strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "mailto:")
		isPath := strings.Contains(t, "\\") || strings.HasPrefix(t, "/") || (len(t) > 2 && t[1] == ':')
		if !isURL && !isPath {
			var hasUpper, hasLower, hasDigit, hasSymbol bool
			allPrintableASCII := true
			for i := 0; i < len(t); i++ {
				c := t[i]
				if c < 33 || c > 126 {
					allPrintableASCII = false
					break
				}
				switch {
				case c >= 'A' && c <= 'Z':
					hasUpper = true
				case c >= 'a' && c <= 'z':
					hasLower = true
				case c >= '0' && c <= '9':
					hasDigit = true
				default:
					hasSymbol = true
				}
			}
			if allPrintableASCII {
				classes := 0
				if hasUpper {
					classes++
				}
				if hasLower {
					classes++
				}
				if hasDigit {
					classes++
				}
				if hasSymbol {
					classes++
				}
				if classes >= 3 && (hasDigit || hasSymbol) {
					return true, "copied password"
				}
			}
		}
	}
	return false, ""
}

// VisibleWindowInfo describes a visible top-level window on the desktop so screenshots
// can blur/redact private or Never-Watch windows even when they are NOT in focus.
type VisibleWindowInfo struct {
	AppName string       `json:"appName"`
	Title   string       `json:"title"`
	Bounds  ScreenBounds `json:"bounds"`
}

// HasVisibleSensitiveWindow returns true when any visible sensitive or Never-Watch
// window overlaps monitorBounds so callers can strictly fail closed if redaction errors.
func HasVisibleSensitiveWindow(monitorBounds ScreenBounds, windows []VisibleWindowInfo, neverWatch []string, maskBuiltins bool) bool {
	if len(windows) == 0 || monitorBounds.Width <= 0 || monitorBounds.Height <= 0 {
		return false
	}
	for _, w := range windows {
		if w.Bounds.Width <= 0 || w.Bounds.Height <= 0 {
			continue
		}
		if sensitive, _ := IsSensitiveWindowWithCustom(w.AppName, w.Title, neverWatch, maskBuiltins); !sensitive {
			continue
		}
		interLeft := max(monitorBounds.Left, w.Bounds.Left)
		interTop := max(monitorBounds.Top, w.Bounds.Top)
		interRight := min(monitorBounds.Left+monitorBounds.Width, w.Bounds.Left+w.Bounds.Width)
		interBottom := min(monitorBounds.Top+monitorBounds.Height, w.Bounds.Top+w.Bounds.Height)
		if interRight > interLeft && interBottom > interTop {
			return true
		}
	}
	return false
}

// RedactSensitiveRegionsInJPEG blurs and frosts any visible sensitive or Never-Watch
// windows directly inside a captured JPEG screenshot (even when side-by-side or unfocused).
func RedactSensitiveRegionsInJPEG(jpegBytes []byte, monitorBounds ScreenBounds, windows []VisibleWindowInfo, neverWatch []string, maskBuiltins bool) ([]byte, []string, error) {
	if len(jpegBytes) == 0 || len(windows) == 0 || monitorBounds.Width <= 0 || monitorBounds.Height <= 0 {
		return jpegBytes, nil, nil
	}
	type redactBox struct {
		label  string
		bounds ScreenBounds
	}
	var boxes []redactBox
	seenLabel := make(map[string]bool)
	var labels []string
	for _, w := range windows {
		if w.Bounds.Width <= 0 || w.Bounds.Height <= 0 {
			continue
		}
		sensitive, label := IsSensitiveWindowWithCustom(w.AppName, w.Title, neverWatch, maskBuiltins)
		if !sensitive {
			continue
		}
		// Check intersection with monitorBounds
		interLeft := max(monitorBounds.Left, w.Bounds.Left)
		interTop := max(monitorBounds.Top, w.Bounds.Top)
		interRight := min(monitorBounds.Left+monitorBounds.Width, w.Bounds.Left+w.Bounds.Width)
		interBottom := min(monitorBounds.Top+monitorBounds.Height, w.Bounds.Top+w.Bounds.Height)
		if interRight <= interLeft || interBottom <= interTop {
			continue
		}
		boxes = append(boxes, redactBox{
			label: label,
			bounds: ScreenBounds{
				Left:   interLeft,
				Top:    interTop,
				Width:  interRight - interLeft,
				Height: interBottom - interTop,
			},
		})
		if label != "" && !seenLabel[label] {
			seenLabel[label] = true
			labels = append(labels, label)
		}
	}
	if len(boxes) == 0 {
		return jpegBytes, nil, nil
	}

	srcImg, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return nil, nil, err
	}
	imgBounds := srcImg.Bounds()
	imgW, imgH := imgBounds.Dx(), imgBounds.Dy()
	if imgW <= 0 || imgH <= 0 {
		return jpegBytes, nil, nil
	}

	dst := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	draw.Draw(dst, dst.Bounds(), srcImg, imgBounds.Min, draw.Src)

	scaleX := float64(imgW) / float64(monitorBounds.Width)
	scaleY := float64(imgH) / float64(monitorBounds.Height)
	const blockSize = 24

	for _, b := range boxes {
		x0 := int(float64(b.bounds.Left-monitorBounds.Left) * scaleX)
		y0 := int(float64(b.bounds.Top-monitorBounds.Top) * scaleY)
		x1 := int(float64(b.bounds.Left+b.bounds.Width-monitorBounds.Left) * scaleX)
		y1 := int(float64(b.bounds.Top+b.bounds.Height-monitorBounds.Top) * scaleY)
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 > imgW {
			x1 = imgW
		}
		if y1 > imgH {
			y1 = imgH
		}
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		// Heavy mosaic pixelation + 60% dark frosted veil so zero text/digits remain legible
		for by := y0; by < y1; by += blockSize {
			byEnd := min(by+blockSize, y1)
			for bx := x0; bx < x1; bx += blockSize {
				bxEnd := min(bx+blockSize, x1)
				var rSum, gSum, bSum, count uint64
				for py := by; py < byEnd; py++ {
					for px := bx; px < bxEnd; px++ {
						off := dst.PixOffset(px, py)
						rSum += uint64(dst.Pix[off])
						gSum += uint64(dst.Pix[off+1])
						bSum += uint64(dst.Pix[off+2])
						count++
					}
				}
				if count == 0 {
					continue
				}
				avgR := uint8((rSum/count)*4/10 + 16*6/10)
				avgG := uint8((gSum/count)*4/10 + 20*6/10)
				avgB := uint8((bSum/count)*4/10 + 32*6/10)
				for py := by; py < byEnd; py++ {
					for px := bx; px < bxEnd; px++ {
						off := dst.PixOffset(px, py)
						dst.Pix[off] = avgR
						dst.Pix[off+1] = avgG
						dst.Pix[off+2] = avgB
						dst.Pix[off+3] = 255
					}
				}
			}
		}
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, nil, err
	}
	return out.Bytes(), labels, nil
}

// isExecutableBinaryHeader detects Windows PE (MZ), ELF, Mach-O, or ZIP-executable spoofing.
func isExecutableBinaryHeader(raw []byte) bool {
	if len(raw) >= 2 && raw[0] == 'M' && raw[1] == 'Z' {
		return true
	}
	if len(raw) >= 4 && bytes.Equal(raw[:4], []byte{0x7F, 'E', 'L', 'F'}) {
		return true
	}
	if len(raw) >= 4 && (bytes.Equal(raw[:4], []byte{0xFE, 0xED, 0xFA, 0xCE}) ||
		bytes.Equal(raw[:4], []byte{0xFE, 0xED, 0xFA, 0xCF}) ||
		bytes.Equal(raw[:4], []byte{0xCF, 0xFA, 0xED, 0xFE}) ||
		bytes.Equal(raw[:4], []byte{0xCE, 0xFA, 0xED, 0xFE})) {
		return true
	}
	return false
}

// ValidateUploadedPayload verifies filename safety, extension allowlist, size limit, and magic bytes.
func ValidateUploadedPayload(filename, mimeType string, decodedBinary []byte, textContent string) error {
	if IsBlockedFilename(filename) {
		return errors.New("file type is blocked for security reasons")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != "" && !allowedReadableExtensions[ext] {
		return fmt.Errorf("unsupported file extension %q (allowed: PDF, images, text, code, CSV, JSON, Markdown)", ext)
	}
	if len(decodedBinary) > 12<<20 {
		return errors.New("binary file exceeds 12 MB limit")
	}
	if len(textContent) > 2<<20 {
		return errors.New("text file exceeds 2 MB limit")
	}

	m := strings.ToLower(strings.TrimSpace(mimeType))
	if len(decodedBinary) > 0 {
		if isExecutableBinaryHeader(decodedBinary) {
			return errors.New("executable binary content rejected")
		}
		switch {
		case m == "application/pdf" || ext == ".pdf":
			if len(decodedBinary) < 5 || !bytes.HasPrefix(decodedBinary, []byte("%PDF-")) {
				return errors.New("invalid PDF file signature")
			}
		case m == "image/jpeg" || ext == ".jpg" || ext == ".jpeg":
			if len(decodedBinary) < 3 || decodedBinary[0] != 0xFF || decodedBinary[1] != 0xD8 || decodedBinary[2] != 0xFF {
				return errors.New("invalid JPEG image signature")
			}
		case m == "image/png" || ext == ".png":
			if len(decodedBinary) < 8 || !bytes.Equal(decodedBinary[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
				return errors.New("invalid PNG image signature")
			}
		case m == "image/webp" || ext == ".webp":
			if len(decodedBinary) < 12 || !bytes.Equal(decodedBinary[:4], []byte("RIFF")) || !bytes.Equal(decodedBinary[8:12], []byte("WEBP")) {
				return errors.New("invalid WebP image signature")
			}
		case m == "image/gif" || ext == ".gif":
			if len(decodedBinary) < 6 || (!bytes.HasPrefix(decodedBinary, []byte("GIF87a")) && !bytes.HasPrefix(decodedBinary, []byte("GIF89a"))) {
				return errors.New("invalid GIF image signature")
			}
		}
	}
	if len(textContent) > 0 && strings.ContainsRune(textContent, 0) {
		return errors.New("binary NUL bytes detected inside text upload")
	}
	return nil
}

const (
	// MaxAvatarUploadBytes is the strict maximum decoded avatar image size (5 MB).
	MaxAvatarUploadBytes = 5 << 20
	// MaxAvatarRequestBodyBytes bounds HTTP upload bodies for a 5 MB Base64 image + JSON envelope.
	MaxAvatarRequestBodyBytes = (MaxAvatarUploadBytes*4)/3 + (128 << 10)
	// MaxAvatarDimension caps image width and height before full decompression.
	MaxAvatarDimension = 4096
	// MaxAvatarPixels caps total decoded pixel count (4096x4096 = 16 MP) to block decompression bombs.
	MaxAvatarPixels = 16_777_216
)

var ErrAvatarTooLarge = errors.New("avatar image exceeds 5 MB limit")

// SanitizeAvatarImage strictly validates raw image bytes by actual contents
// (accepting only genuine JPEG, PNG, or WebP images up to 5 MB), guards against
// oversized decompression bombs using DecodeConfig before pixel allocation,
// fully decodes the image, and safely re-encodes it as a clean JPEG (stripping
// EXIF metadata, comments, and trailing polyglot payloads).
func SanitizeAvatarImage(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty avatar image")
	}
	if len(raw) > MaxAvatarUploadBytes {
		return nil, ErrAvatarTooLarge
	}
	if isExecutableBinaryHeader(raw) {
		return nil, errors.New("invalid image file")
	}

	isJPEG := len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF
	isPNG := len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	isWebP := len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP"))

	var (
		cfg image.Config
		err error
	)
	switch {
	case isJPEG:
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(raw))
	case isPNG:
		cfg, err = png.DecodeConfig(bytes.NewReader(raw))
	case isWebP:
		cfg, err = webp.DecodeConfig(bytes.NewReader(raw))
	default:
		return nil, errors.New("avatar must be a valid JPEG, PNG, or WebP image")
	}
	if err != nil {
		return nil, fmt.Errorf("malformed or unsupported image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, errors.New("invalid image dimensions")
	}
	if cfg.Width > MaxAvatarDimension || cfg.Height > MaxAvatarDimension {
		return nil, fmt.Errorf("image dimensions %dx%d exceed %dx%d limit", cfg.Width, cfg.Height, MaxAvatarDimension, MaxAvatarDimension)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxAvatarPixels {
		return nil, errors.New("image pixel count exceeds safe decompression limit")
	}

	var img image.Image
	switch {
	case isJPEG:
		img, err = jpeg.Decode(bytes.NewReader(raw))
	case isPNG:
		img, err = png.Decode(bytes.NewReader(raw))
	case isWebP:
		img, err = webp.Decode(bytes.NewReader(raw))
	}
	if err != nil {
		return nil, fmt.Errorf("malformed or corrupted image data: %w", err)
	}

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 || w > MaxAvatarDimension || h > MaxAvatarDimension || int64(w)*int64(h) > MaxAvatarPixels {
		return nil, errors.New("decoded image dimensions exceed safe decompression limit")
	}

	// Composite onto a fresh opaque RGBA surface (cleanly flattening PNG/WebP
	// alpha over Lavisto's dark avatar backdrop) and re-encode as fresh JPEG.
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{R: 18, G: 22, B: 32, A: 255}}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, bounds.Min, draw.Over)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88}); err != nil {
		return nil, fmt.Errorf("failed to re-encode avatar image: %w", err)
	}
	reencoded := out.Bytes()
	if len(reencoded) == 0 || len(reencoded) > MaxAvatarUploadBytes {
		return nil, ErrAvatarTooLarge
	}
	return reencoded, nil
}

// ValidateAvatarBytes verifies uploaded image bytes are a genuine, decodable JPEG/PNG/WebP
// image within the 5 MB size cap and safe decompression bounds.
func ValidateAvatarBytes(raw []byte) error {
	_, err := SanitizeAvatarImage(raw)
	return err
}

// =========================================================================
// P1 / Stage 7: Secure Updates (Repo-Pinned HTTPS, Redirect Guard, SHA-256 & Fail-Closed Ed25519)
// =========================================================================

// IsAllowedUpdateURL strictly pins initial update manifest/installer URLs to
// the official Lavisto GitHub repository over HTTPS (rejecting arbitrary GitHub
// repos, CDN hosts like objects.githubusercontent.com as direct targets, and path traversal).
func IsAllowedUpdateURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	cleanPath := u.EscapedPath()
	if strings.Contains(cleanPath, "..") || strings.Contains(u.Path, "..") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "github.com", "raw.githubusercontent.com":
		return strings.HasPrefix(u.Path, "/"+githubRepo+"/")
	default:
		return false
	}
}

// IsAllowedUpdateRedirectURL allows GitHub release asset CDN redirects ONLY when
// the initial request originated from a strictly pinned IsAllowedUpdateURL.
func IsAllowedUpdateRedirectURL(rawURL string, via []*http.Request) bool {
	if len(via) == 0 || len(via) > 5 {
		return false
	}
	if !IsAllowedUpdateURL(via[0].URL.String()) {
		return false
	}
	if IsAllowedUpdateURL(rawURL) {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "objects.githubusercontent.com" || host == "release-assets.githubusercontent.com"
}

func VerifySHA256Bytes(data []byte, expectedHex string) error {
	exp := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(exp) != 64 {
		return errors.New("invalid SHA-256 checksum format in update manifest")
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(actual), []byte(exp)) != 1 {
		return fmt.Errorf("update SHA-256 mismatch: expected %s, got %s", exp, actual)
	}
	return nil
}

// VerifyUpdateManifestSignature strictly verifies an Ed25519 signature over
// "version|downloadUrl|sha256" and FAILS CLOSED when no public key is embedded.
func VerifyUpdateManifestSignature(version, downloadURL, sha256Hex, sigB64, pubKeyB64 string) error {
	if strings.TrimSpace(pubKeyB64) == "" {
		return errors.New("release manifest Ed25519 public key is not configured in this build")
	}
	if strings.TrimSpace(sigB64) == "" {
		return errors.New("update manifest is missing required Ed25519 signature")
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid embedded release public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid manifest signature encoding")
	}
	msg := []byte(fmt.Sprintf("%s|%s|%s", strings.TrimSpace(version), strings.TrimSpace(downloadURL), strings.ToLower(strings.TrimSpace(sha256Hex))))
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
		return errors.New("update manifest cryptographic signature verification failed")
	}
	return nil
}

func applySecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
}

// secureMiddleware protects the local HTTP API from unauthorized local callers,
// browser CSRF attacks, DNS rebinding, unsafe HTTP methods, and oversized bodies.
func (s *Server) secureMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		applySecurityHeaders(w)

		path := r.URL.Path

		// 1. Reject unexpected Host headers (blocks DNS rebinding & wrong port/host)
		if !isAllowedLocalHost(r.Host, s.expectedHost) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "forbidden host (local loopback access only)",
			})
			return
		}

		// 2. Reject unsafe HTTP methods (no OPTIONS/CORS preflight, PUT, PATCH, TRACE, CONNECT)
		if !isAllowedHTTPMethod(path, r.Method) {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
				"error": "HTTP method not allowed",
			})
			return
		}

		// 3. Validate exact expected Origin, Referer, and Sec-Fetch-Site (zero permissive CORS)
		if !isAllowedLocalOrigin(r.Header.Get("Origin"), r.Host, s.expectedOrigin) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "cross-origin request blocked by Lavisto local security policy",
			})
			return
		}
		if !isAllowedLocalReferer(r.Header.Get("Referer"), r.Host, s.expectedOrigin) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "untrusted referer blocked by Lavisto local security policy",
			})
			return
		}
		if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" && sfs != "same-origin" && sfs != "none" {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "cross-site browser request blocked",
			})
			return
		}

		// 4. Enforce per-launch session token on EVERY /api/ route using constant-time comparison
		if strings.HasPrefix(path, "/api/") {
			tok := strings.TrimSpace(r.Header.Get("X-Lavisto-Token"))
			if !constantTimeTokenMatch(s.sessionToken, tok) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{
					"error": "unauthorized: missing or invalid Lavisto session token",
				})
				return
			}

			// 5. Enforce per-route request body size limit (both Content-Length pre-check and streaming MaxBytesReader)
			maxBody := maxRequestBodyBytes(path)
			if r.ContentLength > maxBody {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{
					"error": "request body too large",
				})
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			}

			// 6. Rate-limit expensive AI and desktop-control endpoints
			switch path {
			case "/api/live/session", "/api/live/renew", "/api/live/test-key":
				if !s.limiter.Allow("live_auth", 20, time.Minute) {
					writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limit exceeded for live session creation"})
					return
				}
			case "/api/image/generate", "/api/analyze-file", "/api/files/read":
				if !s.limiter.Allow("ai_heavy", 25, time.Minute) {
					writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limit exceeded for AI analysis/generation"})
					return
				}
			case "/api/desktop/vision-point", "/api/desktop/vision-click", "/api/desktop/canvas-guide", "/api/desktop/type", "/api/workflows/replay":
				if !s.limiter.Allow("desktop_ctrl", 30, time.Minute) {
					writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limit exceeded for desktop automation"})
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}
