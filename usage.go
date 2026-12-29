package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// =========================================================================
// P2: Usage Tracking, Quota Guardrails & Subscription Integration
// =========================================================================

type DailyUsageBucket struct {
	Date            string  `json:"date"` // YYYY-MM-DD
	LiveSessions    int     `json:"liveSessions"`
	LiveMinutes     float64 `json:"liveMinutes"`
	VisionCalls     int     `json:"visionCalls"`
	FileReads       int     `json:"fileReads"`
	ArtGenerations  int     `json:"artGenerations"`
	RoutineRuns     int     `json:"routineRuns"`
	EstimatedCostUS float64 `json:"estimatedCostUsd"`
}

type UsageTotals struct {
	LiveSessions    int     `json:"liveSessions"`
	LiveMinutes     float64 `json:"liveMinutes"`
	VisionCalls     int     `json:"visionCalls"`
	FileReads       int     `json:"fileReads"`
	ArtGenerations  int     `json:"artGenerations"`
	RoutineRuns     int     `json:"routineRuns"`
	EstimatedCostUS float64 `json:"estimatedCostUsd"`
}

type PlanEntitlements struct {
	Tier              string `json:"tier"` // "byok" | "free" | "pro" | "team"
	DisplayName       string `json:"displayName"`
	Status            string `json:"status"` // "active" | "byok" | "inactive"
	Email             string `json:"email,omitempty"`
	MonthlyLiveMinCap int    `json:"monthlyLiveMinCap"` // 0 = unlimited
	MonthlyArtCap     int    `json:"monthlyArtCap"`     // 0 = unlimited
	BillingPortalURL  string `json:"billingPortalUrl"`
	UpgradeURL        string `json:"upgradeUrl"`
}

type UsageSnapshot struct {
	Today        DailyUsageBucket     `json:"today"`
	Month        UsageTotals          `json:"month"`
	Lifetime     UsageTotals          `json:"lifetime"`
	RecentDays   []DailyUsageBucket   `json:"recentDays"`
	Plan         PlanEntitlements     `json:"plan"`
	AIHealth     []AICapabilityHealth `json:"aiHealth"`
	SuccessRate  float64              `json:"aiSuccessRate"`
	FirstSeenAt  string               `json:"firstSeenAt"`
	LastActiveAt string               `json:"lastActiveAt"`
}

type usageStateFile struct {
	FirstSeenAt  string                      `json:"firstSeenAt"`
	LastActiveAt string                      `json:"lastActiveAt"`
	Lifetime     UsageTotals                 `json:"lifetime"`
	Days         map[string]DailyUsageBucket `json:"days"`
}

type UsageStore struct {
	mu    sync.Mutex
	path  string
	state usageStateFile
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

func (u *UsageStore) load() {
	u.mu.Lock()
	defer u.mu.Unlock()
	raw, err := os.ReadFile(u.path)
	if err != nil {
		return
	}
	var loaded usageStateFile
	if json.Unmarshal(raw, &loaded) == nil {
		if loaded.Days == nil {
			loaded.Days = make(map[string]DailyUsageBucket)
		}
		if loaded.FirstSeenAt == "" {
			loaded.FirstSeenAt = time.Now().Format(time.RFC3339)
		}
		u.state = loaded
	}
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
		_ = os.WriteFile(u.path, data, 0o600)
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

// RecordEvent tracks live sessions, vision calls, file reads, art gens, routine runs, and live session minutes.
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
	}

	b.EstimatedCostUS += costDelta
	u.state.Lifetime.EstimatedCostUS += costDelta
	u.state.Days[b.Date] = b
	u.saveLocked()
}

func ResolvePlanEntitlements(cfg AppConfig) PlanEntitlements {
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
	switch tier {
	case "pro":
		return PlanEntitlements{
			Tier:              "pro",
			DisplayName:       "Lavisto Pro",
			Status:            "active",
			Email:             cfg.LicenseEmail,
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
			Email:             cfg.LicenseEmail,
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
			Email:             cfg.LicenseEmail,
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
			Email:             cfg.LicenseEmail,
			MonthlyLiveMinCap: 0, // Unlimited with user's own Gemini API key
			MonthlyArtCap:     0,
			BillingPortalURL:  portalURL,
			UpgradeURL:        upgradeURL,
		}
	}
}

// ValidateSubscriptionLicense validates a structured signed license key format:
// LAVISTO-<TIER>-<ACCOUNT_HEX>-<SIG8> (using HMAC-SHA256 when LAVISTO_LICENSE_SECRET is set, or checksum validation offline).
func ValidateSubscriptionLicense(rawKey string) (tier string, err error) {
	key := strings.ToUpper(strings.TrimSpace(rawKey))
	parts := strings.Split(key, "-")
	if len(parts) != 4 || parts[0] != "LAVISTO" {
		return "", errors.New("invalid license key format (expected LAVISTO-PRO-XXXXXXXX-YYYYYYYY)")
	}
	tier = strings.ToLower(parts[1])
	if tier != "pro" && tier != "team" && tier != "free" {
		return "", errors.New("unrecognized subscription tier in license key")
	}
	if len(parts[2]) < 6 || len(parts[3]) < 8 {
		return "", errors.New("incomplete license key")
	}

	secret := strings.TrimSpace(os.Getenv("LAVISTO_LICENSE_SECRET"))
	if secret == "" {
		secret = "lavisto-desktop-license-v1"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0] + "-" + parts[1] + "-" + parts[2]))
	expectedSig := strings.ToUpper(hex.EncodeToString(mac.Sum(nil))[:8])
	if parts[3] != expectedSig {
		return "", errors.New("license key signature is invalid — please check your subscription receipt")
	}
	return tier, nil
}

// GenerateSignedLicenseKey creates a valid signed license key for testing and issuer tooling.
func GenerateSignedLicenseKey(tier, accountID, secret string) string {
	t := strings.ToUpper(strings.TrimSpace(tier))
	acct := strings.ToUpper(strings.TrimSpace(accountID))
	if secret == "" {
		secret = "lavisto-desktop-license-v1"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("LAVISTO-" + t + "-" + acct))
	sig := strings.ToUpper(hex.EncodeToString(mac.Sum(nil))[:8])
	return fmt.Sprintf("LAVISTO-%s-%s-%s", t, acct, sig)
}

func (u *UsageStore) Snapshot(cfg AppConfig, tracker *AIReliabilityTracker) UsageSnapshot {
	u.mu.Lock()
	defer u.mu.Unlock()

	today := time.Now().Format("2006-01-02")
	monthPrefix := time.Now().Format("2006-01")
	todayBucket := u.state.Days[today]
	if todayBucket.Date == "" {
		todayBucket.Date = today
	}

	var monthTotals UsageTotals
	recent := make([]DailyUsageBucket, 0, 14)
	for i := 13; i >= 0; i-- {
		d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		if b, ok := u.state.Days[d]; ok {
			recent = append(recent, b)
		}
	}
	for k, b := range u.state.Days {
		if strings.HasPrefix(k, monthPrefix) {
			monthTotals.LiveSessions += b.LiveSessions
			monthTotals.LiveMinutes += b.LiveMinutes
			monthTotals.VisionCalls += b.VisionCalls
			monthTotals.FileReads += b.FileReads
			monthTotals.ArtGenerations += b.ArtGenerations
			monthTotals.RoutineRuns += b.RoutineRuns
			monthTotals.EstimatedCostUS += b.EstimatedCostUS
		}
	}

	return UsageSnapshot{
		Today:        todayBucket,
		Month:        monthTotals,
		Lifetime:     u.state.Lifetime,
		RecentDays:   recent,
		Plan:         ResolvePlanEntitlements(cfg),
		AIHealth:     tracker.Snapshot(),
		SuccessRate:  tracker.OverallSuccessRate(),
		FirstSeenAt:  u.state.FirstSeenAt,
		LastActiveAt: u.state.LastActiveAt,
	}
}
