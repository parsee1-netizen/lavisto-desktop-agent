package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

type mockDesktopHost struct {
	activeWindow       string
	activeApp          string
	clipboard          string
	inMeeting          bool
	meetingApp         string
	shotB64            string
	emergencyStopCount atomic.Int32
	clipboardReadCount atomic.Int32
}

func (m *mockDesktopHost) SetMode(string)                  {}
func (m *mockDesktopHost) SetTopMost(bool)                 {}
func (m *mockDesktopHost) SetFrameless(bool)               {}
func (m *mockDesktopHost) SetOpacity(int)                  {}
func (m *mockDesktopHost) SnapWindow(string)               {}
func (m *mockDesktopHost) StartDrag()                      {}
func (m *mockDesktopHost) HideToTray()                     {}
func (m *mockDesktopHost) Quit()                           {}
func (m *mockDesktopHost) GetActiveWindow() string         { return m.activeWindow }
func (m *mockDesktopHost) GetActiveAppName() string        { return m.activeApp }
func (m *mockDesktopHost) IsMeetingActive() (bool, string) { return m.inMeeting, m.meetingApp }
func (m *mockDesktopHost) CaptureActiveMonitorJPEG() (string, ScreenBounds, error) {
	return m.shotB64, ScreenBounds{0, 0, 1920, 1080}, nil
}
func (m *mockDesktopHost) CaptureDesktopJPEG() (string, error)             { return m.shotB64, nil }
func (m *mockDesktopHost) CaptureScreenRegionInteractive() (string, error) { return m.shotB64, nil }
func (m *mockDesktopHost) ShowSpotlight(int, int)                          {}
func (m *mockDesktopHost) ClickAt(int, int, bool) error                    { return nil }
func (m *mockDesktopHost) ShowCanvasGuide([]GuideShape, ScreenBounds, int) {}
func (m *mockDesktopHost) ClearCanvasGuide()                               {}
func (m *mockDesktopHost) DrawMouseStroke([]NormPoint, ScreenBounds) error { return nil }
func (m *mockDesktopHost) TypeTextIntoActiveApp(string, bool) error        { return nil }
func (m *mockDesktopHost) UpdateSubtitleOverlay(bool, string, string)      {}
func (m *mockDesktopHost) OpenInPaint(string) error                        { return nil }
func (m *mockDesktopHost) OpenTarget(string, []string) error               { return nil }
func (m *mockDesktopHost) CopyClipboard(text string) error                 { m.clipboard = text; return nil }
func (m *mockDesktopHost) ReadClipboard() (string, error) {
	m.clipboardReadCount.Add(1)
	return m.clipboard, nil
}
func (m *mockDesktopHost) MediaControl(string) error         { return nil }
func (m *mockDesktopHost) WindowsSystemControl(string) error { return nil }
func (m *mockDesktopHost) SetCopilotTakeover(bool) (map[string]any, error) {
	return map[string]any{"enabled": false}, nil
}
func (m *mockDesktopHost) GetCopilotStatus() map[string]any                     { return map[string]any{"enabled": false} }
func (m *mockDesktopHost) WatchUserSteps(<-chan struct{}, func(RecordedAction)) {}
func (m *mockDesktopHost) ReplayWorkflowActions(LearnedWorkflow, <-chan struct{}, func(string)) error {
	return nil
}
func (m *mockDesktopHost) EmergencyStopAutomation() { m.emergencyStopCount.Add(1) }
func (m *mockDesktopHost) ResetAutomationAbort()    {}
func (m *mockDesktopHost) StreamSystemAudioLoopback(_ context.Context, w io.Writer, flush func()) error {
	_, _ = w.Write(make([]byte, 320))
	if flush != nil {
		flush()
	}
	return nil
}

const (
	testExpectedHost   = "127.0.0.1:19999"
	testExpectedOrigin = "http://127.0.0.1:19999"
)

func newTestSecretCipher(t *testing.T) (func(string) (string, error), func(string) (string, error)) {
	t.Helper()
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		t.Fatalf("failed generating test key: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	protectFn := func(plain string) (string, error) {
		if plain == "" {
			return "", nil
		}
		nonce := make([]byte, gcm.NonceSize())
		if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
			return "", err
		}
		sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
		return "test-aead:" + base64.StdEncoding.EncodeToString(sealed), nil
	}
	unprotectFn := func(enc string) (string, error) {
		if enc == "" {
			return "", nil
		}
		if !strings.HasPrefix(enc, "test-aead:") {
			return "", errors.New("not a valid encrypted blob")
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "test-aead:"))
		if err != nil || len(raw) < gcm.NonceSize() {
			return "", errors.New("invalid ciphertext")
		}
		plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
		if err != nil {
			return "", err
		}
		return string(plain), nil
	}
	return protectFn, unprotectFn
}

func newTestServer(t *testing.T, host *mockDesktopHost) (*Server, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	prot, unprot := newTestSecretCipher(t)
	store := NewConfigStoreWithCrypto(dir, prot, unprot)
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
	srv, err := NewServer(store, assistant, workflows, routines, usage, host, testExpectedHost, testExpectedOrigin)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	return srv, srv.Handler(), dir
}

func doAuthReq(handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, testExpectedOrigin+path, r)
	req.Host = testExpectedHost
	req.Header.Set("Origin", testExpectedOrigin)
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
// TASK 1 / P0: Local API Auth, Exact Host/Origin, Methods, Body Limits & No Token Leak
// =========================================================================
func TestLocalAPISecurityMiddleware(t *testing.T) {
	srv, handler, _ := newTestServer(t, nil)
	tok := srv.SessionToken()

	// 1. Token must be 32 random bytes (64 hex chars) and unique per startup
	if len(tok) != 64 {
		t.Fatalf("expected 64-hex-char (32-byte) session token, got len=%d", len(tok))
	}
	tok2, err := generateSessionToken()
	if err != nil || tok2 == tok || len(tok2) != 64 {
		t.Fatalf("expected distinct 64-hex random tokens, err=%v", err)
	}

	// 2. Root HTML must NEVER leak the session token in HTML body or response headers
	rr := doAuthReq(handler, http.MethodGet, "/", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on /, got %d", rr.Code)
	}
	if strings.Contains(rr.Body.String(), tok) || strings.Contains(rr.Body.String(), "lavisto-token") {
		t.Fatalf("CRITICAL: session token leaked into served HTML!")
	}
	for k, vals := range rr.Header() {
		for _, v := range vals {
			if strings.Contains(v, tok) {
				t.Fatalf("CRITICAL: session token leaked in response header %s", k)
			}
		}
	}
	if rr.Header().Get("X-Frame-Options") != "DENY" || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security headers on / response")
	}
	if rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("permissive CORS header must never be set")
	}

	// 3. EVERY /api/* route — including /api/health and all sensitive routes — must require X-Lavisto-Token
	sensitiveRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/health"},
		{http.MethodGet, "/api/config"},
		{http.MethodGet, "/api/desktop/clipboard"},
		{http.MethodGet, "/api/desktop/screenshot"},
		{http.MethodPost, "/api/desktop/snip-region"},
		{http.MethodGet, "/api/files/search"},
		{http.MethodPost, "/api/files/read"},
		{http.MethodPost, "/api/desktop/system"},
		{http.MethodPost, "/api/desktop/open"},
		{http.MethodPost, "/api/desktop/type"},
		{http.MethodGet, "/api/workflows"},
		{http.MethodPost, "/api/workflows/replay"},
		{http.MethodPost, "/api/routines/run"},
	}
	for _, rt := range sensitiveRoutes {
		if rNoTok := doAuthReq(handler, rt.method, rt.path, "", nil); rNoTok.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without token on %s %s, got %d", rt.method, rt.path, rNoTok.Code)
		}
		if rBadTok := doAuthReq(handler, rt.method, rt.path, strings.Repeat("0", 64), nil); rBadTok.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 with wrong token on %s %s, got %d", rt.method, rt.path, rBadTok.Code)
		}
	}

	// 4. Authenticated /api/health succeeds with minimal non-sensitive payload
	rr = doAuthReq(handler, http.MethodGet, "/api/health", tok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /api/health, got %d", rr.Code)
	}
	var health map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &health)
	if health["version"] != AppVersion {
		t.Fatalf("expected version %s, got %v", AppVersion, health["version"])
	}
	if _, leaked := health["advisors"]; leaked {
		t.Fatalf("expected /api/health not to expose advisor prompts")
	}

	// 5. Unexpected Host headers rejected with 403 (DNS rebinding, wrong port, non-127.0.0.1 host)
	for _, badHost := range []string{"evil.com", "127.0.0.1:9999", "localhost:19999", "127.0.0.1"} {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
		req.Host = badHost
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on bad Host %q, got %d", badHost, rec.Code)
		}
	}

	// 6. Untrusted Origins, Referers, and Sec-Fetch-Site rejected with 403 (zero CORS)
	for _, badOrigin := range []string{"https://evil.example", "http://localhost:19999", "http://127.0.0.1:9999", "https://127.0.0.1:19999", "null"} {
		req := httptest.NewRequest(http.MethodPost, testExpectedOrigin+"/api/config", strings.NewReader(`{}`))
		req.Host = testExpectedHost
		req.Header.Set("Origin", badOrigin)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on untrusted Origin %q, got %d", badOrigin, rec.Code)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("unexpected CORS header on rejected origin %q", badOrigin)
		}
	}
	reqRef := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
	reqRef.Host = testExpectedHost
	reqRef.Header.Set("Referer", "https://evil.example/steal")
	reqRef.Header.Set("X-Lavisto-Token", tok)
	recRef := httptest.NewRecorder()
	handler.ServeHTTP(recRef, reqRef)
	if recRef.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on untrusted Referer, got %d", recRef.Code)
	}
	for _, badSFS := range []string{"cross-site", "same-site"} {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
		req.Host = testExpectedHost
		req.Header.Set("Sec-Fetch-Site", badSFS)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on Sec-Fetch-Site: %s, got %d", badSFS, rec.Code)
		}
	}

	// 7. Unsafe HTTP methods rejected globally with 405 Method Not Allowed
	for _, badMethod := range []string{http.MethodOptions, http.MethodPut, http.MethodPatch, http.MethodTrace} {
		req := httptest.NewRequest(badMethod, testExpectedOrigin+"/api/config", nil)
		req.Host = testExpectedHost
		req.Header.Set("Origin", testExpectedOrigin)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405 on unsafe method %s /api/config, got %d", badMethod, rec.Code)
		}
	}
	reqStaticPost := httptest.NewRequest(http.MethodPost, testExpectedOrigin+"/", nil)
	reqStaticPost.Host = testExpectedHost
	recStaticPost := httptest.NewRecorder()
	handler.ServeHTTP(recStaticPost, reqStaticPost)
	if recStaticPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on POST /, got %d", recStaticPost.Code)
	}

	// 8. Oversized JSON request body (>1 MB) on standard API route rejected by MaxBytesReader
	hugeBody := `{"customPrompt":"` + strings.Repeat("A", (1<<20)+1024) + `"}`
	reqHuge := httptest.NewRequest(http.MethodPost, testExpectedOrigin+"/api/config", strings.NewReader(hugeBody))
	reqHuge.Host = testExpectedHost
	reqHuge.Header.Set("Origin", testExpectedOrigin)
	reqHuge.Header.Set("Content-Type", "application/json")
	reqHuge.Header.Set("X-Lavisto-Token", tok)
	recHuge := httptest.NewRecorder()
	handler.ServeHTTP(recHuge, reqHuge)
	if recHuge.Code != http.StatusBadRequest && recHuge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 400/413 on oversized >1MB body to /api/config, got %d", recHuge.Code)
	}

	// 9. Valid token + exact loopback host + exact origin succeeds
	if rr := doAuthReq(handler, http.MethodGet, "/api/config", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /api/config, got %d: %s", rr.Code, rr.Body.String())
	}
}

// =========================================================================
// TASK 2 / P0: Zero Plaintext API-Key Storage, Fail-Secure OS, Atomic Writes & Safe Migration
// =========================================================================
func TestNoPlaintextAPIKeyFallbackAndMigration(t *testing.T) {
	// 1. Unsupported OS (non-Windows) must fail securely — never write plaintext, Base64, or a local keyfile
	if runtime.GOOS != "windows" {
		if _, err := protectSecret("AIzaSyShouldFailOnLinux12345"); !errors.Is(err, ErrUnsupportedSecretStorage) {
			t.Fatalf("expected ErrUnsupportedSecretStorage from protectSecret on %s, got %v", runtime.GOOS, err)
		}
		if _, err := unprotectSecret("ZmFrZS1iYXNlNjQ="); !errors.Is(err, ErrUnsupportedSecretStorage) {
			t.Fatalf("expected ErrUnsupportedSecretStorage from unprotectSecret on %s, got %v", runtime.GOOS, err)
		}

		unsupDir := t.TempDir()
		unsupStore := NewConfigStoreAt(unsupDir)
		err := unsupStore.Update(func(c *AppConfig) { c.APIKey = "AIzaSyNeverStoreInPlaintext" })
		if !errors.Is(err, ErrUnsupportedSecretStorage) {
			t.Fatalf("expected Update to fail with ErrUnsupportedSecretStorage on %s, got %v", runtime.GOOS, err)
		}
		if _, statErr := os.Stat(filepath.Join(unsupDir, "config.json")); !os.IsNotExist(statErr) {
			t.Fatalf("expected config.json NOT to be written when encryption fails")
		}
		if _, statErr := os.Stat(filepath.Join(unsupDir, ".master.key")); !os.IsNotExist(statErr) {
			t.Fatalf("expected no .master.key fallback file on unsupported OS")
		}
		if unsupStore.Get().APIKey != "" {
			t.Fatalf("expected in-memory APIKey rollback after failed Update")
		}

		// Legacy plaintext config on unsupported OS: must fail migration, notify user (without leaking secret),
		// and preserve existing config.json byte-for-byte untouched!
		unsupLegacyDir := t.TempDir()
		legacySecret := "AIzaSyLegacyUntouchedSecret777"
		origBytes := []byte(`{"apiKey":"` + legacySecret + `","advisorId":"elena","opacity":82}`)
		origPath := filepath.Join(unsupLegacyDir, "config.json")
		if err := os.WriteFile(origPath, origBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		failedMigStore := NewConfigStoreAt(unsupLegacyDir)
		if !failedMigStore.MigrationFailed() {
			t.Fatalf("expected MigrationFailed() == true when migration fails on unsupported OS")
		}
		warn := failedMigStore.SecurityWarning()
		if warn == "" {
			t.Fatalf("expected non-empty user-facing SecurityWarning() on migration failure")
		}
		if strings.Contains(warn, legacySecret) {
			t.Fatalf("CRITICAL: SecurityWarning leaked secret value!")
		}
		afterBytes, err := os.ReadFile(origPath)
		if err != nil || !bytes.Equal(afterBytes, origBytes) {
			t.Fatalf("CRITICAL: failed migration modified existing config.json! got %q", string(afterBytes))
		}
		// Unrelated config save must NOT silently overwrite unmigrated config.json
		if err := failedMigStore.Update(func(c *AppConfig) { c.Opacity = 70 }); !errors.Is(err, ErrMigrationRequired) {
			t.Fatalf("expected ErrMigrationRequired on unrelated Update after failed migration, got %v", err)
		}
		afterUpdateBytes, _ := os.ReadFile(origPath)
		if !bytes.Equal(afterUpdateBytes, origBytes) {
			t.Fatalf("CRITICAL: unrelated Update overwrote unmigrated config.json!")
		}

		// Verify GET /api/config surfaces sanitized securityWarning to the UI
		srv, err := NewServer(
			failedMigStore,
			NewAssistantStore(unsupLegacyDir),
			NewWorkflowStore(unsupLegacyDir),
			NewRoutineStore(unsupLegacyDir),
			NewUsageStore(unsupLegacyDir),
			&mockDesktopHost{},
			testExpectedHost,
			testExpectedOrigin,
		)
		if err != nil {
			t.Fatalf("NewServer failed: %v", err)
		}
		rr := doAuthReq(srv.Handler(), http.MethodGet, "/api/config", srv.SessionToken(), nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 from /api/config, got %d", rr.Code)
		}
		if strings.Contains(rr.Body.String(), legacySecret) {
			t.Fatalf("CRITICAL: /api/config response leaked legacy secret!")
		}
		var cfgResp map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &cfgResp)
		if cfgResp["migrationFailed"] != true || cfgResp["securityWarning"] == "" {
			t.Fatalf("expected migrationFailed=true and non-empty securityWarning in /api/config, got %v", cfgResp)
		}
	}

	// 2. Encrypted storage, atomic writes (0600, no leftover temp files), and round-trip decryption
	dir := t.TempDir()
	prot, unprot := newTestSecretCipher(t)
	cs := NewConfigStoreWithCrypto(dir, prot, unprot)
	secretKey := "AIzaSyTestSecretKey9999988888"

	if err := cs.Update(func(c *AppConfig) { c.APIKey = secretKey; c.Opacity = 88 }); err != nil {
		t.Fatalf("failed to persist encrypted API key: %v", err)
	}

	cfgPath := filepath.Join(dir, "config.json")
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("failed stat config.json: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected config.json mode 0600, got %o", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("atomic write left behind temp file: %s", e.Name())
		}
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("failed reading config.json: %v", err)
	}
	if strings.Contains(string(raw), secretKey) || strings.Contains(string(raw), `"apiKey":`) {
		t.Fatalf("CRITICAL: plaintext API key found in config.json!")
	}
	if strings.Contains(string(raw), base64.StdEncoding.EncodeToString([]byte(secretKey))) {
		t.Fatalf("CRITICAL: plain Base64 of API key found in config.json!")
	}
	if !strings.Contains(string(raw), `"apiKeyEnc"`) {
		t.Fatalf("expected encrypted apiKeyEnc field in config.json")
	}

	reloaded := NewConfigStoreWithCrypto(dir, prot, unprot)
	if got := reloaded.Get().APIKey; got != secretKey {
		t.Fatalf("expected decrypted key %q, got %q", secretKey, got)
	}
	if reloaded.SecurityWarning() != "" || reloaded.MigrationFailed() {
		t.Fatalf("expected clean reload with no warning, got warn=%q failed=%v", reloaded.SecurityWarning(), reloaded.MigrationFailed())
	}

	// 3. Base64 must NEVER be treated as encryption
	b64Dir := t.TempDir()
	b64Prot := func(plain string) (string, error) {
		return base64.StdEncoding.EncodeToString([]byte(plain)), nil
	}
	b64Store := NewConfigStoreWithCrypto(b64Dir, b64Prot, unprot)
	if err := b64Store.Update(func(c *AppConfig) { c.APIKey = secretKey }); err == nil {
		t.Fatalf("CRITICAL: ConfigStore accepted plain Base64 as secret encryption!")
	}
	if _, statErr := os.Stat(filepath.Join(b64Dir, "config.json")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no config.json written when protect returns Base64")
	}

	// Plain Base64 injected directly into apiKeyEnc on disk must fail decryption and warn user without silent overwrite
	fakeB64Dir := t.TempDir()
	fakeB64Cfg := []byte(`{"apiKeyEnc":"` + base64.StdEncoding.EncodeToString([]byte(secretKey)) + `","advisorId":"maya"}`)
	fakeB64Path := filepath.Join(fakeB64Dir, "config.json")
	if err := os.WriteFile(fakeB64Path, fakeB64Cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	fakeB64Store := NewConfigStoreWithCrypto(fakeB64Dir, prot, unprot)
	if fakeB64Store.Get().APIKey != "" {
		t.Fatalf("CRITICAL: unprotect treated plain Base64 as encrypted key!")
	}
	if fakeB64Store.SecurityWarning() == "" {
		t.Fatalf("expected SecurityWarning when stored apiKeyEnc cannot be decrypted")
	}
	if err := fakeB64Store.Update(func(c *AppConfig) { c.Opacity = 77 }); !errors.Is(err, ErrMigrationRequired) {
		t.Fatalf("expected ErrMigrationRequired on unrelated Update after decrypt failure, got %v", err)
	}

	// 4. Safe legacy plaintext migration preserves settings and scrubs plaintext from disk
	legacyDir := t.TempDir()
	legacyKey := "AIzaSyLegacyPlaintext1234567"
	legacyJSON := `{"apiKey":"` + legacyKey + `","advisorId":"kael","voice":"Kore","opacity":85}`
	if err := os.WriteFile(filepath.Join(legacyDir, "config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	migrated := NewConfigStoreWithCrypto(legacyDir, prot, unprot)
	if migrated.Get().APIKey != legacyKey {
		t.Fatalf("expected migrated key %q, got %q", legacyKey, migrated.Get().APIKey)
	}
	if migrated.Get().AdvisorID != "kael" || migrated.Get().Voice != "Kore" || migrated.Get().Opacity != 85 {
		t.Fatalf("legacy migration failed to preserve existing config settings: %+v", migrated.Get())
	}
	if migrated.MigrationFailed() || migrated.SecurityWarning() != "" {
		t.Fatalf("expected zero warnings after successful migration, got %q", migrated.SecurityWarning())
	}
	diskAfter, _ := os.ReadFile(filepath.Join(legacyDir, "config.json"))
	if strings.Contains(string(diskAfter), legacyKey) || strings.Contains(string(diskAfter), `"apiKey"`) {
		t.Fatalf("legacy plaintext apiKey was NOT scrubbed from disk: %s", string(diskAfter))
	}
	if !strings.Contains(string(diskAfter), `"apiKeyEnc"`) {
		t.Fatalf("expected apiKeyEnc on disk after migration")
	}

	// 5. Transactional rollback: failing protect during Update leaves in-memory state and disk file untouched
	failAfterLoad := false
	flakyProt := func(plain string) (string, error) {
		if failAfterLoad {
			return "", errors.New("simulated DPAPI failure")
		}
		return prot(plain)
	}
	txDir := t.TempDir()
	txStore := NewConfigStoreWithCrypto(txDir, flakyProt, unprot)
	if err := txStore.Update(func(c *AppConfig) { c.APIKey = secretKey; c.Opacity = 90 }); err != nil {
		t.Fatal(err)
	}
	beforeTxDisk, _ := os.ReadFile(filepath.Join(txDir, "config.json"))
	failAfterLoad = true
	if err := txStore.Update(func(c *AppConfig) { c.APIKey = "AIzaSyNewKeyThatFails"; c.Opacity = 55 }); err == nil {
		t.Fatalf("expected Update to fail when protect errors")
	}
	if txStore.Get().APIKey != secretKey || txStore.Get().Opacity != 90 {
		t.Fatalf("expected transactional rollback of in-memory config, got opacity=%d", txStore.Get().Opacity)
	}
	afterTxDisk, _ := os.ReadFile(filepath.Join(txDir, "config.json"))
	if !bytes.Equal(beforeTxDisk, afterTxDisk) {
		t.Fatalf("failed Update modified config.json on disk")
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
// TASK 4 / P0: Explicit Consents, Active Capture Indicators & Global Emergency Stop
// =========================================================================
func TestExplicitConsentCaptureIndicatorsAndEmergencyStop(t *testing.T) {
	host := &mockDesktopHost{
		activeWindow: "Untitled - Paint",
		activeApp:    "mspaint",
		clipboard:    "Copied text longer than twelve chars for monitoring check",
		shotB64:      base64.StdEncoding.EncodeToString(encodeTestJPEG(t, 8, 8)),
	}
	srv, handler, _ := newTestServer(t, host)
	tok := srv.SessionToken()

	// 1. Default config must NOT monitor clipboard, screen, or automation before explicit consent
	cfg := srv.store.Get()
	if cfg.SmartClipboard || cfg.ClipboardMonitorConsent || cfg.ContinuousScreenWatch || cfg.ScreenMonitorConsent || cfg.AllowUIControl || cfg.AutomationConsent {
		t.Fatalf("expected monitoring and automation defaults OFF without consent, got %+v", cfg)
	}
	// Polling desktop status must NOT call ReadClipboard() before explicit consent
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("desktop status failed: %d", rr.Code)
	}
	if host.clipboardReadCount.Load() != 0 {
		t.Fatalf("CRITICAL: clipboard was read %d times before explicit user consent!", host.clipboardReadCount.Load())
	}

	// 2. Enabling continuous screen monitoring without explicit consent must fail (403)
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"continuousScreenWatch": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 enabling continuousScreenWatch without consent, got %d", rr.Code)
	}
	// With explicit consent, continuous screen monitoring succeeds and lights up screenCaptureActive
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"screenMonitorConsent": true, "continuousScreenWatch": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 enabling continuousScreenWatch with consent, got %d: %s", rr.Code, rr.Body.String())
	}
	stRR := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	var st map[string]any
	_ = json.Unmarshal(stRR.Body.Bytes(), &st)
	if st["screenCaptureActive"] != true || st["continuousScreenWatch"] != true {
		t.Fatalf("expected screenCaptureActive=true while continuous screen monitoring active, got %v", st)
	}
	// Revoking screen consent immediately disables continuousScreenWatch
	if rr := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"screenMonitorConsent": false}); rr.Code != http.StatusOK {
		t.Fatalf("failed revoking screen consent: %d", rr.Code)
	}
	if srv.store.Get().ContinuousScreenWatch {
		t.Fatal("revoking screenMonitorConsent must disable ContinuousScreenWatch")
	}

	// 3. One-shot screenshot capture also lights up screenCaptureActive indicator
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("screenshot failed: %d", rr.Code)
	}
	stRR = doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	st = map[string]any{}
	_ = json.Unmarshal(stRR.Body.Bytes(), &st)
	if st["screenCaptureActive"] != true {
		t.Fatalf("expected screenCaptureActive=true right after screenshot capture, got %v", st)
	}

	// 4. Enabling clipboard monitoring without explicit consent must fail (403); succeeds with explicit consent
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"smartClipboard": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 enabling smartClipboard without consent, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"clipboardMonitorConsent": true, "smartClipboard": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 enabling smartClipboard with consent, got %d", rr.Code)
	}
	doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	if host.clipboardReadCount.Load() == 0 {
		t.Fatalf("expected clipboard monitoring to poll after explicit consent")
	}

	// 5. Desktop automation requires explicit permission & is halted immediately by Global Emergency Stop
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"allowUIControl": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 enabling allowUIControl without automationConsent, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "hi"}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/desktop/type when automation is OFF, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"automationConsent": true, "allowUIControl": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 enabling desktop automation with explicit consent, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "hello"}); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 on unconfirmed /api/desktop/type, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "hello", "confirmed": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirmed /api/desktop/type with automation permission, got %d: %s", rr.Code, rr.Body.String())
	}

	// Trigger Global Emergency Stop -> must halt host automation, turn AllowUIControl OFF, and block further automation
	estopRR := doAuthReq(handler, http.MethodPost, "/api/automation/emergency-stop", tok, nil)
	if estopRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/automation/emergency-stop, got %d", estopRR.Code)
	}
	if host.emergencyStopCount.Load() < 1 {
		t.Fatal("expected EmergencyStopAutomation() to be called on host")
	}
	if srv.store.Get().AllowUIControl || !srv.IsEmergencyStopped() {
		t.Fatalf("expected AllowUIControl=false and IsEmergencyStopped=true after emergency stop")
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "blocked", "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/desktop/type after emergency stop, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/canvas-stroke", tok, map[string]any{"points": []NormPoint{{0.1, 0.1}, {0.2, 0.2}}, "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/desktop/canvas-stroke after emergency stop, got %d", rr.Code)
	}

	// 6. Verify served UI HTML contains camera/mic/screen indicators, consent modal, Privacy Pause & Emergency Stop
	uiRR := doAuthReq(handler, http.MethodGet, "/", "", nil)
	body := uiRR.Body.String()
	for _, needle := range []string{`id="sensor-activity-bar"`, `id="ind-cam"`, `id="ind-mic"`, `id="ind-screen"`, `id="btn-privacy-pause"`, `id="btn-emergency-stop"`, `id="consent-modal"`, `id="toggle-ui-control-privacy"`, `id="audit-log-list"`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("expected UI HTML to contain %s", needle)
		}
	}
}

// =========================================================================
// TASK 5: Desktop Automation Security (Confirmations, Sensitive Folders,
// Launch & Command-Injection Guards, Workflow Limits, Emergency Stop & Audit Log)
// =========================================================================
func TestDesktopAutomationSecurityAndAuditLog(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	docsDir := filepath.Join(tmpHome, "Documents")
	sshDir := filepath.Join(docsDir, ".ssh")
	pwDir := filepath.Join(docsDir, "Passwords")
	artDir := filepath.Join(tmpHome, "Pictures", "Lavisto Art")
	_ = os.MkdirAll(sshDir, 0o755)
	_ = os.MkdirAll(pwDir, 0o755)
	_ = os.MkdirAll(artDir, 0o755)

	sshNote := filepath.Join(sshDir, "notes.txt")
	pwFile := filepath.Join(pwDir, "bank.txt")
	dbFile := filepath.Join(docsDir, "browser.sqlite")
	rdpFile := filepath.Join(docsDir, "server.rdp")
	goodArt := filepath.Join(artDir, "sketch.png")
	_ = os.WriteFile(sshNote, []byte("private"), 0o600)
	_ = os.WriteFile(pwFile, []byte("secret"), 0o600)
	_ = os.WriteFile(dbFile, []byte("sqlite"), 0o600)
	_ = os.WriteFile(rdpFile, []byte("rdp"), 0o600)
	_ = os.WriteFile(goodArt, encodeTestPNG(t, 8, 8), 0o600)

	// 1. Sensitive folders, hidden directories, ADS, UNC, and Windows device names must be blocked
	blockedPaths := []string{
		sshDir,
		sshNote,
		pwDir,
		pwFile,
		dbFile,
		rdpFile,
		filepath.Join(docsDir, "note.txt:evil.exe"),
		filepath.Join(docsDir, "CON.txt"),
		`\\evil-server\share\payload.exe`,
	}
	for _, p := range blockedPaths {
		if IsSafeUserFilePath(p) {
			t.Fatalf("CRITICAL: sensitive/unsafe path should be blocked: %s", p)
		}
	}
	if !IsSafeUserFilePath(goodArt) {
		t.Fatalf("expected valid art PNG inside Lavisto Art to be allowed: %s", goodArt)
	}
	if _, err := ValidateOpenInPaintPath(goodArt); err != nil {
		t.Fatalf("expected valid art PNG for OpenInPaint, got %v", err)
	}
	if _, err := ValidateOpenInPaintPath(goodArt + `" /c calc.exe`); err == nil {
		t.Fatal("CRITICAL: OpenInPaint path with quote/argument injection must be blocked")
	}

	// 2. Launch target validation & command injection protection
	blockedTargets := []string{
		"cmd", "cmd.exe", "powershell", "powershell.exe", "pwsh", "mshta", "wscript", "rundll32", "regedit",
		"notepad.exe & calc.exe",
		"notepad.exe; whoami",
		"notepad.exe | calc",
		"https://example.com\" & calc",
		"http://insecure.example/page",
		"https://user:pass@example.com/secret",
		"javascript:alert(1)",
		"file:///C:/Windows/System32/cmd.exe",
		"ms-settings:evil;cmd",
		`\\attacker\share\evil.exe`,
	}
	for _, target := range blockedTargets {
		// Even if attacker tries adding powershell/cmd to extraApproved, it MUST still be blocked!
		if _, _, _, err := ValidateLaunchTarget(target, []string{"powershell", "cmd", "notepad.exe & calc.exe"}); err == nil {
			t.Fatalf("CRITICAL: dangerous launch target was NOT blocked: %q", target)
		}
	}
	for _, safeTarget := range []string{"mspaint", "notepad", "documents", "ms-settings:display", "https://aistudio.google.com/apikey"} {
		if _, _, _, err := ValidateLaunchTarget(safeTarget, nil); err != nil {
			t.Fatalf("expected safe launch target %q to pass, got %v", safeTarget, err)
		}
	}

	// 3. Consequential action confirmation gates (428 Precondition Required)
	host := &mockDesktopHost{
		activeWindow: "Untitled - Notepad",
		activeApp:    "notepad",
		clipboard:    "SUPER_PRIVATE_CLIPBOARD_TOKEN_777",
		shotB64:      base64.StdEncoding.EncodeToString(encodeTestJPEG(t, 8, 8)),
	}
	srv, handler, dir := newTestServer(t, host)
	tok := srv.SessionToken()

	// Custom app requires confirmation (428 without confirmed:true, 200 with confirmed:true)
	doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"customApprovedApps": "obs64,powershell"})
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{"target": "powershell", "confirmed": true}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 blocking powershell even with confirmed:true, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{"target": "obs64"}); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 requiring confirmation for custom app obs64, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{"target": "obs64", "confirmed": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for confirmed custom app obs64, got %d: %s", rr.Code, rr.Body.String())
	}

	// System lock_screen & Copilot takeover require explicit confirmation
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/system", tok, map[string]any{"action": "lock_screen"}); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed lock_screen, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/system", tok, map[string]any{"action": "lock_screen", "confirmed": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for confirmed lock_screen, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/copilot", tok, map[string]any{"enabled": true}); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed Copilot takeover, got %d", rr.Code)
	}

	// Enable automation with explicit consent, verify confirmation gates + protected active-app block + stroke limits
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"automationConsent": true, "allowUIControl": true})
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/canvas-stroke", tok, map[string]any{"points": []NormPoint{{0.1, 0.1}, {0.2, 0.2}}}); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed canvas stroke, got %d", rr.Code)
	}
	tooManyPts := make([]NormPoint, 130)
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/canvas-stroke", tok, map[string]any{"points": tooManyPts, "confirmed": true}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >120 stroke points, got %d", rr.Code)
	}

	// Sensitive or shell focused window blocks confirmed typing
	host.activeApp = "powershell"
	host.activeWindow = "Windows PowerShell"
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "whoami", "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 blocking automated typing into powershell, got %d", rr.Code)
	}
	host.activeApp = "notepad"
	host.activeWindow = "Notes - Notepad"

	// 4. Safe workflow execution limits (max steps, dangerous shortcuts, sensitive/shell target)
	tooLongActs := make([]RecordedAction, MaxWorkflowReplaySteps+5)
	for i := range tooLongActs {
		tooLongActs[i] = RecordedAction{Kind: "click", AppName: "mspaint", RelX: 0.5, RelY: 0.5}
	}
	if err := ValidateWorkflowForReplay(LearnedWorkflow{AppName: "mspaint", Actions: tooLongActs}); err == nil {
		t.Fatal("expected workflow exceeding MaxWorkflowReplaySteps to be rejected")
	}
	if err := ValidateWorkflowForReplay(LearnedWorkflow{
		AppName: "notepad",
		Actions: []RecordedAction{{Kind: "hotkey", AppName: "notepad", Shortcut: "Win+R"}},
	}); err == nil {
		t.Fatal("expected workflow with dangerous Win+R shortcut to be rejected")
	}
	if err := ValidateWorkflowForReplay(LearnedWorkflow{
		AppName: "1password",
		Actions: []RecordedAction{{Kind: "click", AppName: "1password", RelX: 0.2, RelY: 0.2}},
	}); err == nil {
		t.Fatal("expected workflow targeting 1Password to be rejected")
	}
	if err := ValidateWorkflowForReplay(LearnedWorkflow{
		AppName: "mspaint",
		Actions: []RecordedAction{{Kind: "click", AppName: "mspaint", RelX: 0.3, RelY: 0.4}},
	}); err != nil {
		t.Fatalf("expected safe Paint workflow to pass validation, got %v", err)
	}

	// RoutineStore.Add sanitizes blocked shells and enforces app/focus limits
	addedRt := srv.routines.Add(DesktopRoutine{
		Name:         "Custom Test",
		OpenApps:     []string{"notepad", "powershell", "cmd & calc", "mspaint", "calc", "chrome", "code", "spotify"},
		FocusMinutes: 9999,
	})
	if len(addedRt.OpenApps) > MaxRoutineApps || addedRt.FocusMinutes != MaxRoutineFocusMinutes {
		t.Fatalf("routine limits not enforced: apps=%v focus=%d", addedRt.OpenApps, addedRt.FocusMinutes)
	}
	for _, app := range addedRt.OpenApps {
		if app == "powershell" || strings.Contains(app, "&") {
			t.Fatalf("CRITICAL: RoutineStore.Add kept blocked/injected app %q", app)
		}
	}

	// 5. Redacted Audit Log — ZERO private typed text, clipboard content, URL query tokens, or secrets!
	secretTyped := "TOP_SECRET_PASSWORD_999"
	secretQuery := "SECRET_URL_QUERY_TOKEN_456"
	secretAPIKey := "AIzaSyAuditShouldRedactThisKey9999"
	doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": secretTyped, "confirmed": true})
	doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil)
	doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{"target": "https://example.com/docs?token=" + secretQuery})
	srv.audit.Record("security", "test_redaction", "key "+secretAPIKey, "blocked", "Bearer "+secretQuery, false)

	auditRR := doAuthReq(handler, http.MethodGet, "/api/audit?limit=50", tok, nil)
	if auditRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/audit, got %d", auditRR.Code)
	}
	auditBody := auditRR.Body.String()
	auditDisk, err := os.ReadFile(filepath.Join(dir, "audit.json"))
	if err != nil {
		t.Fatalf("expected audit.json on disk: %v", err)
	}
	for _, forbidden := range []string{secretTyped, host.clipboard, secretQuery, secretAPIKey} {
		if strings.Contains(auditBody, forbidden) || strings.Contains(string(auditDisk), forbidden) {
			t.Fatalf("CRITICAL: audit log leaked private content/secret %q!", forbidden)
		}
	}
	if !strings.Contains(auditBody, `"type_into_app"`) || !strings.Contains(auditBody, `"chars:23,enter:false"`) {
		t.Fatalf("expected redacted type_into_app metadata in audit log, got: %s", auditBody)
	}
	if !strings.Contains(auditBody, `"https://example.com/docs"`) {
		t.Fatalf("expected sanitized URL without query string in audit log, got: %s", auditBody)
	}

	// Emergency stop also blocks routines and system controls
	doAuthReq(handler, http.MethodPost, "/api/automation/emergency-stop", tok, nil)
	if rr := doAuthReq(handler, http.MethodPost, "/api/routines/run", tok, map[string]any{"name": "Paint Mode"}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 blocking routine run during emergency stop, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/system", tok, map[string]any{"action": "dark_mode"}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 blocking system control during emergency stop, got %d", rr.Code)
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
	validPNG := encodeTestPNG(t, 12, 12)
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

func encodeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 210, A: 200})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 80, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func encodeTestGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("gif.Encode failed: %v", err)
	}
	return buf.Bytes()
}

// buildOversizedDimensionPNGHeader crafts a tiny (<64 byte) valid-CRC PNG IHDR
// claiming giant dimensions (e.g. 5000x5000) to simulate a decompression bomb.
func buildOversizedDimensionPNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	// length
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(ihdr)))
	chunkType := []byte("IHDR")
	buf.Write(chunkType)
	buf.Write(ihdr)
	crc := crc32.NewIEEE()
	_, _ = crc.Write(chunkType)
	_, _ = crc.Write(ihdr)
	_ = binary.Write(&buf, binary.BigEndian, crc.Sum32())
	return buf.Bytes()
}

// =========================================================================
// TASK 3 / P1: Avatar Upload Hardening (5 MB Cap, JPEG/PNG/WebP Decode+Re-Encode,
// Decompression Bomb Protection, Atomic Writes & Untrusted Filenames)
// =========================================================================
func TestAvatarUploadSecurityAndReencoding(t *testing.T) {
	srv, handler, dir := newTestServer(t, nil)
	tok := srv.SessionToken()
	avatarPath := srv.store.CustomAvatarPath()

	// Genuine 8x8 RGBA WebP image
	validWebP, err := base64.StdEncoding.DecodeString("UklGRmAAAABXRUJQVlA4WAoAAAAQAAAABwAABwAAQUxQSAoAAAABB1DkiAhERP8DVlA4IDAAAAAQAgCdASoIAAgAAUAmJaACdLoB+AH4AAPIAP7ni//6s+mhF/ev/+zubVSH9u4AAAA=")
	if err != nil {
		t.Fatalf("failed decoding test webp fixture: %v", err)
	}

	// 1. Valid JPEG, PNG (with appended polyglot marker), and WebP are decoded and safely re-encoded as clean JPEG
	polyglotMarker := []byte("LAVISTO_POLYGLOT_PAYLOAD_MUST_BE_STRIPPED")
	pngWithTrailing := append(encodeTestPNG(t, 24, 18), polyglotMarker...)

	acceptedCases := []struct {
		name  string
		mime  string
		bytes []byte
		wantW int
		wantH int
	}{
		{"valid_jpeg", "image/jpeg", encodeTestJPEG(t, 20, 16), 20, 16},
		{"valid_png_with_trailing_payload", "image/png", pngWithTrailing, 24, 18},
		{"valid_webp_even_with_wrong_mime_prefix", "image/gif", validWebP, 8, 8},
	}
	for _, tc := range acceptedCases {
		rr := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
			"dataUrl":  "data:" + tc.mime + ";base64," + base64.StdEncoding.EncodeToString(tc.bytes),
			"name":     "Companion\x00\nName",
			"filename": "../../../Windows/System32/evil.exe",
		})
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d: %s", tc.name, rr.Code, rr.Body.String())
		}
		saved, err := os.ReadFile(avatarPath)
		if err != nil {
			t.Fatalf("%s: failed reading saved avatar: %v", tc.name, err)
		}
		if bytes.Contains(saved, polyglotMarker) {
			t.Fatalf("%s: CRITICAL: re-encoding failed to strip trailing payload!", tc.name)
		}
		// Must be freshly encoded valid JPEG matching expected dimensions
		decodedImg, err := jpeg.Decode(bytes.NewReader(saved))
		if err != nil {
			t.Fatalf("%s: saved avatar is not a valid re-encoded JPEG: %v", tc.name, err)
		}
		if decodedImg.Bounds().Dx() != tc.wantW || decodedImg.Bounds().Dy() != tc.wantH {
			t.Fatalf("%s: expected %dx%d, got %dx%d", tc.name, tc.wantW, tc.wantH, decodedImg.Bounds().Dx(), decodedImg.Bounds().Dy())
		}
		// Atomic write: no leftover temp files & mode 0600 on Unix
		if runtime.GOOS != "windows" {
			info, _ := os.Stat(avatarPath)
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("%s: expected 0600 avatar mode, got %o", tc.name, info.Mode().Perm())
			}
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.Contains(e.Name(), ".tmp-") {
				t.Fatalf("%s: leftover temp file %s", tc.name, e.Name())
			}
		}
	}
	// Verify display name control chars were stripped
	if got := srv.store.Get().CustomName; got != "CompanionName" {
		t.Fatalf("expected sanitized display name %q, got %q", "CompanionName", got)
	}

	// 2. Unsupported formats (GIF, SVG, text, PE executable) rejected even with spoofed image/png MIME
	rejectedCases := []struct {
		name  string
		bytes []byte
	}{
		{"gif_disguised_as_png", encodeTestGIF(t, 10, 10)},
		{"svg_disguised_as_png", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{"truncated_png_header", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00}},
		{"truncated_jpeg_header", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}},
		{"corrupted_webp_header", []byte("RIFF\x10\x00\x00\x00WEBPVP8 corrupted")},
		{"pe_executable", []byte("MZ\x90\x00\x03\x00\x00\x00")},
	}
	for _, tc := range rejectedCases {
		rr := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
			"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(tc.bytes),
		})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400 Bad Request, got %d: %s", tc.name, rr.Code, rr.Body.String())
		}
	}

	// 3. Decompression bomb (tiny PNG claiming 5000x5000 = 25 MP > 16 MP & > 4096px) rejected at DecodeConfig
	bombPNG := buildOversizedDimensionPNGHeader(5000, 5000)
	if _, err := SanitizeAvatarImage(bombPNG); err == nil {
		t.Fatalf("CRITICAL: decompression bomb PNG was not rejected!")
	}
	bombRR := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
		"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(bombPNG),
	})
	if bombRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on decompression bomb upload, got %d", bombRR.Code)
	}

	// 4. Strict 5 MB upload cap enforced both in SaveCustomAvatar and HTTP /api/avatar/upload (413)
	over5MB := make([]byte, MaxAvatarUploadBytes+1024)
	copy(over5MB, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	if err := srv.store.SaveCustomAvatarBytes(over5MB); !errors.Is(err, ErrAvatarTooLarge) {
		t.Fatalf("expected ErrAvatarTooLarge from SaveCustomAvatarBytes, got %v", err)
	}
	bigPayload := map[string]string{
		"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(over5MB),
	}
	bigRR := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, bigPayload)
	if bigRR.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large on >5MB avatar upload, got %d: %s", bigRR.Code, bigRR.Body.String())
	}

	// 5. Multipart upload ignores malicious traversal filename (../../evil.exe) and writes strictly to fixed internal path
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "../../evil_traversal.exe")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(encodeTestPNG(t, 16, 16))
	_ = mw.WriteField("name", "Safe Avatar")
	_ = mw.Close()

	mpReq := httptest.NewRequest(http.MethodPost, testExpectedOrigin+"/api/avatar/upload", &mpBuf)
	mpReq.Host = testExpectedHost
	mpReq.Header.Set("Origin", testExpectedOrigin)
	mpReq.Header.Set("Content-Type", mw.FormDataContentType())
	mpReq.Header.Set("X-Lavisto-Token", tok)
	mpRec := httptest.NewRecorder()
	handler.ServeHTTP(mpRec, mpReq)
	if mpRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid multipart PNG upload, got %d: %s", mpRec.Code, mpRec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil_traversal.exe")); !os.IsNotExist(err) {
		t.Fatalf("CRITICAL: multipart upload created file using user-provided traversal filename!")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil_traversal.exe")); !os.IsNotExist(err) {
		t.Fatalf("CRITICAL: multipart upload created file using user-provided filename!")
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

	// Subscription license activation (invalid vs valid Ed25519-signed key)
	licPub, licPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("failed generating test Ed25519 keypair: %v", err)
	}
	t.Setenv("LAVISTO_LICENSE_PUBKEY_B64", base64.StdEncoding.EncodeToString(licPub))

	badSub := doAuthReq(handler, http.MethodPost, "/api/subscription/activate", tok, map[string]string{
		"licenseKey": "LAVISTO-PRO-FAKE1234-00000000",
	})
	if badSub.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on forged license key, got %d", badSub.Code)
	}

	validKey, err := GenerateEd25519LicenseKey("pro", "ACC998811", "", licPriv)
	if err != nil {
		t.Fatalf("GenerateEd25519LicenseKey failed: %v", err)
	}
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
