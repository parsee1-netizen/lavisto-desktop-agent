package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/jpeg"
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

// spyDesktopHost wraps mockDesktopHost and counts every privileged host call so
// security tests can prove blocked requests cause ZERO host side effects.
type spyDesktopHost struct {
	mockDesktopHost
	screenshotCalls atomic.Int32
	snipCalls       atomic.Int32
	clipboardWrites atomic.Int32
	openCalls       atomic.Int32
	typeCalls       atomic.Int32
	strokeCalls     atomic.Int32
	clickCalls      atomic.Int32
	systemCalls     atomic.Int32
	copilotCalls    atomic.Int32
	replayCalls     atomic.Int32
}

func newSpyHost(t *testing.T) *spyDesktopHost {
	t.Helper()
	return &spyDesktopHost{
		mockDesktopHost: mockDesktopHost{
			activeWindow: "Untitled - Paint",
			activeApp:    "mspaint",
			clipboard:    "Sensitive clipboard text for security tests",
			shotB64:      base64.StdEncoding.EncodeToString(encodeTestJPEG(t, 8, 8)),
		},
	}
}

func (s *spyDesktopHost) CaptureDesktopJPEG() (string, error) {
	s.screenshotCalls.Add(1)
	return s.mockDesktopHost.CaptureDesktopJPEG()
}

func (s *spyDesktopHost) CaptureActiveMonitorJPEG() (string, ScreenBounds, error) {
	s.screenshotCalls.Add(1)
	return s.mockDesktopHost.CaptureActiveMonitorJPEG()
}

func (s *spyDesktopHost) CaptureScreenRegionInteractive() (string, error) {
	s.snipCalls.Add(1)
	return s.mockDesktopHost.CaptureScreenRegionInteractive()
}

func (s *spyDesktopHost) CopyClipboard(text string) error {
	s.clipboardWrites.Add(1)
	return s.mockDesktopHost.CopyClipboard(text)
}

func (s *spyDesktopHost) OpenTarget(target string, extra []string) error {
	s.openCalls.Add(1)
	return s.mockDesktopHost.OpenTarget(target, extra)
}

func (s *spyDesktopHost) TypeTextIntoActiveApp(text string, pressEnter bool) error {
	s.typeCalls.Add(1)
	return s.mockDesktopHost.TypeTextIntoActiveApp(text, pressEnter)
}

func (s *spyDesktopHost) DrawMouseStroke(pts []NormPoint, b ScreenBounds) error {
	s.strokeCalls.Add(1)
	return s.mockDesktopHost.DrawMouseStroke(pts, b)
}

func (s *spyDesktopHost) ClickAt(x, y int, dbl bool) error {
	s.clickCalls.Add(1)
	return s.mockDesktopHost.ClickAt(x, y, dbl)
}

func (s *spyDesktopHost) WindowsSystemControl(action string) error {
	s.systemCalls.Add(1)
	return s.mockDesktopHost.WindowsSystemControl(action)
}

func (s *spyDesktopHost) SetCopilotTakeover(enable bool) (map[string]any, error) {
	s.copilotCalls.Add(1)
	return s.mockDesktopHost.SetCopilotTakeover(enable)
}

func (s *spyDesktopHost) ReplayWorkflowActions(wf LearnedWorkflow, stopCh <-chan struct{}, onProgress func(string)) error {
	s.replayCalls.Add(1)
	return s.mockDesktopHost.ReplayWorkflowActions(wf, stopCh, onProgress)
}

func newSpyTestServer(t *testing.T, host DesktopHost) (*Server, http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	prot, unprot := newTestSecretCipher(t)
	store := NewConfigStoreWithCrypto(dir, prot, unprot)
	srv, err := NewServer(
		store,
		NewAssistantStore(dir),
		NewWorkflowStore(dir),
		NewRoutineStore(dir),
		NewUsageStore(dir),
		host,
		testExpectedHost,
		testExpectedOrigin,
	)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	return srv, srv.Handler(), dir
}

func doRawReq(handler http.Handler, method, path, token, contentType string, rawBody []byte) *httptest.ResponseRecorder {
	var r io.Reader
	if rawBody != nil {
		r = bytes.NewReader(rawBody)
	}
	req := httptest.NewRequest(method, testExpectedOrigin+path, r)
	req.Host = testExpectedHost
	req.Header.Set("Origin", testExpectedOrigin)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("X-Lavisto-Token", token)
	}
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

// =========================================================================
// TASK 6.1: Unauthorized API Requests (Every /api/* Route Requires Token)
// =========================================================================
func TestSecurityUnauthorizedAPIRequests(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/health"},
		{http.MethodGet, "/api/config"},
		{http.MethodPost, "/api/config"},
		{http.MethodGet, "/api/privacy"},
		{http.MethodPost, "/api/privacy"},
		{http.MethodPost, "/api/automation/emergency-stop"},
		{http.MethodGet, "/api/audit"},
		{http.MethodPost, "/api/avatar/upload"},
		{http.MethodPost, "/api/live/test-key"},
		{http.MethodPost, "/api/live/session"},
		{http.MethodPost, "/api/live/renew"},
		{http.MethodGet, "/api/desktop/active-window"},
		{http.MethodGet, "/api/desktop/status"},
		{http.MethodGet, "/api/desktop/screenshot"},
		{http.MethodPost, "/api/desktop/snip-region"},
		{http.MethodPost, "/api/desktop/subtitle"},
		{http.MethodGet, "/api/desktop/system-audio"},
		{http.MethodPost, "/api/desktop/open"},
		{http.MethodGet, "/api/desktop/clipboard"},
		{http.MethodPost, "/api/desktop/clipboard"},
		{http.MethodPost, "/api/desktop/media"},
		{http.MethodPost, "/api/desktop/system"},
		{http.MethodGet, "/api/desktop/copilot"},
		{http.MethodPost, "/api/desktop/copilot"},
		{http.MethodPost, "/api/window/mode"},
		{http.MethodPost, "/api/window/snap"},
		{http.MethodPost, "/api/window/topmost"},
		{http.MethodPost, "/api/window/frameless"},
		{http.MethodPost, "/api/window/opacity"},
		{http.MethodPost, "/api/window/drag"},
		{http.MethodPost, "/api/window/hide"},
		{http.MethodPost, "/api/window/quit"},
		{http.MethodPost, "/api/window/autostart"},
		{http.MethodGet, "/api/memory"},
		{http.MethodPost, "/api/memory"},
		{http.MethodDelete, "/api/memory"},
		{http.MethodGet, "/api/conversation"},
		{http.MethodPost, "/api/conversation"},
		{http.MethodDelete, "/api/conversation"},
		{http.MethodGet, "/api/reminders"},
		{http.MethodPost, "/api/reminders"},
		{http.MethodGet, "/api/reminders/due"},
		{http.MethodGet, "/api/notes"},
		{http.MethodPost, "/api/notes"},
		{http.MethodPost, "/api/learn/start"},
		{http.MethodPost, "/api/learn/stop"},
		{http.MethodGet, "/api/learn/status"},
		{http.MethodGet, "/api/workflows"},
		{http.MethodPost, "/api/workflows/replay"},
		{http.MethodPost, "/api/workflows/stop-replay"},
		{http.MethodPost, "/api/desktop/vision-point"},
		{http.MethodPost, "/api/desktop/vision-click"},
		{http.MethodPost, "/api/desktop/canvas-guide"},
		{http.MethodPost, "/api/desktop/canvas-guide/clear"},
		{http.MethodPost, "/api/desktop/canvas-stroke"},
		{http.MethodPost, "/api/desktop/type"},
		{http.MethodPost, "/api/analyze-file"},
		{http.MethodGet, "/api/briefing/due"},
		{http.MethodPost, "/api/briefing/now"},
		{http.MethodGet, "/api/routines"},
		{http.MethodPost, "/api/routines/run"},
		{http.MethodGet, "/api/files/search"},
		{http.MethodPost, "/api/files/read"},
		{http.MethodPost, "/api/image/generate"},
		{http.MethodPost, "/api/image/open-paint"},
		{http.MethodGet, "/api/update/check"},
		{http.MethodPost, "/api/update/verify-download"},
		{http.MethodGet, "/api/account"},
		{http.MethodPost, "/api/account"},
		{http.MethodGet, "/api/usage"},
		{http.MethodPost, "/api/usage/heartbeat"},
		{http.MethodGet, "/api/usage/export"},
		{http.MethodPost, "/api/subscription/activate"},
		{http.MethodPost, "/api/subscription/reset"},
	}

	for _, rt := range routes {
		rr := doRawReq(handler, rt.method, rt.path, "", "application/json", []byte(`{}`))
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 without token on %s %s, got %d: %s", rt.method, rt.path, rr.Code, rr.Body.String())
		}
	}

	// Token passed via query string or Authorization: Bearer must NOT authenticate /api/*
	reqQuery := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config?token="+tok, nil)
	reqQuery.Host = testExpectedHost
	reqQuery.Header.Set("Origin", testExpectedOrigin)
	recQuery := httptest.NewRecorder()
	handler.ServeHTTP(recQuery, reqQuery)
	if recQuery.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when token supplied in query param, got %d", recQuery.Code)
	}

	reqBearer := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
	reqBearer.Host = testExpectedHost
	reqBearer.Header.Set("Origin", testExpectedOrigin)
	reqBearer.Header.Set("Authorization", "Bearer "+tok)
	recBearer := httptest.NewRecorder()
	handler.ServeHTTP(recBearer, reqBearer)
	if recBearer.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when token supplied in Authorization header, got %d", recBearer.Code)
	}

	if host.screenshotCalls.Load() != 0 || host.clipboardReadCount.Load() != 0 || host.openCalls.Load() != 0 || host.systemCalls.Load() != 0 {
		t.Fatalf("unauthorized requests caused privileged host side effects")
	}
}

// =========================================================================
// TASK 6.2: Invalid Session Tokens & Constant-Time Match Edge Cases
// =========================================================================
func TestSecurityInvalidSessionTokens(t *testing.T) {
	srv, handler, _ := newSpyTestServer(t, newSpyHost(t))
	tok := srv.SessionToken()

	flipChar := func(s string, idx int) string {
		b := []byte(s)
		if b[idx] == 'a' {
			b[idx] = 'b'
		} else {
			b[idx] = 'a'
		}
		return string(b)
	}

	badTokens := []struct {
		name string
		val  string
	}{
		{"empty", ""},
		{"whitespace_only", "   \t  "},
		{"short_prefix", tok[:32]},
		{"missing_last_char", tok[:len(tok)-1]},
		{"extra_trailing_char", tok + "0"},
		{"first_char_flipped", flipChar(tok, 0)},
		{"middle_char_flipped", flipChar(tok, len(tok)/2)},
		{"last_char_flipped", flipChar(tok, len(tok)-1)},
		{"all_zeros", strings.Repeat("0", len(tok))},
		{"uppercase_hex", strings.ToUpper(tok)},
		{"embedded_null", tok[:16] + "\x00" + tok[17:]},
		{"different_random_token", strings.Repeat("f", len(tok))},
	}

	for _, tc := range badTokens {
		if constantTimeTokenMatch(tok, tc.val) {
			t.Fatalf("constantTimeTokenMatch falsely accepted %s", tc.name)
		}
		rr := doRawReq(handler, http.MethodGet, "/api/config", tc.val, "", nil)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401 on /api/config, got %d", tc.name, rr.Code)
		}
	}

	if constantTimeTokenMatch("", "") {
		t.Fatal("constantTimeTokenMatch must reject empty expected token")
	}
	if !constantTimeTokenMatch(tok, tok) {
		t.Fatal("constantTimeTokenMatch must accept exact token match")
	}
}

// =========================================================================
// TASK 6.3: Invalid Origin, Host, Referer & Sec-Fetch-Site Headers
// =========================================================================
func TestSecurityInvalidOriginHeaders(t *testing.T) {
	srv, handler, _ := newSpyTestServer(t, newSpyHost(t))
	tok := srv.SessionToken()

	badOrigins := []string{
		"https://evil.example",
		"http://evil.example",
		"http://localhost:19999",
		"http://127.0.0.1:19998",
		"https://127.0.0.1:19999",
		"http://127.0.0.1:19999.evil.example",
		"http://127.0.0.1:19999/",
		"http://127.0.0.1:19999/path",
		"http://[::1]:19999",
		"null",
		"NULL",
		"file://",
		"chrome-extension://abcdefghijklmnop",
		"javascript://127.0.0.1:19999",
	}

	for _, origin := range badOrigins {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
		req.Host = testExpectedHost
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Origin %q: expected 403 Forbidden, got %d", origin, rec.Code)
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("Origin %q: permissive CORS header leaked", origin)
		}
	}

	// Host header spoofing / DNS rebinding attempts
	badHosts := []string{
		"",
		"evil.example",
		"evil.example:19999",
		"localhost:19999",
		"127.0.0.1",
		"127.0.0.1:8080",
		"[::1]:19999",
	}
	for _, h := range badHosts {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
		req.Host = h
		req.Header.Set("Origin", testExpectedOrigin)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Host %q: expected 403 Forbidden, got %d", h, rec.Code)
		}
	}

	// Untrusted Referer & cross-site Sec-Fetch-Site headers
	for _, ref := range []string{"https://attacker.example/page", "http://localhost:19999/", "https://127.0.0.1:19999/"} {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
		req.Host = testExpectedHost
		req.Header.Set("Referer", ref)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Referer %q: expected 403 Forbidden, got %d", ref, rec.Code)
		}
	}
	for _, sfs := range []string{"cross-site", "same-site", "Cross-Site"} {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/config", nil)
		req.Host = testExpectedHost
		req.Header.Set("Sec-Fetch-Site", sfs)
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("Sec-Fetch-Site %q: expected 403 Forbidden, got %d", sfs, rec.Code)
		}
	}
}

// =========================================================================
// TASK 6.4: Cross-Origin POST & Preflight CSRF Attempts
// =========================================================================
func TestSecurityCrossOriginPOSTAttempts(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	targets := []struct {
		path string
		body string
	}{
		{"/api/config", `{"opacity":50}`},
		{"/api/privacy", `{"privacyPaused":false,"allowUIControl":true,"automationConsent":true}`},
		{"/api/desktop/open", `{"target":"notepad","confirmed":true}`},
		{"/api/desktop/clipboard", `{"text":"attacker-hijacked"}`},
		{"/api/desktop/system", `{"action":"lock_screen","confirmed":true}`},
		{"/api/desktop/type", `{"text":"pwned","confirmed":true}`},
		{"/api/avatar/upload", `{"dataUrl":"data:image/png;base64,AAAA"}`},
		{"/api/routines/run", `{"name":"Paint Mode"}`},
	}

	contentTypes := []string{
		"application/json",
		"text/plain",
		"application/x-www-form-urlencoded",
		"multipart/form-data; boundary=evil",
	}

	for _, target := range targets {
		// 1. CORS OPTIONS preflight must be rejected (405) with zero CORS headers
		optReq := httptest.NewRequest(http.MethodOptions, testExpectedOrigin+target.path, nil)
		optReq.Host = testExpectedHost
		optReq.Header.Set("Origin", "https://attacker.example")
		optReq.Header.Set("Access-Control-Request-Method", http.MethodPost)
		optReq.Header.Set("Access-Control-Request-Headers", "X-Lavisto-Token, Content-Type")
		optRec := httptest.NewRecorder()
		handler.ServeHTTP(optRec, optReq)
		if optRec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("OPTIONS %s: expected 405, got %d", target.path, optRec.Code)
		}
		if optRec.Header().Get("Access-Control-Allow-Origin") != "" || optRec.Header().Get("Access-Control-Allow-Methods") != "" {
			t.Fatalf("OPTIONS %s: unexpected CORS headers present", target.path)
		}

		// 2. Cross-origin POST across simple & JSON content types (both with and without token)
		for _, ct := range contentTypes {
			for _, withTok := range []bool{false, true} {
				req := httptest.NewRequest(http.MethodPost, testExpectedOrigin+target.path, strings.NewReader(target.body))
				req.Host = testExpectedHost
				req.Header.Set("Origin", "https://attacker.example")
				req.Header.Set("Content-Type", ct)
				req.Header.Set("Sec-Fetch-Site", "cross-site")
				if withTok {
					req.Header.Set("X-Lavisto-Token", tok)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("cross-origin POST %s (ct=%s withTok=%v): expected 403, got %d", target.path, ct, withTok, rec.Code)
				}
				if rec.Header().Get("Access-Control-Allow-Origin") != "" {
					t.Fatalf("cross-origin POST %s leaked Access-Control-Allow-Origin", target.path)
				}
			}
		}
	}

	// Prove zero side effects occurred
	if host.openCalls.Load() != 0 || host.clipboardWrites.Load() != 0 || host.systemCalls.Load() != 0 || host.typeCalls.Load() != 0 {
		t.Fatal("CRITICAL: cross-origin POST triggered host side effects")
	}
	if srv.store.Get().AllowUIControl {
		t.Fatal("CRITICAL: cross-origin POST modified AllowUIControl")
	}
}

// =========================================================================
// TASK 6.5: Malformed JSON Across API Endpoints
// =========================================================================
func TestSecurityMalformedJSON(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// Enable automation consent so automation endpoints reach JSON decoding too
	if rr := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{
		"automationConsent": true,
		"allowUIControl":    true,
	}); rr.Code != http.StatusOK {
		t.Fatalf("setup privacy failed: %d", rr.Code)
	}

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/config"},
		{http.MethodPost, "/api/privacy"},
		{http.MethodPost, "/api/avatar/upload"},
		{http.MethodPost, "/api/live/test-key"},
		{http.MethodPost, "/api/desktop/open"},
		{http.MethodPost, "/api/desktop/clipboard"},
		{http.MethodPost, "/api/desktop/media"},
		{http.MethodPost, "/api/desktop/system"},
		{http.MethodPost, "/api/desktop/copilot"},
		{http.MethodPost, "/api/window/mode"},
		{http.MethodPost, "/api/window/topmost"},
		{http.MethodPost, "/api/window/frameless"},
		{http.MethodPost, "/api/window/opacity"},
		{http.MethodPost, "/api/window/autostart"},
		{http.MethodPost, "/api/memory"},
		{http.MethodDelete, "/api/memory"},
		{http.MethodPost, "/api/reminders"},
		{http.MethodDelete, "/api/reminders"},
		{http.MethodPost, "/api/notes"},
		{http.MethodPost, "/api/learn/start"},
		{http.MethodPost, "/api/learn/stop"},
		{http.MethodDelete, "/api/workflows"},
		{http.MethodPost, "/api/workflows/replay"},
		{http.MethodPost, "/api/desktop/canvas-stroke"},
		{http.MethodPost, "/api/desktop/type"},
		{http.MethodPost, "/api/analyze-file"},
		{http.MethodPost, "/api/routines"},
		{http.MethodDelete, "/api/routines"},
		{http.MethodPost, "/api/routines/run"},
		{http.MethodPost, "/api/files/read"},
		{http.MethodPost, "/api/image/open-paint"},
		{http.MethodPost, "/api/usage/heartbeat"},
		{http.MethodPost, "/api/subscription/activate"},
	}

	malformedPayloads := [][]byte{
		[]byte(`{`),
		[]byte(`{"broken":`),
		[]byte(`not-json-at-all`),
		[]byte(`["array","instead","of","object"]`),
		[]byte(`{"flag": tru}`),
	}

	for _, ep := range endpoints {
		for _, payload := range malformedPayloads {
			rr := doRawReq(handler, ep.method, ep.path, tok, "application/json", payload)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("%s %s with malformed JSON %q: expected 400, got %d (%s)", ep.method, ep.path, string(payload), rr.Code, rr.Body.String())
			}
		}
	}
}

// =========================================================================
// TASK 6.6: Oversized Uploads & Request Body Limits
// =========================================================================
func TestSecurityOversizedUploads(t *testing.T) {
	srv, handler, _ := newSpyTestServer(t, newSpyHost(t))
	tok := srv.SessionToken()

	// 1. Avatar JSON upload > 5 MB -> 413
	over5MB := make([]byte, MaxAvatarUploadBytes+2048)
	copy(over5MB, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	avatarJSON, _ := json.Marshal(map[string]string{
		"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(over5MB),
	})
	if rr := doRawReq(handler, http.MethodPost, "/api/avatar/upload", tok, "application/json", avatarJSON); rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on >5MB JSON avatar upload, got %d: %s", rr.Code, rr.Body.String())
	}

	// 2. Avatar multipart/form-data upload > 5 MB -> 413
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, err := mw.CreateFormFile("file", "huge.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(over5MB)
	_ = mw.Close()
	if rr := doRawReq(handler, http.MethodPost, "/api/avatar/upload", tok, mw.FormDataContentType(), mpBuf.Bytes()); rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on >5MB multipart avatar upload, got %d: %s", rr.Code, rr.Body.String())
	}

	// 3. Standard API endpoint (/api/config) > 1 MB -> 413
	hugeConfig := []byte(`{"customPrompt":"` + strings.Repeat("A", (1<<20)+4096) + `"}`)
	if rr := doRawReq(handler, http.MethodPost, "/api/config", tok, "application/json", hugeConfig); rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on >1MB /api/config request, got %d: %s", rr.Code, rr.Body.String())
	}

	// 4. Analyze-file endpoint > 18 MB -> 413
	hugeAnalyze := []byte(`{"filename":"doc.txt","textContent":"` + strings.Repeat("B", (18<<20)+4096) + `"}`)
	if rr := doRawReq(handler, http.MethodPost, "/api/analyze-file", tok, "application/json", hugeAnalyze); rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on >18MB /api/analyze-file upload, got %d: %s", rr.Code, rr.Body.String())
	}

	// 5. Local file read > 12 MB -> 400
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	docsDir := filepath.Join(tmpHome, "Documents")
	_ = os.MkdirAll(docsDir, 0o755)
	bigFile := filepath.Join(docsDir, "oversized.txt")
	if err := os.WriteFile(bigFile, bytes.Repeat([]byte("X"), (12<<20)+1024), 0o600); err != nil {
		t.Fatal(err)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/files/read", tok, map[string]string{"path": bigFile}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on >12MB local file read, got %d: %s", rr.Code, rr.Body.String())
	}
}

// =========================================================================
// TASK 6.7: Invalid Image Files (Format Spoofing, Corruption & Bombs)
// =========================================================================
func TestSecurityInvalidImageFiles(t *testing.T) {
	srv, handler, _ := newSpyTestServer(t, newSpyHost(t))
	tok := srv.SessionToken()

	// Seed a valid avatar first so we can prove rejected uploads NEVER overwrite/corrupt it
	seedPNG := encodeTestPNG(t, 12, 12)
	if rr := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
		"dataUrl": "data:image/png;base64," + base64.StdEncoding.EncodeToString(seedPNG),
	}); rr.Code != http.StatusOK {
		t.Fatalf("seed valid avatar failed: %d", rr.Code)
	}
	avatarBefore, err := os.ReadFile(srv.store.CustomAvatarPath())
	if err != nil {
		t.Fatal(err)
	}

	invalidImages := []struct {
		name string
		mime string
		data []byte
	}{
		{"empty_bytes", "image/png", []byte{}},
		{"plain_text", "image/jpeg", []byte("hello not an image")},
		{"html_xss", "image/png", []byte("<html><script>alert(1)</script></html>")},
		{"svg_xss", "image/png", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)},
		{"gif_unsupported", "image/png", encodeTestGIF(t, 8, 8)},
		{"bmp_unsupported", "image/jpeg", append([]byte("BM\x36\x00\x00\x00"), make([]byte, 48)...)},
		{"pe_binary", "image/jpeg", []byte("MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00")},
		{"corrupt_jpeg", "image/jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0xFF}},
		{"corrupt_png", "image/png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0xDE, 0xAD, 0xBE, 0xEF}},
		{"corrupt_webp", "image/webp", []byte("RIFF\x20\x00\x00\x00WEBPVP8Xcorrupted")},
		{"bomb_5000x5000", "image/png", buildOversizedDimensionPNGHeader(5000, 5000)},
		{"bomb_4097x10", "image/png", buildOversizedDimensionPNGHeader(4097, 10)},
	}

	for _, tc := range invalidImages {
		if _, err := SanitizeAvatarImage(tc.data); err == nil {
			t.Fatalf("%s: SanitizeAvatarImage unexpectedly accepted invalid image", tc.name)
		}

		// JSON dataUrl route
		rr := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
			"dataUrl": "data:" + tc.mime + ";base64," + base64.StdEncoding.EncodeToString(tc.data),
		})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s (JSON): expected 400, got %d: %s", tc.name, rr.Code, rr.Body.String())
		}

		// Multipart route with misleading .jpg extension
		var mp bytes.Buffer
		mw := multipart.NewWriter(&mp)
		fw, _ := mw.CreateFormFile("file", "photo.jpg")
		_, _ = fw.Write(tc.data)
		_ = mw.Close()
		mpRR := doRawReq(handler, http.MethodPost, "/api/avatar/upload", tok, mw.FormDataContentType(), mp.Bytes())
		if mpRR.Code != http.StatusBadRequest {
			t.Fatalf("%s (multipart): expected 400, got %d: %s", tc.name, mpRR.Code, mpRR.Body.String())
		}

		// /api/image/open-paint with invalid pngData
		if len(tc.data) > 0 {
			paintRR := doAuthReq(handler, http.MethodPost, "/api/image/open-paint", tok, map[string]string{
				"pngData": "data:image/png;base64," + base64.StdEncoding.EncodeToString(tc.data),
			})
			if paintRR.Code != http.StatusBadRequest {
				t.Fatalf("%s (open-paint): expected 400, got %d: %s", tc.name, paintRR.Code, paintRR.Body.String())
			}
		}
	}

	// Invalid base64 encoding in dataUrl
	if rr := doAuthReq(handler, http.MethodPost, "/api/avatar/upload", tok, map[string]string{
		"dataUrl": "data:image/png;base64,%%%NOT-VALID-BASE64%%%",
	}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid base64 dataUrl, got %d", rr.Code)
	}

	// Existing valid avatar on disk must remain intact and valid JPEG
	avatarAfter, err := os.ReadFile(srv.store.CustomAvatarPath())
	if err != nil || !bytes.Equal(avatarBefore, avatarAfter) {
		t.Fatal("invalid image upload modified existing valid avatar on disk")
	}
	if _, err := jpeg.Decode(bytes.NewReader(avatarAfter)); err != nil {
		t.Fatalf("existing avatar no longer decodes as JPEG: %v", err)
	}
}

// =========================================================================
// TASK 6.8: Failed Secret Encryption (No Plaintext Fallback, HTTP & Store)
// =========================================================================
func TestSecurityFailedSecretEncryption(t *testing.T) {
	secret := "AIzaSyNeverPersistInPlaintext12345"

	// 1. Failing protect function via HTTP POST /api/config returns 500, never leaks key, writes nothing to disk
	failDir := t.TempDir()
	failingProt := func(string) (string, error) {
		return "", errors.New("DPAPI subsystem unavailable")
	}
	failingUnprot := func(string) (string, error) {
		return "", errors.New("DPAPI subsystem unavailable")
	}
	failStore := NewConfigStoreWithCrypto(failDir, failingProt, failingUnprot)
	srv, err := NewServer(
		failStore,
		NewAssistantStore(failDir),
		NewWorkflowStore(failDir),
		NewRoutineStore(failDir),
		NewUsageStore(failDir),
		newSpyHost(t),
		testExpectedHost,
		testExpectedOrigin,
	)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	handler := srv.Handler()
	tok := srv.SessionToken()

	rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"apiKey": secret})
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when secret encryption fails, got %d: %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), secret) {
		t.Fatal("CRITICAL: error response leaked API key")
	}
	if _, statErr := os.Stat(filepath.Join(failDir, "config.json")); !os.IsNotExist(statErr) {
		t.Fatal("CRITICAL: config.json was created despite secret encryption failure")
	}
	if failStore.Get().APIKey != "" {
		t.Fatal("in-memory APIKey was not rolled back after encryption failure")
	}

	// 2. Reject Base64-as-encryption and empty-ciphertext outputs
	badProtectors := map[string]func(string) (string, error){
		"plain_base64": func(p string) (string, error) { return base64.StdEncoding.EncodeToString([]byte(p)), nil },
		"raw_base64":   func(p string) (string, error) { return base64.RawStdEncoding.EncodeToString([]byte(p)), nil },
		"passthrough":  func(p string) (string, error) { return p, nil },
		"empty_output": func(string) (string, error) { return "", nil },
	}
	for name, fn := range badProtectors {
		d := t.TempDir()
		cs := NewConfigStoreWithCrypto(d, fn, failingUnprot)
		if err := cs.Update(func(c *AppConfig) { c.APIKey = secret }); err == nil {
			t.Fatalf("CRITICAL: %s protector was accepted as encryption", name)
		}
		if _, statErr := os.Stat(filepath.Join(d, "config.json")); !os.IsNotExist(statErr) {
			t.Fatalf("CRITICAL: %s protector wrote config.json", name)
		}
	}

	// 3. Unsupported OS fails securely without keyfile fallback
	if runtime.GOOS != "windows" {
		if _, err := protectSecret(secret); !errors.Is(err, ErrUnsupportedSecretStorage) {
			t.Fatalf("expected ErrUnsupportedSecretStorage on %s, got %v", runtime.GOOS, err)
		}
	}
}

// =========================================================================
// TASK 6.9: Legacy Secret Migration (Success & Failure Preservation)
// =========================================================================
func TestSecurityLegacySecretMigration(t *testing.T) {
	prot, unprot := newTestSecretCipher(t)
	legacyAPIKey := "AIzaSyLegacyMigrateKey987654321"
	legacyLicense := "LAVISTO-PRO-MIGRATE1-ABCDEF12"

	// 1. Successful migration of both legacy plaintext apiKey and licenseKey
	okDir := t.TempDir()
	legacyJSON := `{"apiKey":"` + legacyAPIKey + `","licenseKey":"` + legacyLicense + `","advisorId":"elena","opacity":84}`
	cfgPath := filepath.Join(okDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	migrated := NewConfigStoreWithCrypto(okDir, prot, unprot)
	if migrated.MigrationFailed() || migrated.SecurityWarning() != "" {
		t.Fatalf("expected clean migration, got failed=%v warn=%q", migrated.MigrationFailed(), migrated.SecurityWarning())
	}
	got := migrated.Get()
	if got.APIKey != legacyAPIKey || got.LicenseKey != legacyLicense || got.AdvisorID != "elena" || got.Opacity != 84 {
		t.Fatalf("migrated config mismatch: %+v", got)
	}
	rawAfter, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, plain := range []string{legacyAPIKey, legacyLicense, `"apiKey"`, `"licenseKey"`} {
		if strings.Contains(string(rawAfter), plain) {
			t.Fatalf("CRITICAL: legacy plaintext %q remained on disk after migration", plain)
		}
	}
	if !strings.Contains(string(rawAfter), `"apiKeyEnc"`) || !strings.Contains(string(rawAfter), `"licenseKeyEnc"`) {
		t.Fatalf("expected encrypted fields on disk after migration, got: %s", string(rawAfter))
	}

	// 2. Failed migration preserves legacy config.json byte-for-byte, warns user without leaking secrets, and blocks silent overwrite
	failDir := t.TempDir()
	failPath := filepath.Join(failDir, "config.json")
	origBytes := []byte(legacyJSON)
	if err := os.WriteFile(failPath, origBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	failStore := NewConfigStoreWithCrypto(
		failDir,
		func(string) (string, error) { return "", errors.New("keychain locked") },
		unprot,
	)
	if !failStore.MigrationFailed() {
		t.Fatal("expected MigrationFailed() == true when migration encryption fails")
	}
	warn := failStore.SecurityWarning()
	if warn == "" || strings.Contains(warn, legacyAPIKey) || strings.Contains(warn, legacyLicense) {
		t.Fatalf("invalid or leaking SecurityWarning: %q", warn)
	}
	diskNow, _ := os.ReadFile(failPath)
	if !bytes.Equal(diskNow, origBytes) {
		t.Fatal("CRITICAL: failed migration altered existing legacy config.json")
	}
	if err := failStore.Update(func(c *AppConfig) { c.Opacity = 70 }); !errors.Is(err, ErrMigrationRequired) {
		t.Fatalf("expected ErrMigrationRequired blocking overwrite after failed migration, got %v", err)
	}
	diskAfterUpdate, _ := os.ReadFile(failPath)
	if !bytes.Equal(diskAfterUpdate, origBytes) {
		t.Fatal("CRITICAL: unrelated Update overwrote unmigrated config.json")
	}
}

// =========================================================================
// TASK 6.10: Unauthorized Clipboard Access
// =========================================================================
func TestSecurityUnauthorizedClipboardAccess(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// 1. Missing token, invalid token, and cross-origin rejected before touching clipboard
	if rr := doRawReq(handler, http.MethodGet, "/api/desktop/clipboard", "", "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated clipboard read, got %d", rr.Code)
	}
	if rr := doRawReq(handler, http.MethodGet, "/api/desktop/clipboard", strings.Repeat("1", 64), "", nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid-token clipboard read, got %d", rr.Code)
	}
	xReq := httptest.NewRequest(http.MethodGet, testExpectedOrigin+"/api/desktop/clipboard", nil)
	xReq.Host = testExpectedHost
	xReq.Header.Set("Origin", "https://evil.example")
	xReq.Header.Set("X-Lavisto-Token", tok)
	xRec := httptest.NewRecorder()
	handler.ServeHTTP(xRec, xReq)
	if xRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin clipboard read, got %d", xRec.Code)
	}

	// 2. Background desktop status polling MUST NOT read clipboard without explicit consent
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("desktop status failed: %d", rr.Code)
	}
	if host.clipboardReadCount.Load() != 0 {
		t.Fatalf("clipboard read %d times without explicit monitoring consent", host.clipboardReadCount.Load())
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"smartClipboard": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 enabling smartClipboard without consent, got %d", rr.Code)
	}

	// 3. Privacy Pause blocks BOTH clipboard read and clipboard write
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": true})
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard read during Privacy Pause, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/clipboard", tok, map[string]string{"text": "blocked"}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard write during Privacy Pause, got %d", rr.Code)
	}

	// 4. AllowClipboard=false blocks BOTH read and write
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": false, "allowClipboard": false})
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard read with AllowClipboard=false, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/clipboard", tok, map[string]string{"text": "blocked"}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard write with AllowClipboard=false, got %d", rr.Code)
	}

	// 5. Sensitive window focused auto-masks clipboard read
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"allowClipboard": true, "sensitiveWindowMask": true})
	host.activeApp = "bitwarden"
	host.activeWindow = "Bitwarden Vault"
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard read while Bitwarden focused, got %d", rr.Code)
	}

	if host.clipboardReadCount.Load() != 0 || host.clipboardWrites.Load() != 0 {
		t.Fatalf("blocked clipboard requests still invoked host (reads=%d writes=%d)", host.clipboardReadCount.Load(), host.clipboardWrites.Load())
	}
}

// =========================================================================
// TASK 6.11: Unauthorized Screenshot Access
// =========================================================================
func TestSecurityUnauthorizedScreenshotAccess(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// 1. Unauthenticated / bad token / cross-origin blocked on both screenshot and snip-region
	for _, ep := range []struct{ method, path string }{
		{http.MethodGet, "/api/desktop/screenshot"},
		{http.MethodPost, "/api/desktop/snip-region"},
	} {
		if rr := doRawReq(handler, ep.method, ep.path, "", "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401 without token, got %d", ep.path, rr.Code)
		}
		if rr := doRawReq(handler, ep.method, ep.path, strings.Repeat("9", 64), "", nil); rr.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401 with bad token, got %d", ep.path, rr.Code)
		}
		req := httptest.NewRequest(ep.method, testExpectedOrigin+ep.path, nil)
		req.Host = testExpectedHost
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("X-Lavisto-Token", tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: expected 403 on cross-origin request, got %d", ep.path, rec.Code)
		}
	}

	// 2. Privacy Pause blocks screenshot & region snip
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": true})
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 screenshot during Privacy Pause, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/snip-region", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 snip-region during Privacy Pause, got %d", rr.Code)
	}

	// 3. AllowScreenCapture=false blocks screenshot & region snip
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": false, "allowScreenCapture": false})
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 screenshot with AllowScreenCapture=false, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/snip-region", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 snip-region with AllowScreenCapture=false, got %d", rr.Code)
	}

	// 4. Sensitive windows (Incognito / Online Banking / 1Password) block screenshot & snip
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"allowScreenCapture": true, "sensitiveWindowMask": true})
	for _, win := range []struct{ app, title string }{
		{"chrome", "Chase Online Banking - Incognito"},
		{"1password", "1Password — Vault"},
		{"keepass", "KeePassXC"},
	} {
		host.activeApp = win.app
		host.activeWindow = win.title
		if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 screenshot for sensitive window %q, got %d", win.title, rr.Code)
		}
		if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/snip-region", tok, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 snip-region for sensitive window %q, got %d", win.title, rr.Code)
		}
	}

	// 5. Continuous screen watch requires explicit ScreenMonitorConsent
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"continuousScreenWatch": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 enabling continuousScreenWatch without consent, got %d", rr.Code)
	}

	if host.screenshotCalls.Load() != 0 || host.snipCalls.Load() != 0 {
		t.Fatalf("blocked screenshot requests still invoked host (shots=%d snips=%d)", host.screenshotCalls.Load(), host.snipCalls.Load())
	}
}

// =========================================================================
// TASK 6.12: Unauthorized Desktop Automation
// =========================================================================
func TestSecurityUnauthorizedDesktopAutomation(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// Seed a workflow so replay checks reach permission/confirmation/estop gates
	wf := LearnedWorkflow{
		ID:      "wf-sec-test",
		Title:   "Paint Click",
		AppName: "mspaint",
		Actions: []RecordedAction{{Kind: "click", AppName: "mspaint", RelX: 0.5, RelY: 0.5}},
	}
	srv.workflows.mu.Lock()
	srv.workflows.workflows = append(srv.workflows.workflows, wf)
	srv.workflows.mu.Unlock()

	// 1. By default, desktop automation is OFF — all automation endpoints must return 403
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "hi", "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/desktop/type with automation OFF, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/canvas-stroke", tok, map[string]any{"points": []NormPoint{{0.1, 0.1}, {0.2, 0.2}}, "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/desktop/canvas-stroke with automation OFF, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/vision-click", tok, map[string]any{"description": "Brush", "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/desktop/vision-click with automation OFF, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/workflows/replay", tok, map[string]any{"id": wf.ID, "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on /api/workflows/replay with automation OFF, got %d", rr.Code)
	}
	// Enabling AllowUIControl without explicit automationConsent must fail (403)
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"allowUIControl": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 enabling allowUIControl without consent, got %d", rr.Code)
	}

	// 2. Grant automation consent — consequential actions STILL require confirmed:true (428)
	if rr := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"automationConsent": true, "allowUIControl": true}); rr.Code != http.StatusOK {
		t.Fatalf("failed enabling automation consent: %d", rr.Code)
	}
	unconfirmedCases := []struct {
		path string
		body map[string]any
	}{
		{"/api/desktop/type", map[string]any{"text": "hello"}},
		{"/api/desktop/canvas-stroke", map[string]any{"points": []NormPoint{{0.1, 0.1}, {0.3, 0.3}}}},
		{"/api/workflows/replay", map[string]any{"id": wf.ID}},
		{"/api/desktop/system", map[string]any{"action": "lock_screen"}},
		{"/api/desktop/system", map[string]any{"action": "open_windows_update"}},
		{"/api/desktop/copilot", map[string]any{"enabled": true}},
	}
	for _, tc := range unconfirmedCases {
		if rr := doAuthReq(handler, http.MethodPost, tc.path, tok, tc.body); rr.Code != http.StatusPreconditionRequired {
			t.Fatalf("expected 428 Precondition Required for unconfirmed %s, got %d: %s", tc.path, rr.Code, rr.Body.String())
		}
	}

	// 3. Command injection & blocked shell launches always rejected (400), even with confirmed:true
	for _, evil := range []string{"cmd", "powershell.exe", "notepad.exe & calc.exe", "https://example.com\" | calc", "ms-settings:display;whoami"} {
		if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{"target": evil, "confirmed": true}); rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting dangerous launch target %q, got %d", evil, rr.Code)
		}
	}

	// 4. Active shell/sensitive window blocks even confirmed typing & mouse strokes (403)
	host.activeApp = "cmd"
	host.activeWindow = "Command Prompt"
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{"text": "dir", "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 blocking confirmed typing into cmd, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/desktop/canvas-stroke", tok, map[string]any{"points": []NormPoint{{0.1, 0.1}, {0.2, 0.2}}, "confirmed": true}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 blocking confirmed stroke over cmd, got %d", rr.Code)
	}
	host.activeApp = "mspaint"
	host.activeWindow = "Untitled - Paint"

	// 5. Global Emergency Stop immediately halts & blocks all automation, routines, and system controls
	if rr := doAuthReq(handler, http.MethodPost, "/api/automation/emergency-stop", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("emergency-stop failed: %d", rr.Code)
	}
	estopBlocked := []struct {
		path string
		body map[string]any
	}{
		{"/api/desktop/type", map[string]any{"text": "blocked", "confirmed": true}},
		{"/api/desktop/canvas-stroke", map[string]any{"points": []NormPoint{{0.1, 0.1}, {0.2, 0.2}}, "confirmed": true}},
		{"/api/desktop/vision-click", map[string]any{"description": "Brush", "confirmed": true}},
		{"/api/workflows/replay", map[string]any{"id": wf.ID, "confirmed": true}},
		{"/api/routines/run", map[string]any{"name": "Paint Mode"}},
		{"/api/desktop/system", map[string]any{"action": "dark_mode", "confirmed": true}},
	}
	for _, tc := range estopBlocked {
		if rr := doAuthReq(handler, http.MethodPost, tc.path, tok, tc.body); rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 on %s while Emergency Stop active, got %d", tc.path, rr.Code)
		}
	}

	// Prove ZERO unauthorized automation actions ever reached the host
	if host.typeCalls.Load() != 0 || host.strokeCalls.Load() != 0 || host.clickCalls.Load() != 0 ||
		host.openCalls.Load() != 0 || host.systemCalls.Load() != 0 || host.copilotCalls.Load() != 0 || host.replayCalls.Load() != 0 {
		t.Fatalf("CRITICAL: unauthorized automation reached host (type=%d stroke=%d click=%d open=%d sys=%d copilot=%d replay=%d)",
			host.typeCalls.Load(), host.strokeCalls.Load(), host.clickCalls.Load(),
			host.openCalls.Load(), host.systemCalls.Load(), host.copilotCalls.Load(), host.replayCalls.Load())
	}
}
