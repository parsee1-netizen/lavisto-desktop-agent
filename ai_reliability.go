package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// =========================================================================
// Stage 2 / P2: AI Agent Reliability — Retry/Backoff, Half-Open Circuit Breaker & Telemetry
// =========================================================================

type AICapabilityHealth struct {
	Capability       string `json:"capability"`
	TotalCalls       int    `json:"totalCalls"`
	SucceededCalls   int    `json:"succeededCalls"`
	FailedCalls      int    `json:"failedCalls"`
	ConsecutiveFails int    `json:"consecutiveFails"`
	CircuitOpen      bool   `json:"circuitOpen"`
	HalfOpenProbe    bool   `json:"halfOpenProbe,omitempty"`
	AvgLatencyMs     int64  `json:"avgLatencyMs"`
	LastError        string `json:"lastError,omitempty"`
	LastUpdated      string `json:"lastUpdated,omitempty"`
}

type capabilityCircuit struct {
	totalCalls       int
	succeededCalls   int
	failedCalls      int
	consecutiveFails int
	openUntil        time.Time
	probeInFlight    bool
	totalLatencyMs   int64
	lastError        string
	lastUpdated      time.Time
}

type AIReliabilityTracker struct {
	mu       sync.Mutex
	circuits map[string]*capabilityCircuit
	cooldown time.Duration
}

var globalAIReliability = NewAIReliabilityTracker()

func NewAIReliabilityTracker() *AIReliabilityTracker {
	return &AIReliabilityTracker{
		circuits: make(map[string]*capabilityCircuit),
		cooldown: 20 * time.Second,
	}
}

func (t *AIReliabilityTracker) getLocked(cap string) *capabilityCircuit {
	c, ok := t.circuits[cap]
	if !ok {
		c = &capabilityCircuit{}
		t.circuits[cap] = c
	}
	return c
}

// Allow implements a 3-state (closed / open / half-open) circuit breaker.
// When cooldown expires after an open circuit, Allow admits a single probe call
// so degraded upstream endpoints are not hit by a thundering herd.
func (t *AIReliabilityTracker) Allow(cap string) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.getLocked(cap)
	now := time.Now()
	if !c.openUntil.IsZero() {
		if now.Before(c.openUntil) {
			wait := int(time.Until(c.openUntil).Seconds()) + 1
			return fmt.Errorf("AI %s temporarily cooling down after repeated errors — retrying automatically in %ds", cap, wait)
		}
		// Cooldown elapsed: transition to half-open and allow one recovery probe.
		if c.probeInFlight {
			return fmt.Errorf("AI %s is probing recovery — please retry in a moment", cap)
		}
		c.probeInFlight = true
	}
	return nil
}

// ReleaseProbe clears an in-flight half-open probe when a caller cancels
// before receiving an upstream outcome.
func (t *AIReliabilityTracker) ReleaseProbe(cap string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if c, ok := t.circuits[cap]; ok {
		c.probeInFlight = false
	}
}

func (t *AIReliabilityTracker) RecordSuccess(cap string, latency time.Duration) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.getLocked(cap)
	c.totalCalls++
	c.succeededCalls++
	c.consecutiveFails = 0
	c.openUntil = time.Time{}
	c.probeInFlight = false
	c.totalLatencyMs += latency.Milliseconds()
	c.lastError = ""
	c.lastUpdated = time.Now()
}

func (t *AIReliabilityTracker) RecordFailure(cap string, latency time.Duration, errMsg string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.getLocked(cap)
	wasProbe := c.probeInFlight
	c.probeInFlight = false
	c.totalCalls++
	c.failedCalls++
	c.consecutiveFails++
	c.totalLatencyMs += latency.Milliseconds()
	c.lastError = sanitizeAuditText(errMsg, 180)
	c.lastUpdated = time.Now()
	cd := t.cooldown
	if cd <= 0 {
		cd = 20 * time.Second
	}
	// Open circuit briefly after 4 consecutive failures, or immediately re-open if a half-open probe fails.
	if c.consecutiveFails >= 4 || wasProbe {
		c.openUntil = time.Now().Add(cd)
	}
}

func (t *AIReliabilityTracker) Snapshot() []AICapabilityHealth {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	out := make([]AICapabilityHealth, 0, len(t.circuits))
	for name, c := range t.circuits {
		var avg int64
		if c.totalCalls > 0 {
			avg = c.totalLatencyMs / int64(c.totalCalls)
		}
		ts := ""
		if !c.lastUpdated.IsZero() {
			ts = c.lastUpdated.Format(time.RFC3339)
		}
		out = append(out, AICapabilityHealth{
			Capability:       name,
			TotalCalls:       c.totalCalls,
			SucceededCalls:   c.succeededCalls,
			FailedCalls:      c.failedCalls,
			ConsecutiveFails: c.consecutiveFails,
			CircuitOpen:      !c.openUntil.IsZero() && now.Before(c.openUntil),
			HalfOpenProbe:    c.probeInFlight,
			AvgLatencyMs:     avg,
			LastError:        c.lastError,
			LastUpdated:      ts,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Capability < out[j].Capability })
	return out
}

func (t *AIReliabilityTracker) OverallSuccessRate() float64 {
	if t == nil {
		return 100.0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	total, okCount := 0, 0
	for _, c := range t.circuits {
		total += c.totalCalls
		okCount += c.succeededCalls
	}
	if total == 0 {
		return 100.0
	}
	return float64(okCount) * 100.0 / float64(total)
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusInternalServerError ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func parseRetryAfter(val string, maxWait time.Duration) time.Duration {
	ra := strings.TrimSpace(val)
	if ra == "" {
		return 0
	}
	if sec, err := strconv.Atoi(ra); err == nil {
		if sec <= 0 {
			return 0
		}
		d := time.Duration(sec) * time.Second
		if d > maxWait {
			return maxWait
		}
		return d
	}
	if when, err := http.ParseTime(ra); err == nil {
		d := time.Until(when)
		if d <= 0 {
			return 0
		}
		if d > maxWait {
			return maxWait
		}
		return d
	}
	return 0
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// FriendlyGeminiError translates raw HTTP errors into actionable, user-friendly guidance
// while redacting any accidental secret tokens.
func FriendlyGeminiError(statusCode int, rawBody string) string {
	low := strings.ToLower(rawBody)
	switch {
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden || strings.Contains(low, "api_key_invalid"):
		return "Gemini API key was rejected (HTTP " + strconv.Itoa(statusCode) + "). Check or update your key in Studio → Desktop."
	case statusCode == http.StatusTooManyRequests || strings.Contains(low, "resource_exhausted") || strings.Contains(low, "quota"):
		return "Gemini rate limit or quota reached (HTTP 429). Please wait a moment and try again, or upgrade your API tier."
	case statusCode >= 500:
		return fmt.Sprintf("Gemini API had a temporary server hiccup (HTTP %d). Lavisto retried automatically — please try again shortly.", statusCode)
	default:
		snippet := sanitizeAuditText(rawBody, 220)
		return fmt.Sprintf("Gemini request failed (HTTP %d): %s", statusCode, snippet)
	}
}

// DoGeminiJSON executes a Gemini REST POST/GET request with circuit breaker, exponential backoff + jitter,
// Retry-After handling, and structured latency telemetry.
func DoGeminiJSON(client *http.Client, tracker *AIReliabilityTracker, capability, method, endpoint, apiKey string, payload []byte, maxAttempts int) (int, []byte, error) {
	return DoGeminiJSONWithContext(context.Background(), client, tracker, capability, method, endpoint, apiKey, payload, maxAttempts)
}

// DoGeminiJSONWithContext executes a context-aware Gemini REST request. Caller cancellations
// abort retries immediately without penalizing the capability's circuit breaker.
func DoGeminiJSONWithContext(ctx context.Context, client *http.Client, tracker *AIReliabilityTracker, capability, method, endpoint, apiKey string, payload []byte, maxAttempts int) (int, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if tracker == nil {
		tracker = globalAIReliability
	}
	if err := tracker.Allow(capability); err != nil {
		return http.StatusServiceUnavailable, nil, err
	}
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if maxAttempts > 4 {
		maxAttempts = 4
	}

	var lastStatus int
	var lastBody []byte
	var lastErr error
	var pendingRetryAfter time.Duration
	start := time.Now()

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(350*(1<<(attempt-1)))*time.Millisecond + time.Duration(rand.Intn(180))*time.Millisecond
			if pendingRetryAfter > backoff {
				backoff = pendingRetryAfter
			}
			if backoff > 4*time.Second {
				backoff = 4 * time.Second
			}
			pendingRetryAfter = 0
			if err := sleepWithContext(ctx, backoff); err != nil {
				tracker.ReleaseProbe(capability)
				return 0, nil, err
			}
		}

		var bodyReader io.Reader
		if len(payload) > 0 {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
		if err != nil {
			tracker.RecordFailure(capability, time.Since(start), err.Error())
			return 0, nil, err
		}
		if len(payload) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("x-goog-api-key", apiKey)

		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				tracker.ReleaseProbe(capability)
				return 0, nil, err
			}
			lastErr = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			if errors.Is(readErr, context.Canceled) {
				tracker.ReleaseProbe(capability)
				return 0, nil, readErr
			}
			lastErr = readErr
			continue
		}

		lastStatus = resp.StatusCode
		lastBody = raw
		lastErr = nil

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			tracker.RecordSuccess(capability, time.Since(start))
			return resp.StatusCode, raw, nil
		}

		if !isRetryableStatus(resp.StatusCode) {
			tracker.RecordFailure(capability, time.Since(start), fmt.Sprintf("HTTP %d", resp.StatusCode))
			return resp.StatusCode, raw, errors.New(FriendlyGeminiError(resp.StatusCode, string(raw)))
		}
		pendingRetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), 3*time.Second)
	}

	if lastErr != nil {
		tracker.RecordFailure(capability, time.Since(start), lastErr.Error())
		return 0, nil, fmt.Errorf("could not reach Gemini API after %d attempts: %w", maxAttempts, lastErr)
	}
	msg := FriendlyGeminiError(lastStatus, string(lastBody))
	tracker.RecordFailure(capability, time.Since(start), fmt.Sprintf("HTTP %d", lastStatus))
	return lastStatus, lastBody, errors.New(msg)
}

// ParseFlexibleJSON extracts and unmarshals the first valid JSON object or array even when wrapped in markdown fences or prose.
func ParseFlexibleJSON(rawText string, dst any) error {
	trimmed := strings.TrimSpace(rawText)
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```JSON")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	trimmed = strings.TrimSpace(trimmed)

	if err := json.Unmarshal([]byte(trimmed), dst); err == nil {
		return nil
	}
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(trimmed[start:end+1]), dst); err == nil {
			return nil
		}
	}
	aStart := strings.Index(trimmed, "[")
	aEnd := strings.LastIndex(trimmed, "]")
	if aStart >= 0 && aEnd > aStart {
		if err := json.Unmarshal([]byte(trimmed[aStart:aEnd+1]), dst); err == nil {
			return nil
		}
	}
	return errors.New("no valid JSON object found in AI response")
}
