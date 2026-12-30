package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const maxAuditEntries = 500

// AuditEntry records a security-relevant automation, launch, file, or privacy
// event using strictly redacted metadata (never raw typed text, clipboard
// contents, file bodies, URL query strings, or secrets).
type AuditEntry struct {
	Timestamp string `json:"timestamp"`
	Category  string `json:"category"`
	Action    string `json:"action"`
	Target    string `json:"target,omitempty"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason,omitempty"`
	Confirmed bool   `json:"confirmed"`
}

type AuditStore struct {
	mu      sync.Mutex
	path    string
	entries []AuditEntry
}

var auditSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`AIza[0-9A-Za-z\-_]{10,}`),
	regexp.MustCompile(`(?i)bearer\s+[0-9A-Za-z\-._~+/]+=*`),
	regexp.MustCompile(`sk_(live|test)_[0-9A-Za-z]{8,}`),
	regexp.MustCompile(`sk-[0-9A-Za-z]{12,}`),
	regexp.MustCompile(`LAVISTO-[A-Z]+-[0-9A-Z\-]{6,}`),
	regexp.MustCompile(`gh[pousr]_[0-9A-Za-z]{12,}`),
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]+-----`),
}

func NewAuditStore(configDir string) *AuditStore {
	as := &AuditStore{
		path: filepath.Join(configDir, "audit.json"),
	}
	as.load()
	return as
}

func (a *AuditStore) load() {
	a.mu.Lock()
	defer a.mu.Unlock()
	raw, err := os.ReadFile(a.path)
	if err != nil {
		return
	}
	var loaded []AuditEntry
	if json.Unmarshal(raw, &loaded) == nil {
		if len(loaded) > maxAuditEntries {
			loaded = loaded[len(loaded)-maxAuditEntries:]
		}
		a.entries = loaded
	}
}

func sanitizeAuditText(s string, maxLen int) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	for _, re := range auditSecretPatterns {
		trimmed = re.ReplaceAllString(trimmed, "[REDACTED]")
	}
	var b strings.Builder
	b.Grow(min(len(trimmed), maxLen))
	count := 0
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
		count++
		if count >= maxLen {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// SanitizeAuditURL strips credentials, query parameters, and fragments so
// tokens or private query terms are never written to the audit log.
func SanitizeAuditURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme == "" {
		return sanitizeAuditText(rawURL, 64)
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return sanitizeAuditText(u.String(), 120)
}

// SanitizeAuditFilePath records only the safe user root label and extension
// (never full user profile paths, private document titles, or file contents).
func SanitizeAuditFilePath(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	ext := strings.ToLower(filepath.Ext(clean))
	if ext == "" {
		ext = "(dir)"
	}
	lowClean := strings.ToLower(clean)
	for _, root := range safeUserRoots() {
		rootAbs, err := filepath.Abs(filepath.Clean(root.path))
		if err != nil {
			continue
		}
		if strings.HasPrefix(lowClean, strings.ToLower(rootAbs)) {
			return sanitizeAuditText(root.label+"/*"+ext, 64)
		}
	}
	return sanitizeAuditText("outside-root/*"+ext, 64)
}

func (a *AuditStore) Record(category, action, target, outcome, reason string, confirmed bool) {
	if a == nil {
		return
	}
	entry := AuditEntry{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Category:  sanitizeAuditText(category, 32),
		Action:    sanitizeAuditText(action, 48),
		Target:    sanitizeAuditText(target, 120),
		Outcome:   sanitizeAuditText(outcome, 24),
		Reason:    sanitizeAuditText(reason, 160),
		Confirmed: confirmed,
	}

	a.mu.Lock()
	a.entries = append(a.entries, entry)
	if len(a.entries) > maxAuditEntries {
		a.entries = a.entries[len(a.entries)-maxAuditEntries:]
	}
	snapshot := make([]AuditEntry, len(a.entries))
	copy(snapshot, a.entries)
	a.mu.Unlock()

	if data, err := json.MarshalIndent(snapshot, "", "  "); err == nil {
		_ = writeFileAtomic(a.path, data, 0o600)
	}
}

func (a *AuditStore) Recent(limit int) []AuditEntry {
	if a == nil {
		return nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > maxAuditEntries {
		limit = maxAuditEntries
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	total := len(a.entries)
	if total == 0 {
		return []AuditEntry{}
	}
	start := total - limit
	if start < 0 {
		start = 0
	}
	out := make([]AuditEntry, 0, total-start)
	// Return newest first for UI readability.
	for i := total - 1; i >= start; i-- {
		out = append(out, a.entries[i])
	}
	return out
}
