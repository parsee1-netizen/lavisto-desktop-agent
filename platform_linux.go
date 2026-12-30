//go:build !windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

type LinuxDevHost struct {
	store          *ConfigStore
	replaceCopilot bool
}

func newPlatformHost(store *ConfigStore) *LinuxDevHost {
	return &LinuxDevHost{store: store, replaceCopilot: store.Get().ReplaceCopilot}
}

func (h *LinuxDevHost) Run(appURL, _ string) {
	fmt.Printf("Lavisto Desktop Agent v%s dev server running at %s\n", AppVersion, appURL)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
}

func (h *LinuxDevHost) SetMode(mode string)         { log.Printf("[dev] SetMode(%s)", mode) }
func (h *LinuxDevHost) SetTopMost(top bool)         { log.Printf("[dev] SetTopMost(%v)", top) }
func (h *LinuxDevHost) SetFrameless(frameless bool) { log.Printf("[dev] SetFrameless(%v)", frameless) }
func (h *LinuxDevHost) SetOpacity(percent int)      { log.Printf("[dev] SetOpacity(%d%%)", percent) }
func (h *LinuxDevHost) SnapWindow(corner string)    { log.Printf("[dev] SnapWindow(%s)", corner) }
func (h *LinuxDevHost) SetStartMinimized(minimized bool) {
	log.Printf("[dev] SetStartMinimized(%v)", minimized)
}
func (h *LinuxDevHost) StartDrag()                              {}
func (h *LinuxDevHost) HideToTray()                             { log.Printf("[dev] HideToTray()") }
func (h *LinuxDevHost) Quit()                                   { os.Exit(0) }
func (h *LinuxDevHost) GetActiveWindow() string                 { return "Lavisto Desktop Agent (Preview)" }
func (h *LinuxDevHost) GetActiveAppName() string                { return "DemoApp" }
func (h *LinuxDevHost) IsMeetingActive() (bool, string)         { return false, "" }
func (h *LinuxDevHost) ListVisibleWindows() []VisibleWindowInfo { return nil }
func (h *LinuxDevHost) SyncWebViewPermissions(cfg AppConfig) {
	log.Printf("[dev] SyncWebViewPermissions(onboarded=%v, paused=%v, cam=%v, mic=%v)", cfg.PrivacyOnboardingCompleted, cfg.PrivacyPaused, cfg.AllowCamera, cfg.AllowMicrophone)
}

func (h *LinuxDevHost) WatchUserSteps(stopCh <-chan struct{}, onStep func(RecordedAction)) {
	// Emit 2 simulated preview steps so local Linux tests can verify Follow-Me distillation
	onStep(RecordedAction{
		Timestamp:   "12:00:01",
		Kind:        "click",
		AppName:     "DemoApp",
		WindowTitle: "DemoApp - Workspace",
		RelX:        0.22,
		RelY:        0.15,
	})
	onStep(RecordedAction{
		Timestamp:   "12:00:03",
		Kind:        "hotkey",
		AppName:     "DemoApp",
		WindowTitle: "DemoApp - Workspace",
		Shortcut:    "Ctrl+S",
	})
	<-stopCh
}

func (h *LinuxDevHost) ReplayWorkflowActions(wf LearnedWorkflow, stopCh <-chan struct{}, onProgress func(string)) error {
	onProgress("Preview replay finished for " + wf.Title)
	return nil
}

func (h *LinuxDevHost) CaptureActiveMonitorJPEG() (string, ScreenBounds, error) {
	return "", ScreenBounds{Left: 0, Top: 0, Width: 1920, Height: 1080}, errors.New("desktop screen capture runs on Windows")
}

func (h *LinuxDevHost) CaptureDesktopJPEG() (string, error) {
	return "", errors.New("desktop screen capture runs on Windows")
}

func (h *LinuxDevHost) ShowSpotlight(screenX, screenY int) {
	log.Printf("[dev] ShowSpotlight(%d, %d)", screenX, screenY)
}

func (h *LinuxDevHost) ClickAt(screenX, screenY int, doubleClick bool) error {
	log.Printf("[dev] ClickAt(%d, %d, dbl=%v)", screenX, screenY, doubleClick)
	return nil
}

func (h *LinuxDevHost) OpenTarget(target string, extraApproved []string) error {
	log.Printf("[dev] OpenTarget(%s)", target)
	return nil
}

func (h *LinuxDevHost) CopyClipboard(text string) error {
	log.Printf("[dev] CopyClipboard(%d chars)", len(text))
	return nil
}

func (h *LinuxDevHost) ReadClipboard() (string, error) {
	return "Sample clipboard preview text", nil
}

func (h *LinuxDevHost) MediaControl(action string) error {
	log.Printf("[dev] MediaControl(%s)", action)
	return nil
}

func (h *LinuxDevHost) WindowsSystemControl(action string) error {
	log.Printf("[dev] WindowsSystemControl(%s)", action)
	return nil
}

func (h *LinuxDevHost) GetCopilotStatus() map[string]any {
	return map[string]any{
		"enabled":              h.replaceCopilot,
		"copilotHidden":        h.replaceCopilot,
		"winCRegistered":       h.replaceCopilot,
		"copilotKeyRegistered": h.replaceCopilot,
	}
}

func (h *LinuxDevHost) SetCopilotTakeover(enable bool) (map[string]any, error) {
	h.replaceCopilot = enable
	st := h.GetCopilotStatus()
	st["ok"] = true
	st["message"] = "Copilot takeover preview updated"
	return st, nil
}

func (h *LinuxDevHost) ShowCanvasGuide(shapes []GuideShape, bounds ScreenBounds, durationSec int) {
	log.Printf("[dev] ShowCanvasGuide(%d shapes, %ds)", len(shapes), durationSec)
}

func (h *LinuxDevHost) ClearCanvasGuide() {
	log.Printf("[dev] ClearCanvasGuide()")
}

func (h *LinuxDevHost) DrawMouseStroke(points []NormPoint, bounds ScreenBounds) error {
	log.Printf("[dev] DrawMouseStroke(%d pts)", len(points))
	return nil
}

func (h *LinuxDevHost) TypeTextIntoActiveApp(text string, pressEnter bool) error {
	log.Printf("[dev] TypeTextIntoActiveApp(%d chars, enter=%v)", len(text), pressEnter)
	return nil
}

func (h *LinuxDevHost) CaptureScreenRegionInteractive() (string, error) {
	return "", errors.New("interactive screen snip runs on Windows")
}

func (h *LinuxDevHost) UpdateSubtitleOverlay(enabled bool, speaker, text string) {
	log.Printf("[dev] SubtitleOverlay(enabled=%v, %s: %s)", enabled, speaker, text)
}

func (h *LinuxDevHost) OpenInPaint(filePath string) error {
	log.Printf("[dev] OpenInPaint(%s)", filePath)
	return nil
}

func (h *LinuxDevHost) EmergencyStopAutomation() {
	log.Printf("[dev] EmergencyStopAutomation()")
}

func (h *LinuxDevHost) ResetAutomationAbort() {}

func (h *LinuxDevHost) SetEmergencyStopHandler(_ func()) {}

func platformGetAutoStart() bool       { return false }
func platformSetAutoStart(bool) error  { return nil }
func platformGetCopilotTakeover() bool { return false }
