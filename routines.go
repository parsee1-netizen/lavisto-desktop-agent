package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// =========================================================================
// 1. Desktop Routines / 1-Command Macros (Paint Mode, Work Mode, Chill Mode)
// =========================================================================
type DesktopRoutine struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	OpenApps     []string `json:"openApps,omitempty"`
	WindowMode   string   `json:"windowMode,omitempty"`  // "" | "mini" | "floating" | "docked" | "studio"
	Theme        string   `json:"theme,omitempty"`       // "" | "dark_mode" | "light_mode"
	ScreenWatch  bool     `json:"screenWatch,omitempty"` // turn on continuous screen watch
	FocusMinutes int      `json:"focusMinutes,omitempty"`
	MediaAction  string   `json:"mediaAction,omitempty"` // "" | "play_pause"
	PromptCue    string   `json:"promptCue,omitempty"`   // optional voice cue sent to live session
	Builtin      bool     `json:"builtin,omitempty"`
	RunCount     int      `json:"runCount,omitempty"`
	LastRunAt    string   `json:"lastRunAt,omitempty"`
}

type RoutineStore struct {
	mu        sync.RWMutex
	path      string
	routines  []DesktopRoutine
	recovered bool
}

func defaultRoutines() []DesktopRoutine {
	return []DesktopRoutine{
		{
			ID:          "paint_mode",
			Name:        "Paint Mode",
			Description: "Opens Microsoft Paint, docks Lavisto to the side, turns on Screen Watch, and starts the Paint Coach",
			OpenApps:    []string{"mspaint"},
			WindowMode:  "docked",
			ScreenWatch: true,
			PromptCue:   "Paint Mode is now active! Microsoft Paint is open and I'm watching your screen. Ask what you'd like to paint today so I can spotlight tools and project a glowing tracing guide onto your canvas!",
			Builtin:     true,
		},
		{
			ID:           "work_mode",
			Name:         "Work Mode",
			Description:  "Turns on Dark Mode, docks Lavisto right, sets a 25-minute focus timer, and opens your browser",
			OpenApps:     []string{"chrome"},
			WindowMode:   "docked",
			Theme:        "dark_mode",
			FocusMinutes: 25,
			PromptCue:    "Work Mode is ON! Dark mode is set and your 25-minute focus timer has started. Let's crush your top priority — what are we working on first?",
			Builtin:      true,
		},
		{
			ID:          "chill_mode",
			Name:        "Chill Mode",
			Description: "Switches Lavisto to Mini Floating Orb and starts your music playback",
			WindowMode:  "mini",
			MediaAction: "play_pause",
			PromptCue:   "Chill Mode active — I've tucked into my mini orb and queued your music. Just call my name anytime.",
			Builtin:     true,
		},
	}
}

func NewRoutineStore(configDir string) *RoutineStore {
	rs := &RoutineStore{
		path:     filepath.Join(configDir, "routines.json"),
		routines: defaultRoutines(),
	}
	rs.load()
	return rs
}

func (r *RoutineStore) Recovered() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.recovered
}

func (r *RoutineStore) load() {
	r.mu.Lock()
	defer r.mu.Unlock()
	var loaded []DesktopRoutine
	recovered, err := readJSONFileWithBackup(r.path, &loaded)
	if err != nil {
		return
	}
	if len(loaded) > 0 {
		r.routines = loaded
		r.recovered = recovered
	}
}

const (
	MaxRoutineApps         = 5
	MaxRoutineFocusMinutes = 240
)

func (r *RoutineStore) saveLocked() {
	if data, err := json.MarshalIndent(r.routines, "", "  "); err == nil {
		_ = writeFileAtomicWithBackup(r.path, data, 0o600)
	}
}

func (r *RoutineStore) List() []DesktopRoutine {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]DesktopRoutine, len(r.routines))
	copy(out, r.routines)
	return out
}

func (r *RoutineStore) Find(query string) (DesktopRoutine, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return DesktopRoutine{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, rt := range r.routines {
		if strings.ToLower(rt.ID) == q || strings.ToLower(rt.Name) == q {
			return rt, true
		}
	}
	for _, rt := range r.routines {
		if strings.Contains(strings.ToLower(rt.Name), q) || strings.Contains(q, strings.ToLower(rt.Name)) {
			return rt, true
		}
	}
	return DesktopRoutine{}, false
}

func (r *RoutineStore) RecordRun(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.routines {
		if r.routines[i].ID == id {
			r.routines[i].RunCount++
			r.routines[i].LastRunAt = time.Now().Format("Jan 2, 15:04")
			r.saveLocked()
			return
		}
	}
}

func (r *RoutineStore) Add(rt DesktopRoutine) DesktopRoutine {
	r.mu.Lock()
	defer r.mu.Unlock()
	rt.Name = strings.TrimSpace(rt.Name)
	if rt.Name == "" {
		rt.Name = "My Routine"
	}
	if len(rt.Name) > 80 {
		rt.Name = rt.Name[:80]
	}
	if rt.ID == "" {
		rt.ID = fmt.Sprintf("rt_%d", time.Now().UnixNano())
	}

	// Sanitize & bound routine launch targets to prevent command injection or resource abuse.
	var safeApps []string
	for _, rawApp := range rt.OpenApps {
		if len(safeApps) >= MaxRoutineApps {
			break
		}
		app := strings.TrimSpace(rawApp)
		if app == "" || ContainsShellMetachars(app) {
			continue
		}
		low := strings.ToLower(app)
		stem := strings.TrimSuffix(low, ".exe")
		if blockedLaunchExecutables[low] || blockedLaunchExecutables[stem] {
			continue
		}
		safeApps = append(safeApps, app)
	}
	rt.OpenApps = safeApps

	switch rt.WindowMode {
	case "", "mini", "floating", "docked", "studio":
	default:
		rt.WindowMode = ""
	}
	switch rt.Theme {
	case "", "dark_mode", "light_mode":
	default:
		rt.Theme = ""
	}
	if rt.MediaAction != "" {
		if norm, err := ValidateMediaControlAction(rt.MediaAction); err == nil {
			rt.MediaAction = norm
		} else {
			rt.MediaAction = ""
		}
	}
	if rt.FocusMinutes < 0 {
		rt.FocusMinutes = 0
	}
	if rt.FocusMinutes > MaxRoutineFocusMinutes {
		rt.FocusMinutes = MaxRoutineFocusMinutes
	}

	if rt.Description == "" {
		var parts []string
		if len(rt.OpenApps) > 0 {
			parts = append(parts, "Opens "+strings.Join(rt.OpenApps, ", "))
		}
		if rt.WindowMode != "" {
			parts = append(parts, "Mode: "+rt.WindowMode)
		}
		if rt.FocusMinutes > 0 {
			parts = append(parts, fmt.Sprintf("%dm focus timer", rt.FocusMinutes))
		}
		if len(parts) == 0 {
			parts = append(parts, "Custom desktop routine")
		}
		rt.Description = strings.Join(parts, " · ")
	}
	r.routines = append(r.routines, rt)
	r.saveLocked()
	return rt
}

func (r *RoutineStore) Delete(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, rt := range r.routines {
		if rt.ID == id {
			r.routines = append(r.routines[:i], r.routines[i+1:]...)
			r.saveLocked()
			return true
		}
	}
	return false
}

// =========================================================================
// 2. Local File Finder (Safe Read-Only Search in Documents/Downloads/Desktop)
// =========================================================================
type LocalFileMatch struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Folder     string `json:"folder"`
	Ext        string `json:"ext"`
	SizeKB     int64  `json:"sizeKB"`
	ModifiedAt string `json:"modifiedAt"`
	modUnix    int64
}

func userArtDir() string {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Pictures", "Lavisto Art")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func safeUserRoots() []struct{ label, path string } {
	home, _ := os.UserHomeDir()
	return []struct{ label, path string }{
		{"Documents", filepath.Join(home, "Documents")},
		{"Downloads", filepath.Join(home, "Downloads")},
		{"Desktop", filepath.Join(home, "Desktop")},
		{"Lavisto Art", filepath.Join(home, "Pictures", "Lavisto Art")},
	}
}

func IsSafeUserFilePath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if HasUnsafeWindowsPathSyntax(trimmed) {
		return false
	}
	abs, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return false
	}
	// Resolve symlinks to prevent escaping allowed user folders via symlinked files or parent dirs.
	resolved := abs
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		resolved = eval
	} else if parentEval, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		resolved = filepath.Join(parentEval, filepath.Base(abs))
	}

	inRoot := false
	isExactRoot := false
	matchedRoot := ""
	lowResolved := strings.ToLower(resolved)
	for _, root := range safeUserRoots() {
		rootAbs, err := filepath.Abs(filepath.Clean(root.path))
		if err != nil {
			continue
		}
		rootEval := rootAbs
		if ev, err := filepath.EvalSymlinks(rootAbs); err == nil {
			rootEval = ev
		}
		lowRoot := strings.ToLower(rootEval)
		if lowResolved == lowRoot {
			inRoot = true
			isExactRoot = true
			matchedRoot = rootEval
			break
		}
		if strings.HasPrefix(lowResolved, lowRoot+string(os.PathSeparator)) {
			inRoot = true
			matchedRoot = rootEval
			break
		}
	}
	if !inRoot {
		return false
	}
	if isExactRoot {
		return true
	}

	// Reject any sensitive or hidden subfolder inside allowed user roots (e.g. Documents/.ssh, Desktop/Passwords, .git).
	if rel, err := filepath.Rel(matchedRoot, resolved); err != nil || HasSensitivePathSegment(rel) {
		return false
	}
	// Allow opening safe non-sensitive subdirectories (e.g., Documents/Lavisto Notes),
	// and reject blocked files/executables/secrets.
	if info, err := os.Stat(resolved); err == nil && info.IsDir() {
		return true
	}
	return !IsBlockedFilename(resolved)
}

func scoreLocalFileMatch(fnameLow, pathLow string, tokens []string) (int, bool) {
	if len(tokens) == 0 {
		return 1, true
	}
	fullQuery := strings.Join(tokens, " ")
	score := 0
	for _, tok := range tokens {
		inName := strings.Contains(fnameLow, tok)
		inPath := strings.Contains(pathLow, tok)
		if !inName && !inPath {
			return 0, false
		}
		if inName {
			score += 10
		} else {
			score += 4
		}
	}
	stem := strings.TrimSuffix(fnameLow, filepath.Ext(fnameLow))
	if stem == fullQuery || fnameLow == fullQuery {
		score += 30
	} else if strings.HasPrefix(fnameLow, fullQuery) {
		score += 15
	} else if strings.Contains(fnameLow, fullQuery) {
		score += 8
	}
	return score, true
}

func SearchLocalFiles(query, extFilter string) []LocalFileMatch {
	q := strings.ToLower(strings.TrimSpace(query))
	tokens := strings.Fields(q)
	ext := strings.ToLower(strings.TrimSpace(extFilter))
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}

	type scoredMatch struct {
		match LocalFileMatch
		score int
	}
	var scored []scoredMatch
	scanned := 0
	const maxScan = 4000

	for _, root := range safeUserRoots() {
		if _, err := os.Stat(root.path); err != nil {
			continue
		}
		baseDepth := strings.Count(filepath.Clean(root.path), string(os.PathSeparator))
		_ = filepath.WalkDir(root.path, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			scanned++
			if scanned > maxScan {
				return fs.SkipAll
			}
			// Never traverse or surface symlinks pointing outside user folders
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			depth := strings.Count(filepath.Clean(p), string(os.PathSeparator)) - baseDepth
			if d.IsDir() {
				name := strings.ToLower(d.Name())
				if depth > 0 && (depth > 3 || strings.HasPrefix(name, ".") || name == "node_modules" || name == ".git" || HasSensitivePathSegment(name)) {
					return filepath.SkipDir
				}
				return nil
			}
			fname := d.Name()
			if strings.HasPrefix(fname, ".") || strings.EqualFold(fname, "desktop.ini") || IsBlockedFilename(p) {
				return nil
			}
			fext := strings.ToLower(filepath.Ext(fname))
			if ext != "" && fext != ext {
				return nil
			}
			sc, ok := scoreLocalFileMatch(strings.ToLower(fname), strings.ToLower(p), tokens)
			if !ok {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			scored = append(scored, scoredMatch{
				score: sc,
				match: LocalFileMatch{
					Name:       fname,
					Path:       p,
					Folder:     root.label,
					Ext:        strings.TrimPrefix(fext, "."),
					SizeKB:     (info.Size() + 1023) / 1024,
					ModifiedAt: info.ModTime().Format("Jan 2, 2006 15:04"),
					modUnix:    info.ModTime().Unix(),
				},
			})
			return nil
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].match.modUnix > scored[j].match.modUnix
	})
	limit := min(15, len(scored))
	matches := make([]LocalFileMatch, 0, limit)
	for i := 0; i < limit; i++ {
		matches = append(matches, scored[i].match)
	}
	return matches
}

// =========================================================================
// 3. AI Art Reference & Image Generator (Paid Raster + Free-Tier SVG Fallback)
// =========================================================================
type GeneratedArtResult struct {
	Prompt   string `json:"prompt"`
	MimeType string `json:"mimeType"`
	DataURL  string `json:"dataUrl"`
	FilePath string `json:"filePath"`
	Filename string `json:"filename"`
	Mode     string `json:"mode"` // "raster" | "vector_svg"
}

func GenerateReferenceImageWithGemini(apiKey string, client *http.Client, prompt, aspectRatio string) (GeneratedArtResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return GeneratedArtResult{}, fmt.Errorf("Gemini API key is not configured")
	}
	p := strings.TrimSpace(prompt)
	if p == "" {
		return GeneratedArtResult{}, fmt.Errorf("image prompt is required")
	}
	if aspectRatio == "" {
		aspectRatio = "1:1"
	}

	artDir := userArtDir()
	ts := time.Now().Format("2006-01-02_15-04-05")
	slug := sanitizeFilename(p)

	// 1. Try Gemini 3.1 Flash-Lite Image on v1beta (Paid Tier raster generation)
	imgBody := map[string]any{
		"model":               "gemini-3.1-flash-lite-image",
		"store":               false,
		"input":               p,
		"response_modalities": []string{"text", "image"},
		"response_format": map[string]any{
			"type":         "image",
			"aspect_ratio": aspectRatio,
		},
	}
	b, _ := json.Marshal(imgBody)
	req, _ := http.NewRequest(http.MethodPost, "https://generativelanguage.googleapis.com/v1beta/interactions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	if resp, err := client.Do(req); err == nil {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var parsed struct {
				Steps []struct {
					Type    string `json:"type"`
					Content []struct {
						Type     string `json:"type"`
						MimeType string `json:"mime_type"`
						Data     string `json:"data"`
					} `json:"content"`
				} `json:"steps"`
			}
			if json.Unmarshal(raw, &parsed) == nil {
				for _, st := range parsed.Steps {
					for _, c := range st.Content {
						if c.Type == "image" && c.Data != "" {
							mime := c.MimeType
							if mime == "" {
								mime = "image/png"
							}
							ext := ".png"
							if strings.Contains(mime, "jpeg") || strings.Contains(mime, "jpg") {
								ext = ".jpg"
							}
							fname := fmt.Sprintf("%s_%s%s", ts, slug, ext)
							fullPath := filepath.Join(artDir, fname)
							if decoded, decErr := base64.StdEncoding.DecodeString(c.Data); decErr == nil {
								_ = writeFileAtomic(fullPath, decoded, 0o644)
							}
							return GeneratedArtResult{
								Prompt:   p,
								MimeType: mime,
								DataURL:  "data:" + mime + ";base64," + c.Data,
								FilePath: fullPath,
								Filename: fname,
								Mode:     "raster",
							}, nil
						}
					}
				}
			}
		}
	}

	// 2. Universal Free-Tier fallback: crisp, colorful SVG illustration via gemini-3.5-flash-lite
	svgPrompt := fmt.Sprintf(
		"Create a clean, colorful, beginner-friendly visual art reference illustration as a standalone SVG for: %q.\n"+
			"Requirements:\n"+
			"- Return ONLY valid <svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 640 640\" width=\"640\" height=\"640\">...</svg> with NO markdown fences and NO extra text.\n"+
			"- Use rich harmonious gradients, clear layered shapes, soft highlights, and clean outlines so someone painting in Microsoft Paint can easily use it as a visual reference.",
		p,
	)
	svgBody := map[string]any{
		"model":             "gemini-3.5-flash-lite",
		"store":             false,
		"generation_config": map[string]any{"thinking_level": "minimal"},
		"input":             svgPrompt,
	}
	sb, _ := json.Marshal(svgBody)
	_, sraw, err := DoGeminiJSON(client, globalAIReliability, "art_generate", http.MethodPost, "https://generativelanguage.googleapis.com/v1/interactions", apiKey, sb, 3)
	if err != nil {
		return GeneratedArtResult{}, err
	}
	var sparsed struct {
		Steps []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(sraw, &sparsed); err != nil {
		return GeneratedArtResult{}, err
	}
	var svgText strings.Builder
	for _, st := range sparsed.Steps {
		if st.Type == "model_output" {
			for _, c := range st.Content {
				if c.Type == "text" {
					svgText.WriteString(c.Text)
				}
			}
		}
	}
	svg := strings.TrimSpace(svgText.String())
	if start := strings.Index(svg, "<svg"); start >= 0 {
		if end := strings.LastIndex(svg, "</svg>"); end > start {
			svg = svg[start : end+len("</svg>")]
		}
	}
	if !strings.HasPrefix(svg, "<svg") {
		return GeneratedArtResult{}, fmt.Errorf("could not generate art reference")
	}
	fname := fmt.Sprintf("%s_%s.svg", ts, slug)
	fullPath := filepath.Join(artDir, fname)
	_ = writeFileAtomic(fullPath, []byte(svg), 0o644)
	b64 := base64.StdEncoding.EncodeToString([]byte(svg))
	return GeneratedArtResult{
		Prompt:   p,
		MimeType: "image/svg+xml",
		DataURL:  "data:image/svg+xml;base64," + b64,
		FilePath: fullPath,
		Filename: fname,
		Mode:     "vector_svg",
	}, nil
}
