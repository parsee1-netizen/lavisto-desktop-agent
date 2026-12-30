package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ScreenBounds struct {
	Left   int
	Top    int
	Width  int
	Height int
}

type NormPoint struct {
	X float64 `json:"x"` // 0.0..1.0
	Y float64 `json:"y"` // 0.0..1.0
}

type GuideShape struct {
	Type   string      `json:"type"`             // "circle" | "line" | "rect" | "polyline" | "text"
	X      float64     `json:"x,omitempty"`      // 0.0..1.0
	Y      float64     `json:"y,omitempty"`      // 0.0..1.0
	X2     float64     `json:"x2,omitempty"`     // 0.0..1.0
	Y2     float64     `json:"y2,omitempty"`     // 0.0..1.0
	Radius float64     `json:"radius,omitempty"` // 0.0..0.5 (fraction of min monitor dim)
	Points []NormPoint `json:"points,omitempty"` // for polyline / freehand trace guide
	Color  string      `json:"color,omitempty"`  // "gold" | "cyan" | "pink" | "green"
	Label  string      `json:"label,omitempty"`  // optional step label drawn beside shape
}

type RecordedAction struct {
	Index       int     `json:"index"`
	Timestamp   string  `json:"timestamp"`
	Kind        string  `json:"kind"` // "click" | "right_click" | "hotkey" | "window_switch"
	AppName     string  `json:"appName"`
	WindowTitle string  `json:"windowTitle"`
	RelX        float64 `json:"relX"`
	RelY        float64 `json:"relY"`
	ScreenX     int     `json:"screenX"`
	ScreenY     int     `json:"screenY"`
	Shortcut    string  `json:"shortcut,omitempty"`
	Description string  `json:"description,omitempty"`
	Screenshot  string  `json:"-"` // Annotated JPEG b64 held only in RAM during active learning session
}

type LearnedWorkflow struct {
	ID           string           `json:"id"`
	AppName      string           `json:"appName"`
	WindowHint   string           `json:"windowHint"`
	Title        string           `json:"title"`
	Summary      string           `json:"summary"`
	Steps        []string         `json:"steps"`
	Actions      []RecordedAction `json:"actions"`
	TimesUsed    int              `json:"timesUsed"`
	SuccessCount int              `json:"successCount,omitempty"`
	FailCount    int              `json:"failCount,omitempty"`
	LastRunAt    string           `json:"lastRunAt,omitempty"`
	LastOutcome  string           `json:"lastOutcome,omitempty"` // "succeeded" | "failed" | "stopped"
	LastError    string           `json:"lastError,omitempty"`
	CreatedAt    string           `json:"createdAt"`
}

type LearnSessionStatus struct {
	Active            bool             `json:"active"`
	Goal              string           `json:"goal"`
	TargetApp         string           `json:"targetApp"`
	StepCount         int              `json:"stepCount"`
	RecentSteps       []RecordedAction `json:"recentSteps"`
	Replaying         bool             `json:"replaying"`
	ReplayStatus      string           `json:"replayStatus"`
	LastReplayOutcome string           `json:"lastReplayOutcome,omitempty"`
	LastReplayError   string           `json:"lastReplayError,omitempty"`
}

const (
	MaxWorkflowReplaySteps    = 40
	MaxWorkflowReplayDuration = 90 * time.Second
	MinWorkflowReplayCooldown = 3 * time.Second
)

type WorkflowStore struct {
	mu                sync.RWMutex
	path              string
	workflows         []LearnedWorkflow
	learning          bool
	learnGoal         string
	targetApp         string
	recorded          []RecordedAction
	stopLearnCh       chan struct{}
	replaying         bool
	replayStatus      string
	lastReplayOutcome string
	lastReplayError   string
	stopReplayCh      chan struct{}
	replayDoneCh      chan struct{}
	lastReplayAt      time.Time
	recovered         bool
	neverWatchFn      func() []string
}

func NewWorkflowStore(configDir string) *WorkflowStore {
	ws := &WorkflowStore{
		path: filepath.Join(configDir, "workflows.json"),
	}
	ws.load()
	return ws
}

func (w *WorkflowStore) SetNeverWatchProvider(fn func() []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.neverWatchFn = fn
}

func (w *WorkflowStore) neverWatchLocked() []string {
	if w.neverWatchFn != nil {
		return w.neverWatchFn()
	}
	return nil
}

func (w *WorkflowStore) Recovered() bool {
	if w == nil {
		return false
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.recovered
}

func (w *WorkflowStore) load() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if recovered, err := readJSONFileWithBackup(w.path, &w.workflows); err == nil {
		w.recovered = recovered
	}
}

func (w *WorkflowStore) saveLocked() {
	if len(w.workflows) > 50 {
		w.workflows = w.workflows[len(w.workflows)-50:]
	}
	if data, err := json.MarshalIndent(w.workflows, "", "  "); err == nil {
		_ = writeFileAtomicWithBackup(w.path, data, 0o600)
	}
}

func (w *WorkflowStore) List() []LearnedWorkflow {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]LearnedWorkflow, len(w.workflows))
	copy(out, w.workflows)
	return out
}

func (w *WorkflowStore) MatchForApp(appName, windowTitle string) []LearnedWorkflow {
	w.mu.RLock()
	defer w.mu.RUnlock()
	appLow := strings.ToLower(strings.TrimSpace(appName))
	titleLow := strings.ToLower(strings.TrimSpace(windowTitle))
	if appLow == "" && titleLow == "" {
		return nil
	}
	var out []LearnedWorkflow
	for _, wf := range w.workflows {
		wfApp := strings.ToLower(strings.TrimSpace(wf.AppName))
		wfHint := strings.ToLower(strings.TrimSpace(wf.WindowHint))
		matched := false
		if wfApp != "" && appLow != "" && (strings.Contains(appLow, wfApp) || strings.Contains(wfApp, appLow)) {
			matched = true
		}
		if !matched && wfHint != "" && titleLow != "" && strings.Contains(titleLow, wfHint) {
			matched = true
		}
		if !matched && wfApp != "" && titleLow != "" && strings.Contains(titleLow, wfApp) {
			matched = true
		}
		if matched {
			out = append(out, wf)
		}
	}
	return out
}

func (w *WorkflowStore) GetByID(id string) (LearnedWorkflow, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	for _, wf := range w.workflows {
		if wf.ID == id {
			return wf, true
		}
	}
	return LearnedWorkflow{}, false
}

func (w *WorkflowStore) Delete(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, wf := range w.workflows {
		if wf.ID == id {
			w.workflows = append(w.workflows[:i], w.workflows[i+1:]...)
			w.saveLocked()
			return true
		}
	}
	return false
}

// UpdateMetadata safely renames or annotates an existing saved workflow without re-recording it.
func (w *WorkflowStore) UpdateMetadata(id, title, summary string) (LearnedWorkflow, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.workflows {
		if w.workflows[i].ID == id {
			if t := sanitizeAuditText(title, 100); t != "" {
				w.workflows[i].Title = t
			}
			if s := sanitizeAuditText(summary, 280); s != "" {
				w.workflows[i].Summary = s
			}
			w.saveLocked()
			return w.workflows[i], true
		}
	}
	return LearnedWorkflow{}, false
}

// CompactRecordedActions removes sensitive/blocked steps, drops dangerous shortcuts,
// collapses duplicate consecutive window switches, clamps click coordinates to [0,1],
// and re-indexes remaining actions so saved workflows replay cleanly.
func CompactRecordedActions(actions []RecordedAction) []RecordedAction {
	out := make([]RecordedAction, 0, len(actions))
	for _, a := range actions {
		if blocked, _ := IsBlockedAutomationApp(a.AppName, a.WindowTitle); blocked {
			continue
		}
		switch a.Kind {
		case "click", "double_click", "right_click":
			if a.RelX < 0 {
				a.RelX = 0
			} else if a.RelX > 1 {
				a.RelX = 1
			}
			if a.RelY < 0 {
				a.RelY = 0
			} else if a.RelY > 1 {
				a.RelY = 1
			}
		case "hotkey":
			a.Shortcut = strings.TrimSpace(a.Shortcut)
			if a.Shortcut == "" || IsDangerousShortcut(a.Shortcut) {
				continue
			}
		case "window_switch":
			if len(out) > 0 {
				prev := out[len(out)-1]
				if prev.Kind == "window_switch" && strings.EqualFold(prev.AppName, a.AppName) && strings.EqualFold(prev.WindowTitle, a.WindowTitle) {
					continue
				}
			}
		default:
			continue
		}
		a.Index = len(out) + 1
		out = append(out, a)
		if len(out) >= MaxWorkflowReplaySteps {
			break
		}
	}
	return out
}

func (w *WorkflowStore) Status() LearnSessionStatus {
	w.mu.RLock()
	defer w.mu.RUnlock()
	recent := w.recorded
	if len(recent) > 6 {
		recent = recent[len(recent)-6:]
	}
	cp := make([]RecordedAction, len(recent))
	copy(cp, recent)
	return LearnSessionStatus{
		Active:            w.learning,
		Goal:              w.learnGoal,
		TargetApp:         w.targetApp,
		StepCount:         len(w.recorded),
		RecentSteps:       cp,
		Replaying:         w.replaying,
		ReplayStatus:      w.replayStatus,
		LastReplayOutcome: w.lastReplayOutcome,
		LastReplayError:   w.lastReplayError,
	}
}

func (w *WorkflowStore) StartLearning(goal string, host DesktopHost) LearnSessionStatus {
	w.mu.Lock()
	if w.learning && w.stopLearnCh != nil {
		close(w.stopLearnCh)
	}
	w.learning = true
	w.learnGoal = strings.TrimSpace(goal)
	w.targetApp = ""
	w.recorded = nil
	stopCh := make(chan struct{})
	w.stopLearnCh = stopCh
	w.mu.Unlock()

	if host != nil {
		go host.WatchUserSteps(stopCh, func(act RecordedAction) {
			w.mu.RLock()
			neverWatch := w.neverWatchLocked()
			w.mu.RUnlock()
			// Privacy & safety filter: never record steps or screenshots from user Never-Watch apps, password managers, banking apps, or command shells.
			if blocked, _ := IsBlockedAutomationAppWithCustom(act.AppName, act.WindowTitle, neverWatch); blocked {
				return
			}
			if act.Kind == "hotkey" && IsDangerousShortcut(act.Shortcut) {
				return
			}
			w.mu.Lock()
			defer w.mu.Unlock()
			if !w.learning {
				return
			}
			act.Index = len(w.recorded) + 1
			if w.targetApp == "" && act.AppName != "" {
				w.targetApp = act.AppName
			}
			// Keep at most 25 steps per session; retain screenshots on up to 10 key steps to stay fast
			if len(w.recorded) >= 25 {
				return
			}
			shotCount := 0
			for _, r := range w.recorded {
				if r.Screenshot != "" {
					shotCount++
				}
			}
			if shotCount >= 10 {
				act.Screenshot = ""
			}
			w.recorded = append(w.recorded, act)
		})
	}
	return w.Status()
}

func (w *WorkflowStore) StopAndDistill(titleOverride, apiKey string, httpClient *http.Client) (LearnedWorkflow, error) {
	w.mu.Lock()
	if w.stopLearnCh != nil {
		close(w.stopLearnCh)
		w.stopLearnCh = nil
	}
	w.learning = false
	goal := w.learnGoal
	targetApp := w.targetApp
	rawActions := make([]RecordedAction, len(w.recorded))
	copy(rawActions, w.recorded)
	w.recorded = nil
	w.mu.Unlock()

	actions := CompactRecordedActions(rawActions)
	if len(actions) == 0 {
		return LearnedWorkflow{}, fmt.Errorf("no steps were recorded yet — open an app and click through a few steps while Follow-Me Learning is active")
	}

	if targetApp == "" {
		targetApp = actions[0].AppName
	}
	if targetApp == "" {
		targetApp = "Windows App"
	}

	// Build fallback summary & steps in case API key isn't set or offline
	wfTitle := strings.TrimSpace(titleOverride)
	if wfTitle == "" {
		wfTitle = strings.TrimSpace(goal)
	}
	if wfTitle == "" {
		wfTitle = fmt.Sprintf("How I use %s", targetApp)
	}

	fallbackSteps := make([]string, 0, len(actions))
	for _, a := range actions {
		switch a.Kind {
		case "hotkey":
			fallbackSteps = append(fallbackSteps, fmt.Sprintf("Press %s in %s (%s)", a.Shortcut, a.AppName, a.WindowTitle))
		case "right_click":
			fallbackSteps = append(fallbackSteps, fmt.Sprintf("Right-click at (%.0f%%, %.0f%%) in %s", a.RelX*100, a.RelY*100, a.WindowTitle))
		case "window_switch":
			fallbackSteps = append(fallbackSteps, fmt.Sprintf("Switch to %s (%s)", a.AppName, a.WindowTitle))
		default:
			fallbackSteps = append(fallbackSteps, fmt.Sprintf("Click at (%.0f%%, %.0f%%) in %s", a.RelX*100, a.RelY*100, a.WindowTitle))
		}
	}

	wf := LearnedWorkflow{
		ID:         fmt.Sprintf("wf_%d", time.Now().UnixNano()),
		AppName:    targetApp,
		WindowHint: targetApp,
		Title:      wfTitle,
		Summary:    fmt.Sprintf("Learned %d steps in %s.", len(actions), targetApp),
		Steps:      fallbackSteps,
		Actions:    actions,
		CreatedAt:  time.Now().Format("Jan 2, 15:04"),
	}

	// Use Gemini Helium multimodal Interactions API to visually understand EVERY button/menu clicked!
	if strings.TrimSpace(apiKey) != "" && httpClient != nil {
		if distilled, err := distillWithGeminiHelium(apiKey, httpClient, targetApp, wfTitle, actions); err == nil {
			if distilled.AppName != "" {
				wf.AppName = distilled.AppName
			}
			if distilled.WindowHint != "" {
				wf.WindowHint = distilled.WindowHint
			}
			if distilled.Title != "" {
				wf.Title = distilled.Title
			}
			if distilled.Summary != "" {
				wf.Summary = distilled.Summary
			}
			if len(distilled.Steps) > 0 {
				wf.Steps = distilled.Steps
			}
		}
	}

	// Strip temporary screenshots before persisting
	for i := range wf.Actions {
		wf.Actions[i].Screenshot = ""
	}

	w.mu.Lock()
	w.workflows = append(w.workflows, wf)
	w.saveLocked()
	w.mu.Unlock()

	return wf, nil
}

type distilledPayload struct {
	AppName    string   `json:"appName"`
	WindowHint string   `json:"windowHint"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Steps      []string `json:"steps"`
}

func distillWithGeminiHelium(apiKey string, client *http.Client, appName, goal string, actions []RecordedAction) (distilledPayload, error) {
	var logLines strings.Builder
	logLines.WriteString(fmt.Sprintf("The user showed Lavisto how they use the Windows application '%s' (goal: '%s').\n", appName, goal))
	logLines.WriteString("Below are the recorded steps and annotated screenshots (an orange ring marks where the user clicked).\n")
	logLines.WriteString("Analyze the exact UI buttons, menus, tabs, or shortcuts the user interacted with, and return ONLY valid JSON with keys: appName, windowHint, title, summary, steps (an array of clear, concise numbered-style instructions describing each step in plain human language).\n\nRecorded events:\n")

	inputs := []map[string]any{}
	for _, a := range actions {
		line := fmt.Sprintf("Step %d [%s]: app=%q window=%q", a.Index, a.Kind, a.AppName, a.WindowTitle)
		if a.Kind == "click" || a.Kind == "right_click" {
			line += fmt.Sprintf(" pos=(%.0f%%, %.0f%%)", a.RelX*100, a.RelY*100)
		}
		if a.Shortcut != "" {
			line += fmt.Sprintf(" shortcut=%s", a.Shortcut)
		}
		logLines.WriteString(line + "\n")
	}

	inputs = append(inputs, map[string]any{"type": "text", "text": logLines.String()})
	for _, a := range actions {
		if a.Screenshot != "" {
			inputs = append(inputs, map[string]any{
				"type": "text",
				"text": fmt.Sprintf("Screenshot for Step %d (%s in %s):", a.Index, a.Kind, a.WindowTitle),
			})
			inputs = append(inputs, map[string]any{
				"type":      "image",
				"mime_type": "image/jpeg",
				"data":      a.Screenshot,
			})
		}
	}

	reqBody := map[string]any{
		"model":             "gemini-3.5-flash-lite",
		"store":             false,
		"generation_config": map[string]any{"thinking_level": "minimal"},
		"input":             inputs,
	}
	b, _ := json.Marshal(reqBody)
	_, raw, err := DoGeminiJSON(client, globalAIReliability, "workflow_distill", http.MethodPost, "https://generativelanguage.googleapis.com/v1/interactions", apiKey, b, 3)
	if err != nil {
		return distilledPayload{}, err
	}

	var parsed struct {
		Steps []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return distilledPayload{}, err
	}
	var text strings.Builder
	for _, st := range parsed.Steps {
		if st.Type == "model_output" {
			for _, c := range st.Content {
				if c.Type == "text" {
					text.WriteString(c.Text)
				}
			}
		}
	}
	var out distilledPayload
	if err := ParseFlexibleJSON(text.String(), &out); err != nil {
		return distilledPayload{}, err
	}
	return out, nil
}

// ValidateWorkflowForReplay enforces safe workflow execution limits before
// starting any automated replay: step cap, valid action kinds, normalized
// coordinate bounds, dangerous-shortcut rejection, and sensitive/shell app blocking.
func ValidateWorkflowForReplay(wf LearnedWorkflow) error {
	if len(wf.Actions) == 0 {
		return fmt.Errorf("workflow has no recorded actions to replay")
	}
	if len(wf.Actions) > MaxWorkflowReplaySteps {
		return fmt.Errorf("workflow has %d actions, exceeding the safe replay limit of %d steps", len(wf.Actions), MaxWorkflowReplaySteps)
	}
	if blocked, label := IsBlockedAutomationApp(wf.AppName, wf.WindowHint); blocked {
		return fmt.Errorf("automated workflow replay is blocked for sensitive or system app (%s)", label)
	}
	for i, act := range wf.Actions {
		if blocked, label := IsBlockedAutomationApp(act.AppName, act.WindowTitle); blocked {
			return fmt.Errorf("step %d targets blocked sensitive or system app (%s)", i+1, label)
		}
		switch act.Kind {
		case "click", "double_click", "right_click":
			if act.RelX < 0 || act.RelX > 1 || act.RelY < 0 || act.RelY > 1 {
				return fmt.Errorf("step %d has out-of-bounds click coordinates", i+1)
			}
		case "hotkey":
			if strings.TrimSpace(act.Shortcut) == "" {
				return fmt.Errorf("step %d has an empty shortcut", i+1)
			}
			if IsDangerousShortcut(act.Shortcut) {
				return fmt.Errorf("step %d contains blocked destructive/system shortcut (%s)", i+1, act.Shortcut)
			}
		case "window_switch":
		default:
			return fmt.Errorf("step %d has unsupported action kind %q", i+1, act.Kind)
		}
	}
	return nil
}

func (w *WorkflowStore) StartReplay(id string, host DesktopHost) error {
	wf, ok := w.GetByID(id)
	if !ok {
		return fmt.Errorf("workflow not found")
	}
	if host == nil {
		return fmt.Errorf("desktop host unavailable")
	}
	if err := ValidateWorkflowForReplay(wf); err != nil {
		return err
	}

	w.mu.Lock()
	if !w.replaying && !w.lastReplayAt.IsZero() && time.Since(w.lastReplayAt) < MinWorkflowReplayCooldown {
		w.mu.Unlock()
		return fmt.Errorf("please wait a few seconds before starting another workflow replay")
	}
	var prevDone chan struct{}
	if w.replaying {
		if w.stopReplayCh != nil {
			close(w.stopReplayCh)
			w.stopReplayCh = nil
		}
		prevDone = w.replayDoneCh
	}
	w.mu.Unlock()

	// Wait briefly for any previous replay goroutine to exit before starting a new one
	// so two replays never overlap or race on desktop input.
	if prevDone != nil {
		select {
		case <-prevDone:
		case <-time.After(600 * time.Millisecond):
		}
	}

	w.mu.Lock()
	// Close any channel created during an interleaved call before replacing it.
	if w.stopReplayCh != nil {
		close(w.stopReplayCh)
	}
	w.replaying = true
	w.lastReplayAt = time.Now()
	w.lastReplayOutcome = "running"
	w.lastReplayError = ""
	w.replayStatus = fmt.Sprintf("Replaying '%s' (%d steps — Ctrl+Shift+X / ESC to stop)...", wf.Title, len(wf.Actions))
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	w.stopReplayCh = stopCh
	w.replayDoneCh = doneCh
	for i := range w.workflows {
		if w.workflows[i].ID == id {
			w.workflows[i].TimesUsed++
			w.workflows[i].LastRunAt = time.Now().Format("Jan 2, 15:04")
			w.saveLocked()
			break
		}
	}
	w.mu.Unlock()

	go func() {
		defer close(doneCh)
		// Hard wall-clock deadline scoped strictly to THIS replay's stopCh so
		// an expiring timer can never cancel a subsequent replay.
		timer := time.AfterFunc(MaxWorkflowReplayDuration, func() {
			w.stopReplayFor(stopCh)
		})
		defer timer.Stop()

		replayErr := host.ReplayWorkflowActions(wf, stopCh, func(msg string) {
			w.mu.Lock()
			if w.stopReplayCh == stopCh {
				w.replayStatus = msg
			}
			w.mu.Unlock()
		})

		stopped := false
		select {
		case <-stopCh:
			stopped = true
		default:
		}

		outcome := "succeeded"
		errMsg := ""
		if stopped {
			outcome = "stopped"
		} else if replayErr != nil {
			outcome = "failed"
			errMsg = sanitizeAuditText(replayErr.Error(), 160)
		}

		w.mu.Lock()
		for i := range w.workflows {
			if w.workflows[i].ID == id {
				w.workflows[i].LastOutcome = outcome
				w.workflows[i].LastError = errMsg
				if outcome == "succeeded" {
					w.workflows[i].SuccessCount++
				} else if outcome == "failed" {
					w.workflows[i].FailCount++
				}
				w.saveLocked()
				break
			}
		}
		if w.stopReplayCh == stopCh {
			w.replaying = false
			w.replayStatus = ""
			w.lastReplayOutcome = outcome
			w.lastReplayError = errMsg
			w.stopReplayCh = nil
			w.replayDoneCh = nil
		}
		w.mu.Unlock()
	}()
	return nil
}

func (w *WorkflowStore) stopReplayFor(targetCh chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopReplayCh != nil && w.stopReplayCh == targetCh {
		close(w.stopReplayCh)
		w.stopReplayCh = nil
		w.replaying = false
		w.replayStatus = ""
		w.lastReplayOutcome = "stopped"
	}
}

func (w *WorkflowStore) StopReplay() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopReplayCh != nil {
		close(w.stopReplayCh)
		w.stopReplayCh = nil
	}
	w.replaying = false
	w.replayStatus = ""
	w.lastReplayOutcome = "stopped"
}

// CancelLearning immediately stops any active Follow-Me step recording without persisting.
func (w *WorkflowStore) CancelLearning() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopLearnCh != nil {
		close(w.stopLearnCh)
		w.stopLearnCh = nil
	}
	w.learning = false
	w.recorded = nil
}

func (w *WorkflowStore) FormatWorkflowsForPrompt() string {
	list := w.List()
	if len(list) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\nLearned App Workflows (apps the user has taught you how they use):\n")
	for _, wf := range list {
		sb.WriteString(fmt.Sprintf("- App: %s | Workflow [%s]: %s — %s\n", wf.AppName, wf.ID, wf.Title, wf.Summary))
		for i, st := range wf.Steps {
			if i >= 8 {
				break
			}
			sb.WriteString(fmt.Sprintf("    %d. %s\n", i+1, st))
		}
	}
	return sb.String()
}

type LocatedUIElement struct {
	Found bool    `json:"found"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Label string  `json:"label"`
	Note  string  `json:"note"`
}

func LocateUIElementWithGeminiHelium(apiKey string, client *http.Client, screenshotB64, description string) (LocatedUIElement, error) {
	if strings.TrimSpace(apiKey) == "" {
		return LocatedUIElement{}, fmt.Errorf("Gemini API key is not configured")
	}
	prompt := fmt.Sprintf(
		"Look carefully at this Windows desktop screenshot and locate the center of the UI element described as: %q.\n"+
			"Return ONLY valid JSON with keys: found (boolean), x (number 0.0 to 1.0 from left edge), y (number 0.0 to 1.0 from top edge), label (short name of what you found), note (brief location description). If you cannot see the element, return {\"found\": false, \"x\": 0, \"y\": 0, \"label\": \"\", \"note\": \"not visible\"}.",
		description,
	)

	reqBody := map[string]any{
		"model":             "gemini-3.5-flash-lite",
		"store":             false,
		"generation_config": map[string]any{"thinking_level": "minimal"},
		"input": []map[string]any{
			{"type": "text", "text": prompt},
			{"type": "image", "mime_type": "image/jpeg", "data": screenshotB64},
		},
	}
	b, _ := json.Marshal(reqBody)
	_, raw, err := DoGeminiJSON(client, globalAIReliability, "vision_point", http.MethodPost, "https://generativelanguage.googleapis.com/v1/interactions", apiKey, b, 3)
	if err != nil {
		return LocatedUIElement{}, err
	}

	var parsed struct {
		Steps []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return LocatedUIElement{}, err
	}
	var text strings.Builder
	for _, st := range parsed.Steps {
		if st.Type == "model_output" {
			for _, c := range st.Content {
				if c.Type == "text" {
					text.WriteString(c.Text)
				}
			}
		}
	}
	var out LocatedUIElement
	if err := ParseFlexibleJSON(text.String(), &out); err != nil {
		return LocatedUIElement{}, err
	}
	if out.X < 0 || out.X > 1 || out.Y < 0 || out.Y > 1 {
		out.Found = false
	}
	return out, nil
}

type CanvasGuideResult struct {
	Title       string       `json:"title"`
	CanvasFound bool         `json:"canvasFound"`
	Steps       []string     `json:"steps"`
	Shapes      []GuideShape `json:"shapes"`
}

func GenerateCanvasGuideWithGeminiHelium(apiKey string, client *http.Client, screenshotB64, appName, subject string) (CanvasGuideResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return CanvasGuideResult{}, fmt.Errorf("Gemini API key is not configured")
	}
	prompt := fmt.Sprintf(
		"You are an interactive visual drawing & app coach looking at the user's Windows screen (active app: %q).\n"+
			"The user wants you to show them how to draw/paint: %q.\n"+
			"1. Locate the exact blank drawing canvas area inside the screenshot (strictly avoid toolbars, ribbons, color palettes, and borders!).\n"+
			"2. Create 3 to 9 simple, clear tracing guide shapes positioned strictly INSIDE that canvas area using normalized screen coordinates (0.0 to 1.0).\n"+
			"3. Also provide 4 to 6 short, friendly step-by-step painting instructions (including which Paint tools & colors to pick).\n"+
			"Return ONLY valid JSON matching:\n"+
			"{\"title\": \"...\", \"canvasFound\": true, \"steps\": [\"Step 1...\", \"Step 2...\"], \"shapes\": ["+
			"{\"type\": \"line\", \"x\": 0.25, \"y\": 0.62, \"x2\": 0.72, \"y2\": 0.62, \"color\": \"gold\", \"label\": \"1. Horizon\"},"+
			"{\"type\": \"circle\", \"x\": 0.50, \"y\": 0.45, \"radius\": 0.08, \"color\": \"cyan\", \"label\": \"2. Sun\"},"+
			"{\"type\": \"polyline\", \"points\": [{\"x\":0.25,\"y\":0.62},{\"x\":0.40,\"y\":0.42},{\"x\":0.55,\"y\":0.62}], \"color\": \"green\", \"label\": \"3. Mountain\"}"+
			"]}\n"+
			"Allowed shape types: circle, line, rect, polyline. Allowed colors: gold, cyan, pink, green.",
		appName, subject,
	)

	reqBody := map[string]any{
		"model":             "gemini-3.5-flash-lite",
		"store":             false,
		"generation_config": map[string]any{"thinking_level": "minimal"},
		"input": []map[string]any{
			{"type": "text", "text": prompt},
			{"type": "image", "mime_type": "image/jpeg", "data": screenshotB64},
		},
	}
	b, _ := json.Marshal(reqBody)
	_, raw, err := DoGeminiJSON(client, globalAIReliability, "canvas_guide", http.MethodPost, "https://generativelanguage.googleapis.com/v1/interactions", apiKey, b, 3)
	if err != nil {
		return CanvasGuideResult{}, err
	}

	var parsed struct {
		Steps []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return CanvasGuideResult{}, err
	}
	var text strings.Builder
	for _, st := range parsed.Steps {
		if st.Type == "model_output" {
			for _, c := range st.Content {
				if c.Type == "text" {
					text.WriteString(c.Text)
				}
			}
		}
	}
	var out CanvasGuideResult
	if err := ParseFlexibleJSON(text.String(), &out); err != nil {
		return CanvasGuideResult{}, err
	}
	return out, nil
}

type AnalyzedFileResult struct {
	Filename  string   `json:"filename"`
	Summary   string   `json:"summary"`
	KeyPoints []string `json:"keyPoints"`
	Context   string   `json:"context"`
}

// AnalyzeDroppedFileWithGemini reads a dropped PDF, image, or text/code document
// using gemini-3.5-flash-lite and returns a concise summary + rich context for Live Q&A.
func AnalyzeDroppedFileWithGemini(apiKey string, client *http.Client, filename, mimeType, dataB64, textContent, question string) (AnalyzedFileResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return AnalyzedFileResult{}, fmt.Errorf("Gemini API key is not configured")
	}
	q := strings.TrimSpace(question)
	if q == "" {
		q = "Summarize what this file is about and extract the most important facts, numbers, dates, or action items so I can answer follow-up voice questions about it."
	}

	prompt := fmt.Sprintf(
		"The user dropped a file named %q (mime: %q) onto their desktop AI companion.\n"+
			"Task: %s\n"+
			"Return ONLY valid JSON with keys:\n"+
			"- summary (string: 2-3 clear spoken-friendly sentences summarizing the file)\n"+
			"- keyPoints (array of 3-6 concise bullet strings with key facts, data, or code details)\n"+
			"- context (string: concise 600-1200 char reference digest containing names, numbers, dates, sections, or snippets so a voice assistant can accurately answer follow-up questions).",
		filename, mimeType, q,
	)

	inputs := []map[string]any{
		{"type": "text", "text": prompt},
	}

	lowMime := strings.ToLower(strings.TrimSpace(mimeType))
	if dataB64 != "" && strings.HasPrefix(lowMime, "image/") {
		inputs = append(inputs, map[string]any{
			"type":      "image",
			"mime_type": lowMime,
			"data":      dataB64,
		})
	} else if dataB64 != "" && lowMime == "application/pdf" {
		inputs = append(inputs, map[string]any{
			"type":      "document",
			"mime_type": "application/pdf",
			"data":      dataB64,
		})
	} else if strings.TrimSpace(textContent) != "" {
		snippet := textContent
		if len(snippet) > 48000 {
			snippet = snippet[:48000] + "\n...[truncated]..."
		}
		inputs = append(inputs, map[string]any{
			"type": "text",
			"text": fmt.Sprintf("File contents (%s):\n\n%s", filename, snippet),
		})
	} else {
		return AnalyzedFileResult{}, fmt.Errorf("unsupported or empty file — drop a PDF, image, or text/code file")
	}

	reqBody := map[string]any{
		"model":             "gemini-3.5-flash-lite",
		"store":             false,
		"generation_config": map[string]any{"thinking_level": "minimal"},
		"input":             inputs,
	}
	b, _ := json.Marshal(reqBody)
	_, raw, err := DoGeminiJSON(client, globalAIReliability, "file_analyze", http.MethodPost, "https://generativelanguage.googleapis.com/v1/interactions", apiKey, b, 3)
	if err != nil {
		return AnalyzedFileResult{}, err
	}

	var parsed struct {
		Steps []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return AnalyzedFileResult{}, err
	}
	var text strings.Builder
	for _, st := range parsed.Steps {
		if st.Type == "model_output" {
			for _, c := range st.Content {
				if c.Type == "text" {
					text.WriteString(c.Text)
				}
			}
		}
	}
	var out AnalyzedFileResult
	if err := ParseFlexibleJSON(text.String(), &out); err != nil {
		// Graceful fallback if model returned plain prose
		out = AnalyzedFileResult{
			Filename: filename,
			Summary:  strings.TrimSpace(text.String()),
			Context:  strings.TrimSpace(text.String()),
		}
	}
	out.Filename = filename
	return out, nil
}
