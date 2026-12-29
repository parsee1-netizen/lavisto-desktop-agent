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

type AssistantStore struct {
	mu           sync.RWMutex
	memPath      string
	remPath      string
	notesDir     string
	memories     []MemoryItem
	reminders    []ReminderItem
}

func NewAssistantStore(configDir string) *AssistantStore {
	home, _ := os.UserHomeDir()
	notesDir := filepath.Join(home, "Documents", "Lavisto Notes")
	_ = os.MkdirAll(notesDir, 0o755)

	as := &AssistantStore{
		memPath:  filepath.Join(configDir, "memory.json"),
		remPath:  filepath.Join(configDir, "reminders.json"),
		notesDir: notesDir,
	}
	as.load()
	return as
}

func (a *AssistantStore) NotesDir() string {
	return a.notesDir
}

func (a *AssistantStore) load() {
	a.mu.Lock()
	defer a.mu.Unlock()

	if data, err := os.ReadFile(a.memPath); err == nil {
		_ = json.Unmarshal(data, &a.memories)
	}
	if data, err := os.ReadFile(a.remPath); err == nil {
		_ = json.Unmarshal(data, &a.reminders)
	}
}

func (a *AssistantStore) saveMemoriesLocked() {
	if len(a.memories) > 60 {
		a.memories = a.memories[len(a.memories)-60:]
	}
	data, err := json.MarshalIndent(a.memories, "", "  ")
	if err == nil {
		_ = os.WriteFile(a.memPath, data, 0o600)
	}
}

func (a *AssistantStore) saveRemindersLocked() {
	data, err := json.MarshalIndent(a.reminders, "", "  ")
	if err == nil {
		_ = os.WriteFile(a.remPath, data, 0o600)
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
	fact = strings.TrimSpace(fact)
	category = strings.TrimSpace(category)
	if category == "" {
		category = "general"
	}
	// Deduplicate exact matches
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

func (a *AssistantStore) FormatMemoriesForPrompt() string {
	mems := a.ListMemories()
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
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '-' || r == '_' {
			sb.WriteRune(r)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		out = "Note"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return strings.ReplaceAll(out, " ", "-")
}

func (a *AssistantStore) SaveNote(title, content, category string) (NoteEntry, error) {
	_ = os.MkdirAll(a.notesDir, 0o755)
	if strings.TrimSpace(title) == "" {
		title = "Voice Note"
	}
	if strings.TrimSpace(category) == "" {
		category = "note"
	}
	ts := time.Now().Format("2006-01-02_15-04-05")
	fname := fmt.Sprintf("%s_%s.md", ts, sanitizeFilename(title))
	fullPath := filepath.Join(a.notesDir, fname)

	md := fmt.Sprintf("# %s\n\n- Category: %s\n- Saved: %s\n\n%s\n",
		title, category, time.Now().Format("2006-01-02 15:04"), strings.TrimSpace(content))
	if err := os.WriteFile(fullPath, []byte(md), 0o644); err != nil {
		return NoteEntry{}, err
	}
	prev := strings.TrimSpace(content)
	if len(prev) > 120 {
		prev = prev[:120] + "..."
	}
	return NoteEntry{
		Filename:  fname,
		Title:     title,
		Category:  category,
		Preview:   prev,
		UpdatedAt: time.Now().Format("Jan 2, 15:04"),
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
		if len(preview) > 110 {
			preview = preview[:110] + "..."
		}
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
