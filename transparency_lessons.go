package main

import (
	"encoding/base64"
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
// Feature 2: "What Was Sent to Google" Transparency Log
// =========================================================================

const maxSentLogEntries = 120

// SentPayloadEntry describes one outbound payload sent to Google Gemini (screenshot,
// local file, clipboard snippet, or live session), strictly redacted of secrets.
type SentPayloadEntry struct {
	ID              string   `json:"id"`
	Timestamp       string   `json:"timestamp"`
	Kind            string   `json:"kind"` // "screenshot" | "file" | "clipboard" | "live_session"
	Destination     string   `json:"destination"`
	Source          string   `json:"source"`
	Summary         string   `json:"summary"`
	SizeBytes       int      `json:"sizeBytes,omitempty"`
	RedactedWindows []string `json:"redactedWindows,omitempty"`
	AIInitiated     bool     `json:"aiInitiated,omitempty"`
	UserConfirmed   bool     `json:"userConfirmed,omitempty"`
}

type TransparencyLog struct {
	mu        sync.Mutex
	path      string
	entries   []SentPayloadEntry
	recovered bool
}

func NewTransparencyLog(configDir string) *TransparencyLog {
	t := &TransparencyLog{
		path: filepath.Join(configDir, "sent_log.json"),
	}
	t.load()
	return t
}

func (t *TransparencyLog) load() {
	if t == nil || t.path == "" {
		return
	}
	var list []SentPayloadEntry
	recovered, err := readJSONFileWithBackup(t.path, &list)
	if err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(list) > maxSentLogEntries {
		list = list[len(list)-maxSentLogEntries:]
	}
	t.entries = list
	t.recovered = recovered
}

func (t *TransparencyLog) saveLocked() {
	if t == nil || t.path == "" {
		return
	}
	if data, err := json.MarshalIndent(t.entries, "", "  "); err == nil {
		_ = writeFileAtomicWithBackup(t.path, data, 0o600)
	}
}

func (t *TransparencyLog) Record(entry SentPayloadEntry) SentPayloadEntry {
	if t == nil {
		return entry
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if entry.ID == "" {
		entry.ID = fmt.Sprintf("sent_%d", time.Now().UnixNano())
	}
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().Format(time.RFC3339)
	}
	if entry.Destination == "" {
		entry.Destination = "Google Gemini API"
	}
	entry.Summary = TruncateRunes(sanitizeAuditText(strings.TrimSpace(entry.Summary), 160), 160, "...")
	entry.Source = TruncateRunes(strings.TrimSpace(entry.Source), 64, "")
	t.entries = append(t.entries, entry)
	if len(t.entries) > maxSentLogEntries {
		t.entries = t.entries[len(t.entries)-maxSentLogEntries:]
	}
	t.saveLocked()
	return entry
}

func (t *TransparencyLog) List(kind string, limit int) []SentPayloadEntry {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	k := strings.ToLower(strings.TrimSpace(kind))
	if limit <= 0 || limit > maxSentLogEntries {
		limit = 50
	}
	out := make([]SentPayloadEntry, 0, min(limit, len(t.entries)))
	for i := len(t.entries) - 1; i >= 0 && len(out) < limit; i-- {
		e := t.entries[i]
		if k != "" && k != "all" && strings.ToLower(e.Kind) != k {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (t *TransparencyLog) SummaryCounts() map[string]int {
	counts := map[string]int{
		"total":        0,
		"screenshot":   0,
		"file":         0,
		"clipboard":    0,
		"live_session": 0,
	}
	if t == nil {
		return counts
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	counts["total"] = len(t.entries)
	for _, e := range t.entries {
		counts[e.Kind]++
	}
	return counts
}

func (t *TransparencyLog) Clear() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entries = nil
	t.saveLocked()
}

// =========================================================================
// Feature 4: Paint Coaching Lesson Recaps (Steps + Before/After Pictures)
// =========================================================================

const maxSavedLessons = 30

type LessonStep struct {
	Timestamp  string `json:"timestamp"`
	Text       string `json:"text"`
	ShapeCount int    `json:"shapeCount,omitempty"`
}

type LessonRecap struct {
	ID         string       `json:"id"`
	Subject    string       `json:"subject"`
	AppName    string       `json:"appName"`
	StartedAt  string       `json:"startedAt"`
	FinishedAt string       `json:"finishedAt,omitempty"`
	DurationS  int          `json:"durationSec,omitempty"`
	Summary    string       `json:"summary,omitempty"`
	Steps      []LessonStep `json:"steps"`
	HasBefore  bool         `json:"hasBefore"`
	HasAfter   bool         `json:"hasAfter"`
}

type LessonStore struct {
	mu        sync.Mutex
	dir       string
	imagesDir string
	path      string
	active    *LessonRecap
	activeAt  time.Time
	lessons   []LessonRecap
	recovered bool
}

func NewLessonStore(configDir string) *LessonStore {
	imgDir := filepath.Join(configDir, "lessons")
	_ = os.MkdirAll(imgDir, 0o700)
	ls := &LessonStore{
		dir:       configDir,
		imagesDir: imgDir,
		path:      filepath.Join(configDir, "lessons.json"),
	}
	ls.load()
	return ls
}

func (l *LessonStore) Recovered() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recovered
}

func (l *LessonStore) load() {
	var list []LessonRecap
	recovered, err := readJSONFileWithBackup(l.path, &list)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lessons = list
	l.recovered = recovered
}

func (l *LessonStore) saveLocked() {
	if len(l.lessons) > maxSavedLessons {
		// Clean up old images for pruned lessons
		for _, old := range l.lessons[maxSavedLessons:] {
			_ = os.Remove(filepath.Join(l.imagesDir, old.ID+"-before.jpg"))
			_ = os.Remove(filepath.Join(l.imagesDir, old.ID+"-after.jpg"))
		}
		l.lessons = l.lessons[:maxSavedLessons]
	}
	if data, err := json.MarshalIndent(l.lessons, "", "  "); err == nil {
		_ = writeFileAtomicWithBackup(l.path, data, 0o600)
	}
}

func (l *LessonStore) writeSnapshotLocked(lessonID, kind, jpegB64 string) bool {
	rawB64 := strings.TrimSpace(jpegB64)
	if rawB64 == "" {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil || len(raw) == 0 || len(raw) > 5<<20 {
		return false
	}
	dst := filepath.Join(l.imagesDir, fmt.Sprintf("%s-%s.jpg", lessonID, kind))
	if err := writeFileAtomic(dst, raw, 0o600); err != nil {
		return false
	}
	return true
}

func (l *LessonStore) StartLesson(subject, appName, beforeB64 string) LessonRecap {
	l.mu.Lock()
	defer l.mu.Unlock()
	subj := TruncateRunes(strings.TrimSpace(subject), 100, "")
	if subj == "" {
		subj = "Paint Practice Session"
	}
	app := TruncateRunes(strings.TrimSpace(appName), 60, "")
	if app == "" {
		app = "Microsoft Paint"
	}
	now := time.Now()
	id := fmt.Sprintf("lsn_%d", now.UnixNano())
	hasBefore := l.writeSnapshotLocked(id, "before", beforeB64)
	rec := LessonRecap{
		ID:        id,
		Subject:   subj,
		AppName:   app,
		StartedAt: now.Format(time.RFC3339),
		Steps:     []LessonStep{},
		HasBefore: hasBefore,
	}
	l.active = &rec
	l.activeAt = now
	return rec
}

func (l *LessonStore) RecordStep(text string, shapeCount int) (LessonRecap, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		return LessonRecap{}, false
	}
	clean := TruncateRunes(strings.TrimSpace(text), 200, "...")
	if clean == "" {
		return *l.active, true
	}
	if len(l.active.Steps) < 40 {
		l.active.Steps = append(l.active.Steps, LessonStep{
			Timestamp:  time.Now().Format("15:04:05"),
			Text:       clean,
			ShapeCount: shapeCount,
		})
	}
	return *l.active, true
}

func (l *LessonStore) FinishLesson(afterB64, summary string) (LessonRecap, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		return LessonRecap{}, false
	}
	rec := *l.active
	now := time.Now()
	rec.FinishedAt = now.Format(time.RFC3339)
	if !l.activeAt.IsZero() {
		sec := int(now.Sub(l.activeAt).Seconds())
		if sec < 1 {
			sec = 1
		}
		rec.DurationS = sec
	}
	rec.HasAfter = l.writeSnapshotLocked(rec.ID, "after", afterB64)
	cleanSum := TruncateRunes(strings.TrimSpace(summary), 300, "...")
	if cleanSum == "" {
		cleanSum = fmt.Sprintf("Completed %d guided steps in %s.", len(rec.Steps), rec.AppName)
	}
	rec.Summary = cleanSum

	l.lessons = append([]LessonRecap{rec}, l.lessons...)
	l.active = nil
	l.activeAt = time.Time{}
	l.saveLocked()
	return rec, true
}

func (l *LessonStore) Active() *LessonRecap {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active == nil {
		return nil
	}
	cp := *l.active
	cp.Steps = append([]LessonStep(nil), l.active.Steps...)
	return &cp
}

func (l *LessonStore) List() []LessonRecap {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LessonRecap, len(l.lessons))
	copy(out, l.lessons)
	return out
}

func (l *LessonStore) Delete(id string) bool {
	if l == nil || strings.TrimSpace(id) == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, item := range l.lessons {
		if item.ID == id {
			_ = os.Remove(filepath.Join(l.imagesDir, item.ID+"-before.jpg"))
			_ = os.Remove(filepath.Join(l.imagesDir, item.ID+"-after.jpg"))
			l.lessons = append(l.lessons[:i], l.lessons[i+1:]...)
			l.saveLocked()
			return true
		}
	}
	return false
}

func isValidLessonID(id string) bool {
	if !strings.HasPrefix(id, "lsn_") || len(id) < 8 || len(id) > 40 {
		return false
	}
	for i := 4; i < len(id); i++ {
		c := id[i]
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (l *LessonStore) ImagePath(id, kind string) (string, error) {
	if l == nil {
		return "", errors.New("lesson store unavailable")
	}
	if !isValidLessonID(id) {
		return "", errors.New("invalid lesson id")
	}
	if kind != "before" && kind != "after" {
		return "", errors.New("kind must be before or after")
	}
	p := filepath.Join(l.imagesDir, fmt.Sprintf("%s-%s.jpg", id, kind))
	if _, err := os.Stat(p); err != nil {
		return "", os.ErrNotExist
	}
	return p, nil
}
