package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// =========================================================================
// STAGE 5: Workflow Automation — Learning Filter, Compaction, Replay Telemetry,
// Routine Reliability & Multi-Token Local File Search
// =========================================================================

type stepEmitterHost struct {
	spyDesktopHost
	stepsToEmit []RecordedAction
	replayErr   error
}

func (h *stepEmitterHost) WatchUserSteps(stopCh <-chan struct{}, onStep func(RecordedAction)) {
	for _, st := range h.stepsToEmit {
		onStep(st)
	}
	<-stopCh
}

func (h *stepEmitterHost) ReplayWorkflowActions(wf LearnedWorkflow, stopCh <-chan struct{}, onProgress func(string)) error {
	if onProgress != nil {
		onProgress("Executing " + wf.Title)
	}
	return h.replayErr
}

func TestStage5LearningPrivacyFilterCompactionAndMetadata(t *testing.T) {
	// 1. CompactRecordedActions drops blocked/sensitive steps, dangerous shortcuts, duplicate switches, and clamps coords
	raw := []RecordedAction{
		{Kind: "window_switch", AppName: "mspaint", WindowTitle: "Canvas - Paint"},
		{Kind: "window_switch", AppName: "mspaint", WindowTitle: "Canvas - Paint"}, // duplicate -> collapsed
		{Kind: "click", AppName: "1password", WindowTitle: "1Password Vault", RelX: 0.5, RelY: 0.5},
		{Kind: "hotkey", AppName: "mspaint", WindowTitle: "Canvas - Paint", Shortcut: "Win+R"},
		{Kind: "click", AppName: "mspaint", WindowTitle: "Canvas - Paint", RelX: 1.4, RelY: -0.2},
		{Kind: "hotkey", AppName: "mspaint", WindowTitle: "Canvas - Paint", Shortcut: "Ctrl+S"},
	}
	compacted := CompactRecordedActions(raw)
	if len(compacted) != 3 {
		t.Fatalf("expected 3 compacted actions, got %d: %+v", len(compacted), compacted)
	}
	if compacted[0].Kind != "window_switch" || compacted[1].Kind != "click" || compacted[2].Shortcut != "Ctrl+S" {
		t.Fatalf("unexpected compacted sequence: %+v", compacted)
	}
	if compacted[1].RelX != 1.0 || compacted[1].RelY != 0.0 {
		t.Fatalf("expected clamped coordinates (1, 0), got (%v, %v)", compacted[1].RelX, compacted[1].RelY)
	}
	if err := ValidateWorkflowForReplay(LearnedWorkflow{AppName: "mspaint", Actions: compacted}); err != nil {
		t.Fatalf("expected compacted workflow to pass replay validation, got %v", err)
	}

	// 2. Live Follow-Me recording drops sensitive/shell steps in real time before storing
	host := &stepEmitterHost{
		spyDesktopHost: *newSpyHost(t),
		stepsToEmit: []RecordedAction{
			{Kind: "click", AppName: "1password", WindowTitle: "1Password Vault", RelX: 0.5, RelY: 0.5, Screenshot: "MUST_NOT_RECORD"},
			{Kind: "hotkey", AppName: "powershell", WindowTitle: "Windows PowerShell", Shortcut: "Ctrl+C"},
			{Kind: "click", AppName: "mspaint", WindowTitle: "Sketch - Paint", RelX: 0.25, RelY: 0.35},
		},
	}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	srv.workflows.StartLearning("Paint brush", host)
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if srv.workflows.Status().StepCount == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	wf, err := srv.workflows.StopAndDistill("My Paint Flow", "", nil)
	if err != nil {
		t.Fatalf("StopAndDistill failed: %v", err)
	}
	if len(wf.Actions) != 1 || wf.Actions[0].AppName != "mspaint" {
		t.Fatalf("expected only mspaint step recorded, got %+v", wf.Actions)
	}

	// 3. POST /api/workflows renames/annotates workflow safely and redacts secrets
	updRR := doAuthReq(handler, http.MethodPost, "/api/workflows", tok, map[string]string{
		"id":      wf.ID,
		"title":   "Quick Brush Setup",
		"summary": "Selects brush without leaking AIzaSySecretShouldRedact9999",
	})
	if updRR.Code != http.StatusOK {
		t.Fatalf("expected 200 updating workflow metadata, got %d: %s", updRR.Code, updRR.Body.String())
	}
	updated, ok := srv.workflows.GetByID(wf.ID)
	if !ok || updated.Title != "Quick Brush Setup" || strings.Contains(updated.Summary, "AIzaSySecretShouldRedact") {
		t.Fatalf("unexpected updated workflow: %+v", updated)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/workflows", tok, map[string]string{"id": "nonexistent", "title": "X"}); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 updating nonexistent workflow, got %d", rr.Code)
	}
}

func TestStage5ReplayOutcomeTracking(t *testing.T) {
	host := &stepEmitterHost{
		spyDesktopHost: *newSpyHost(t),
	}
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	wf := LearnedWorkflow{
		ID:      "wf-outcome-1",
		AppName: "mspaint",
		Title:   "Paint Save",
		Actions: []RecordedAction{{Kind: "hotkey", AppName: "mspaint", Shortcut: "Ctrl+S"}},
	}
	srv.workflows.mu.Lock()
	srv.workflows.workflows = append(srv.workflows.workflows, wf)
	srv.workflows.mu.Unlock()

	// 1. Successful replay updates SuccessCount & LastOutcome="succeeded"
	if err := srv.workflows.StartReplay(wf.ID, host); err != nil {
		t.Fatalf("StartReplay failed: %v", err)
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && srv.workflows.Status().Replaying {
		time.Sleep(10 * time.Millisecond)
	}
	got, _ := srv.workflows.GetByID(wf.ID)
	if got.SuccessCount != 1 || got.LastOutcome != "succeeded" || got.LastRunAt == "" {
		t.Fatalf("expected SuccessCount=1 and LastOutcome=succeeded, got %+v", got)
	}

	// 2. Failed replay records FailCount, LastOutcome="failed", and sanitized LastError on /api/learn/status
	host.replayErr = errors.New("window closed (token Bearer secret_abc123456789)")
	srv.workflows.mu.Lock()
	srv.workflows.lastReplayAt = time.Time{} // bypass cooldown for test
	srv.workflows.mu.Unlock()

	if err := srv.workflows.StartReplay(wf.ID, host); err != nil {
		t.Fatalf("second StartReplay failed: %v", err)
	}
	deadline = time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && srv.workflows.Status().Replaying {
		time.Sleep(10 * time.Millisecond)
	}
	got2, _ := srv.workflows.GetByID(wf.ID)
	if got2.FailCount != 1 || got2.LastOutcome != "failed" || strings.Contains(got2.LastError, "secret_abc123456789") {
		t.Fatalf("unexpected failed replay stats: %+v", got2)
	}
	stRR := doAuthReq(handler, http.MethodGet, "/api/learn/status", tok, nil)
	if stRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/learn/status, got %d", stRR.Code)
	}
	var st LearnSessionStatus
	_ = json.Unmarshal(stRR.Body.Bytes(), &st)
	if st.LastReplayOutcome != "failed" || strings.Contains(st.LastReplayError, "secret_abc123456789") {
		t.Fatalf("unexpected /api/learn/status replay outcome: %+v", st)
	}
}

func TestStage5RoutineReliabilityAndMultiTokenFileSearch(t *testing.T) {
	// 1. Empty query must NOT accidentally match the first routine
	srv, handler, _ := newSpyTestServer(t, newSpyHost(t))
	tok := srv.SessionToken()
	if _, found := srv.routines.Find(""); found {
		t.Fatal("CRITICAL: RoutineStore.Find(\"\") must return false")
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/routines/run", tok, map[string]string{"name": ""}); rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 running routine with empty name, got %d", rr.Code)
	}

	// 2. Running a routine updates RunCount/LastRunAt and reports partial failures cleanly
	doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"customApprovedApps": "obs64"})
	customRt := srv.routines.Add(DesktopRoutine{
		Name:     "Stream Prep",
		OpenApps: []string{"notepad", "obs64"}, // obs64 needs confirmation -> should report in actionsFailed when unconfirmed
	})
	runRR := doAuthReq(handler, http.MethodPost, "/api/routines/run", tok, map[string]string{"id": customRt.ID})
	if runRR.Code != http.StatusOK {
		t.Fatalf("expected 200 running routine, got %d: %s", runRR.Code, runRR.Body.String())
	}
	var runResp struct {
		OK            bool     `json:"ok"`
		ActionsDone   []string `json:"actionsDone"`
		ActionsFailed []string `json:"actionsFailed"`
	}
	_ = json.Unmarshal(runRR.Body.Bytes(), &runResp)
	if len(runResp.ActionsDone) != 1 || len(runResp.ActionsFailed) != 1 {
		t.Fatalf("expected 1 done (notepad) and 1 failed/unconfirmed (obs64), got done=%v failed=%v", runResp.ActionsDone, runResp.ActionsFailed)
	}
	rtUpdated, _ := srv.routines.Find(customRt.ID)
	if rtUpdated.RunCount != 1 || rtUpdated.LastRunAt == "" {
		t.Fatalf("expected routine RunCount=1 and LastRunAt set, got %+v", rtUpdated)
	}

	// 3. Multi-token relevance search finds out-of-order words & ranks exact/filename matches first
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	docsDir := filepath.Join(tmpHome, "Documents")
	subDir := filepath.Join(docsDir, "finance")
	_ = os.MkdirAll(subDir, 0o755)

	exactFile := filepath.Join(docsDir, "2026_Q4_Budget_Final.pdf")
	folderOnlyMatch := filepath.Join(subDir, "q4_notes.txt")
	unrelated := filepath.Join(docsDir, "recipe.txt")
	_ = os.WriteFile(exactFile, []byte("%PDF-1.7"), 0o600)
	_ = os.WriteFile(folderOnlyMatch, []byte("notes"), 0o600)
	_ = os.WriteFile(unrelated, []byte("pasta"), 0o600)

	hits := SearchLocalFiles("budget q4", "")
	if len(hits) != 1 || hits[0].Name != "2026_Q4_Budget_Final.pdf" {
		t.Fatalf("expected multi-token query 'budget q4' to match 2026_Q4_Budget_Final.pdf, got %+v", hits)
	}

	// Exact stem match outranks looser partial match
	exactStem := filepath.Join(docsDir, "report.txt")
	looseMatch := filepath.Join(docsDir, "my_old_report_draft_copy.txt")
	_ = os.WriteFile(exactStem, []byte("final"), 0o600)
	_ = os.WriteFile(looseMatch, []byte("draft"), 0o600)
	hits2 := SearchLocalFiles("report", "txt")
	if len(hits2) < 2 || hits2[0].Name != "report.txt" {
		t.Fatalf("expected exact stem 'report.txt' ranked first, got %+v", hits2)
	}
}
