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
	store *ConfigStore
}

func newPlatformHost(store *ConfigStore) *LinuxDevHost {
	return &LinuxDevHost{store: store}
}

func (h *LinuxDevHost) Run(appURL string) {
	fmt.Printf("Lavisto Desktop Agent dev server running at %s\n", appURL)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
}

func (h *LinuxDevHost) SetMode(mode string) {
	log.Printf("[dev] SetMode(%s)", mode)
}

func (h *LinuxDevHost) SetTopMost(top bool) {
	log.Printf("[dev] SetTopMost(%v)", top)
}

func (h *LinuxDevHost) HideToTray() {
	log.Printf("[dev] HideToTray()")
}

func (h *LinuxDevHost) Quit() {
	log.Printf("[dev] Quit()")
	os.Exit(0)
}

func (h *LinuxDevHost) GetActiveWindow() string {
	return "Lavisto Desktop Agent (Preview)"
}

func (h *LinuxDevHost) CaptureDesktopJPEG() (string, error) {
	return "", errors.New("desktop screen capture is available on Windows")
}

func (h *LinuxDevHost) OpenTarget(target string) error {
	log.Printf("[dev] OpenTarget(%s)", target)
	return nil
}

func (h *LinuxDevHost) CopyClipboard(text string) error {
	log.Printf("[dev] CopyClipboard(%d chars)", len(text))
	return nil
}

func platformGetAutoStart() bool {
	return false
}

func platformSetAutoStart(enabled bool) error {
	return nil
}
