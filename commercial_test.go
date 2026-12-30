package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setTestLicenseVerifyPubKey(t *testing.T, pubB64 string) {
	t.Helper()
	prev := licenseVerifyPubKeyB64
	licenseVerifyPubKeyB64 = pubB64
	t.Cleanup(func() {
		licenseVerifyPubKeyB64 = prev
	})
}

func setupTestEd25519LicenseKeypair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey failed: %v", err)
	}
	setTestLicenseVerifyPubKey(t, base64.StdEncoding.EncodeToString(pub))
	return pub, priv
}

func TestStage6LicenseValidationAndMasking(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	// 0a. Runtime env vars MUST NOT allow forging a license key against the pinned key or empty key
	attackerPub, attackerPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey failed: %v", err)
	}
	forgedTeamKey, err := GenerateEd25519LicenseKey("team", "FORGED123", "", attackerPriv)
	if err != nil {
		t.Fatalf("GenerateEd25519LicenseKey failed: %v", err)
	}
	t.Setenv("LAVISTO_LICENSE_PUBKEY_B64", base64.StdEncoding.EncodeToString(attackerPub))
	t.Setenv("LAVISTO_LICENSE_SECRET", "attacker-secret")
	if _, err := parseAndValidateSubscriptionLicenseAt(forgedTeamKey, now); err == nil {
		t.Fatal("CRITICAL: attacker forged a Team license by overriding LAVISTO_LICENSE_PUBKEY_B64 env var")
	}

	// 0b. Fail-closed when compile-time key is empty (even if env vars are set!)
	setTestLicenseVerifyPubKey(t, "")
	if _, err := parseAndValidateSubscriptionLicenseAt(forgedTeamKey, now); err == nil {
		t.Fatal("expected license verification to fail closed when compile-time public key is empty")
	}

	_, priv := setupTestEd25519LicenseKeypair(t)

	// 1. Valid 4-part Ed25519-signed license key
	key4, err := GenerateEd25519LicenseKey("pro", "ACC998811", "", priv)
	if err != nil {
		t.Fatalf("GenerateEd25519LicenseKey failed: %v", err)
	}
	parsed, err := parseAndValidateSubscriptionLicenseAt(key4, now)
	if err != nil {
		t.Fatalf("expected valid 4-part Ed25519 license key, got error: %v", err)
	}
	if parsed.Tier != "pro" || parsed.AccountID != "ACC998811" || parsed.ExpiresAt != "" {
		t.Fatalf("unexpected parsed license: %+v", parsed)
	}

	// 2. Valid 5-part Ed25519-signed license key with future expiration
	key5Future, err := GenerateEd25519LicenseKey("team", "ORG445566", "20271231", priv)
	if err != nil {
		t.Fatalf("GenerateEd25519LicenseKey (expiry) failed: %v", err)
	}
	parsed5, err := parseAndValidateSubscriptionLicenseAt(key5Future, now)
	if err != nil {
		t.Fatalf("expected valid 5-part Ed25519 license key, got error: %v", err)
	}
	if parsed5.Tier != "team" || parsed5.AccountID != "ORG445566" || parsed5.ExpiresAt != "2027-12-31" {
		t.Fatalf("unexpected parsed 5-part license: %+v", parsed5)
	}

	// 3. Key signed with a DIFFERENT private key must be rejected
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	forgedKey, _ := GenerateEd25519LicenseKey("team", "ORG445566", "", otherPriv)
	if _, err := parseAndValidateSubscriptionLicenseAt(forgedKey, now); err == nil {
		t.Fatal("expected key signed by wrong private key to be rejected")
	}

	// 4. Expired 5-part key must be rejected
	key5Expired, _ := GenerateEd25519LicenseKey("pro", "ACC123456", "20250101", priv)
	if _, err := parseAndValidateSubscriptionLicenseAt(key5Expired, now); err == nil {
		t.Fatal("expected expired license key to be rejected")
	}

	// 5. Malformed signature / account ID must be rejected
	if _, err := parseAndValidateSubscriptionLicenseAt("LAVISTO-PRO-ACC998811-DEADBEEF", now); err == nil {
		t.Fatal("expected forged short signature to be rejected")
	}
	if _, err := parseAndValidateSubscriptionLicenseAt("LAVISTO-PRO-BAD$ACCT-12345678", now); err == nil {
		t.Fatal("expected invalid account ID characters to be rejected")
	}

	// 6. Masking never leaks full account token or signature
	masked := MaskLicenseKey(key4)
	if strings.Contains(masked, "ACC998811") || strings.Contains(masked, strings.Split(key4, "-")[3]) {
		t.Fatalf("masked key leaked sensitive parts: %s", masked)
	}
	if !strings.HasPrefix(masked, "LAVISTO-PRO-") || !strings.HasSuffix(masked, "11-••••") {
		t.Fatalf("unexpected masked license format: %s", masked)
	}

	// 7. Email validation
	if err := ValidateEmailAddress(""); err != nil {
		t.Fatalf("empty optional email should be allowed: %v", err)
	}
	if err := ValidateEmailAddress("founder@lavisto.example"); err != nil {
		t.Fatalf("valid email rejected: %v", err)
	}
	for _, bad := range []string{"not-an-email", "a@b", "bad email@example.com", "a@b@c.com", "user@domain.com\r\nBcc:evil@x.com"} {
		if err := ValidateEmailAddress(bad); err == nil {
			t.Fatalf("expected invalid email %q to be rejected", bad)
		}
	}

	// 8. Expired saved license downgrades effective entitlements to free caps
	expiredPlan := resolvePlanEntitlementsAt(AppConfig{
		PlanTier:         "pro",
		LicenseExpiresAt: "2025-06-01",
	}, now)
	if expiredPlan.Status != "expired" || expiredPlan.MonthlyLiveMinCap != 120 || expiredPlan.MonthlyArtCap != 20 {
		t.Fatalf("expected expired pro license to enforce free caps, got %+v", expiredPlan)
	}
}

func TestStage6QuotaEnforcementAndUnlimitedPlans(t *testing.T) {
	_, priv := setupTestEd25519LicenseKeypair(t)
	srv, handler, _ := newTestServer(t, nil)
	tok := srv.SessionToken()

	// Seed an API key and activate a Free-tier license
	if err := srv.store.Update(func(c *AppConfig) {
		c.APIKey = "AIzaSyStage6QuotaTestKey1234567890"
	}); err != nil {
		t.Fatalf("store update failed: %v", err)
	}
	freeKey, _ := GenerateEd25519LicenseKey("free", "FREE12345", "", priv)
	actRR := doAuthReq(handler, http.MethodPost, "/api/subscription/activate", tok, map[string]string{
		"licenseKey": freeKey,
		"email":      "freeuser@lavisto.example",
	})
	if actRR.Code != http.StatusOK {
		t.Fatalf("expected 200 activating free license, got %d: %s", actRR.Code, actRR.Body.String())
	}

	// Consume 120 minutes of live usage (exact Free monthly cap)
	srv.usage.RecordEvent("live_minutes", 120)
	liveRR := doAuthReq(handler, http.MethodPost, "/api/live/session", tok, nil)
	if liveRR.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 when free monthly live cap is reached, got %d: %s", liveRR.Code, liveRR.Body.String())
	}
	var liveErr struct {
		Error         string      `json:"error"`
		QuotaExceeded bool        `json:"quotaExceeded"`
		Quota         QuotaStatus `json:"quota"`
	}
	_ = json.Unmarshal(liveRR.Body.Bytes(), &liveErr)
	if !liveErr.QuotaExceeded || !liveErr.Quota.LiveExceeded || liveErr.Quota.LiveMinutesCap != 120 {
		t.Fatalf("unexpected live quota response: %+v", liveErr)
	}

	// Consume 20 art generations (exact Free monthly art cap)
	for i := 0; i < 20; i++ {
		srv.usage.RecordEvent("art_generate", 0)
	}
	artRR := doAuthReq(handler, http.MethodPost, "/api/image/generate", tok, map[string]any{
		"prompt": "sunflower still life",
	})
	if artRR.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 when free monthly art cap is reached, got %d: %s", artRR.Code, artRR.Body.String())
	}

	// Heartbeat returns live quota status
	hbRR := doAuthReq(handler, http.MethodPost, "/api/usage/heartbeat", tok, map[string]any{"minutes": 1})
	if hbRR.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d", hbRR.Code)
	}
	var hbResp struct {
		OK    bool        `json:"ok"`
		Quota QuotaStatus `json:"quota"`
	}
	_ = json.Unmarshal(hbRR.Body.Bytes(), &hbResp)
	if !hbResp.Quota.LiveExceeded {
		t.Fatalf("expected heartbeat quota.liveExceeded=true, got %+v", hbResp.Quota)
	}

	// Upgrade to Team tier -> caps become unlimited (0)
	teamKey, _ := GenerateEd25519LicenseKey("team", "TEAM889900", "", priv)
	teamRR := doAuthReq(handler, http.MethodPost, "/api/subscription/activate", tok, map[string]string{
		"licenseKey": teamKey,
	})
	if teamRR.Code != http.StatusOK {
		t.Fatalf("team activation failed: %d: %s", teamRR.Code, teamRR.Body.String())
	}
	if q, err := srv.usage.CheckQuota(srv.store.Get(), "live_session"); err != nil || q.LiveExceeded {
		t.Fatalf("team tier should be unlimited, got q=%+v err=%v", q, err)
	}
	if q, err := srv.usage.CheckQuota(srv.store.Get(), "art_generate"); err != nil || q.ArtExceeded {
		t.Fatalf("team art quota should be unlimited, got q=%+v err=%v", q, err)
	}

	// Reset back to BYOK -> also unlimited
	resetRR := doAuthReq(handler, http.MethodPost, "/api/subscription/reset", tok, nil)
	if resetRR.Code != http.StatusOK {
		t.Fatalf("reset failed: %d", resetRR.Code)
	}
	if q, err := srv.usage.CheckQuota(srv.store.Get(), "live_session"); err != nil || q.LiveMinutesRemaining != -1 {
		t.Fatalf("BYOK should be unlimited (-1 remaining), got q=%+v err=%v", q, err)
	}
}

func TestStage6AccountSubscriptionAndAnalytics(t *testing.T) {
	_, priv := setupTestEd25519LicenseKeypair(t)
	srv, handler, dir := newTestServer(t, nil)
	tok := srv.SessionToken()

	// Update account profile via POST /api/account
	badEmailRR := doAuthReq(handler, http.MethodPost, "/api/account", tok, map[string]string{
		"email": "invalid-email",
	})
	if badEmailRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid email, got %d", badEmailRR.Code)
	}

	updRR := doAuthReq(handler, http.MethodPost, "/api/account", tok, map[string]string{
		"email":         "owner@lavisto.example",
		"updateChannel": "beta",
	})
	if updRR.Code != http.StatusOK {
		t.Fatalf("expected 200 updating account profile, got %d: %s", updRR.Code, updRR.Body.String())
	}

	// Activate Ed25519-signed Pro license with future expiry
	futureExp := time.Now().AddDate(1, 0, 0).Format("20060102")
	proKey, _ := GenerateEd25519LicenseKey("pro", "ACCT778899", futureExp, priv)
	actRR := doAuthReq(handler, http.MethodPost, "/api/subscription/activate", tok, map[string]string{
		"licenseKey": proKey,
		"email":      "pro@lavisto.example",
	})
	if actRR.Code != http.StatusOK {
		t.Fatalf("expected 200 activating pro key, got %d: %s", actRR.Code, actRR.Body.String())
	}
	if strings.Contains(actRR.Body.String(), proKey) {
		t.Fatal("CRITICAL: raw license key leaked in activation HTTP response")
	}

	// GET /api/account must expose masked key & metadata, never raw key
	acctRR := doAuthReq(handler, http.MethodGet, "/api/account", tok, nil)
	if acctRR.Code != http.StatusOK {
		t.Fatalf("GET /api/account failed: %d", acctRR.Code)
	}
	if strings.Contains(acctRR.Body.String(), proKey) {
		t.Fatal("CRITICAL: raw license key leaked in GET /api/account")
	}
	var acctResp struct {
		OK      bool             `json:"ok"`
		Account AccountProfile   `json:"account"`
		Plan    PlanEntitlements `json:"plan"`
		Quota   QuotaStatus      `json:"quota"`
	}
	if err := json.Unmarshal(acctRR.Body.Bytes(), &acctResp); err != nil {
		t.Fatalf("failed decoding /api/account: %v", err)
	}
	if acctResp.Account.AccountID != "ACCT778899" || acctResp.Account.Email != "pro@lavisto.example" || acctResp.Account.UpdateChannel != "beta" || acctResp.Account.MaskedLicenseKey == "" {
		t.Fatalf("unexpected account profile: %+v", acctResp.Account)
	}

	// Audit log and config.json must never contain the raw license key
	if rawAudit, err := os.ReadFile(filepath.Join(dir, "audit.json")); err == nil {
		if strings.Contains(string(rawAudit), proKey) {
			t.Fatal("CRITICAL: raw license key leaked in audit.json")
		}
	}
	if rawCfg, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
		if strings.Contains(string(rawCfg), proKey) {
			t.Fatal("CRITICAL: raw license key leaked in config.json")
		}
	}

	// Record analytics events including workflow replays and check snapshot + CSV
	srv.usage.RecordEvent("live_session", 0)
	srv.usage.RecordEvent("live_session", 0)
	srv.usage.RecordEvent("live_minutes", 15)
	srv.usage.RecordEvent("workflow_replay", 0)

	// Verify usage.json exists with 0600 permissions (atomic write)
	st, err := os.Stat(filepath.Join(dir, "usage.json"))
	if err != nil {
		t.Fatalf("expected usage.json on disk: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("expected usage.json mode 0600, got %o", st.Mode().Perm())
	}

	uRR := doAuthReq(handler, http.MethodGet, "/api/usage", tok, nil)
	if uRR.Code != http.StatusOK {
		t.Fatalf("/api/usage failed: %d", uRR.Code)
	}
	var usageResp struct {
		OK    bool          `json:"ok"`
		Usage UsageSnapshot `json:"usage"`
	}
	_ = json.Unmarshal(uRR.Body.Bytes(), &usageResp)
	if usageResp.Usage.ActiveDaysLast30 < 1 {
		t.Fatalf("expected activeDaysLast30 >= 1, got %d", usageResp.Usage.ActiveDaysLast30)
	}
	if usageResp.Usage.AvgSessionMinutes != 7.5 {
		t.Fatalf("expected avgSessionMinutes=7.5, got %v", usageResp.Usage.AvgSessionMinutes)
	}
	if usageResp.Usage.Today.WorkflowReplays != 1 || usageResp.Usage.Quota.LiveMinutesCap != 1500 {
		t.Fatalf("unexpected usage snapshot: today=%+v quota=%+v", usageResp.Usage.Today, usageResp.Usage.Quota)
	}

	csvRR := doAuthReq(handler, http.MethodGet, "/api/usage/export?format=csv", tok, nil)
	if csvRR.Code != http.StatusOK || !strings.Contains(csvRR.Body.String(), "workflow_replays") {
		t.Fatalf("expected workflow_replays in CSV export, got %d: %s", csvRR.Code, csvRR.Body.String())
	}
}

func TestStage6VerifiedUpdateFlow(t *testing.T) {
	srv, handler, _ := newTestServer(t, nil)
	tok := srv.SessionToken()

	installerBytes := []byte("MSI-STAGE6-SIGNED-PAYLOAD-BINARY-0123456789")
	sum := sha256.Sum256(installerBytes)
	validSHA := hex.EncodeToString(sum[:])

	updPub, updPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("failed generating update keypair: %v", err)
	}

	var mockUpdateServer *httptest.Server
	var validSigB64 string
	mockUpdateServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version":     "9.9.0",
				"downloadUrl": mockUpdateServer.URL + "/Lavisto-Agent-Setup.msi",
				"sha256":      validSHA,
				"signature":   validSigB64,
				"notes":       "Stage 6 Commercial Readiness test release",
			})
		case "/Lavisto-Agent-Setup.msi":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(installerBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockUpdateServer.Close()

	dlURL := mockUpdateServer.URL + "/Lavisto-Agent-Setup.msi"
	validSigB64 = base64.StdEncoding.EncodeToString(ed25519.Sign(updPriv, []byte("9.9.0|"+dlURL+"|"+validSHA)))

	dlDir := t.TempDir()
	srv.updateVersionURL = mockUpdateServer.URL + "/version.json"
	srv.updateDownloadsDir = dlDir
	srv.updateURLValidator = func(raw string) bool {
		return strings.HasPrefix(raw, mockUpdateServer.URL+"/")
	}

	// 0. When releaseManifestPubKeyB64 is UNSET, update check & download MUST FAIL CLOSED!
	prevReleasePub := releaseManifestPubKeyB64
	releaseManifestPubKeyB64 = ""
	t.Cleanup(func() {
		releaseManifestPubKeyB64 = prevReleasePub
	})
	unconfiguredChk := doAuthReq(handler, http.MethodGet, "/api/update/check", tok, nil)
	var uncfg struct {
		UpdateAvailable bool `json:"updateAvailable"`
		SignatureValid  bool `json:"signatureValid"`
	}
	_ = json.Unmarshal(unconfiguredChk.Body.Bytes(), &uncfg)
	if uncfg.UpdateAvailable || uncfg.SignatureValid {
		t.Fatalf("update check must fail closed when no release public key is configured, got %+v", uncfg)
	}
	unconfiguredDL := doAuthReq(handler, http.MethodPost, "/api/update/verify-download", tok, map[string]string{
		"downloadUrl": dlURL,
		"sha256":      validSHA,
		"signature":   validSigB64,
		"version":     "9.9.0",
	})
	if unconfiguredDL.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when release public key is unconfigured, got %d: %s", unconfiguredDL.Code, unconfiguredDL.Body.String())
	}
	releaseManifestPubKeyB64 = prevReleasePub

	// Configure test Ed25519 release public key
	srv.releaseManifestPubKeyB64 = base64.StdEncoding.EncodeToString(updPub)

	// 1. /api/update/check reports newer version + valid Ed25519 signature + SHA-256 requirement
	chkRR := doAuthReq(handler, http.MethodGet, "/api/update/check", tok, nil)
	if chkRR.Code != http.StatusOK {
		t.Fatalf("/api/update/check failed: %d", chkRR.Code)
	}
	var chk struct {
		UpdateAvailable   bool   `json:"updateAvailable"`
		LatestVersion     string `json:"latestVersion"`
		SHA256            string `json:"sha256"`
		Signature         string `json:"signature"`
		SignatureValid    bool   `json:"signatureValid"`
		SHA256Required    bool   `json:"sha256Required"`
		ManifestReachable bool   `json:"manifestReachable"`
		Channel           string `json:"channel"`
	}
	_ = json.Unmarshal(chkRR.Body.Bytes(), &chk)
	if !chk.UpdateAvailable || !chk.SignatureValid || chk.LatestVersion != "9.9.0" || chk.SHA256 != validSHA || chk.Signature != validSigB64 || !chk.SHA256Required || !chk.ManifestReachable || chk.Channel != "stable" {
		t.Fatalf("unexpected update check response: %+v", chk)
	}

	// 2. Missing SHA-256 must be rejected (400) — never allow unverified downloads
	noSHARR := doAuthReq(handler, http.MethodPost, "/api/update/verify-download", tok, map[string]string{
		"downloadUrl": dlURL,
		"signature":   validSigB64,
		"version":     "9.9.0",
	})
	if noSHARR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when sha256 is omitted, got %d: %s", noSHARR.Code, noSHARR.Body.String())
	}

	// 3. Missing or forged Ed25519 signature must be rejected (403)
	badSigRR := doAuthReq(handler, http.MethodPost, "/api/update/verify-download", tok, map[string]string{
		"downloadUrl": dlURL,
		"sha256":      validSHA,
		"signature":   base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize)),
		"version":     "9.9.0",
	})
	if badSigRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on forged Ed25519 signature, got %d: %s", badSigRR.Code, badSigRR.Body.String())
	}

	// 4. Untrusted domain must be rejected (403)
	evilURLRR := doAuthReq(handler, http.MethodPost, "/api/update/verify-download", tok, map[string]string{
		"downloadUrl": "https://evil.example.com/malware.msi",
		"sha256":      validSHA,
		"signature":   validSigB64,
		"version":     "9.9.0",
	})
	if evilURLRR.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on untrusted update URL, got %d: %s", evilURLRR.Code, evilURLRR.Body.String())
	}

	// 5. Tampered payload (SHA-256 mismatch even with a signed wrong hash) must fail (502) and NOT write to disk
	wrongSHA := strings.Repeat("a", 64)
	signedWrongHash := base64.StdEncoding.EncodeToString(ed25519.Sign(updPriv, []byte("9.9.0|"+dlURL+"|"+wrongSHA)))
	tamperRR := doAuthReq(handler, http.MethodPost, "/api/update/verify-download", tok, map[string]string{
		"downloadUrl": dlURL,
		"sha256":      wrongSHA,
		"signature":   signedWrongHash,
		"version":     "9.9.0",
	})
	if tamperRR.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on SHA-256 mismatch, got %d: %s", tamperRR.Code, tamperRR.Body.String())
	}
	entries, _ := os.ReadDir(dlDir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 files written on SHA-256 mismatch, found %d", len(entries))
	}

	// 6. Valid Ed25519 signature + valid SHA-256 downloads, verifies, and atomically writes the MSI file
	okRR := doAuthReq(handler, http.MethodPost, "/api/update/verify-download", tok, map[string]string{
		"downloadUrl": dlURL,
		"sha256":      validSHA,
		"signature":   validSigB64,
		"version":     "9.9.0",
	})
	if okRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on verified update download, got %d: %s", okRR.Code, okRR.Body.String())
	}
	var dlResp struct {
		OK        bool   `json:"ok"`
		Path      string `json:"path"`
		SHA256    string `json:"sha256"`
		Verified  bool   `json:"verified"`
		SizeBytes int    `json:"sizeBytes"`
	}
	_ = json.Unmarshal(okRR.Body.Bytes(), &dlResp)
	if !dlResp.OK || !dlResp.Verified || dlResp.SHA256 != validSHA || dlResp.SizeBytes != len(installerBytes) {
		t.Fatalf("unexpected verified download response: %+v", dlResp)
	}
	written, err := os.ReadFile(dlResp.Path)
	if err != nil || string(written) != string(installerBytes) {
		t.Fatalf("verified installer content mismatch: err=%v len=%d", err, len(written))
	}
}
