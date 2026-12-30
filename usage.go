package main

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Build-time injectable Ed25519 public key (base64 raw 32 bytes) used to verify
// offline-signed Lavisto subscription licenses without embedding any signing secret.
// Override via: -ldflags="-X main.licenseVerifyPubKeyB64=<base64>"
var licenseVerifyPubKeyB64 = ""

func resolveLicenseVerifyPubKeyB64() string {
	if envPub := strings.TrimSpace(os.Getenv("LAVISTO_LICENSE_PUBKEY_B64")); envPub != "" {
		return envPub
	}
	return strings.TrimSpace(licenseVerifyPubKeyB64)
}

// =========================================================================
// Stage 6 / P2: Commercial Licensing, Accounts, Quotas & Local Analytics
// =========================================================================

type DailyUsageBucket struct {
	Date            string  `json:"date"` // YYYY-MM-DD
	LiveSessions    int     `json:"liveSessions"`
	LiveMinutes     float64 `json:"liveMinutes"`
	VisionCalls     int     `json:"visionCalls"`
	FileReads       int     `json:"fileReads"`
	ArtGenerations  int     `json:"artGenerations"`
	RoutineRuns     int     `json:"routineRuns"`
	WorkflowReplays int     `json:"workflowReplays,omitempty"`
	EstimatedCostUS float64 `json:"estimatedCostUsd"`
}

type UsageTotals struct {
	LiveSessions    int     `json:"liveSessions"`
	LiveMinutes     float64 `json:"liveMinutes"`
	VisionCalls     int     `json:"visionCalls"`
	FileReads       int     `json:"fileReads"`
	ArtGenerations  int     `json:"artGenerations"`
	RoutineRuns     int     `json:"routineRuns"`
	WorkflowReplays int     `json:"workflowReplays,omitempty"`
	EstimatedCostUS float64 `json:"estimatedCostUsd"`
}

type PlanEntitlements struct {
	Tier              string `json:"tier"` // "byok" | "free" | "pro" | "team"
	DisplayName       string `json:"displayName"`
	Status            string `json:"status"` // "active" | "byok" | "expired" | "inactive"
	AccountID         string `json:"accountId,omitempty"`
	Email             string `json:"email,omitempty"`
	ActivatedAt       string `json:"activatedAt,omitempty"`
	ExpiresAt         string `json:"expiresAt,omitempty"`
	MonthlyLiveMinCap int    `json:"monthlyLiveMinCap"` // 0 = unlimited
	MonthlyArtCap     int    `json:"monthlyArtCap"`     // 0 = unlimited
	BillingPortalURL  string `json:"billingPortalUrl"`
	UpgradeURL        string `json:"upgradeUrl"`
}

type AccountProfile struct {
	AccountID        string `json:"accountId,omitempty"`
	Email            string `json:"email,omitempty"`
	Tier             string `json:"tier"`
	Status           string `json:"status"`
	ActivatedAt      string `json:"activatedAt,omitempty"`
	ExpiresAt        string `json:"expiresAt,omitempty"`
	MaskedLicenseKey string `json:"maskedLicenseKey,omitempty"`
	UpdateChannel    string `json:"updateChannel"`
}

type QuotaStatus struct {
	LiveMinutesUsed      float64 `json:"liveMinutesUsed"`
	LiveMinutesCap       int     `json:"liveMinutesCap"`       // 0 = unlimited
	LiveMinutesRemaining float64 `json:"liveMinutesRemaining"` // -1 = unlimited
	LiveUsagePct         float64 `json:"liveUsagePct"`
	LiveExceeded         bool    `json:"liveExceeded"`
	ArtUsed              int     `json:"artUsed"`
	ArtCap               int     `json:"artCap"`       // 0 = unlimited
	ArtRemaining         int     `json:"artRemaining"` // -1 = unlimited
	ArtUsagePct          float64 `json:"artUsagePct"`
	ArtExceeded          bool    `json:"artExceeded"`
}

type ParsedLicense struct {
	Tier      string
	AccountID string
	ExpiresAt string // YYYY-MM-DD when encoded in 5-part key, otherwise ""
}

type UsageSnapshot struct {
	Today             DailyUsageBucket     `json:"today"`
	Month             UsageTotals          `json:"month"`
	Lifetime          UsageTotals          `json:"lifetime"`
	RecentDays        []DailyUsageBucket   `json:"recentDays"`
	Plan              PlanEntitlements     `json:"plan"`
	Account           AccountProfile       `json:"account"`
	Quota             QuotaStatus          `json:"quota"`
	ActiveDaysLast30  int                  `json:"activeDaysLast30"`
	AvgSessionMinutes float64              `json:"avgSessionMinutes"`
	AIHealth          []AICapabilityHealth `json:"aiHealth"`
	SuccessRate       float64              `json:"aiSuccessRate"`
	FirstSeenAt       string               `json:"firstSeenAt"`
	LastActiveAt      string               `json:"lastActiveAt"`
}

type usageStateFile struct {
	FirstSeenAt  string                      `json:"firstSeenAt"`
	LastActiveAt string                      `json:"lastActiveAt"`
	Lifetime     UsageTotals                 `json:"lifetime"`
	Days         map[string]DailyUsageBucket `json:"days"`
}

type UsageStore struct {
	mu        sync.Mutex
	path      string
	state     usageStateFile
	recovered bool
}

func NewUsageStore(configDir string) *UsageStore {
	now := time.Now().Format(time.RFC3339)
	us := &UsageStore{
		path: filepath.Join(configDir, "usage.json"),
		state: usageStateFile{
			FirstSeenAt:  now,
			LastActiveAt: now,
			Days:         make(map[string]DailyUsageBucket),
		},
	}
	us.load()
	return us
}

func (u *UsageStore) Recovered() bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.recovered
}

func (u *UsageStore) load() {
	u.mu.Lock()
	defer u.mu.Unlock()
	var loaded usageStateFile
	recovered, err := readJSONFileWithBackup(u.path, &loaded)
	if err != nil {
		return
	}
	if loaded.Days == nil {
		loaded.Days = make(map[string]DailyUsageBucket)
	}
	if loaded.FirstSeenAt == "" {
		loaded.FirstSeenAt = time.Now().Format(time.RFC3339)
	}
	u.state = loaded
	u.recovered = recovered
}

func (u *UsageStore) saveLocked() {
	u.state.LastActiveAt = time.Now().Format(time.RFC3339)
	// Retain up to 90 days of daily buckets to keep disk footprint tiny
	if len(u.state.Days) > 90 {
		cutoff := time.Now().AddDate(0, 0, -90).Format("2006-01-02")
		for k := range u.state.Days {
			if k < cutoff {
				delete(u.state.Days, k)
			}
		}
	}
	if data, err := json.MarshalIndent(u.state, "", "  "); err == nil {
		_ = writeFileAtomicWithBackup(u.path, data, 0o600)
	}
}

func (u *UsageStore) todayBucketLocked() DailyUsageBucket {
	today := time.Now().Format("2006-01-02")
	b, ok := u.state.Days[today]
	if !ok {
		b = DailyUsageBucket{Date: today}
	}
	return b
}

// RecordEvent tracks live sessions, vision calls, file reads, art gens, routine runs, workflow replays, and live session minutes.
func (u *UsageStore) RecordEvent(kind string, minutesDelta float64) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()

	b := u.todayBucketLocked()
	var costDelta float64

	switch kind {
	case "live_session":
		b.LiveSessions++
		u.state.Lifetime.LiveSessions++
		costDelta = 0.002
	case "live_minutes":
		if minutesDelta > 0 && minutesDelta <= 120 {
			b.LiveMinutes += minutesDelta
			u.state.Lifetime.LiveMinutes += minutesDelta
			// Estimated blended Gemini Live WebRTC cost (~$0.012/min audio+1fps vision)
			costDelta = minutesDelta * 0.012
		}
	case "vision_call":
		b.VisionCalls++
		u.state.Lifetime.VisionCalls++
		costDelta = 0.0015
	case "file_read":
		b.FileReads++
		u.state.Lifetime.FileReads++
		costDelta = 0.002
	case "art_generate":
		b.ArtGenerations++
		u.state.Lifetime.ArtGenerations++
		costDelta = 0.015
	case "routine_run":
		b.RoutineRuns++
		u.state.Lifetime.RoutineRuns++
	case "workflow_replay":
		b.WorkflowReplays++
		u.state.Lifetime.WorkflowReplays++
	}

	b.EstimatedCostUS += costDelta
	u.state.Lifetime.EstimatedCostUS += costDelta
	u.state.Days[b.Date] = b
	u.saveLocked()
}

func NormalizeUpdateChannel(channel string) string {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "beta":
		return "beta"
	default:
		return "stable"
	}
}

// ValidateEmailAddress validates an optional user account email without allowing
// control characters, whitespace, or malformed addresses.
func ValidateEmailAddress(email string) error {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return nil
	}
	if len(trimmed) > 254 {
		return errors.New("email address is too long")
	}
	for _, r := range trimmed {
		if r <= 0x20 || r == 0x7f {
			return errors.New("email address contains invalid characters")
		}
	}
	at := strings.IndexByte(trimmed, '@')
	if at <= 0 || at != strings.LastIndexByte(trimmed, '@') || at == len(trimmed)-1 {
		return errors.New("invalid email address format")
	}
	domain := trimmed[at+1:]
	dot := strings.LastIndexByte(domain, '.')
	if dot <= 0 || dot >= len(domain)-1 {
		return errors.New("invalid email domain")
	}
	return nil
}

// MaskLicenseKey returns a safe display representation of a license key without
// exposing the full account token or HMAC signature.
func MaskLicenseKey(rawKey string) string {
	key := strings.ToUpper(strings.TrimSpace(rawKey))
	if key == "" {
		return ""
	}
	parts := strings.Split(key, "-")
	if len(parts) < 4 || parts[0] != "LAVISTO" {
		return "LAVISTO-••••"
	}
	acct := parts[2]
	maskedAcct := "••••"
	if len(acct) >= 4 {
		maskedAcct = strings.Repeat("•", len(acct)-2) + acct[len(acct)-2:]
	}
	if len(parts) == 5 {
		return fmt.Sprintf("LAVISTO-%s-%s-%s-••••", parts[1], maskedAcct, parts[3])
	}
	return fmt.Sprintf("LAVISTO-%s-%s-••••", parts[1], maskedAcct)
}

func isLicenseExpired(expiresAt string, now time.Time) bool {
	exp := strings.TrimSpace(expiresAt)
	if exp == "" {
		return false
	}
	t, err := time.Parse("2006-01-02", exp)
	if err != nil {
		return false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return today.After(t)
}

func ResolvePlanEntitlements(cfg AppConfig) PlanEntitlements {
	return resolvePlanEntitlementsAt(cfg, time.Now())
}

func resolvePlanEntitlementsAt(cfg AppConfig, now time.Time) PlanEntitlements {
	portalURL := strings.TrimSpace(os.Getenv("LAVISTO_BILLING_PORTAL_URL"))
	if portalURL == "" {
		portalURL = "https://github.com/parsee1-netizen/lavisto-desktop-agent#plans-and-licensing"
	}
	upgradeURL := strings.TrimSpace(os.Getenv("LAVISTO_UPGRADE_URL"))
	if upgradeURL == "" {
		upgradeURL = portalURL
	}

	tier := strings.ToLower(strings.TrimSpace(cfg.PlanTier))
	if tier == "" {
		tier = "byok"
	}
	expired := tier != "byok" && isLicenseExpired(cfg.LicenseExpiresAt, now)
	if expired {
		return PlanEntitlements{
			Tier:              tier,
			DisplayName:       fmt.Sprintf("Lavisto %s (Expired · Free Caps)", strings.ToUpper(tier[:1])+tier[1:]),
			Status:            "expired",
			AccountID:         cfg.LicenseAccountID,
			Email:             cfg.LicenseEmail,
			ActivatedAt:       cfg.LicenseActivatedAt,
			ExpiresAt:         cfg.LicenseExpiresAt,
			MonthlyLiveMinCap: 120,
			MonthlyArtCap:     20,
			BillingPortalURL:  portalURL,
			UpgradeURL:        upgradeURL,
		}
	}

	switch tier {
	case "pro":
		return PlanEntitlements{
			Tier:              "pro",
			DisplayName:       "Lavisto Pro",
			Status:            "active",
			AccountID:         cfg.LicenseAccountID,
			Email:             cfg.LicenseEmail,
			ActivatedAt:       cfg.LicenseActivatedAt,
			ExpiresAt:         cfg.LicenseExpiresAt,
			MonthlyLiveMinCap: 1500,
			MonthlyArtCap:     300,
			BillingPortalURL:  portalURL,
			UpgradeURL:        upgradeURL,
		}
	case "team":
		return PlanEntitlements{
			Tier:              "team",
			DisplayName:       "Lavisto Team",
			Status:            "active",
			AccountID:         cfg.LicenseAccountID,
			Email:             cfg.LicenseEmail,
			ActivatedAt:       cfg.LicenseActivatedAt,
			ExpiresAt:         cfg.LicenseExpiresAt,
			MonthlyLiveMinCap: 0, // Unlimited
			MonthlyArtCap:     0,
			BillingPortalURL:  portalURL,
			UpgradeURL:        upgradeURL,
		}
	case "free":
		return PlanEntitlements{
			Tier:              "free",
			DisplayName:       "Free Tier",
			Status:            "active",
			AccountID:         cfg.LicenseAccountID,
			Email:             cfg.LicenseEmail,
			ActivatedAt:       cfg.LicenseActivatedAt,
			ExpiresAt:         cfg.LicenseExpiresAt,
			MonthlyLiveMinCap: 120,
			MonthlyArtCap:     20,
			BillingPortalURL:  portalURL,
			UpgradeURL:        upgradeURL,
		}
	default:
		return PlanEntitlements{
			Tier:              "byok",
			DisplayName:       "BYOK (Own Gemini Key · Unlimited)",
			Status:            "byok",
			AccountID:         cfg.LicenseAccountID,
			Email:             cfg.LicenseEmail,
			ActivatedAt:       cfg.LicenseActivatedAt,
			ExpiresAt:         cfg.LicenseExpiresAt,
			MonthlyLiveMinCap: 0, // Unlimited with user's own Gemini API key
			MonthlyArtCap:     0,
			BillingPortalURL:  portalURL,
			UpgradeURL:        upgradeURL,
		}
	}
}

func ResolveAccountProfile(cfg AppConfig) AccountProfile {
	plan := ResolvePlanEntitlements(cfg)
	return AccountProfile{
		AccountID:        cfg.LicenseAccountID,
		Email:            cfg.LicenseEmail,
		Tier:             plan.Tier,
		Status:           plan.Status,
		ActivatedAt:      cfg.LicenseActivatedAt,
		ExpiresAt:        cfg.LicenseExpiresAt,
		MaskedLicenseKey: MaskLicenseKey(cfg.LicenseKey),
		UpdateChannel:    NormalizeUpdateChannel(cfg.UpdateChannel),
	}
}

func isAlnumASCII(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

// ParseAndValidateSubscriptionLicense verifies a signed license key.
// Production builds verify asymmetric Ed25519 signatures using an embedded PUBLIC key
// (licenseVerifyPubKeyB64 / LAVISTO_LICENSE_PUBKEY_B64) so no signing secret is ever
// present in the source code or binary. If no Ed25519 public key is set, an explicit
// LAVISTO_LICENSE_SECRET env var may be used for private enterprise/test deployments;
// otherwise license activation fails closed (never falling back to a hardcoded secret).
//
// Supported formats:
//   - LAVISTO-<TIER>-<ACCOUNT_ID>-<SIG_HEX>
//   - LAVISTO-<TIER>-<ACCOUNT_ID>-<YYYYMMDD>-<SIG_HEX> (with expiration date enforcement)
func ParseAndValidateSubscriptionLicense(rawKey string) (ParsedLicense, error) {
	return parseAndValidateSubscriptionLicenseAt(rawKey, time.Now())
}

func parseAndValidateSubscriptionLicenseAt(rawKey string, now time.Time) (ParsedLicense, error) {
	key := strings.ToUpper(strings.TrimSpace(rawKey))
	parts := strings.Split(key, "-")
	if (len(parts) != 4 && len(parts) != 5) || parts[0] != "LAVISTO" {
		return ParsedLicense{}, errors.New("invalid license key format (expected LAVISTO-PRO-XXXXXXXX-YYYYYYYY)")
	}
	tier := strings.ToLower(parts[1])
	if tier != "pro" && tier != "team" && tier != "free" {
		return ParsedLicense{}, errors.New("unrecognized subscription tier in license key")
	}
	acctID := parts[2]
	if len(acctID) < 6 || len(acctID) > 24 || !isAlnumASCII(acctID) {
		return ParsedLicense{}, errors.New("invalid account identifier in license key")
	}

	var payload string
	var providedSig string
	var expiresAt string
	if len(parts) == 4 {
		providedSig = parts[3]
		payload = parts[0] + "-" + parts[1] + "-" + parts[2]
	} else {
		expRaw := parts[3]
		if len(expRaw) != 8 {
			return ParsedLicense{}, errors.New("invalid expiration date in license key (expected YYYYMMDD)")
		}
		expTime, err := time.Parse("20060102", expRaw)
		if err != nil {
			return ParsedLicense{}, errors.New("invalid expiration date in license key")
		}
		expiresAt = expTime.Format("2006-01-02")
		providedSig = parts[4]
		payload = parts[0] + "-" + parts[1] + "-" + parts[2] + "-" + parts[3]
	}

	if len(providedSig) < 8 || !isAlnumASCII(providedSig) {
		return ParsedLicense{}, errors.New("incomplete license key")
	}

	if pubB64 := resolveLicenseVerifyPubKeyB64(); pubB64 != "" {
		pubBytes, err := base64.StdEncoding.DecodeString(pubB64)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			return ParsedLicense{}, errors.New("invalid embedded license verification public key")
		}
		sigBytes, err := hex.DecodeString(providedSig)
		if err != nil || len(sigBytes) != ed25519.SignatureSize {
			return ParsedLicense{}, errors.New("license key signature is invalid — please check your subscription receipt")
		}
		if !ed25519.Verify(ed25519.PublicKey(pubBytes), []byte(payload), sigBytes) {
			return ParsedLicense{}, errors.New("license key signature is invalid — please check your subscription receipt")
		}
	} else if secret := strings.TrimSpace(os.Getenv("LAVISTO_LICENSE_SECRET")); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(payload))
		expectedSig := strings.ToUpper(hex.EncodeToString(mac.Sum(nil))[:8])
		if !hmac.Equal([]byte(providedSig), []byte(expectedSig)) {
			return ParsedLicense{}, errors.New("license key signature is invalid — please check your subscription receipt")
		}
	} else {
		return ParsedLicense{}, errors.New("license verification key is not configured in this build — use BYOK (Own Gemini Key) or install an official signed Lavisto release")
	}

	if expiresAt != "" && isLicenseExpired(expiresAt, now) {
		return ParsedLicense{}, fmt.Errorf("license key expired on %s — please renew your subscription", expiresAt)
	}
	return ParsedLicense{
		Tier:      tier,
		AccountID: acctID,
		ExpiresAt: expiresAt,
	}, nil
}

// ValidateSubscriptionLicense validates a structured signed license key and returns its tier.
func ValidateSubscriptionLicense(rawKey string) (tier string, err error) {
	parsed, err := ParseAndValidateSubscriptionLicense(rawKey)
	if err != nil {
		return "", err
	}
	return parsed.Tier, nil
}

// GenerateEd25519LicenseKey creates an offline Ed25519-signed license key (used by issuer tooling & tests).
func GenerateEd25519LicenseKey(tier, accountID, expiresYYYYMMDD string, privKey ed25519.PrivateKey) (string, error) {
	if len(privKey) != ed25519.PrivateKeySize {
		return "", errors.New("invalid Ed25519 private key")
	}
	t := strings.ToUpper(strings.TrimSpace(tier))
	acct := strings.ToUpper(strings.TrimSpace(accountID))
	exp := strings.TrimSpace(expiresYYYYMMDD)
	payload := fmt.Sprintf("LAVISTO-%s-%s", t, acct)
	if exp != "" {
		payload = fmt.Sprintf("%s-%s", payload, exp)
	}
	sig := ed25519.Sign(privKey, []byte(payload))
	return fmt.Sprintf("%s-%s", payload, strings.ToUpper(hex.EncodeToString(sig))), nil
}

// GenerateSignedLicenseKey creates a valid 4-part HMAC-signed license key using an explicit non-empty secret.
func GenerateSignedLicenseKey(tier, accountID, secret string) string {
	sec := strings.TrimSpace(secret)
	if sec == "" {
		return ""
	}
	t := strings.ToUpper(strings.TrimSpace(tier))
	acct := strings.ToUpper(strings.TrimSpace(accountID))
	mac := hmac.New(sha256.New, []byte(sec))
	mac.Write([]byte("LAVISTO-" + t + "-" + acct))
	sig := strings.ToUpper(hex.EncodeToString(mac.Sum(nil))[:8])
	return fmt.Sprintf("LAVISTO-%s-%s-%s", t, acct, sig)
}

// GenerateSignedLicenseKeyWithExpiry creates a valid 5-part HMAC-signed license key using an explicit non-empty secret.
func GenerateSignedLicenseKeyWithExpiry(tier, accountID, expiresYYYYMMDD, secret string) string {
	sec := strings.TrimSpace(secret)
	if sec == "" {
		return ""
	}
	t := strings.ToUpper(strings.TrimSpace(tier))
	acct := strings.ToUpper(strings.TrimSpace(accountID))
	exp := strings.TrimSpace(expiresYYYYMMDD)
	payload := fmt.Sprintf("LAVISTO-%s-%s-%s", t, acct, exp)
	mac := hmac.New(sha256.New, []byte(sec))
	mac.Write([]byte(payload))
	sig := strings.ToUpper(hex.EncodeToString(mac.Sum(nil))[:8])
	return fmt.Sprintf("%s-%s", payload, sig)
}

func computeQuotaFromTotals(month UsageTotals, plan PlanEntitlements) QuotaStatus {
	q := QuotaStatus{
		LiveMinutesUsed:      math.Round(month.LiveMinutes*100) / 100,
		LiveMinutesCap:       plan.MonthlyLiveMinCap,
		LiveMinutesRemaining: -1,
		ArtUsed:              month.ArtGenerations,
		ArtCap:               plan.MonthlyArtCap,
		ArtRemaining:         -1,
	}
	if plan.MonthlyLiveMinCap > 0 {
		rem := float64(plan.MonthlyLiveMinCap) - month.LiveMinutes
		if rem < 0 {
			rem = 0
		}
		q.LiveMinutesRemaining = math.Round(rem*100) / 100
		pct := (month.LiveMinutes / float64(plan.MonthlyLiveMinCap)) * 100.0
		if pct > 100 {
			pct = 100
		}
		q.LiveUsagePct = math.Round(pct*10) / 10
		q.LiveExceeded = month.LiveMinutes >= float64(plan.MonthlyLiveMinCap)
	}
	if plan.MonthlyArtCap > 0 {
		rem := plan.MonthlyArtCap - month.ArtGenerations
		if rem < 0 {
			rem = 0
		}
		q.ArtRemaining = rem
		pct := (float64(month.ArtGenerations) / float64(plan.MonthlyArtCap)) * 100.0
		if pct > 100 {
			pct = 100
		}
		q.ArtUsagePct = math.Round(pct*10) / 10
		q.ArtExceeded = month.ArtGenerations >= plan.MonthlyArtCap
	}
	return q
}

func (u *UsageStore) monthTotalsLocked(monthPrefix string) UsageTotals {
	var monthTotals UsageTotals
	for k, b := range u.state.Days {
		if strings.HasPrefix(k, monthPrefix) {
			monthTotals.LiveSessions += b.LiveSessions
			monthTotals.LiveMinutes += b.LiveMinutes
			monthTotals.VisionCalls += b.VisionCalls
			monthTotals.FileReads += b.FileReads
			monthTotals.ArtGenerations += b.ArtGenerations
			monthTotals.RoutineRuns += b.RoutineRuns
			monthTotals.WorkflowReplays += b.WorkflowReplays
			monthTotals.EstimatedCostUS += b.EstimatedCostUS
		}
	}
	return monthTotals
}

// ComputeQuota returns the user's current monthly usage against their active plan entitlements.
func (u *UsageStore) ComputeQuota(cfg AppConfig) QuotaStatus {
	plan := ResolvePlanEntitlements(cfg)
	if u == nil {
		return computeQuotaFromTotals(UsageTotals{}, plan)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	monthTotals := u.monthTotalsLocked(time.Now().Format("2006-01"))
	return computeQuotaFromTotals(monthTotals, plan)
}

// CheckQuota enforces monthly limits on capped tiers (free, pro, or expired licenses)
// while keeping unlimited plans (BYOK, Team) unrestricted.
func (u *UsageStore) CheckQuota(cfg AppConfig, kind string) (QuotaStatus, error) {
	q := u.ComputeQuota(cfg)
	plan := ResolvePlanEntitlements(cfg)
	switch kind {
	case "live_session", "live_minutes":
		if q.LiveExceeded {
			return q, fmt.Errorf("monthly live voice limit reached (%d / %d min on %s) — upgrade your plan or switch to BYOK (Own Gemini Key) for unlimited usage", int(math.Round(q.LiveMinutesUsed)), q.LiveMinutesCap, plan.DisplayName)
		}
	case "art_generate":
		if q.ArtExceeded {
			return q, fmt.Errorf("monthly reference art limit reached (%d / %d images on %s) — upgrade your plan or switch to BYOK (Own Gemini Key) for unlimited usage", q.ArtUsed, q.ArtCap, plan.DisplayName)
		}
	}
	return q, nil
}

func (u *UsageStore) Snapshot(cfg AppConfig, tracker *AIReliabilityTracker) UsageSnapshot {
	u.mu.Lock()
	defer u.mu.Unlock()

	now := time.Now()
	today := now.Format("2006-01-02")
	monthPrefix := now.Format("2006-01")
	cutoff30 := now.AddDate(0, 0, -29).Format("2006-01-02")
	todayBucket := u.state.Days[today]
	if todayBucket.Date == "" {
		todayBucket.Date = today
	}

	recent := make([]DailyUsageBucket, 0, 14)
	for i := 13; i >= 0; i-- {
		d := now.AddDate(0, 0, -i).Format("2006-01-02")
		if b, ok := u.state.Days[d]; ok {
			recent = append(recent, b)
		}
	}
	monthTotals := u.monthTotalsLocked(monthPrefix)

	activeDays30 := 0
	for k, b := range u.state.Days {
		if k >= cutoff30 && (b.LiveSessions > 0 || b.LiveMinutes > 0 || b.VisionCalls > 0 || b.FileReads > 0 || b.ArtGenerations > 0 || b.RoutineRuns > 0 || b.WorkflowReplays > 0) {
			activeDays30++
		}
	}

	avgSessionMin := 0.0
	if u.state.Lifetime.LiveSessions > 0 {
		avgSessionMin = math.Round((u.state.Lifetime.LiveMinutes/float64(u.state.Lifetime.LiveSessions))*100) / 100
	}

	plan := resolvePlanEntitlementsAt(cfg, now)
	quota := computeQuotaFromTotals(monthTotals, plan)

	return UsageSnapshot{
		Today:             todayBucket,
		Month:             monthTotals,
		Lifetime:          u.state.Lifetime,
		RecentDays:        recent,
		Plan:              plan,
		Account:           ResolveAccountProfile(cfg),
		Quota:             quota,
		ActiveDaysLast30:  activeDays30,
		AvgSessionMinutes: avgSessionMin,
		AIHealth:          tracker.Snapshot(),
		SuccessRate:       tracker.OverallSuccessRate(),
		FirstSeenAt:       u.state.FirstSeenAt,
		LastActiveAt:      u.state.LastActiveAt,
	}
}
