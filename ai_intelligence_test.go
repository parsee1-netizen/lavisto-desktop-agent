package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// =========================================================================
// STAGE 2: AI Intelligence — Reliability, Memory Continuity, Context & Live Renew
// =========================================================================

func TestStage2HalfOpenCircuitBreakerAndContextCancel(t *testing.T) {
	tracker := NewAIReliabilityTracker()
	tracker.cooldown = 40 * time.Millisecond

	// Open circuit with 4 consecutive failures (also verify secret redaction in LastError)
	secretErr := "upstream rejected AIzaSyShouldBeRedacted999999"
	for i := 0; i < 4; i++ {
		tracker.RecordFailure("live_session", 10*time.Millisecond, secretErr)
	}
	if err := tracker.Allow("live_session"); err == nil {
		t.Fatal("expected circuit to be open immediately after 4 consecutive failures")
	}

	snap := tracker.Snapshot()
	if len(snap) != 1 || !snap[0].CircuitOpen {
		t.Fatalf("expected open circuit in snapshot, got %+v", snap)
	}
	if strings.Contains(snap[0].LastError, "AIzaSyShouldBeRedacted") {
		t.Fatalf("CRITICAL: LastError telemetry leaked secret: %q", snap[0].LastError)
	}

	// Wait for cooldown -> half-open admits exactly ONE probe
	time.Sleep(55 * time.Millisecond)
	if err := tracker.Allow("live_session"); err != nil {
		t.Fatalf("expected half-open probe to be admitted after cooldown: %v", err)
	}
	if err := tracker.Allow("live_session"); err == nil {
		t.Fatal("expected concurrent second call to be blocked while half-open probe is in flight")
	}
	// Failing the half-open probe immediately re-opens the circuit
	tracker.RecordFailure("live_session", 5*time.Millisecond, "still down")
	if err := tracker.Allow("live_session"); err == nil {
		t.Fatal("expected failed half-open probe to immediately re-open circuit")
	}

	// Wait again -> succeeding half-open probe closes the circuit cleanly
	time.Sleep(55 * time.Millisecond)
	if err := tracker.Allow("live_session"); err != nil {
		t.Fatalf("expected second half-open probe after cooldown: %v", err)
	}
	tracker.RecordSuccess("live_session", 8*time.Millisecond)
	if err := tracker.Allow("live_session"); err != nil {
		t.Fatalf("expected closed circuit after successful probe: %v", err)
	}

	// Context cancellation aborts retry immediately without incrementing failure count
	var hits atomic.Int32
	slowTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer slowTS.Close()

	cancelTracker := NewAIReliabilityTracker()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	_, _, err := DoGeminiJSONWithContext(ctx, slowTS.Client(), cancelTracker, "cancel_cap", http.MethodPost, slowTS.URL, "k", []byte(`{}`), 3)
	if err == nil {
		t.Fatal("expected cancelled context error")
	}
	if hits.Load() != 1 {
		t.Fatalf("expected retry sleep to abort immediately on context cancel (hits=%d)", hits.Load())
	}

	// ParseRetryAfter handles seconds, HTTP-date, and caps at maxWait
	if d := parseRetryAfter("2", 3*time.Second); d != 2*time.Second {
		t.Fatalf("expected 2s Retry-After, got %v", d)
	}
	if d := parseRetryAfter("99", 3*time.Second); d != 3*time.Second {
		t.Fatalf("expected Retry-After capped at 3s, got %v", d)
	}
	futureDate := time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat)
	if d := parseRetryAfter(futureDate, 3*time.Second); d <= 0 || d > 3*time.Second {
		t.Fatalf("expected positive bounded Retry-After for HTTP-date, got %v", d)
	}

	// FriendlyGeminiError redacts secrets in arbitrary error bodies
	friendly := FriendlyGeminiError(http.StatusBadRequest, "bad token Bearer secret_tok_123456789")
	if strings.Contains(friendly, "secret_tok_123456789") {
		t.Fatalf("CRITICAL: FriendlyGeminiError leaked bearer token: %q", friendly)
	}

	// Deterministic sorted Snapshot() order
	sortTracker := NewAIReliabilityTracker()
	sortTracker.RecordSuccess("zeta", time.Millisecond)
	sortTracker.RecordSuccess("alpha", time.Millisecond)
	sortTracker.RecordSuccess("mid", time.Millisecond)
	sorted := sortTracker.Snapshot()
	if len(sorted) != 3 || sorted[0].Capability != "alpha" || sorted[1].Capability != "mid" || sorted[2].Capability != "zeta" {
		t.Fatalf("expected sorted capability snapshot, got %+v", sorted)
	}

	// ParseFlexibleJSON extracts fenced JSON arrays as well as objects
	var arr []string
	if err := ParseFlexibleJSON("Here you go:\n```json\n[\"step1\", \"step2\"]\n```", &arr); err != nil || len(arr) != 2 {
		t.Fatalf("expected ParseFlexibleJSON array extraction, err=%v arr=%v", err, arr)
	}
}

func TestStage2ConversationMemoryContinuityAndRanking(t *testing.T) {
	dir := t.TempDir()
	as := NewAssistantStore(dir)

	// 1. AddMemory redacts API keys & secrets and writes atomically (0600)
	secretKey := "AIzaSyMemoryMustRedactThisKey999"
	mSecret := as.AddMemory("My test key is "+secretKey, "profile")
	if strings.Contains(mSecret.Fact, secretKey) || !strings.Contains(mSecret.Fact, "[REDACTED]") {
		t.Fatalf("CRITICAL: AddMemory did not redact secret: %+v", mSecret)
	}
	memDisk, err := os.ReadFile(filepath.Join(dir, "memory.json"))
	if err != nil {
		t.Fatalf("expected memory.json on disk: %v", err)
	}
	if strings.Contains(string(memDisk), secretKey) {
		t.Fatal("CRITICAL: secret leaked to memory.json on disk")
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(filepath.Join(dir, "memory.json"))
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("expected memory.json mode 0600, got %o", info.Mode().Perm())
		}
	}

	// 2. Relevance-ranked memory selection surfaces matching context + profile facts first
	as.AddMemory("User enjoys watercolor sunset landscapes in Paint", "hobby")
	as.AddMemory("User prefers short concise answers", "preference")
	as.AddMemory("Last summer visited Rome", "general")
	as.AddMemory("Working on quarterly Excel budget spreadsheet", "project")

	ranked := as.RelevantMemories("mspaint sunset watercolor drawing", 2)
	if len(ranked) != 2 || !strings.Contains(ranked[0].Fact, "watercolor sunset") {
		t.Fatalf("expected Paint/sunset memory ranked #1 for Paint context, got %+v", ranked)
	}

	// 3. Rolling conversation continuity persists atomically, deduplicates, redacts secrets, and reloads
	as.RecordTurn("user", "Can you teach me to draw a mountain sunset in Paint?", "mspaint")
	_, dup := as.RecordTurn("user", "Can you teach me to draw a mountain sunset in Paint?", "mspaint")
	if dup {
		t.Fatal("expected consecutive duplicate turn to be deduplicated")
	}
	as.RecordTurn("model", "Sure! Let's start with a soft orange horizon line.", "mspaint")
	as.RecordTurn("user", "Here is Bearer super_secret_token_99999", "notepad")

	reloaded := NewAssistantStore(dir)
	turns := reloaded.RecentTurns(10)
	if len(turns) != 3 {
		t.Fatalf("expected 3 persisted conversation turns across restart, got %d", len(turns))
	}
	if strings.Contains(turns[2].Text, "super_secret_token_99999") {
		t.Fatalf("CRITICAL: conversation turn leaked secret token: %+v", turns[2])
	}
	recap := reloaded.FormatRecentConversationForPrompt(5)
	if !strings.Contains(recap, "mountain sunset") || !strings.Contains(recap, "orange horizon") {
		t.Fatalf("expected recent conversation recap to include turns, got %q", recap)
	}

	// 4. HTTP /api/conversation respects Privacy Pause and Sensitive Window Masking
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	if rr := doAuthReq(handler, http.MethodPost, "/api/conversation", tok, map[string]string{
		"source": "user",
		"text":   "Let's review my sketch",
	}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 recording conversation turn, got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doAuthReq(handler, http.MethodGet, "/api/conversation", tok, nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "review my sketch") {
		t.Fatalf("expected recorded turn in GET /api/conversation, got %d: %s", rr.Code, rr.Body.String())
	}

	// Privacy Pause blocks recording new turns
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": true})
	if rr := doAuthReq(handler, http.MethodPost, "/api/conversation", tok, map[string]string{
		"source": "user",
		"text":   "Should not be recorded while paused",
	}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 recording conversation during Privacy Pause, got %d", rr.Code)
	}
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": false})

	// Clear conversation via DELETE
	if rr := doAuthReq(handler, http.MethodDelete, "/api/conversation", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 clearing conversation, got %d", rr.Code)
	}
	if len(srv.assistant.RecentTurns(10)) != 0 {
		t.Fatal("expected conversation history to be empty after DELETE /api/conversation")
	}
}

func TestStage2DesktopContextAwarenessAndLiveSessionRenew(t *testing.T) {
	var lastCreateBody map[string]any
	var renewHits atomic.Int32

	mockGemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/interactions":
			_ = json.NewDecoder(r.Body).Decode(&lastCreateBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"int_stage2_test_001"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/interactions/int_stage2_test_001/auth_tokens":
			n := renewHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"auth_token":"auth_tokens/ephemeral_tok_` + string(rune('0'+n)) + `"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGemini.Close()

	host := newSpyHost(t)
	host.activeApp = "mspaint"
	host.activeWindow = "Sunset.png - Paint"

	srv, handler, _ := newSpyTestServer(t, host)
	srv.geminiBaseURL = mockGemini.URL
	srv.http = mockGemini.Client()
	tok := srv.SessionToken()

	// Seed API key, memory, reminder, workflow, and recent conversation turn
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"apiKey": "AIzaSyStage2LiveKeyTest12345"}); rr.Code != http.StatusOK {
		t.Fatalf("failed saving test API key: %d %s", rr.Code, rr.Body.String())
	}
	srv.assistant.AddMemory("User loves painting sunsets in Paint", "hobby")
	srv.assistant.AddReminder("Stand up and stretch", 15)
	srv.assistant.RecordTurn("user", "Show me how to blend orange and purple sky colors", "mspaint")
	srv.workflows.mu.Lock()
	srv.workflows.workflows = append(srv.workflows.workflows, LearnedWorkflow{
		ID:      "wf-paint-sky",
		AppName: "mspaint",
		Title:   "Sky Gradient Brush",
	})
	srv.workflows.mu.Unlock()

	// 1. POST /api/live/session injects desktop context, relevant memories, workflows, and conversation continuity
	sessRR := doAuthReq(handler, http.MethodPost, "/api/live/session", tok, nil)
	if sessRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/live/session, got %d: %s", sessRR.Code, sessRR.Body.String())
	}
	var sessResp map[string]any
	_ = json.Unmarshal(sessRR.Body.Bytes(), &sessResp)
	if sessResp["interactionId"] != "int_stage2_test_001" || sessResp["tokenExpiresAt"] == "" {
		t.Fatalf("expected interactionId and tokenExpiresAt in response, got %+v", sessResp)
	}
	sysInstr, _ := lastCreateBody["system_instruction"].(string)
	for _, want := range []string{
		"Current Desktop Context",
		"mspaint (Sunset.png - Paint)",
		"Sky Gradient Brush",
		"Stand up and stretch",
		"User loves painting sunsets in Paint",
		"blend orange and purple sky colors",
	} {
		if !strings.Contains(sysInstr, want) {
			t.Fatalf("expected system_instruction to include %q", want)
		}
	}

	// 2. When a sensitive window is focused, desktop context MUST mask it and NEVER leak title into Gemini prompt
	host.activeApp = "1password"
	host.activeWindow = "1Password — Personal Vault Secret"
	if rr := doAuthReq(handler, http.MethodPost, "/api/live/session", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on masked /api/live/session, got %d", rr.Code)
	}
	maskedInstr, _ := lastCreateBody["system_instruction"].(string)
	if strings.Contains(maskedInstr, "Personal Vault Secret") {
		t.Fatal("CRITICAL: sensitive window title leaked into Gemini system_instruction!")
	}
	if !strings.Contains(maskedInstr, "[masked for privacy]") {
		t.Fatal("expected [masked for privacy] placeholder in desktop context for sensitive window")
	}

	// 3. POST /api/live/renew refreshes ephemeral token on the SAME interactionId and blocks traversal IDs
	if rr := doAuthReq(handler, http.MethodPost, "/api/live/renew", tok, map[string]string{"interactionId": "../evil"}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting path-traversal interactionId, got %d", rr.Code)
	}
	renewRR := doAuthReq(handler, http.MethodPost, "/api/live/renew", tok, map[string]string{"interactionId": "int_stage2_test_001"})
	if renewRR.Code != http.StatusOK {
		t.Fatalf("expected 200 renewing live token, got %d: %s", renewRR.Code, renewRR.Body.String())
	}
	var renewResp map[string]any
	_ = json.Unmarshal(renewRR.Body.Bytes(), &renewResp)
	if renewResp["interactionId"] != "int_stage2_test_001" || !strings.HasPrefix(renewResp["authToken"].(string), "auth_tokens/") {
		t.Fatalf("unexpected renew response: %+v", renewResp)
	}
}
