package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type mockDesktopHost struct {
	activeWindow string
	activeApp    string
	clipboard    string
	inMeeting    bool
	meetingApp   string
	shotB64      string
}

func (m *mockDesktopHost) SetMode(string)                                                     {}
func (m *mockDesktopHost) SetTopMost(bool)                                                    {}
func (m *mockDesktopHost) SetFrameless(bool)                                                  {}
func (m *mockDesktopHost) SetOpacity(int)                                                     {}
func (m *mockDesktopHost) StartDrag()                                                         {}
func (m *mockDesktopHost) HideToTray()                                                        {}
func (m *mockDesktopHost) Quit()                                                              {}
func (m *mockDesktopHost) GetActiveWindow() string                                            { return m.activeWindow }
func (m *mockDesktopHost) GetActiveAppName() string                                           { return m.activeApp }
func (m *mockDesktopHost) IsMeetingActive() (bool, string)                                    { return m.inMeeting, m.meetingApp }
func (m *mockDesktopHost) CaptureActiveMonitorJPEG() (string, ScreenBounds, error)            { return m.shotB64, ScreenBounds{0, 0, 1920, 1080}, nil }
func (m *mockDesktopHost) CaptureDesktopJPEG() (string, error)                                { return m.shotB64, nil }
func (m *mockDesktopHost) CaptureScreenRegionInteractive() (string, error)                    { return m.shotB64, nil }
func (m *mockDesktopHost) ShowSpotlight(int, int)                                             {}
func (m *mockDesktopHost) ClickAt(int, int, bool) error                                       { return nil }
func (m *mockDesktopHost) ShowCanvasGuide([]GuideShape, ScreenBounds, int)                    {}
func (m *mockDesktopHost) ClearCanvasGuide()                                                  {}
func (m *mockDesktopHost) DrawMouseStroke([]NormPoint, ScreenBounds) error                    { return nil }
func (m *mockDesktopHost) TypeTextIntoActiveApp(string, bool) error                           { return nil }
func (m *mockDesktopHost) UpdateSubtitleOverlay(bool, string, string)                         {}
func (m *mockDesktopHost) OpenInPaint(string) error                                           { return nil }
func (m *mockDesktopHost) OpenTarget(string, []string) error                                  { return nil }
func (m *mockDesktopHost) CopyClipboard(text string) error                                    { m.clipboard = text; return nil }
func (m *mockDesktopHost) ReadClipboard() (string, error)                                     { return m.clipboard, nil }
func (m *mockDesktopHost) MediaControl(string) error                                          { return nil }
func (m *mockDesktopHost) WindowsSystemControl(string) error                                  { return nil }
func (m *mockDesktopHost) SetCopilotTakeover(bool) (map[string]any, error)                    { return map[string]any{"enabled": false}, nil }
func (m *mockDesktopHost) GetCopilotStatus() map[string]any                                   { return map[string]any{"enabled": false} }
func (m *mockDesktopHost) WatchUserSteps(<-chan struct{}, func(RecordedAction))               {}
func (m *mockDesktopHost) ReplayWorkflowActions(LearnedWorkflow, <-chan struct{}, func(string)) error {
	return nil
}
func (m *mockDesktopHost) StreamSystemAudioLoopback(_ context.Context, w io.Writer, flush func()) error {
	_, _ = w.Write(make([]byte, 320))
	if flush != nil {
		flush()
	}
	return nil
}

func newTestServer(t *testing.T, host *mockDesktopHost) (*Server, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	store := NewConfigStoreAt(dir)
	assistant := NewAssistantStore(dir)
	workflows := NewWorkflowStore(dir)
	routines := NewRoutineStore(dir)
	usage := NewUsageStore(dir)
	if host == nil {
		host = &mockDesktopHost{
			activeWindow: "Untitled - Paint",
			activeApp:    "mspaint",
			clipboard:    "Hello Lavisto clipboard sample text",
			shotB64:      base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}),
		}
	}
	srv := NewServer(store, assistant, workflows, routines, usage, host)
	return srv, srv.Handler(), dir
}

func doAuthReq(handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "http://localhost:19999"+path, r)
	req.Host = "localhost:19999"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-Lavisto-Token", token)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

// =========================================================================
// P0: Local API Auth, CSRF, Host Pinning & Security Headers
// =========================================================================
func TestLocalAPISecurityMiddleware(t *testing.T) {
	srv, handler, _ := newTestServer(t, nil)

	// 1. /api/health returns minimal non-sensitive metadata without auth
	rr := doAuthReq(handler, http.MethodGet, "/api/health", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/health, got %d", rr.Code)
	}
	var health map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &health)
	if health["version"] != AppVersion {
		t.Fatalf("expected version %s, got %v", AppVersion, health["version"])
	}
	if _, leaked := health["advisors"]; leaked {
		t.Fatalf("expected /api/health not to expose advisor prompts")
	}

	// 2. Protected /api/* rejects missing or wrong token with 401
	if rr := doAuthReq(handler, http.MethodGet, "/api/config", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/config", "wrong-token", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", rr.Code)
	}

	// 3. DNS rebinding host rejected with 403
	req := httptest.NewRequest(http.MethodGet, "http://evil.com/api/config", nil)
	req.Host = "evil.com"
	req.Header.Set("X-Lavisto-Token", srv.SessionToken())
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on DNS rebinding Host, got %d", rr.Code)
	}

	// 4. Cross-origin CSRF rejected with 403
	req = httptest.NewRequest(http.MethodPost, "http://localhost:19999/api/config", strings.NewReader(`{}`))
	req.Host = "localhost:19999"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("X-Lavisto-Token", srv.SessionToken())
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin Origin header, got %d", rr.Code)
	}

	// 5. Cross-site Sec-Fetch-Site rejected with 403
	req = httptest.NewRequest(http.MethodGet, "http://localhost:19999/api/config", nil)
	req.Host = "localhost:19999"
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("X-Lavisto-Token", srv.SessionToken())
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on Sec-Fetch-Site: cross-site, got %d", rr.Code)
	}

	// 6. Root HTML injects per-session meta token and security headers
	rr = doAuthReq(handler, http.MethodGet, "/", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on /, got %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `<meta name="lavisto-token" content="`+srv.SessionToken()+`" />`) {
		t.Fatalf("expected session token meta tag injected into index.html")
	}
	if rr.Header().Get("X-Frame-Options") != "DENY" || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security headers on / response")
	}

	// 7. Valid token + loopback host succeeds
	if rr := doAuthReq(handler, http.MethodGet, "/api/config", srv.SessionToken(), nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /api/config, got %d: %s", rr.Code, rr.Body.String())
	}
}

// =========================================================================
// P0: Zero Plaintext API-Key Storage & Legacy Scrubbing
// =========================================================================
func TestNoPlaintextAPIKeyFallbackAndMigration(t *testing.T) {
	dir := t.TempDir()
	cs := NewConfigStoreAt(dir)
	secretKey := "AIzaSyTestSecretKey9999988888"

	if err := cs.Update(func(c *AppConfig) { c.APIKey = secretKey }); err != nil {
		t.Fatalf("failed to persist encrypted API key: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("failed reading config.json: %v", err)
	}
	if strings.Contains(string(raw), secretKey) {
		t.Fatalf("CRITICAL: plaintext API key found in config.json!")
	}
	if !strings.Contains(string(raw), `"apiKeyEnc"`) {
		t.Fatalf("expected encrypted apiKeyEnc field in config.json")
	}

	// Reload store and confirm round-trip decryption
	reloaded := NewConfigStoreAt(dir)
	if got := reloaded.Get().APIKey; got != secretKey {
		t.Fatalf("expected decrypted key %q, got %q", secretKey, got)
	}

	// Test legacy plaintext migration & automatic scrub
	legacyDir := t.TempDir()
	legacyKey := "AIzaSyLegacyPlaintext1234567"
	legacyJSON := `{"apiKey":"` + legacyKey + `","advisorId":"maya"}`
	if err := os.WriteFile(filepath.Join(legacyDir, "config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	migrated := NewConfigStoreAt(legacyDir)
	if migrated.Get().APIKey != legacyKey {
		t.Fatalf("expected migrated key %q, got %q", legacyKey, migrated.Get().APIKey)
	}
	diskAfter, _ := os.ReadFile(filepath.Join(legacyDir, "config.json"))
	if strings.Contains(string(diskAfter), legacyKey) || strings.Contains(string(diskAfter), `"apiKey"`) {
		t.Fatalf("legacy plaintext apiKey was NOT scrubbed from disk: %s", string(diskAfter))
	}
}

// =========================================================================
// P0: Camera, Microphone, Screen & Sensitive Window Privacy Controls
// =========================================================================
func TestPrivacyControlsAndSensitiveWindowMask(t *testing.T) {
	host := &mockDesktopHost{
		activeWindow: "Untitled - Paint",
		activeApp:    "mspaint",
		clipboard:    "Some copied text longer than twelve chars",
		shotB64:      base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xE0}),
	}
	srv, handler, _ := newTestServer(t, host)
	tok := srv.SessionToken()

	// Normal screenshot succeeds
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 screenshot normally, got %d", rr.Code)
	}

	// Enable Privacy Pause via /api/privacy
	rr := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 setting privacyPaused, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 screenshot during Privacy Pause, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/snip-region", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 snip during Privacy Pause, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard read during Privacy Pause, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/system-audio", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 system-audio during Privacy Pause, got %d", rr.Code)
	}

	// Resume privacy, then focus 1Password -> Sensitive Window Auto-Mask must block screenshot & clipboard
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": false, "sensitiveWindowMask": true})
	host.activeApp = "1password"
	host.activeWindow = "1Password — Personal Vault"
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 screenshot when 1Password focused, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard read when 1Password focused, got %d", rr.Code)
	}
	stRR := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	var st map[string]any
	_ = json.Unmarshal(stRR.Body.Bytes(), &st)
	if st["sensitiveActive"] != true || st["clipboardChanged"] == true {
		t.Fatalf("expected sensitiveActive=true and clipboard suppressed, got %v", st)
	}
}

// =========================================================================
// P1: File Upload Validation & Local File Access Sandbox
// =========================================================================
func TestFileUploadValidationAndLocalFileSandbox(t *testing.T) {
	// Point HOME to an isolated temp directory for safeUserRoots()
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	docsDir := filepath.Join(tmpHome, "Documents")
	_ = os.MkdirAll(docsDir, 0o755)

	outsideFile := filepath.Join(tmpHome, "secret_outside.txt")
	_ = os.WriteFile(outsideFile, []byte("top secret"), 0o600)
	symlinkEscape := filepath.Join(docsDir, "escape.txt")
	_ = os.Symlink(outsideFile, symlinkEscape)

	blockedExe := filepath.Join(docsDir, "malware.exe")
	_ = os.WriteFile(blockedExe, []byte("MZ\x90\x00"), 0o644)
	blockedEnv := filepath.Join(docsDir, ".env")
	_ = os.WriteFile(blockedEnv, []byte("SECRET=123"), 0o600)
	safeNote := filepath.Join(docsDir, "meeting_notes.txt")
	_ = os.WriteFile(safeNote, []byte("Action items: ship v2.7.0"), 0o644)

	if IsSafeUserFilePath("/etc/passwd") {
		t.Fatal("should block /etc/passwd")
	}
	if IsSafeUserFilePath(symlinkEscape) {
		t.Fatal("should block symlink escaping Documents/")
	}
	if IsSafeUserFilePath(blockedExe) {
		t.Fatal("should block .exe even inside Documents/")
	}
	if IsSafeUserFilePath(blockedEnv) {
		t.Fatal("should block .env even inside Documents/")
	}
	if !IsSafeUserFilePath(safeNote) {
		t.Fatal("should allow safe .txt inside Documents/")
	}

	// SearchLocalFiles must only return safeNote (not symlink, not .exe, not .env)
	matches := SearchLocalFiles("", "")
	if len(matches) != 1 || matches[0].Name != "meeting_notes.txt" {
		t.Fatalf("expected only meeting_notes.txt in SearchLocalFiles, got %+v", matches)
	}

	// ValidateUploadedPayload magic-byte & spoofing checks
	if err := ValidateUploadedPayload("fake.pdf", "application/pdf", []byte("MZ\x90\x00not a pdf"), ""); err == nil {
		t.Fatal("expected PE executable disguised as PDF to be rejected")
	}
	if err := ValidateUploadedPayload("bad.png", "image/png", []byte("not a png"), ""); err == nil {
		t.Fatal("expected invalid PNG signature to be rejected")
	}
	if err := ValidateUploadedPayload("script.bat", "text/plain", nil, "echo hi"); err == nil {
		t.Fatal("expected .bat upload to be rejected")
	}
	if err := ValidateUploadedPayload("nul.txt", "text/plain", nil, "abc\x00def"); err == nil {
		t.Fatal("expected NUL bytes in text upload to be rejected")
	}
	if err := ValidateUploadedPayload("valid.pdf", "application/pdf", []byte("%PDF-1.7\n1 0 obj"), ""); err != nil {
		t.Fatalf("expected valid PDF to pass, got %v", err)
	}
	validPNG := []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00}
	if err := ValidateUploadedPayload("ok.png", "image/png", validPNG, ""); err != nil {
		t.Fatalf("expected valid PNG to pass, got %v", err)
	}

	// Avatar endpoint rejects spoofed bytes and accepts valid PNG
	srv, handler, _ := newTestServer(t, nil)
	tok := srv.SessionToken()
	badAvatar := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
		"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("MZ\x90\x00fake")),
	})
	if badAvatar.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on spoofed avatar, got %d", badAvatar.Code)
	}
	goodAvatar := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
		"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(validPNG),
	})
	if goodAvatar.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid PNG avatar, got %d: %s", goodAvatar.Code, goodAvatar.Body.String())
	}
}

// =========================================================================
// P1: Secure Updates (HTTPS Pinning, Semver, SHA-256 & Ed25519 Signature)
// =========================================================================
func TestSecureUpdatesAndSemver(t *testing.T) {
	if !isNewerVersion("2.7.0", "2.6.0") || !isNewerVersion("2.10.0", "2.9.9") {
		t.Fatal("semver comparison failed for newer versions")
	}
	if isNewerVersion("2.7.0", "2.7.0") || isNewerVersion("2.6.9", "2.7.0") {
		t.Fatal("semver comparison returned false positive")
	}

	if !IsAllowedUpdateURL(installerRawURL) {
		t.Fatal("official GitHub installer URL should be allowed")
	}
	if IsAllowedUpdateURL("http://github.com/parsee1-netizen/lavisto-desktop-agent/raw/main/Lavisto-Agent-Setup.msi") {
		t.Fatal("non-HTTPS update URL must be rejected")
	}
	if IsAllowedUpdateURL("https://evil.com/Lavisto-Agent-Setup.msi") {
		t.Fatal("untrusted update host must be rejected")
	}
	if IsAllowedUpdateURL("https://github.com/attacker/fake-repo/raw/main/Lavisto-Agent-Setup.msi") {
		t.Fatal("other GitHub repos must be rejected")
	}

	payload := []byte("lavisto-msi-test-binary-payload")
	sum := sha256.Sum256(payload)
	goodHex := hex.EncodeToString(sum[:])
	if err := VerifySHA256Bytes(payload, goodHex); err != nil {
		t.Fatalf("expected matching SHA-256 to verify: %v", err)
	}
	if err := VerifySHA256Bytes(append(payload, 0x01), goodHex); err == nil {
		t.Fatal("expected tampered payload to fail SHA-256 verification")
	}

	// Ed25519 manifest signature verification
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	msg := []byte("2.7.0|" + installerRawURL + "|" + goodHex)
	sigB64 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))
	if err := VerifyUpdateManifestSignature("2.7.0", installerRawURL, goodHex, sigB64, pubB64); err != nil {
		t.Fatalf("valid Ed25519 signature failed: %v", err)
	}
	if err := VerifyUpdateManifestSignature("2.7.0", installerRawURL, strings.Repeat("a", 64), sigB64, pubB64); err == nil {
		t.Fatal("tampered SHA-256 should fail Ed25519 verification")
	}
}

// =========================================================================
// P2: AI Reliability (Retry/Backoff, Circuit Breaker & Flexible JSON)
// =========================================================================
func TestAIReliabilityRetryCircuitBreakerAndJSONParser(t *testing.T) {
	var attempts atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("temporary overload"))
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("slow down"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()

	tracker := NewAIReliabilityTracker()
	status, raw, err := DoGeminiJSON(ts.Client(), tracker, "test_retry", http.MethodPost, ts.URL, "key", []byte(`{}`), 3)
	if err != nil || status != http.StatusOK || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("expected retry to recover on 3rd attempt, got status=%d err=%v body=%s", status, err, string(raw))
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}

	// Circuit breaker opens after 4 consecutive failures
	cbTracker := NewAIReliabilityTracker()
	failTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer failTS.Close()
	for i := 0; i < 4; i++ {
		_, _, _ = DoGeminiJSON(failTS.Client(), cbTracker, "cb_cap", http.MethodPost, failTS.URL, "key", []byte(`{}`), 1)
	}
	if err := cbTracker.Allow("cb_cap"); err == nil {
		t.Fatal("expected circuit breaker to be open after 4 consecutive failures")
	}

	// Flexible JSON parser extracts fenced JSON with leading prose
	var obj struct {
		Found bool    `json:"found"`
		X     float64 `json:"x"`
	}
	messy := "Sure! Here is the coordinate:\n```json\n{\"found\": true, \"x\": 0.42}\n```\nHope that helps!"
	if err := ParseFlexibleJSON(messy, &obj); err != nil || !obj.Found || obj.X != 0.42 {
		t.Fatalf("ParseFlexibleJSON failed: err=%v obj=%+v", err, obj)
	}
}

// =========================================================================
// P2: Usage Tracking, Export & Subscription License Activation
// =========================================================================
func TestUsageTrackingAndSubscriptions(t *testing.T) {
	srv, handler, dir := newTestServer(t, nil)
	tok := srv.SessionToken()

	// Record heartbeat + run routine
	if rr := doAuthReq(handler, http.MethodPost, "/api/usage/heartbeat", tok, map[string]any{"minutes": 2.5}); rr.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/routines/run", tok, map[string]any{"name": "Paint Mode"}); rr.Code != http.StatusOK {
		t.Fatalf("routine run failed: %d", rr.Code)
	}

	// Verify JSON snapshot
	uRR := doAuthReq(handler, http.MethodGet, "/api/usage", tok, nil)
	if uRR.Code != http.StatusOK {
		t.Fatalf("/api/usage failed: %d", uRR.Code)
	}
	var resp struct {
		OK    bool          `json:"ok"`
		Usage UsageSnapshot `json:"usage"`
	}
	_ = json.Unmarshal(uRR.Body.Bytes(), &resp)
	if resp.Usage.Today.LiveMinutes < 2.5 || resp.Usage.Today.RoutineRuns < 1 {
		t.Fatalf("unexpected usage metrics: %+v", resp.Usage.Today)
	}

	// Verify CSV export
	csvRR := doAuthReq(handler, http.MethodGet, "/api/usage/export?format=csv", tok, nil)
	if csvRR.Code != http.StatusOK || !strings.Contains(csvRR.Body.String(), "date,live_sessions,live_minutes") {
		t.Fatalf("CSV export failed: %d %s", csvRR.Code, csvRR.Body.String())
	}

	// Subscription license activation (invalid vs valid signed key)
	badSub := doAuthReq(handler, http.MethodPost, "/api/subscription/activate", tok, map[string]string{
		"licenseKey": "LAVISTO-PRO-FAKE1234-00000000",
	})
	if badSub.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on forged license key, got %d", badSub.Code)
	}

	validKey := GenerateSignedLicenseKey("pro", "ACC998811", "")
	goodSub := doAuthReq(handler, http.MethodPost, "/api/subscription/activate", tok, map[string]string{
		"licenseKey": validKey,
		"email":      "founder@lavisto.example",
	})
	if goodSub.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid license activation, got %d: %s", goodSub.Code, goodSub.Body.String())
	}
	// Ensure license key is ALSO encrypted on disk (zero plaintext!)
	rawCfg, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if strings.Contains(string(rawCfg), validKey) {
		t.Fatal("CRITICAL: plaintext license key found in config.json!")
	}
	if srv.store.Get().PlanTier != "pro" {
		t.Fatalf("expected planTier=pro, got %s", srv.store.Get().PlanTier)
	}

	// Reset back to BYOK
	resetRR := doAuthReq(handler, http.MethodPost, "/api/subscription/reset", tok, nil)
	if resetRR.Code != http.StatusOK || srv.store.Get().PlanTier != "byok" {
		t.Fatalf("expected reset to byok, got %d %s", resetRR.Code, srv.store.Get().PlanTier)
	}
}
