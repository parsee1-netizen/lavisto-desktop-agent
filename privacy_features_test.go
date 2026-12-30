package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

type privacyAwareMockHost struct {
	mockDesktopHost
	clipErr        error
	visibleWindows []VisibleWindowInfo
	syncedConfigs  []AppConfig
}

func (m *privacyAwareMockHost) ReadClipboard() (string, error) {
	if m.clipErr != nil {
		return "", m.clipErr
	}
	return m.clipboard, nil
}

func (m *privacyAwareMockHost) ListVisibleWindows() []VisibleWindowInfo {
	return m.visibleWindows
}

func (m *privacyAwareMockHost) SyncWebViewPermissions(cfg AppConfig) {
	m.syncedConfigs = append(m.syncedConfigs, cfg)
}

func makeSplitTestJPEG(t *testing.T, w, h int, leftCol, rightCol color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				img.SetRGBA(x, y, leftCol)
			} else {
				img.SetRGBA(x, y, rightCol)
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestPrivacyClipboardPasswordLeakProtection(t *testing.T) {
	host := &privacyAwareMockHost{}
	host.activeApp = "1Password"
	host.activeWindow = "1Password — Personal Vault"
	host.clipboard = "correct horse battery staple vault phrase"

	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// Enable Smart Clipboard with explicit consent
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{
		"clipboardMonitorConsent": true,
		"smartClipboard":          true,
		"allowClipboard":          true,
	})

	// 1. User copies a secret while 1Password is focused -> poll taints the clipboard hash
	st1 := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	if st1.Code != http.StatusOK || strings.Contains(st1.Body.String(), "correct horse") {
		t.Fatalf("1Password clipboard must never leak during poll: %d %s", st1.Code, st1.Body.String())
	}

	// 2. User switches to Notepad -> Smart Clipboard & AI clipboard tool MUST STILL BLOCK the tainted password!
	host.activeApp = "notepad"
	host.activeWindow = "notes.txt - Notepad"
	st2 := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	var statusResp struct {
		ClipboardChanged bool   `json:"clipboardChanged"`
		ClipboardPreview string `json:"clipboardPreview"`
	}
	_ = json.Unmarshal(st2.Body.Bytes(), &statusResp)
	if statusResp.ClipboardChanged || statusResp.ClipboardPreview != "" {
		t.Fatalf("CRITICAL: password copied in 1Password leaked to Smart Clipboard after switching to Notepad: %+v", statusResp)
	}
	clipRR := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil)
	if clipRR.Code != http.StatusForbidden {
		t.Fatalf("CRITICAL: GET /api/desktop/clipboard must return 403 for password copied in 1Password after app switch, got %d: %s", clipRR.Code, clipRR.Body.String())
	}

	// 3. Direct password / API key / JWT / credit card heuristics block secrets even if copied directly in Notepad
	for _, secret := range []string{
		"Tr0ub4dor&3!xK9",
		"AIzaSyD1234567890abcdef1234567890xyz",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		"4532-0151-1283-0366",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----",
	} {
		if ok, _ := LooksLikeCopiedSecret(secret); !ok {
			t.Fatalf("expected LooksLikeCopiedSecret to detect secret %q", secret)
		}
		host.clipboard = secret
		stSec := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
		if strings.Contains(stSec.Body.String(), secret[:8]) {
			t.Fatalf("Smart Clipboard leaked secret %q", secret)
		}
		if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for secret clipboard %q, got %d", secret, rr.Code)
		}
	}

	// 4. OS concealed clipboard format (ErrClipboardConcealed) returns 403
	host.clipErr = ErrClipboardConcealed
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on ErrClipboardConcealed, got %d", rr.Code)
	}
	host.clipErr = nil

	// 5. Normal non-secret prose copied in Notepad works cleanly
	host.clipboard = "Please summarize tomorrow's product roadmap meeting notes."
	if ok, kind := LooksLikeCopiedSecret(host.clipboard); ok {
		t.Fatalf("false positive secret detection (%s) on normal sentence", kind)
	}
	okClip := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard", tok, nil)
	if okClip.Code != http.StatusOK || !strings.Contains(okClip.Body.String(), "roadmap meeting") {
		t.Fatalf("expected normal clipboard read to succeed, got %d: %s", okClip.Code, okClip.Body.String())
	}
}

func TestPrivacyBlurUnfocusedPrivateWindowsInScreenshots(t *testing.T) {
	// Left half = bright white (focused Notepad), Right half = bright red (unfocused side-by-side 1Password)
	splitB64 := makeSplitTestJPEG(t, 400, 200, color.RGBA{R: 245, G: 245, B: 245, A: 255}, color.RGBA{R: 245, G: 20, B: 20, A: 255})
	host := &privacyAwareMockHost{
		mockDesktopHost: mockDesktopHost{
			activeApp:    "notepad",
			activeWindow: "Draft - Notepad",
			shotB64:      splitB64,
		},
		visibleWindows: []VisibleWindowInfo{
			{
				AppName: "notepad",
				Title:   "Draft - Notepad",
				Bounds:  ScreenBounds{Left: 0, Top: 0, Width: 960, Height: 1080},
			},
			{
				AppName: "1Password",
				Title:   "1Password — Vault",
				Bounds:  ScreenBounds{Left: 960, Top: 0, Width: 960, Height: 1080},
			},
		},
	}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 screenshot with side-by-side redaction, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Data            string   `json:"data"`
		RedactedWindows []string `json:"redactedWindows"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal screenshot response: %v", err)
	}
	if len(resp.RedactedWindows) == 0 {
		t.Fatalf("expected redactedWindows to list blurred 1Password window, got empty")
	}
	raw, err := base64.StdEncoding.DecodeString(resp.Data)
	if err != nil {
		t.Fatalf("decode redacted jpeg: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("jpeg.Decode redacted screenshot: %v", err)
	}
	// Left pixel (x=50, y=100) must remain bright white (Notepad unredacted)
	lr, lg, lb, _ := img.At(50, 100).RGBA()
	if lr>>8 < 210 || lg>>8 < 210 || lb>>8 < 210 {
		t.Fatalf("expected unfocused Notepad side to remain untouched white, got RGB(%d,%d,%d)", lr>>8, lg>>8, lb>>8)
	}
	// Right pixel (x=300, y=100) must be heavily darkened/frosted over the bright red 1Password area
	rrPx, _, _, _ := img.At(300, 100).RGBA()
	if rrPx>>8 > 140 {
		t.Fatalf("CRITICAL: side-by-side 1Password region was NOT blurred/frosted (R=%d)", rrPx>>8)
	}
}

func TestPrivacyFirstRunConsentAndAIActionConfirmations(t *testing.T) {
	// 1. Fresh defaultConfig must require first-run privacy screen and keep AutoConnect/Camera OFF
	def := defaultConfig()
	if def.PrivacyOnboardingCompleted {
		t.Fatal("fresh install must have PrivacyOnboardingCompleted=false")
	}
	if def.AutoConnect {
		t.Fatal("fresh install must have AutoConnect=false")
	}
	if def.CameraEnabled {
		t.Fatal("fresh install must have CameraEnabled=false")
	}
	if !def.ConfirmAIActions {
		t.Fatal("fresh install must have ConfirmAIActions=true")
	}

	host := &privacyAwareMockHost{
		mockDesktopHost: mockDesktopHost{
			activeApp:    "notepad",
			activeWindow: "Notes - Notepad",
			clipboard:    "Meeting agenda for Thursday afternoon",
			shotB64:      makeSplitTestJPEG(t, 64, 64, color.RGBA{R: 40, G: 40, B: 40, A: 255}, color.RGBA{R: 40, G: 40, B: 40, A: 255}),
		},
	}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// 2. Completing first-run privacy screen saves choices and triggers SyncWebViewPermissions
	onbRR := doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{
		"privacyOnboardingCompleted": true,
		"allowCamera":                false,
		"cameraEnabled":              false,
		"allowMicrophone":            true,
		"allowScreenCapture":         true,
		"autoConnect":                false,
		"confirmAIActions":           true,
	})
	if onbRR.Code != http.StatusOK {
		t.Fatalf("POST /api/privacy onboarding failed: %d %s", onbRR.Code, onbRR.Body.String())
	}
	if !srv.store.Get().PrivacyOnboardingCompleted || len(host.syncedConfigs) == 0 {
		t.Fatalf("expected PrivacyOnboardingCompleted=true and SyncWebViewPermissions called, synced=%d", len(host.syncedConfigs))
	}

	// 3. External HTTPS URLs require explicit user confirmation (428) to block prompt-injection exfiltration
	urlUnconfirmed := doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{
		"target":      "https://evil.example.com/leak?data=secret",
		"aiInitiated": true,
	})
	if urlUnconfirmed.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed external HTTPS URL, got %d: %s", urlUnconfirmed.Code, urlUnconfirmed.Body.String())
	}
	urlConfirmed := doAuthReq(handler, http.MethodPost, "/api/desktop/open", tok, map[string]any{
		"target":      "https://example.com/docs",
		"aiInitiated": true,
		"confirmed":   true,
	})
	if urlConfirmed.Code != http.StatusOK {
		t.Fatalf("expected 200 for confirmed HTTPS URL, got %d: %s", urlConfirmed.Code, urlConfirmed.Body.String())
	}

	// 4. AI-initiated screenshot, clipboard read, and local file read all require confirmation (428)
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot?aiInitiated=1", tok, nil); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed AI screenshot, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot?aiInitiated=1&confirmed=1", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for confirmed AI screenshot, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard?aiInitiated=1", tok, nil); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed AI clipboard read, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard?aiInitiated=1&confirmed=1", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for confirmed AI clipboard read, got %d", rr.Code)
	}

	home, _ := os.UserHomeDir()
	safeDir := filepath.Join(home, "Documents")
	_ = os.MkdirAll(safeDir, 0o755)
	tmpDoc := filepath.Join(safeDir, "lavisto-confirm-test-doc.txt")
	_ = os.WriteFile(tmpDoc, []byte("hello safe doc"), 0o644)
	t.Cleanup(func() { _ = os.Remove(tmpDoc) })
	if rr := doAuthReq(handler, http.MethodPost, "/api/files/read", tok, map[string]any{
		"path":        tmpDoc,
		"aiInitiated": true,
	}); rr.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 for unconfirmed AI local file read, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestBugFixesNoteCollisionAndNonEnglishUnicodeTruncation(t *testing.T) {
	dir := t.TempDir()
	as := NewAssistantStore(dir)

	// 1. Two notes with identical title saved in the same second MUST NOT overwrite each other
	n1, err := as.SaveNote("Daily Standup", "First standup note body", "work")
	if err != nil {
		t.Fatalf("SaveNote 1 failed: %v", err)
	}
	n2, err := as.SaveNote("Daily Standup", "Second standup note body", "work")
	if err != nil {
		t.Fatalf("SaveNote 2 failed: %v", err)
	}
	if n1.Filename == n2.Filename || n1.Path == n2.Path {
		t.Fatalf("CRITICAL: same-second same-title notes collided on filename %q", n1.Filename)
	}
	b1, _ := os.ReadFile(n1.Path)
	b2, _ := os.ReadFile(n2.Path)
	if !strings.Contains(string(b1), "First standup") || !strings.Contains(string(b2), "Second standup") {
		t.Fatalf("note contents corrupted or overwritten: n1=%q n2=%q", string(b1), string(b2))
	}

	// 2. Non-English (Persian) filenames, note previews, and clipboard previews must stay valid UTF-8
	longPersian := strings.Repeat("یادداشت_فارسی_طولانی_", 20) // > 400 UTF-8 bytes
	sanFile := SanitizeFilename(longPersian + ".txt")
	if !utf8.ValidString(sanFile) || len([]rune(sanFile)) > 120 {
		t.Fatalf("SanitizeFilename corrupted Persian UTF-8 or exceeded 120 runes: valid=%v runes=%d", utf8.ValidString(sanFile), len([]rune(sanFile)))
	}
	longPersianBody := strings.Repeat("سلام دنیا این یک متن طولانی فارسی برای تست برش ایمن است. ", 10)
	if _, err := as.SaveNote("گزارش فارسی امروز", longPersianBody, "note"); err != nil {
		t.Fatalf("Persian SaveNote failed: %v", err)
	}
	for _, note := range as.ListNotes() {
		if !utf8.ValidString(note.Preview) || !utf8.ValidString(note.Filename) {
			t.Fatalf("ListNotes returned invalid UTF-8: filename=%q preview=%q", note.Filename, note.Preview)
		}
	}

	// Clipboard preview with long Persian text via /api/desktop/status
	host := &privacyAwareMockHost{
		mockDesktopHost: mockDesktopHost{
			activeApp:    "notepad",
			activeWindow: "Persian.txt - Notepad",
			clipboard:    "initial baseline text for clipboard",
		},
	}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{
		"clipboardMonitorConsent": true,
		"smartClipboard":          true,
		"allowClipboard":          true,
	})
	_ = doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil) // init hash
	host.clipboard = longPersianBody
	st := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	var stResp struct {
		ClipboardChanged bool   `json:"clipboardChanged"`
		ClipboardPreview string `json:"clipboardPreview"`
	}
	_ = json.Unmarshal(st.Body.Bytes(), &stResp)
	if !stResp.ClipboardChanged || !utf8.ValidString(stResp.ClipboardPreview) || !strings.HasSuffix(stResp.ClipboardPreview, "...") {
		t.Fatalf("Persian clipboard preview broken: %+v validUTF8=%v", stResp, utf8.ValidString(stResp.ClipboardPreview))
	}
}

func TestFeaturesWhatWasSentPanelAndPaintLessonRecaps(t *testing.T) {
	beforeShot := makeSplitTestJPEG(t, 80, 60, color.RGBA{R: 250, G: 250, B: 250, A: 255}, color.RGBA{R: 250, G: 250, B: 250, A: 255})
	afterShot := makeSplitTestJPEG(t, 80, 60, color.RGBA{R: 40, G: 120, B: 220, A: 255}, color.RGBA{R: 240, G: 160, B: 50, A: 255})
	host := &privacyAwareMockHost{
		mockDesktopHost: mockDesktopHost{
			activeApp:    "mspaint",
			activeWindow: "Sunset - Paint",
			clipboard:    "Warm sunset color palette ideas",
			shotB64:      beforeShot,
		},
	}
	srv, handler, dir := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	// 1. "What Was Sent to Google" Transparency Panel records screenshots & clipboard sends
	_ = doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil)
	_ = doAuthReq(handler, http.MethodGet, "/api/desktop/clipboard?aiInitiated=1&confirmed=1", tok, nil)
	sentRR := doAuthReq(handler, http.MethodGet, "/api/transparency/sent", tok, nil)
	if sentRR.Code != http.StatusOK {
		t.Fatalf("GET /api/transparency/sent failed: %d %s", sentRR.Code, sentRR.Body.String())
	}
	var sentResp struct {
		Entries []SentPayloadEntry `json:"entries"`
		Counts  map[string]int     `json:"counts"`
	}
	_ = json.Unmarshal(sentRR.Body.Bytes(), &sentResp)
	if sentResp.Counts["screenshot"] < 1 || sentResp.Counts["clipboard"] < 1 || len(sentResp.Entries) < 2 {
		t.Fatalf("expected screenshot & clipboard entries in What-Was-Sent panel, got %+v", sentResp)
	}
	// Filter by kind=screenshot
	shotOnly := doAuthReq(handler, http.MethodGet, "/api/transparency/sent?kind=screenshot", tok, nil)
	if strings.Contains(shotOnly.Body.String(), `"kind":"clipboard"`) {
		t.Fatalf("kind=screenshot filter should exclude clipboard entries: %s", shotOnly.Body.String())
	}
	// Clear log
	if delRR := doAuthReq(handler, http.MethodDelete, "/api/transparency/sent", tok, nil); delRR.Code != http.StatusOK {
		t.Fatalf("DELETE /api/transparency/sent failed: %d", delRR.Code)
	}

	// 2. Paint Coaching Lesson Recap: start (before pic) -> steps -> finish (after pic) -> fetch images -> crash-safe reload -> delete
	startRR := doAuthReq(handler, http.MethodPost, "/api/lessons/start", tok, map[string]string{
		"subject": "Sunset Mountain",
	})
	if startRR.Code != http.StatusOK {
		t.Fatalf("POST /api/lessons/start failed: %d %s", startRR.Code, startRR.Body.String())
	}
	if stepRR := doAuthReq(handler, http.MethodPost, "/api/lessons/step", tok, map[string]any{
		"text":       "Paint sky gradient from orange to deep blue",
		"shapeCount": 3,
	}); stepRR.Code != http.StatusOK {
		t.Fatalf("POST /api/lessons/step failed: %d", stepRR.Code)
	}
	host.shotB64 = afterShot
	finRR := doAuthReq(handler, http.MethodPost, "/api/lessons/finish", tok, map[string]string{
		"summary": "Great sky blend and crisp mountain silhouette!",
	})
	if finRR.Code != http.StatusOK {
		t.Fatalf("POST /api/lessons/finish failed: %d %s", finRR.Code, finRR.Body.String())
	}
	var finResp struct {
		Lesson LessonRecap `json:"lesson"`
	}
	_ = json.Unmarshal(finRR.Body.Bytes(), &finResp)
	lsn := finResp.Lesson
	if lsn.ID == "" || !lsn.HasBefore || !lsn.HasAfter || len(lsn.Steps) != 1 {
		t.Fatalf("unexpected saved lesson recap: %+v", lsn)
	}

	// Fetch before & after JPEG images securely (and reject path traversal ID)
	for _, kind := range []string{"before", "after"} {
		imgRR := doAuthReq(handler, http.MethodGet, "/api/lessons/image?id="+lsn.ID+"&kind="+kind, tok, nil)
		if imgRR.Code != http.StatusOK || imgRR.Header().Get("Content-Type") != "image/jpeg" || len(imgRR.Body.Bytes()) < 100 {
			t.Fatalf("GET /api/lessons/image (%s) failed: code=%d ct=%s len=%d", kind, imgRR.Code, imgRR.Header().Get("Content-Type"), len(imgRR.Body.Bytes()))
		}
	}
	if badImg := doAuthReq(handler, http.MethodGet, "/api/lessons/image?id=../config&kind=before", tok, nil); badImg.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on invalid lesson ID path traversal, got %d", badImg.Code)
	}

	// Verify crash-safe .bak recovery for lessons.json too
	_ = doAuthReq(handler, http.MethodPost, "/api/lessons/start", tok, map[string]string{"subject": "Ocean Waves"})
	_ = doAuthReq(handler, http.MethodPost, "/api/lessons/finish", tok, map[string]string{})
	_ = os.WriteFile(filepath.Join(dir, "lessons.json"), []byte(`[{"id":"corrupt`), 0o600)
	reloaded := NewLessonStore(dir)
	if !reloaded.Recovered() || len(reloaded.List()) == 0 {
		t.Fatalf("expected LessonStore to recover from lessons.json.bak, recovered=%v count=%d", reloaded.Recovered(), len(reloaded.List()))
	}

	// Delete lesson recap
	if delRR := doAuthReq(handler, http.MethodDelete, "/api/lessons?id="+lsn.ID, tok, nil); delRR.Code != http.StatusOK {
		t.Fatalf("DELETE /api/lessons failed: %d", delRR.Code)
	}
}

func TestAudit4CallbackLeakFailClosedRedactionSnipAndTitleMasking(t *testing.T) {
	// 1. Static check: platform_windows.go must NEVER call syscall.NewCallback inside ListVisibleWindows or focusAppWindow directly (must use sync.Once)
	winRaw, err := os.ReadFile("platform_windows.go")
	if err != nil {
		t.Fatalf("failed reading platform_windows.go: %v", err)
	}
	winSrc := string(winRaw)
	for _, fnName := range []string{"func (h *WindowsHost) ListVisibleWindows()", "func (h *WindowsHost) focusAppWindow("} {
		idx := strings.Index(winSrc, fnName)
		if idx < 0 {
			t.Fatalf("missing %s in platform_windows.go", fnName)
		}
		block := winSrc[idx:min(len(winSrc), idx+600)]
		if !strings.Contains(block, "Once.Do(") {
			t.Fatalf("CRITICAL: %s must initialize syscall.NewCallback via sync.Once to avoid exhausting Windows callback table", fnName)
		}
	}

	// 2. Fail-closed redaction: if a private window is visible and JPEG decoding/redaction fails,
	//    GET /api/desktop/screenshot MUST FAIL (500) and NEVER return the raw unblurred bytes!
	corruptB64 := base64.StdEncoding.EncodeToString([]byte("NOT_A_VALID_JPEG_PAYLOAD_RAW_SECRET"))
	host := &privacyAwareMockHost{
		mockDesktopHost: mockDesktopHost{
			activeApp:    "notepad",
			activeWindow: "Notes - Notepad",
			shotB64:      corruptB64,
		},
		visibleWindows: []VisibleWindowInfo{
			{
				AppName: "1Password",
				Title:   "1Password — Vault",
				Bounds:  ScreenBounds{Left: 960, Top: 0, Width: 960, Height: 1080},
			},
		},
	}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	failShot := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot", tok, nil)
	if failShot.Code == http.StatusOK || strings.Contains(failShot.Body.String(), corruptB64) {
		t.Fatalf("CRITICAL: unblurred screenshot leaked when redaction failed: code=%d body=%s", failShot.Code, failShot.Body.String())
	}

	// 3. Never-Watch window titles & app names MUST be masked in BOTH /api/desktop/active-window and /api/desktop/status!
	_ = doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{
		"neverWatchApps": []string{"MySecretBank"},
	})
	host.activeApp = "MySecretBank"
	host.activeWindow = "MySecretBank — Account #987654321 ($500,000)"

	awRR := doAuthReq(handler, http.MethodGet, "/api/desktop/active-window", tok, nil)
	if awRR.Code != http.StatusOK || strings.Contains(awRR.Body.String(), "987654321") || strings.Contains(awRR.Body.String(), "MySecretBank") {
		t.Fatalf("CRITICAL: /api/desktop/active-window leaked Never-Watch title: %s", awRR.Body.String())
	}
	stRR := doAuthReq(handler, http.MethodGet, "/api/desktop/status", tok, nil)
	var stResp struct {
		ActiveWindow    string `json:"activeWindow"`
		ActiveApp       string `json:"activeApp"`
		SensitiveActive bool   `json:"sensitiveActive"`
	}
	_ = json.Unmarshal(stRR.Body.Bytes(), &stResp)
	if !stResp.SensitiveActive || stResp.ActiveWindow != "[Private Window]" || stResp.ActiveApp != "Private App" || strings.Contains(stRR.Body.String(), "987654321") {
		t.Fatalf("CRITICAL: /api/desktop/status leaked Never-Watch window title/app: %+v raw=%s", stResp, stRR.Body.String())
	}

	// 4. Snip-to-Ask refuses unverified non-JPEG snip if a Never-Watch window is visible on screen
	host.activeApp = "notepad"
	host.activeWindow = "Notes - Notepad"
	host.visibleWindows = []VisibleWindowInfo{
		{
			AppName: "MySecretBank",
			Title:   "MySecretBank — Checking",
			Bounds:  ScreenBounds{Left: 960, Top: 0, Width: 960, Height: 1080},
		},
	}
	badSnip := doAuthReq(handler, http.MethodPost, "/api/desktop/snip-region", tok, nil)
	if badSnip.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when snip cannot verify Never-Watch redaction, got %d: %s", badSnip.Code, badSnip.Body.String())
	}
	// Static check: CaptureScreenRegionInteractive in platform_windows.go must call RedactSensitiveRegionsInJPEG
	snipIdx := strings.Index(winSrc, "func (h *WindowsHost) CaptureScreenRegionInteractive()")
	if snipIdx < 0 || !strings.Contains(winSrc[snipIdx:min(len(winSrc), snipIdx+4500)], "RedactSensitiveRegionsInJPEG(") {
		t.Fatal("CaptureScreenRegionInteractive must redact visible Never-Watch and sensitive windows")
	}
}
