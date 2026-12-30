package main

import (
	"errors"
	"strings"
)

// WorkArea represents a monitor's usable desktop work area (excluding taskbar) in pixels.
type WorkArea struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// WindowRect represents an OS window's position and size in virtual desktop pixels.
type WindowRect struct {
	X      int32
	Y      int32
	Width  int32
	Height int32
}

func (wa WorkArea) Valid() bool {
	return wa.Right-wa.Left >= 320 && wa.Bottom-wa.Top >= 240
}

func (wa WorkArea) Width() int32  { return wa.Right - wa.Left }
func (wa WorkArea) Height() int32 { return wa.Bottom - wa.Top }

// NormalizeWindowMode returns a valid Lavisto window mode, defaulting to "floating".
func NormalizeWindowMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "mini":
		return "mini"
	case "docked":
		return "docked"
	case "studio":
		return "studio"
	default:
		return "floating"
	}
}

// ValidateSnapCorner validates a requested corner/edge snap preset.
func ValidateSnapCorner(corner string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(corner))
	switch c {
	case "bottom-right", "bottom-left", "top-right", "top-left", "center", "reset":
		return c, nil
	default:
		return "", errors.New("unsupported snap corner (use bottom-right, bottom-left, top-right, top-left, center, or reset)")
	}
}

// ClampWindowToWorkArea guarantees a window fits inside the active monitor's
// work area and never spawns off-screen when displays change or disconnect.
func ClampWindowToWorkArea(r WindowRect, wa WorkArea) WindowRect {
	if !wa.Valid() {
		wa = WorkArea{Left: 0, Top: 0, Right: 1280, Bottom: 720}
	}
	if r.Width < 160 {
		r.Width = 160
	}
	if r.Height < 160 {
		r.Height = 160
	}
	maxW := wa.Width()
	maxH := wa.Height()
	if r.Width > maxW {
		r.Width = maxW
	}
	if r.Height > maxH {
		r.Height = maxH
	}
	if r.X < wa.Left {
		r.X = wa.Left
	}
	if r.Y < wa.Top {
		r.Y = wa.Top
	}
	if r.X+r.Width > wa.Right {
		r.X = wa.Right - r.Width
	}
	if r.Y+r.Height > wa.Bottom {
		r.Y = wa.Bottom - r.Height
	}
	return r
}

func defaultSizeForMode(mode string, wa WorkArea) (int32, int32) {
	switch NormalizeWindowMode(mode) {
	case "mini":
		return 224, 224
	case "docked":
		w := int32(410)
		if wa.Width() < 900 {
			w = 350
		}
		return w, wa.Height()
	case "studio":
		w, h := int32(980), int32(700)
		if wa.Width() < w+32 {
			w = max(640, wa.Width()-32)
		}
		if wa.Height() < h+32 {
			h = max(480, wa.Height()-32)
		}
		return w, h
	default:
		return 370, 576
	}
}

// ComputeSnapRect computes a cleanly padded corner or centered window position inside wa.
func ComputeSnapRect(mode string, wa WorkArea, corner string) WindowRect {
	if !wa.Valid() {
		wa = WorkArea{Left: 0, Top: 0, Right: 1280, Bottom: 720}
	}
	m := NormalizeWindowMode(mode)
	w, h := defaultSizeForMode(m, wa)
	if m == "docked" {
		if corner == "top-left" || corner == "bottom-left" {
			return ClampWindowToWorkArea(WindowRect{X: wa.Left, Y: wa.Top, Width: w, Height: h}, wa)
		}
		return ClampWindowToWorkArea(WindowRect{X: wa.Right - w, Y: wa.Top, Width: w, Height: h}, wa)
	}

	pad := int32(20)
	if m == "mini" {
		pad = 24
	}
	var x, y int32
	switch strings.ToLower(strings.TrimSpace(corner)) {
	case "top-left":
		x, y = wa.Left+pad, wa.Top+pad
	case "top-right":
		x, y = wa.Right-w-pad, wa.Top+pad
	case "bottom-left":
		x, y = wa.Left+pad, wa.Bottom-h-pad
	case "center":
		x = wa.Left + (wa.Width()-w)/2
		y = wa.Top + (wa.Height()-h)/2
	default: // "bottom-right", "reset", ""
		x, y = wa.Right-w-pad, wa.Bottom-h-pad
	}
	return ClampWindowToWorkArea(WindowRect{X: x, Y: y, Width: w, Height: h}, wa)
}

// ComputeWindowRect calculates the target window rect for a mode, preserving a saved
// floating/mini position when valid and clamping it onto the current monitor work area.
func ComputeWindowRect(mode string, wa WorkArea, snapCorner string, savedX, savedY int32, hasSaved bool) WindowRect {
	if !wa.Valid() {
		wa = WorkArea{Left: 0, Top: 0, Right: 1280, Bottom: 720}
	}
	m := NormalizeWindowMode(mode)
	w, h := defaultSizeForMode(m, wa)
	switch m {
	case "docked":
		return ComputeSnapRect("docked", wa, snapCorner)
	case "studio":
		return ComputeSnapRect("studio", wa, "center")
	default:
		if hasSaved {
			return ClampWindowToWorkArea(WindowRect{X: savedX, Y: savedY, Width: w, Height: h}, wa)
		}
		if snapCorner == "" {
			snapCorner = "bottom-right"
		}
		return ComputeSnapRect(m, wa, snapCorner)
	}
}

// ShouldStartMinimized determines whether Lavisto should boot quietly into the system tray.
// CLI flags take precedence: --show forces visible; --minimized / --background forces tray start.
func ShouldStartMinimized(args []string, cfg AppConfig) bool {
	for _, arg := range args {
		switch strings.ToLower(strings.TrimSpace(arg)) {
		case "--show", "/show":
			return false
		case "--minimized", "-minimized", "--background", "--tray", "/minimized":
			return true
		}
	}
	return cfg.StartMinimized
}
