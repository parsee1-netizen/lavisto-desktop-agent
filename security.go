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
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Optional build-time Ed25519 public key (base64 raw 32 bytes) for signed update manifests.
// Override via: -ldflags="-X main.releaseManifestPubKeyB64=<base64>"
var releaseManifestPubKeyB64 = ""

func generateSessionToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// Fallback to SHA-256 of timestamp + process details only if OS CSPRNG fails
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d-%d", time.Now().UnixNano(), len(b))))
		return hex.EncodeToString(sum[:])
	}
	return hex.EncodeToString(b)
}

func constantTimeTokenMatch(expected, provided string) bool {
	if expected == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

// isAllowedLocalHost strictly permits loopback hostnames to prevent DNS rebinding attacks.
func isAllowedLocalHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// isAllowedLocalOrigin rejects cross-origin requests from external websites (CSRF protection).
func isAllowedLocalOrigin(origin, reqHost string) bool {
	o := strings.TrimSpace(origin)
	if o == "" {
		return true
	}
	if strings.EqualFold(o, "null") {
		return false
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if !isAllowedLocalHost(u.Host) {
		return false
	}
	// If request Host includes a port, require exact host:port match
	if strings.Contains(reqHost, ":") && !strings.EqualFold(u.Host, reqHost) {
		return false
	}
	return true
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

// =========================================================================
// P1: File Upload & Local File Access Hardening
// =========================================================================
var blockedExtensions = map[string]bool{
	".exe": true, ".dll": true, ".sys": true, ".bat": true, ".cmd": true,
	".ps1": true, ".psm1": true, ".vbs": true, ".vbe": true, ".scr": true,
	".msi": true, ".msp": true, ".com": true, ".cpl": true, ".jar": true,
	".pif": true, ".reg": true, ".lnk": true, ".hta": true, ".wsf": true,
	".sh": true, ".so": true, ".dylib": true,
	// Private keys, credentials & password vaults
	".pem": true, ".key": true, ".pfx": true, ".p12": true, ".jks": true,
	".kdbx": true, ".kdb": true, ".ppk": true, ".ovpn": true, ".env": true,
}

var blockedBasenames = map[string]bool{
	".env": true, ".env.local": true, ".env.production": true,
	"id_rsa": true, "id_ed25519": true, "id_ecdsa": true,
	".netrc": true, ".npmrc": true, ".pypirc": true,
	"credentials.json": true, "secrets.json": true, "config.json": true,
	".master.key": true,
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

func IsBlockedFilename(path string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(path)))
	if base == "" || base == "." || base == ".." {
		return true
	}
	if strings.ContainsRune(path, 0) {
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

func SanitizeFilename(name string) string {
	clean := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	clean = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, clean)
	if len(clean) > 120 {
		clean = clean[:120]
	}
	if clean == "" || clean == "." || clean == ".." {
		return "uploaded-file"
	}
	return clean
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

// ValidateAvatarBytes verifies uploaded custom companion avatar is a genuine JPEG/PNG/WebP under 8 MB.
func ValidateAvatarBytes(raw []byte) error {
	if len(raw) == 0 {
		return errors.New("empty avatar image")
	}
	if len(raw) > 8<<20 {
		return errors.New("avatar image exceeds 8 MB limit")
	}
	if isExecutableBinaryHeader(raw) {
		return errors.New("invalid image file")
	}
	isJPEG := len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF
	isPNG := len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	isWebP := len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP"))
	if !isJPEG && !isPNG && !isWebP {
		return errors.New("avatar must be a valid JPEG, PNG, or WebP image")
	}
	return nil
}

// =========================================================================
// P1: Secure Updates (HTTPS Pinning, SHA-256 Digest & Ed25519 Verification)
// =========================================================================
func IsAllowedUpdateURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "github.com":
		return strings.HasPrefix(u.Path, "/"+githubRepo+"/")
	case "raw.githubusercontent.com":
		return strings.HasPrefix(u.Path, "/"+githubRepo+"/")
	case "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return true
	default:
		return false
	}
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

// VerifyUpdateManifestSignature verifies an optional Ed25519 signature over "version|downloadUrl|sha256".
func VerifyUpdateManifestSignature(version, downloadURL, sha256Hex, sigB64, pubKeyB64 string) error {
	if strings.TrimSpace(pubKeyB64) == "" {
		return nil // Unsigned dev mode when no release public key is embedded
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
// browser CSRF attacks, and DNS rebinding.
func (s *Server) secureMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		applySecurityHeaders(w)

		// 1. Block DNS rebinding (Host header must be localhost / 127.0.0.1 / ::1)
		if !isAllowedLocalHost(r.Host) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "forbidden host (local loopback access only)",
			})
			return
		}

		// 2. Block cross-origin browser CSRF requests
		if !isAllowedLocalOrigin(r.Header.Get("Origin"), r.Host) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "cross-origin request blocked by Lavisto local security policy",
			})
			return
		}
		if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs == "cross-site" {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "cross-site browser request blocked",
			})
			return
		}

		// 3. Enforce per-launch session token on all /api/* routes except minimal /api/health
		path := r.URL.Path
		if strings.HasPrefix(path, "/api/") && path != "/api/health" {
			tok := strings.TrimSpace(r.Header.Get("X-Lavisto-Token"))
			if !constantTimeTokenMatch(s.sessionToken, tok) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{
					"error": "unauthorized: missing or invalid Lavisto session token",
				})
				return
			}

			// 4. Rate-limit expensive AI and desktop-control endpoints
			switch path {
			case "/api/live/session", "/api/live/test-key":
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

