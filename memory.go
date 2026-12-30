package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type MemoryItem struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Fact      string `json:"fact"`
	CreatedAt string `json:"createdAt"`
}

type ReminderItem struct {
	ID        string `json:"id"`
	Message   string `json:"message"`
	DueAtUnix int64  `json:"dueAtUnix"`
	DueAtISO  string `json:"dueAtIso"`
	Fired     bool   `json:"fired"`
}

type NoteEntry struct {
	Filename  string `json:"filename"`
	Title     string `json:"title"`
	Category  string `json:"category"`
	Preview   string `json:"preview"`
	UpdatedAt string `json:"updatedAt"`
	Path      string `json:"path"`
}

type ConversationTurn struct {
	ID        string `json:"id"`
	Source    string `json:"source"` // "user" | "model"
	Text      string `json:"text"`
	ActiveApp string `json:"activeApp,omitempty"`
	Timestamp string `json:"timestamp"`
}

const (
	maxStoredMemories      = 80
	maxConversationTurns   = 24
	maxConversationTurnLen = 500
	maxPromptMemories      = 25
	maxMemoryFactLen       = 360
)

type AssistantStore struct {
	mu             sync.RWMutex
	memPath        string
	remPath        string
	convPath       string
	notesDir       string
	memories       []MemoryItem
	reminders      []ReminderItem
	conversation   []ConversationTurn
	recoveredItems []string
}

func NewAssistantStore(configDir string) *AssistantStore {
	home, _ := os.UserHomeDir()
	notesDir := filepath.Join(home, "Documents", "Lavisto Notes")
	_ = os.MkdirAll(notesDir, 0o755)

	as := &AssistantStore{
		memPath:  filepath.Join(configDir, "memory.json"),
		remPath:  filepath.Join(configDir, "reminders.json"),
		convPath: filepath.Join(configDir, "conversation.json"),
		notesDir: notesDir,
	}
	as.load()
	return as
}

func (a *AssistantStore) NotesDir() string {
	return a.notesDir
}

func (a *AssistantStore) RecoveredItems() []string {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if len(a.recoveredItems) == 0 {
		return nil
	}
	out := make([]string, len(a.recoveredItems))
	copy(out, a.recoveredItems)
	return out
}

func (a *AssistantStore) load() {
	a.mu.Lock()
	defer a.mu.Unlock()

	if rec, err := readJSONFileWithBackup(a.memPath, &a.memories); err == nil && rec {
		a.recoveredItems = append(a.recoveredItems, "memories")
	}
	if rec, err := readJSONFileWithBackup(a.remPath, &a.reminders); err == nil && rec {
		a.recoveredItems = append(a.recoveredItems, "reminders")
	}
	if rec, err := readJSONFileWithBackup(a.convPath, &a.conversation); err == nil {
		if rec {
			a.recoveredItems = append(a.recoveredItems, "conversation")
		}
		if len(a.conversation) > maxConversationTurns {
			a.conversation = a.conversation[len(a.conversation)-maxConversationTurns:]
		}
	}
}

func (a *AssistantStore) saveMemoriesLocked() {
	if len(a.memories) > maxStoredMemories {
		a.memories = a.memories[len(a.memories)-maxStoredMemories:]
	}
	data, err := json.MarshalIndent(a.memories, "", "  ")
	if err == nil {
		_ = writeFileAtomicWithBackup(a.memPath, data, 0o600)
	}
}

func (a *AssistantStore) saveRemindersLocked() {
	data, err := json.MarshalIndent(a.reminders, "", "  ")
	if err == nil {
		_ = writeFileAtomicWithBackup(a.remPath, data, 0o600)
	}
}

func (a *AssistantStore) saveConversationLocked() {
	if len(a.conversation) > maxConversationTurns {
		a.conversation = a.conversation[len(a.conversation)-maxConversationTurns:]
	}
	data, err := json.MarshalIndent(a.conversation, "", "  ")
	if err == nil {
		_ = writeFileAtomicWithBackup(a.convPath, data, 0o600)
	}
}

func (a *AssistantStore) ListMemories() []MemoryItem {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]MemoryItem, len(a.memories))
	copy(out, a.memories)
	return out
}

func (a *AssistantStore) AddMemory(fact, category string) MemoryItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Redact API keys, tokens, and private key headers so secrets are never persisted in Living Memory.
	fact = sanitizeAuditText(fact, maxMemoryFactLen)
	category = strings.ToLower(sanitizeAuditText(category, 32))
	if category == "" {
		category = "general"
	}
	if fact == "" {
		return MemoryItem{}
	}
	// Deduplicate exact matches (case-insensitive)
	for _, m := range a.memories {
		if strings.EqualFold(m.Fact, fact) {
			return m
		}
	}
	item := MemoryItem{
		ID:        fmt.Sprintf("mem_%d", time.Now().UnixNano()),
		Category:  category,
		Fact:      fact,
		CreatedAt: time.Now().Format("2006-01-02 15:04"),
	}
	a.memories = append(a.memories, item)
	a.saveMemoriesLocked()
	return item
}

func (a *AssistantStore) DeleteMemoryByID(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, m := range a.memories {
		if m.ID == id {
			a.memories = append(a.memories[:i], a.memories[i+1:]...)
			a.saveMemoriesLocked()
			return true
		}
	}
	return false
}

func (a *AssistantStore) ForgetMemoryByQuery(query string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 0
	}
	kept := make([]MemoryItem, 0, len(a.memories))
	removed := 0
	for _, m := range a.memories {
		if strings.Contains(strings.ToLower(m.Fact), q) || strings.Contains(strings.ToLower(m.Category), q) {
			removed++
			continue
		}
		kept = append(kept, m)
	}
	if removed > 0 {
		a.memories = kept
		a.saveMemoriesLocked()
	}
	return removed
}

func tokenizeContextWords(s string) map[string]struct{} {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	out := make(map[string]struct{}, len(words))
	for _, w := range words {
		if len(w) >= 3 {
			out[w] = struct{}{}
		}
	}
	return out
}

// RelevantMemories ranks stored Living Memories by contextual keyword overlap,
// core profile/preference priority, and recency so prompts stay high-signal.
func (a *AssistantStore) RelevantMemories(contextText string, limit int) []MemoryItem {
	mems := a.ListMemories()
	if len(mems) == 0 {
		return nil
	}
	if limit <= 0 || limit > len(mems) {
		limit = len(mems)
	}
	ctxWords := tokenizeContextWords(contextText)
	type scoredMem struct {
		item  MemoryItem
		score int
		idx   int
	}
	scored := make([]scoredMem, len(mems))
	for i, m := range mems {
		sc := 0
		catLow := strings.ToLower(m.Category)
		if catLow == "profile" || catLow == "preference" {
			sc += 6
		}
		if len(ctxWords) > 0 {
			for w := range tokenizeContextWords(m.Fact + " " + m.Category) {
				if _, ok := ctxWords[w]; ok {
					sc += 10
				}
			}
		}
		// Slight recency boost for newer facts
		sc += (i * 3) / max(1, len(mems))
		scored[i] = scoredMem{item: m, score: sc, idx: i}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].idx > scored[j].idx
	})
	out := make([]MemoryItem, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, scored[i].item)
	}
	return out
}

func (a *AssistantStore) FormatMemoriesForPrompt() string {
	return a.FormatMemoriesForContext("", maxPromptMemories)
}

func (a *AssistantStore) FormatMemoriesForContext(contextText string, limit int) string {
	if limit <= 0 {
		limit = maxPromptMemories
	}
	mems := a.RelevantMemories(contextText, limit)
	if len(mems) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\nLiving Memory (things you remember about this user across sessions):\n")
	for _, m := range mems {
		sb.WriteString(fmt.Sprintf("- [%s] %s\n", m.Category, m.Fact))
	}
	return sb.String()
}

// RecordTurn persists a redacted user/model conversation turn for continuity across reconnects and restarts.
func (a *AssistantStore) RecordTurn(source, text, activeApp string) (ConversationTurn, bool) {
	src := strings.ToLower(strings.TrimSpace(source))
	if src != "user" && src != "model" {
		return ConversationTurn{}, false
	}
	cleanText := sanitizeAuditText(text, maxConversationTurnLen)
	if cleanText == "" {
		return ConversationTurn{}, false
	}
	cleanApp := sanitizeAuditText(activeApp, 48)

	a.mu.Lock()
	defer a.mu.Unlock()

	// Avoid duplicate consecutive identical turns (e.g. duplicate stop events)
	if n := len(a.conversation); n > 0 {
		last := a.conversation[n-1]
		if last.Source == src && strings.EqualFold(last.Text, cleanText) {
			return last, false
		}
	}
	turn := ConversationTurn{
		ID:        fmt.Sprintf("turn_%d", time.Now().UnixNano()),
		Source:    src,
		Text:      cleanText,
		ActiveApp: cleanApp,
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
	}
	a.conversation = append(a.conversation, turn)
	a.saveConversationLocked()
	return turn, true
}

func (a *AssistantStore) RecentTurns(limit int) []ConversationTurn {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if len(a.conversation) == 0 {
		return nil
	}
	if limit <= 0 || limit > len(a.conversation) {
		limit = len(a.conversation)
	}
	start := len(a.conversation) - limit
	out := make([]ConversationTurn, limit)
	copy(out, a.conversation[start:])
	return out
}

func (a *AssistantStore) ClearConversation() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.conversation = nil
	a.saveConversationLocked()
}

// FormatRecentConversationForPrompt returns a concise recap of recent turns so reconnects
// and restarts preserve conversational continuity without re-triggering a spoken turn.
func (a *AssistantStore) FormatRecentConversationForPrompt(maxTurns int) string {
	turns := a.RecentTurns(maxTurns)
	if len(turns) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\nRecent Conversation Continuity (do NOT repeat aloud unless asked; use silently for context):\n")
	for _, t := range turns {
		speaker := "User"
		if t.Source == "model" {
			speaker = "Assistant"
		}
		if t.ActiveApp != "" {
			sb.WriteString(fmt.Sprintf("- %s [%s]: %s\n", speaker, t.ActiveApp, t.Text))
		} else {
			sb.WriteString(fmt.Sprintf("- %s: %s\n", speaker, t.Text))
		}
	}
	return sb.String()
}

// Reminders
func (a *AssistantStore) ListReminders() []ReminderItem {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]ReminderItem, 0, len(a.reminders))
	for _, r := range a.reminders {
		if !r.Fired {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DueAtUnix < out[j].DueAtUnix })
	return out
}

func (a *AssistantStore) AddReminder(message string, minutes float64) ReminderItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	if minutes <= 0 {
		minutes = 1
	}
	due := time.Now().Add(time.Duration(minutes * float64(time.Minute)))
	item := ReminderItem{
		ID:        fmt.Sprintf("rem_%d", time.Now().UnixNano()),
		Message:   strings.TrimSpace(message),
		DueAtUnix: due.Unix(),
		DueAtISO:  due.Format(time.RFC3339),
		Fired:     false,
	}
	a.reminders = append(a.reminders, item)
	a.saveRemindersLocked()
	return item
}

func (a *AssistantStore) DeleteReminder(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i, r := range a.reminders {
		if r.ID == id {
			a.reminders = append(a.reminders[:i], a.reminders[i+1:]...)
			a.saveRemindersLocked()
			return true
		}
	}
	return false
}

func (a *AssistantStore) PopDueReminders() []ReminderItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().Unix()
	var due []ReminderItem
	changed := false
	for i := range a.reminders {
		if !a.reminders[i].Fired && a.reminders[i].DueAtUnix <= now {
			a.reminders[i].Fired = true
			due = append(due, a.reminders[i])
			changed = true
		}
	}
	if changed {
		// Prune old fired reminders beyond last 20
		kept := make([]ReminderItem, 0, len(a.reminders))
		for _, r := range a.reminders {
			if !r.Fired {
				kept = append(kept, r)
			}
		}
		a.reminders = kept
		a.saveRemindersLocked()
	}
	return due
}

// Voice Notes & Tasks saved as Markdown in Documents/Lavisto Notes
func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Quick Note"
	}
	var sb strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' {
			sb.WriteRune(r)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		out = "Note"
	}
	out = TruncateRunes(out, 48, "")
	return strings.ReplaceAll(out, " ", "-")
}

func (a *AssistantStore) SaveNote(title, content, category string) (NoteEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	_ = os.MkdirAll(a.notesDir, 0o755)
	if strings.TrimSpace(title) == "" {
		title = "Voice Note"
	}
	if strings.TrimSpace(category) == "" {
		category = "note"
	}
	now := time.Now()
	ts := now.Format("2006-01-02_15-04-05")
	slug := sanitizeFilename(title)

	// Guarantee collision-free filenames even when two notes with the same title
	// are saved within the same second.
	fname := fmt.Sprintf("%s_%s.md", ts, slug)
	fullPath := filepath.Join(a.notesDir, fname)
	if _, err := os.Stat(fullPath); err == nil {
		for seq := 2; seq <= 10000; seq++ {
			candidate := fmt.Sprintf("%s_%s-%d.md", ts, slug, seq)
			candidatePath := filepath.Join(a.notesDir, candidate)
			if _, statErr := os.Stat(candidatePath); os.IsNotExist(statErr) {
				fname = candidate
				fullPath = candidatePath
				break
			}
		}
	}

	md := fmt.Sprintf("# %s\n\n- Category: %s\n- Saved: %s\n\n%s\n",
		title, category, now.Format("2006-01-02 15:04"), strings.TrimSpace(content))
	if err := writeFileAtomic(fullPath, []byte(md), 0o644); err != nil {
		return NoteEntry{}, err
	}
	prev := TruncateRunes(strings.TrimSpace(content), 120, "...")
	return NoteEntry{
		Filename:  fname,
		Title:     title,
		Category:  category,
		Preview:   prev,
		UpdatedAt: now.Format("Jan 2, 15:04"),
		Path:      fullPath,
	}, nil
}

func (a *AssistantStore) ListNotes() []NoteEntry {
	entries, err := os.ReadDir(a.notesDir)
	if err != nil {
		return nil
	}
	var notes []NoteEntry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			continue
		}
		info, _ := e.Info()
		fullPath := filepath.Join(a.notesDir, e.Name())
		raw, _ := os.ReadFile(fullPath)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		title := strings.TrimSuffix(e.Name(), ".md")
		preview := ""
		if len(lines) > 0 && strings.HasPrefix(lines[0], "# ") {
			title = strings.TrimPrefix(lines[0], "# ")
		}
		for _, ln := range lines[1:] {
			ln = strings.TrimSpace(ln)
			if ln != "" && !strings.HasPrefix(ln, "- Category:") && !strings.HasPrefix(ln, "- Saved:") {
				preview = ln
				break
			}
		}
		preview = TruncateRunes(preview, 110, "...")
		updated := ""
		if info != nil {
			updated = info.ModTime().Format("Jan 2, 15:04")
		}
		notes = append(notes, NoteEntry{
			Filename:  e.Name(),
			Title:     title,
			Preview:   preview,
			UpdatedAt: updated,
			Path:      fullPath,
		})
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].Filename > notes[j].Filename })
	if len(notes) > 25 {
		notes = notes[:25]
	}
	return notes
}
