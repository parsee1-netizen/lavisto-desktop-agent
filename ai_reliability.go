package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// =========================================================================
// P2: AI Agent Reliability — Retry/Backoff, Circuit Breaker & Telemetry
// =========================================================================

type AICapabilityHealth struct {
	Capability       string `json:"capability"`
	TotalCalls       int    `json:"totalCalls"`
	SucceededCalls   int    `json:"succeededCalls"`
	FailedCalls      int    `json:"failedCalls"`
	ConsecutiveFails int    `json:"consecutiveFails"`
	CircuitOpen      bool   `json:"circuitOpen"`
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
	totalLatencyMs   int64
	lastError        string
	lastUpdated      time.Time
}

type AIReliabilityTracker struct {
	mu       sync.Mutex
	circuits map[string]*capabilityCircuit
}

var globalAIReliability = NewAIReliabilityTracker()

func NewAIReliabilityTracker() *AIReliabilityTracker {
	return &AIReliabilityTracker{
		circuits: make(map[string]*capabilityCircuit),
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

func (t *AIReliabilityTracker) Allow(cap string) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.getLocked(cap)
	if !c.openUntil.IsZero() && time.Now().Before(c.openUntil) {
		wait := int(time.Until(c.openUntil).Seconds()) + 1
		return fmt.Errorf("AI %s temporarily cooling down after repeated errors — retrying automatically in %ds", cap, wait)
	}
	return nil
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
	c.totalCalls++
	c.failedCalls++
	c.consecutiveFails++
	c.totalLatencyMs += latency.Milliseconds()
	c.lastError = errMsg
	c.lastUpdated = time.Now()
	// Open circuit briefly (20s) after 4 consecutive failures to avoid hammering a degraded endpoint
	if c.consecutiveFails >= 4 {
		c.openUntil = time.Now().Add(20 * time.Second)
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
			AvgLatencyMs:     avg,
			LastError:        c.lastError,
			LastUpdated:      ts,
		})
	}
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

// FriendlyGeminiError translates raw HTTP errors into actionable, user-friendly guidance.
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
		snippet := strings.TrimSpace(rawBody)
		if len(snippet) > 220 {
			snippet = snippet[:220] + "..."
		}
		return fmt.Sprintf("Gemini request failed (HTTP %d): %s", statusCode, snippet)
	}
}

// DoGeminiJSON executes a Gemini REST POST/GET request with circuit breaker, exponential backoff + jitter,
// Retry-After handling, and structured latency telemetry.
func DoGeminiJSON(client *http.Client, tracker *AIReliabilityTracker, capability, method, endpoint, apiKey string, payload []byte, maxAttempts int) (int, []byte, error) {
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
	start := time.Now()

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(350*(1<<(attempt-1)))*time.Millisecond + time.Duration(rand.Intn(180))*time.Millisecond
			if backoff > 4*time.Second {
				backoff = 4 * time.Second
			}
			time.Sleep(backoff)
		}

		var bodyReader io.Reader
		if len(payload) > 0 {
			bodyReader = bytes.NewReader(payload)
		}
		req, err := http.NewRequest(method, endpoint, bodyReader)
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
			lastErr = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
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
		// Respect Retry-After header when reasonable (<= 3s)
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if sec, convErr := strconv.Atoi(ra); convErr == nil && sec > 0 && sec <= 3 {
				time.Sleep(time.Duration(sec) * time.Second)
			}
		}
	}

	if lastErr != nil {
		tracker.RecordFailure(capability, time.Since(start), lastErr.Error())
		return 0, nil, fmt.Errorf("could not reach Gemini API after %d attempts: %w", maxAttempts, lastErr)
	}
	msg := FriendlyGeminiError(lastStatus, string(lastBody))
	tracker.RecordFailure(capability, time.Since(start), fmt.Sprintf("HTTP %d", lastStatus))
	return lastStatus, lastBody, errors.New(msg)
}

// ParseFlexibleJSON extracts and unmarshals the first valid JSON object even when wrapped in markdown fences or prose.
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
		return json.Unmarshal([]byte(trimmed[start:end+1]), dst)
	}
	return errors.New("no valid JSON object found in AI response")
}
