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

func (h *LinuxDevHost) Run(appURL string) {
	fmt.Printf("Lavisto Desktop Agent v%s dev server running at %s\n", AppVersion, appURL)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
}

func (h *LinuxDevHost) SetMode(mode string)          { log.Printf("[dev] SetMode(%s)", mode) }
func (h *LinuxDevHost) SetTopMost(top bool)          { log.Printf("[dev] SetTopMost(%v)", top) }
func (h *LinuxDevHost) SetFrameless(frameless bool)  { log.Printf("[dev] SetFrameless(%v)", frameless) }
func (h *LinuxDevHost) SetOpacity(percent int)       { log.Printf("[dev] SetOpacity(%d%%)", percent) }
func (h *LinuxDevHost) StartDrag()                   {}
func (h *LinuxDevHost) HideToTray()                  { log.Printf("[dev] HideToTray()") }
func (h *LinuxDevHost) Quit()                        { os.Exit(0) }
func (h *LinuxDevHost) GetActiveWindow() string      { return "Lavisto Desktop Agent (Preview)" }
func (h *LinuxDevHost) IsMeetingActive() (bool, string) { return false, "" }

func (h *LinuxDevHost) CaptureDesktopJPEG() (string, error) {
	return "", errors.New("desktop screen capture runs on Windows")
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

func platformGetAutoStart() bool       { return false }
func platformSetAutoStart(bool) error  { return nil }
func platformGetCopilotTakeover() bool { return false }
