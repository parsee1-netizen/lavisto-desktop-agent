package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAuditFixPersianArabicUnicodeVoiceTyping(t *testing.T) {
	// 3,500 Persian characters = ~7,000 UTF-8 bytes (>4000 bytes, <4000 runes).
	// Previously len(normalized) > 4000 cut Persian/Arabic dictation in half and split UTF-8 bytes.
	persian := strings.Repeat("سلام دنیا\u200c ", 350) // 10 runes * 350 = 3500 runes
	if len(persian) <= 4000 {
		t.Fatalf("expected Persian sample to exceed 4000 UTF-8 bytes, got %d", len(persian))
	}
	got := NormalizeTypedTextRunes(persian, 4000)
	if len(got) != len([]rune(persian)) {
		t.Fatalf("Persian text was prematurely truncated: got %d runes, want %d", len(got), len([]rune(persian)))
	}
	if !utf8.ValidString(string(got)) || strings.ContainsRune(string(got), utf8.RuneError) {
		t.Fatal("Persian text produced invalid UTF-8 after normalization")
	}

	// 4,500 Arabic characters must truncate cleanly at exactly 4,000 runes with zero corrupted bytes.
	arabic := strings.Repeat("مرحبا بالعالم\r\n", 300) // 15 runes (after \r\n->\n = 14) * 300 = 4200 runes
	gotArabic := NormalizeTypedTextRunes(arabic, 4000)
	if len(gotArabic) != 4000 {
		t.Fatalf("expected exactly 4000 Arabic runes, got %d", len(gotArabic))
	}
	if !utf8.ValidString(string(gotArabic)) || strings.ContainsRune(string(gotArabic), utf8.RuneError) {
		t.Fatal("Arabic text produced invalid UTF-8 or RuneError after truncation")
	}
	if strings.ContainsRune(string(gotArabic), '\r') {
		t.Fatal("expected CRLF to normalize to LF")
	}

	// Supplementary plane emojis (UTF-16 surrogate pairs) must remain intact.
	mixed := "سلام 🎨🚀 مرحبا"
	gotMixed := NormalizeTypedTextRunes(mixed, 4000)
	if string(gotMixed) != mixed {
		t.Fatalf("mixed Persian/Arabic/emoji mismatch: got %q, want %q", string(gotMixed), mixed)
	}
}

type blockingReplayHost struct {
	mockDesktopHost
	mu          sync.Mutex
	startedChs  []chan struct{}
	stoppedCnt  int
	activeCount int
	maxOverlap  int
}

func (b *blockingReplayHost) ReplayWorkflowActions(wf LearnedWorkflow, stopCh <-chan struct{}, onProgress func(string)) error {
	b.mu.Lock()
	b.activeCount++
	if b.activeCount > b.maxOverlap {
		b.maxOverlap = b.activeCount
	}
	started := make(chan struct{})
	b.startedChs = append(b.startedChs, started)
	b.mu.Unlock()

	close(started)
	<-stopCh

	b.mu.Lock()
	b.stoppedCnt++
	b.activeCount--
	b.mu.Unlock()
	return nil
}

func (b *blockingReplayHost) waitStarted(t *testing.T, idx int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		var ch chan struct{}
		if len(b.startedChs) > idx {
			ch = b.startedChs[idx]
		}
		b.mu.Unlock()
		if ch != nil {
			<-ch
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for replay #%d to start", idx+1)
}

func TestAuditFixStopWorksOnFirstSecondAndThirdReplay(t *testing.T) {
	host := &blockingReplayHost{}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	wf := LearnedWorkflow{
		ID:      "wf-stop-test",
		Title:   "Multi-Replay Stop Test",
		AppName: "mspaint",
		Actions: []RecordedAction{{Kind: "click", AppName: "mspaint", RelX: 0.5, RelY: 0.5}},
	}
	srv.workflows.mu.Lock()
	srv.workflows.workflows = append(srv.workflows.workflows, wf)
	srv.workflows.mu.Unlock()

	// Replay #1 -> Stop via HTTP /api/workflows/stop-replay
	if err := srv.workflows.StartReplay(wf.ID, host); err != nil {
		t.Fatalf("replay #1 start failed: %v", err)
	}
	host.waitStarted(t, 0)
	stop1 := doAuthReq(handler, http.MethodPost, "/api/workflows/stop-replay", tok, nil)
	if stop1.Code != http.StatusOK {
		t.Fatalf("stop #1 failed: %d", stop1.Code)
	}
	waitUntil(t, 2*time.Second, func() bool {
		host.mu.Lock()
		defer host.mu.Unlock()
		return host.stoppedCnt == 1 && !srv.workflows.Status().Replaying
	})

	// Clear cooldown and run Replay #2 -> Stop via HTTP /api/workflows/stop-replay
	srv.workflows.mu.Lock()
	srv.workflows.lastReplayAt = time.Time{}
	srv.workflows.mu.Unlock()

	if err := srv.workflows.StartReplay(wf.ID, host); err != nil {
		t.Fatalf("replay #2 start failed: %v", err)
	}
	host.waitStarted(t, 1)
	stop2 := doAuthReq(handler, http.MethodPost, "/api/workflows/stop-replay", tok, nil)
	if stop2.Code != http.StatusOK {
		t.Fatalf("stop #2 failed: %d", stop2.Code)
	}
	waitUntil(t, 2*time.Second, func() bool {
		host.mu.Lock()
		defer host.mu.Unlock()
		return host.stoppedCnt == 2 && !srv.workflows.Status().Replaying
	})

	// Replay #3 started while Replay #3b replaces it -> must drain without overlap, then stop cleanly
	srv.workflows.mu.Lock()
	srv.workflows.lastReplayAt = time.Time{}
	srv.workflows.mu.Unlock()

	if err := srv.workflows.StartReplay(wf.ID, host); err != nil {
		t.Fatalf("replay #3 start failed: %v", err)
	}
	host.waitStarted(t, 2)
	if err := srv.workflows.StartReplay(wf.ID, host); err != nil {
		t.Fatalf("replay #4 replacement start failed: %v", err)
	}
	host.waitStarted(t, 3)
	srv.workflows.StopReplay()

	waitUntil(t, 2*time.Second, func() bool {
		host.mu.Lock()
		defer host.mu.Unlock()
		return host.stoppedCnt == 4 && !srv.workflows.Status().Replaying
	})

	host.mu.Lock()
	overlap := host.maxOverlap
	host.mu.Unlock()
	if overlap > 1 {
		t.Fatalf("replays overlapped concurrently (maxOverlap=%d)", overlap)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("condition not satisfied before timeout")
}

func TestAuditFixGlobalRequestSizeLimitsReturn413(t *testing.T) {
	srv, handler, _ := newTestServer(t, nil)
	tok := srv.SessionToken()
	oversized := bytes.Repeat([]byte("A"), (1<<20)+1024) // > 1 MB default API limit

	endpoints := []string{
		"/api/config",
		"/api/memory",
		"/api/notes",
		"/api/desktop/open",
		"/api/account",
		"/api/workflows",
	}
	for _, ep := range endpoints {
		// 1. Known Content-Length rejected immediately in secureMiddleware with 413
		req := httptest.NewRequest(http.MethodPost, testExpectedOrigin+ep, bytes.NewReader(oversized))
		req.Host = testExpectedHost
		req.Header.Set("Origin", testExpectedOrigin)
		req.Header.Set("X-Lavisto-Token", tok)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected 413 for oversized Content-Length on %s, got %d: %s", ep, rr.Code, rr.Body.String())
		}

		// 2. Chunked/unknown ContentLength (-1) bounded by MaxBytesReader (never reads unbounded body)
		reqChunked := httptest.NewRequest(http.MethodPost, testExpectedOrigin+ep, io.NopCloser(bytes.NewReader(oversized)))
		reqChunked.ContentLength = -1
		reqChunked.Host = testExpectedHost
		reqChunked.Header.Set("Origin", testExpectedOrigin)
		reqChunked.Header.Set("X-Lavisto-Token", tok)
		reqChunked.Header.Set("Content-Type", "application/json")
		rr2 := httptest.NewRecorder()
		handler.ServeHTTP(rr2, reqChunked)
		if rr2.Code != http.StatusRequestEntityTooLarge && rr2.Code != http.StatusBadRequest {
			t.Fatalf("expected 413/400 for chunked oversized body on %s, got %d", ep, rr2.Code)
		}
	}
}

func TestAuditFixLauncherShortcutsAtomicSavesAndContracts(t *testing.T) {
	// 1. Folder shortcuts including notes_folder and art_folder validate cleanly
	for _, target := range []string{"documents", "downloads", "desktop", "notes_folder", "art_folder"} {
		res, kind, confirm, err := ValidateLaunchTarget(target, nil)
		if err != nil || kind != "folder" || confirm || res != target {
			t.Fatalf("ValidateLaunchTarget(%q) unexpected result: res=%q kind=%q confirm=%v err=%v", target, res, kind, confirm, err)
		}
	}

	// 2. Zero non-atomic os.WriteFile calls in production Go files
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatalf("failed reading %s: %v", name, err)
		}
		if strings.Contains(string(raw), "os.WriteFile(") {
			t.Fatalf("non-atomic os.WriteFile found in production file %s (use writeFileAtomic)", name)
		}
	}

	// 3. Win32 screenshot capture must deselect hBmp before GetDIBits and check BitBlt return
	winSrc, err := os.ReadFile("platform_windows.go")
	if err != nil {
		t.Fatalf("failed reading platform_windows.go: %v", err)
	}
	winText := string(winSrc)
	if strings.Count(winText, "Win32 GetDIBits requires hBmp NOT be selected into any DC when called.") < 2 {
		t.Fatal("expected both screenshot capture paths in platform_windows.go to deselect hBmp before GetDIBits")
	}
	if strings.Count(winText, "BitBlt screen capture failed") < 2 {
		t.Fatal("expected both screenshot capture paths in platform_windows.go to verify BitBlt return status")
	}

	// 4. Frontend privacy & End Live media release invariants
	jsSrc, err := os.ReadFile(filepath.Join("frontend-build", "src", "app.js"))
	if err != nil {
		t.Fatalf("failed reading app.js: %v", err)
	}
	jsText := string(jsSrc)
	for _, mustHave := range []string{
		"const wantAudio = !paused && state.config?.allowMicrophone !== false;",
		"if (!wantAudio && !wantVideo)",
		"Physically stop & release hardware microphone tracks (never just mute).",
		"Always release hardware webcam & microphone tracks when ending Live (LED off immediately).",
		"btn-wf-stop",
	} {
		if !strings.Contains(jsText, mustHave) {
			t.Fatalf("frontend-build/src/app.js missing required privacy/lifecycle fix: %q", mustHave)
		}
	}
}

func TestAudit2AllFourHighPrioritySecurityFixes(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// 1. Session token must NEVER appear in served home page HTML, redirect headers, or JS bundle
	for _, p := range []string{"/", "/index.html", "/app.bundle.js"} {
		req := httptest.NewRequest(http.MethodGet, testExpectedOrigin+p, nil)
		req.Host = testExpectedHost
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK && rr.Code != http.StatusMovedPermanently {
			t.Fatalf("GET %s failed: %d", p, rr.Code)
		}
		if strings.Contains(rr.Body.String(), tok) || strings.Contains(rr.Header().Get("Location"), tok) {
			t.Fatalf("CRITICAL: session token leaked in served static response %s", p)
		}
	}

	// 2. Zero hardcoded license signing secret anywhere in production Go source
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, _ := os.ReadFile(filepath.Clean(name))
		if strings.Contains(string(raw), "lavisto-desktop-license-v1") {
			t.Fatalf("CRITICAL: hardcoded license signing secret found in %s", name)
		}
	}

	// 3. Update URL pinning rejects arbitrary GitHub CDN hosts & path traversal;
	//    VerifyUpdateManifestSignature fails closed when public key is empty.
	for _, bad := range []string{
		"https://objects.githubusercontent.com/github-production-release-asset-123/evil.msi",
		"https://release-assets.githubusercontent.com/any-attacker/evil.msi",
		"https://github.com/parsee1-netizen/lavisto-desktop-agent/../../attacker/evil/raw/main/a.msi",
		"https://github.com/other-owner/other-repo/releases/download/v1/a.msi",
	} {
		if IsAllowedUpdateURL(bad) {
			t.Fatalf("IsAllowedUpdateURL must reject %s", bad)
		}
	}
	if !IsAllowedUpdateURL("https://github.com/parsee1-netizen/lavisto-desktop-agent/raw/main/Lavisto-Agent-Setup.msi") {
		t.Fatal("official pinned repo URL must be allowed")
	}
	// Redirect to GitHub CDN is allowed ONLY when originating from our pinned repo
	pinnedOrig, _ := http.NewRequest(http.MethodGet, installerRawURL, nil)
	if !IsAllowedUpdateRedirectURL("https://objects.githubusercontent.com/asset/123", []*http.Request{pinnedOrig}) {
		t.Fatal("expected redirect from pinned repo to objects.githubusercontent.com to be allowed")
	}
	unpinnedOrig, _ := http.NewRequest(http.MethodGet, "https://github.com/attacker/repo/raw/main/x.msi", nil)
	if IsAllowedUpdateRedirectURL("https://objects.githubusercontent.com/asset/123", []*http.Request{unpinnedOrig}) {
		t.Fatal("redirect from non-pinned repo must be rejected")
	}
	if err := VerifyUpdateManifestSignature("2.8.0", installerRawURL, strings.Repeat("a", 64), "", ""); err == nil {
		t.Fatal("VerifyUpdateManifestSignature must fail closed when pubKeyB64 is empty")
	}

	// 4. Follow-Me Learning must strictly respect Privacy Pause, AllowScreenCapture, and sensitive windows
	// 4a. Blocked during Privacy Pause
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": true})
	learnPaused := doAuthReq(handler, http.MethodPost, "/api/learn/start", tok, map[string]string{"goal": "test"})
	if learnPaused.Code != http.StatusForbidden {
		t.Fatalf("expected 403 starting Follow-Me Learning during Privacy Pause, got %d: %s", learnPaused.Code, learnPaused.Body.String())
	}
	if srv.workflows.Status().Active {
		t.Fatal("Follow-Me Learning must NOT become active during Privacy Pause")
	}

	// 4b. Blocked when AllowScreenCapture is OFF
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": false, "allowScreenCapture": false})
	learnNoScreen := doAuthReq(handler, http.MethodPost, "/api/learn/start", tok, map[string]string{"goal": "test"})
	if learnNoScreen.Code != http.StatusForbidden {
		t.Fatalf("expected 403 starting Follow-Me Learning when allowScreenCapture=false, got %d", learnNoScreen.Code)
	}

	// 4c. Blocked when a password manager is focused
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"allowScreenCapture": true})
	host.activeApp = "1Password"
	host.activeWindow = "1Password — Personal Vault"
	learnSens := doAuthReq(handler, http.MethodPost, "/api/learn/start", tok, map[string]string{"goal": "test"})
	if learnSens.Code != http.StatusForbidden {
		t.Fatalf("expected 403 starting Follow-Me Learning over 1Password, got %d", learnSens.Code)
	}

	// 4d. Active Follow-Me Learning is immediately cancelled if Privacy Pause or AllowScreenCapture=false is toggled
	host.activeApp = "mspaint"
	host.activeWindow = "Untitled - Paint"
	learnOK := doAuthReq(handler, http.MethodPost, "/api/learn/start", tok, map[string]string{"goal": "paint"})
	if learnOK.Code != http.StatusOK || !srv.workflows.Status().Active {
		t.Fatalf("expected learning to start over Paint, got %d active=%v", learnOK.Code, srv.workflows.Status().Active)
	}
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"allowScreenCapture": false})
	if srv.workflows.Status().Active {
		t.Fatal("expected Follow-Me Learning to cancel immediately when allowScreenCapture is turned off")
	}

	// 4e. Static Win32 contract: WatchUserSteps must check PrivacyPaused, AllowScreenCapture, and IsBlockedAutomationAppWithCustom before taking screenshots
	winSrc, _ := os.ReadFile("platform_windows.go")
	winText := string(winSrc)
	watchIdx := strings.Index(winText, "func (h *WindowsHost) WatchUserSteps(")
	if watchIdx < 0 {
		t.Fatal("WatchUserSteps not found in platform_windows.go")
	}
	watchBody := winText[watchIdx:]
	privacyIdx := strings.Index(watchBody, "if cfg.PrivacyPaused || !cfg.AllowScreenCapture")
	blockedIdx := strings.Index(watchBody, "IsBlockedAutomationAppWithCustom(appName, title, neverWatch)")
	captureIdx := strings.Index(watchBody, "captureAnnotatedJPEG(")
	if privacyIdx < 0 || blockedIdx < 0 || captureIdx < 0 || privacyIdx > captureIdx || blockedIdx > captureIdx {
		t.Fatalf("WatchUserSteps must check PrivacyPaused/AllowScreenCapture (%d) and IsBlockedAutomationAppWithCustom (%d) BEFORE captureAnnotatedJPEG (%d)", privacyIdx, blockedIdx, captureIdx)
	}
}

func TestFeatureNeverWatchAppsEndToEnd(t *testing.T) {
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// Configure custom Never Watch list (and even turn off built-in mask to prove explicit user blocks always enforce)
	upd := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{
		"sensitiveWindowMask":     false,
		"neverWatchApps":          []string{"Chase", "wireguard.exe", "wireguard.exe"},
		"clipboardMonitorConsent": true,
		"smartClipboard":          true,
		"automationConsent":       true,
		"allowUIControl":          true,
	})
	if upd.Code != http.StatusOK {
		t.Fatalf("POST /api/privacy neverWatchApps failed: %d: %s", upd.Code, upd.Body.String())
	}
	gotList := srv.store.Get().NeverWatchApps
	if len(gotList) != 2 {
		t.Fatalf("expected deduplicated 2-entry neverWatchApps, got %v", gotList)
	}

	// Switch active foreground app to WireGuard (in user's Never Watch list)
	host.activeApp = "wireguard"
	host.activeWindow = "WireGuard — Corporate VPN"

	// 1. Screenshot blocked (0 host screenshot calls)
	shotRR := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil)
	if shotRR.Code != http.StatusForbidden || host.screenshotCalls.Load() != 0 {
		t.Fatalf("expected 403 and 0 screenshot calls for Never-Watch app, got %d calls=%d", shotRR.Code, host.screenshotCalls.Load())
	}

	// 2. Clipboard read blocked
	clipRR := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil)
	if clipRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 clipboard read for Never-Watch app, got %d", clipRR.Code)
	}

	// 3. Follow-Me Learning blocked
	learnRR := doAuthReq(handler, http.MethodPost, "/api/learn/start", tok, map[string]string{"goal": "vpn"})
	if learnRR.Code != http.StatusForbidden || srv.workflows.Status().Active {
		t.Fatalf("expected 403 Follow-Me Learning for Never-Watch app, got %d active=%v", learnRR.Code, srv.workflows.Status().Active)
	}

	// 4. Desktop status reports sensitiveActive=true and disables clipboard monitoring
	stRR := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	if stRR.Code != http.StatusOK || !strings.Contains(stRR.Body.String(), `"sensitiveActive":true`) || !strings.Contains(stRR.Body.String(), `"clipboardMonitoring":false`) {
		t.Fatalf("expected desktop status to mask Never-Watch app, got %d: %s", stRR.Code, stRR.Body.String())
	}

	// 5. Desktop automation typing blocked even when confirmed=true
	typeRR := doAuthReq(handler, http.MethodPost, "/api/desktop/type", tok, map[string]any{
		"text":      "hello",
		"confirmed": true,
	})
	if typeRR.Code != http.StatusForbidden || host.typeCalls.Load() != 0 {
		t.Fatalf("expected 403 and 0 type calls for Never-Watch app, got %d calls=%d", typeRR.Code, host.typeCalls.Load())
	}

	// 6. Remove wireguard from Never Watch list -> screenshots succeed again
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"neverWatchApps": []string{"Chase"}})
	shotOK := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil)
	if shotOK.Code != http.StatusOK {
		t.Fatalf("expected 200 screenshot after removing app from Never Watch list, got %d", shotOK.Code)
	}
}

func TestFeatureCrashSafeBackupAndAutomaticRecovery(t *testing.T) {
	dir := t.TempDir()
	prot, unprot := newTestSecretCipher(t)

	// 1. Write valid config (with encrypted API key + neverWatchApps) twice so config.json.bak is populated
	cs1 := NewConfigStoreWithCrypto(dir, prot, unprot)
	if err := cs1.Update(func(c *AppConfig) {
		c.APIKey = "AIzaSyCrashRecoveryKey1234567890"
		c.NeverWatchApps = []string{"Chase", "QuickBooks"}
		c.Voice = "Charon"
	}); err != nil {
		t.Fatalf("first config save failed: %v", err)
	}
	if err := cs1.Update(func(c *AppConfig) {
		c.Opacity = 85
	}); err != nil {
		t.Fatalf("second config save failed: %v", err)
	}

	// 2. Write memories and reminders twice so memory.json.bak and reminders.json.bak exist
	as1 := NewAssistantStore(dir)
	as1.AddMemory("Prefers morning briefings", "preference")
	as1.AddMemory("Uses Microsoft Paint for sketches", "preference")
	as1.AddReminder("Stretch break", 15)
	as1.AddReminder("Check inbox", 30)

	// 3. Simulate a sudden power cut mid-save: truncate/corrupt primary JSON files!
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"apiKeyEnc": "TRUNCATED_HALF_WRITE`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "memory.json"), []byte(`[{"id":"corrupt`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reminders.json"), []byte(`{invalid`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. Restart stores & server -> all 3 files must automatically recover from .bak!
	cs2 := NewConfigStoreWithCrypto(dir, prot, unprot)
	as2 := NewAssistantStore(dir)
	wf2 := NewWorkflowStore(dir)
	rt2 := NewRoutineStore(dir)
	us2 := NewUsageStore(dir)

	cfg := cs2.Get()
	if cfg.APIKey != "AIzaSyCrashRecoveryKey1234567890" {
		t.Fatalf("expected API key recovered from config.json.bak, got %q", cfg.APIKey)
	}
	if cfg.Voice != "Charon" || len(cfg.NeverWatchApps) != 2 {
		t.Fatalf("expected settings recovered from config.json.bak, got voice=%q neverWatch=%v", cfg.Voice, cfg.NeverWatchApps)
	}
	if cs2.RecoveryNotice() == "" {
		t.Fatal("expected non-empty ConfigStore.RecoveryNotice()")
	}
	if len(as2.ListMemories()) == 0 || len(as2.ListReminders()) == 0 {
		t.Fatalf("expected memories (%d) and reminders (%d) recovered from .bak", len(as2.ListMemories()), len(as2.ListReminders()))
	}

	// 5. Verify /api/config and /api/health expose the user-facing recoveryNotice!
	srv, err := NewServer(cs2, as2, wf2, rt2, us2, &mockDesktopHost{}, testExpectedHost, testExpectedOrigin)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	handler := srv.Handler()
	tok := srv.SessionToken()

	cfgRR := doAuthReq(handler, http.MethodGet, "/api/config", tok, nil)
	if cfgRR.Code != http.StatusOK || !strings.Contains(cfgRR.Body.String(), "Restored last good") {
		t.Fatalf("expected recoveryNotice in GET /api/config, got %d: %s", cfgRR.Code, cfgRR.Body.String())
	}
	healthRR := doAuthReq(handler, http.MethodGet, "/api/health", tok, nil)
	if healthRR.Code != http.StatusOK || !strings.Contains(healthRR.Body.String(), "Restored last good") {
		t.Fatalf("expected recoveryNotice in GET /api/health, got %d: %s", healthRR.Code, healthRR.Body.String())
	}
}

func TestAudit3UpdateSigningLicenseAntiForgeryAndReleaseHygiene(t *testing.T) {
	// 1. Built-in Ed25519 public keys must be non-empty and valid 32-byte keys
	updPubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(releaseManifestPubKeyB64))
	if err != nil || len(updPubBytes) != ed25519.PublicKeySize {
		t.Fatalf("embedded releaseManifestPubKeyB64 must be a valid 32-byte Ed25519 public key")
	}
	licPubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(licenseVerifyPubKeyB64))
	if err != nil || len(licPubBytes) != ed25519.PublicKeySize {
		t.Fatalf("embedded licenseVerifyPubKeyB64 must be a valid 32-byte Ed25519 public key")
	}

	// 2. Real version.json on disk must carry a valid Ed25519 signature verified by built-in releaseManifestPubKeyB64,
	//    and tampering with version/downloadUrl/sha256 MUST fail verification.
	rawVer, err := os.ReadFile("version.json")
	if err != nil {
		t.Fatalf("failed reading version.json: %v", err)
	}
	var m struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
		SHA256      string `json:"sha256"`
		Signature   string `json:"signature"`
	}
	if err := json.Unmarshal(rawVer, &m); err != nil {
		t.Fatalf("invalid version.json: %v", err)
	}
	if err := VerifyUpdateManifestSignature(m.Version, m.DownloadURL, m.SHA256, m.Signature, releaseManifestPubKeyB64); err != nil {
		t.Fatalf("real version.json must verify against built-in releaseManifestPubKeyB64: %v", err)
	}
	if err := VerifyUpdateManifestSignature("9.9.9", m.DownloadURL, m.SHA256, m.Signature, releaseManifestPubKeyB64); err == nil {
		t.Fatal("tampered version must fail Ed25519 signature check")
	}
	if err := VerifyUpdateManifestSignature(m.Version, m.DownloadURL, strings.Repeat("0", 64), m.Signature, releaseManifestPubKeyB64); err == nil {
		t.Fatal("tampered sha256 must fail Ed25519 signature check")
	}

	// 3. Attacker setting LAVISTO_LICENSE_PUBKEY_B64 or LAVISTO_LICENSE_SECRET env vars MUST NOT be able to forge a license
	attackerPub, attackerPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey failed: %v", err)
	}
	forgedKey, err := GenerateEd25519LicenseKey("team", "ATTACKER1", "20991231", attackerPriv)
	if err != nil {
		t.Fatalf("GenerateEd25519LicenseKey failed: %v", err)
	}
	t.Setenv("LAVISTO_LICENSE_PUBKEY_B64", base64.StdEncoding.EncodeToString(attackerPub))
	t.Setenv("LAVISTO_LICENSE_SECRET", "forged-secret")
	if _, err := ParseAndValidateSubscriptionLicense(forgedKey); err == nil {
		t.Fatal("CRITICAL: attacker forged a paid Team license via environment variables")
	}

	// Static check: usage.go must never read LAVISTO_LICENSE_PUBKEY_B64 or LAVISTO_LICENSE_SECRET from env
	usageSrc, err := os.ReadFile("usage.go")
	if err != nil {
		t.Fatalf("failed reading usage.go: %v", err)
	}
	for _, forbidden := range []string{"LAVISTO_LICENSE_PUBKEY_B64", "LAVISTO_LICENSE_SECRET"} {
		if strings.Contains(string(usageSrc), forbidden) {
			t.Fatalf("CRITICAL: usage.go must not reference runtime env override %s", forbidden)
		}
	}
}
