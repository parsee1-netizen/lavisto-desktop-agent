//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	windowClassName = "LavistoDesktopAgentWindow"
	windowTitle     = "Lavisto Desktop Agent"

	wsOverlappedWindow = 0x00CF0000
	wsPopup            = 0x80000000
	wsThickFrame       = 0x00040000
	wsVisible          = 0x10000000

	wsExTopMost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExAppWindow   = 0x00040000
	wsExLayered     = 0x00080000

	gwlStyle    = ^uintptr(15) // -16
	gwlExStyle  = ^uintptr(19) // -20
	lwaColorKey = 0x00000001
	lwaAlpha    = 0x00000002

	swHide    = 0
	swShow    = 5
	swRestore = 9

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040

	hwndTopMost   = ^uintptr(0) // -1
	hwndNoTopMost = ^uintptr(1) // -2
	hwndBroadcast = 0xFFFF

	wmDestroy         = 0x0002
	wmMove            = 0x0003
	wmSize            = 0x0005
	wmActivate        = 0x0006
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	wmSettingChange   = 0x001A
	wmGetMinMax       = 0x0024
	wmDisplayChange   = 0x007E
	wmSetIcon         = 0x0080
	wmNCLButtonDown   = 0x00A1
	wmCommand         = 0x0111
	wmMoving          = 0x0216
	wmPowerBroadcast  = 0x0218
	wmExitSizeMove    = 0x0232
	wmDpiChanged      = 0x02E0
	wmHotKey          = 0x0312
	wmApp             = 0x8000
	wmTrayCallback    = wmApp + 1
	wmAppDispatch     = wmApp + 10

	pbtApmResumeSuspend   = 0x0007
	pbtApmResumeAutomatic = 0x0012

	htCaption = 2

	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	iconSmall = 0
	iconBig   = 1
	imageIcon = 1

	nimAdd    = 0x00000000
	nimDelete = 0x00000002
	nifMsg    = 0x00000001
	nifIcon   = 0x00000002
	nifTip    = 0x00000004

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	modControl          = 0x0002
	modShift            = 0x0004
	modWin              = 0x0008
	modNoRepeat         = 0x4000
	vkSpace             = 0x20
	vkLeft              = 0x25
	vkRight             = 0x27
	vkLWin              = 0x5B
	vkF23               = 0x86 // Physical Windows Copilot key sends Win+Shift+F23
	hotkeyToggle        = 1
	hotkeyMic           = 2
	hotkeyCopilotC      = 3 // Win+C
	hotkeyCopilotHw     = 4 // Win+Shift+F23 (Copilot hardware key)
	hotkeySnip          = 5 // Ctrl+Shift+S (Snip-to-Ask Region Capture)
	hotkeyPrivacy       = 6 // Ctrl+Shift+P (Instant Privacy Kill-Switch)
	hotkeyEmergencyStop = 7 // Ctrl+Shift+X (Global Emergency Stop for Automation)

	vkVolumeMute     = 0xAD
	vkVolumeDown     = 0xAE
	vkVolumeUp       = 0xAF
	vkMediaNextTrack = 0xB0
	vkMediaPrevTrack = 0xB1
	vkMediaPlayPause = 0xB3
	keyeventfKeyUp   = 0x0002

	spiGetWorkArea = 0x0030
	smCXScreen     = 0
	smCYScreen     = 1
	srccopy        = 0x00CC0020
	dibRGBColors   = 0
	biRGB          = 0
	cfUnicodeText  = 13
	gmemMoveable   = 0x0002

	idTrayToggle        = 1001
	idTrayFloating      = 1002
	idTrayMini          = 1003
	idTrayDocked        = 1004
	idTrayStudio        = 1005
	idTrayTopMost       = 1006
	idTrayFrameless     = 1007
	idTrayQuit          = 1008
	idTraySnapReset     = 1009
	idTrayPrivacy       = 1010
	idTrayEmergencyStop = 1011
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	modDwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	modOle32    = windows.NewLazySystemDLL("ole32.dll")

	procRegisterClassExW           = modUser32.NewProc("RegisterClassExW")
	procRegisterWindowMessageW     = modUser32.NewProc("RegisterWindowMessageW")
	procCreateWindowExW            = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW             = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow              = modUser32.NewProc("DestroyWindow")
	procShowWindow                 = modUser32.NewProc("ShowWindow")
	procUpdateWindow               = modUser32.NewProc("UpdateWindow")
	procSetWindowPos               = modUser32.NewProc("SetWindowPos")
	procGetWindowLongPtrW          = modUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW          = modUser32.NewProc("SetWindowLongPtrW")
	procSetLayeredWindowAttributes = modUser32.NewProc("SetLayeredWindowAttributes")
	procReleaseCapture             = modUser32.NewProc("ReleaseCapture")
	procSetForegroundWindow        = modUser32.NewProc("SetForegroundWindow")
	procIsWindowVisible            = modUser32.NewProc("IsWindowVisible")
	procFindWindowW                = modUser32.NewProc("FindWindowW")
	procGetMessageW                = modUser32.NewProc("GetMessageW")
	procPeekMessageW               = modUser32.NewProc("PeekMessageW")
	procTranslateMessage           = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW           = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage            = modUser32.NewProc("PostQuitMessage")
	procPostMessageW               = modUser32.NewProc("PostMessageW")
	procSendMessageW               = modUser32.NewProc("SendMessageW")
	procSendMessageTimeoutW        = modUser32.NewProc("SendMessageTimeoutW")
	procLoadImageW                 = modUser32.NewProc("LoadImageW")
	procLoadCursorW                = modUser32.NewProc("LoadCursorW")
	procMessageBoxW                = modUser32.NewProc("MessageBoxW")
	procSystemParametersInfoW      = modUser32.NewProc("SystemParametersInfoW")
	procGetSystemMetrics           = modUser32.NewProc("GetSystemMetrics")
	procGetForegroundWindow        = modUser32.NewProc("GetForegroundWindow")
	procGetWindowTextW             = modUser32.NewProc("GetWindowTextW")
	procGetWindowRect              = modUser32.NewProc("GetWindowRect")
	procGetWindowThreadProcessId   = modUser32.NewProc("GetWindowThreadProcessId")
	procGetAsyncKeyState           = modUser32.NewProc("GetAsyncKeyState")
	procSetCursorPos               = modUser32.NewProc("SetCursorPos")
	procMouseEvent                 = modUser32.NewProc("mouse_event")
	procEnumWindows                = modUser32.NewProc("EnumWindows")
	procMonitorFromWindow          = modUser32.NewProc("MonitorFromWindow")
	procMonitorFromPoint           = modUser32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW            = modUser32.NewProc("GetMonitorInfoW")
	procSetWindowRgn               = modUser32.NewProc("SetWindowRgn")
	procBeginPaint                 = modUser32.NewProc("BeginPaint")
	procEndPaint                   = modUser32.NewProc("EndPaint")
	procInvalidateRect             = modUser32.NewProc("InvalidateRect")
	procDrawTextW                  = modUser32.NewProc("DrawTextW")
	procFillRect                   = modUser32.NewProc("FillRect")
	procRegisterHotKey             = modUser32.NewProc("RegisterHotKey")
	procUnregisterHotKey           = modUser32.NewProc("UnregisterHotKey")
	procCreatePopupMenu            = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW                = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu             = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu                = modUser32.NewProc("DestroyMenu")
	procGetCursorPos               = modUser32.NewProc("GetCursorPos")
	procGetDC                      = modUser32.NewProc("GetDC")
	procReleaseDC                  = modUser32.NewProc("ReleaseDC")
	procOpenClipboard              = modUser32.NewProc("OpenClipboard")
	procEmptyClipboard             = modUser32.NewProc("EmptyClipboard")
	procGetClipboardData           = modUser32.NewProc("GetClipboardData")
	procSetClipboardData           = modUser32.NewProc("SetClipboardData")
	procCloseClipboard             = modUser32.NewProc("CloseClipboard")
	procRegisterClipboardFormatW   = modUser32.NewProc("RegisterClipboardFormatW")
	procIsClipboardFormatAvailable = modUser32.NewProc("IsClipboardFormatAvailable")
	procIsIconic                   = modUser32.NewProc("IsIconic")
	procKeybdEvent                 = modUser32.NewProc("keybd_event")
	procSendInput                  = modUser32.NewProc("SendInput")
	procLockWorkStation            = modUser32.NewProc("LockWorkStation")
	procSetProcessDpiAwareCtx      = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware         = modUser32.NewProc("SetProcessDPIAware")
	procDwmGetWindowAttribute      = modDwmapi.NewProc("DwmGetWindowAttribute")

	procGetModuleHandleW = modKernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = modKernel32.NewProc("GlobalAlloc")
	procGlobalFree       = modKernel32.NewProc("GlobalFree")
	procGlobalSize       = modKernel32.NewProc("GlobalSize")
	procGlobalLock       = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock     = modKernel32.NewProc("GlobalUnlock")

	procShellNotifyIconW = modShell32.NewProc("Shell_NotifyIconW")
	procShellExecuteW    = modShell32.NewProc("ShellExecuteW")

	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procGetDIBits              = modGdi32.NewProc("GetDIBits")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
	procCreateSolidBrush       = modGdi32.NewProc("CreateSolidBrush")
	procCreateEllipticRgn      = modGdi32.NewProc("CreateEllipticRgn")
	procCreatePen              = modGdi32.NewProc("CreatePen")
	procExtCreatePen           = modGdi32.NewProc("ExtCreatePen")
	procEllipse                = modGdi32.NewProc("Ellipse")
	procRectangle              = modGdi32.NewProc("Rectangle")
	procRoundRect              = modGdi32.NewProc("RoundRect")
	procCreateFontW            = modGdi32.NewProc("CreateFontW")
	procMoveToEx               = modGdi32.NewProc("MoveToEx")
	procLineTo                 = modGdi32.NewProc("LineTo")
	procSetBkMode              = modGdi32.NewProc("SetBkMode")
	procSetBkColor             = modGdi32.NewProc("SetBkColor")
	procSetTextColor           = modGdi32.NewProc("SetTextColor")
	procTextOutW               = modGdi32.NewProc("TextOutW")
	procGetStockObject         = modGdi32.NewProc("GetStockObject")

	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
	procCoInitializeEx        = modOle32.NewProc("CoInitializeEx")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type minMaxInfo struct {
	PtReserved     point
	PtMaxSize      point
	PtMaxPosition  point
	PtMinTrackSize point
	PtMaxTrackSize point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeoutOrVer    uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type logBrush struct {
	lbStyle uint32
	lbColor uint32
	lbHatch uintptr
}

// osPtr converts an OS-owned memory address (e.g. Win32 LPARAM or GlobalLock handle)
// into an unsafe.Pointer without tripping go vet's Go-heap uintptr heuristic.
func osPtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

type WindowsHost struct {
	store                *ConfigStore
	hwnd                 uintptr
	hIcon                uintptr
	chromium             *edge.Chromium
	alwaysOnTop          bool
	frameless            bool
	startMinimized       bool
	msgTaskbarCreated    uintptr
	replaceCopilot       bool
	winCRegistered       bool
	copilotKeyRegistered bool
	opacity              int
	mode                 string
	mutexHandle          windows.Handle

	extMu             sync.Mutex
	lastExternalHwnd  uintptr
	lastExternalTitle string
	lastExternalApp   string

	dispatchMu sync.Mutex
	dispatchQ  []func()

	automationAborted atomic.Bool
	emergencyMu       sync.Mutex
	onEmergencyStop   func()
}

func (h *WindowsHost) SetStartMinimized(minimized bool) {
	h.startMinimized = minimized
}

func (h *WindowsHost) SetEmergencyStopHandler(fn func()) {
	h.emergencyMu.Lock()
	h.onEmergencyStop = fn
	h.emergencyMu.Unlock()
}

func (h *WindowsHost) EmergencyStopAutomation() {
	h.automationAborted.Store(true)
	h.ClearCanvasGuide()
}

func (h *WindowsHost) ResetAutomationAbort() {
	h.automationAborted.Store(false)
}

var activeHost *WindowsHost

func newPlatformHost(store *ConfigStore) *WindowsHost {
	mutexName, _ := windows.UTF16PtrFromString("LavistoDesktopAgent_SingleInstance_v1")
	h, err := windows.CreateMutex(nil, false, mutexName)
	if err == windows.ERROR_ALREADY_EXISTS {
		cls, _ := windows.UTF16PtrFromString(windowClassName)
		existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
		if existing != 0 {
			// Ensure a tray-hidden instance becomes visible and focused immediately.
			procShowWindow.Call(existing, swShow)
			procShowWindow.Call(existing, swRestore)
			procSetForegroundWindow.Call(existing)
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil
	}

	cfg := store.Get()
	op := cfg.Opacity
	if op < 45 || op > 100 {
		op = 100
	}
	return &WindowsHost{
		store:          store,
		alwaysOnTop:    cfg.AlwaysOnTop,
		frameless:      cfg.FramelessFloating,
		replaceCopilot: cfg.ReplaceCopilot,
		opacity:        op,
		mode:           NormalizeWindowMode(cfg.WindowMode),
		mutexHandle:    h,
	}
}

func (h *WindowsHost) dispatch(fn func()) {
	h.dispatchMu.Lock()
	h.dispatchQ = append(h.dispatchQ, fn)
	h.dispatchMu.Unlock()
	if h.hwnd != 0 {
		procPostMessageW.Call(h.hwnd, wmAppDispatch, 0, 0)
	}
}

func (h *WindowsHost) drainDispatch() {
	h.dispatchMu.Lock()
	q := h.dispatchQ
	h.dispatchQ = nil
	h.dispatchMu.Unlock()
	for _, fn := range q {
		fn()
	}
}

func (h *WindowsHost) activeMonitorWorkArea() WorkArea {
	if h.hwnd != 0 {
		hMon, _, _ := procMonitorFromWindow.Call(h.hwnd, 2) // MONITOR_DEFAULTTONEAREST
		if hMon != 0 {
			var mi monitorInfo
			mi.cbSize = uint32(unsafe.Sizeof(mi))
			if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
				wa := WorkArea{
					Left:   mi.rcWork.Left,
					Top:    mi.rcWork.Top,
					Right:  mi.rcWork.Right,
					Bottom: mi.rcWork.Bottom,
				}
				if wa.Valid() {
					return wa
				}
			}
		}
	}
	var raw rect
	if r, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&raw)), 0); r != 0 {
		wa := WorkArea{Left: raw.Left, Top: raw.Top, Right: raw.Right, Bottom: raw.Bottom}
		if wa.Valid() {
			return wa
		}
	}
	return WorkArea{Left: 0, Top: 0, Right: 1280, Bottom: 720}
}

func (h *WindowsHost) positionForMode(mode string) (int32, int32, int32, int32) {
	wa := h.activeMonitorWorkArea()
	cfg := h.store.Get()
	r := ComputeWindowRect(mode, wa, cfg.SnapCorner, cfg.FloatingX, cfg.FloatingY, cfg.HasFloatingPos)
	return r.X, r.Y, r.Width, r.Height
}

func (h *WindowsHost) applySnap(corner string) {
	if h.hwnd == 0 {
		return
	}
	wa := h.activeMonitorWorkArea()
	r := ComputeSnapRect(h.mode, wa, corner)
	z := hwndNoTopMost
	if h.alwaysOnTop || h.mode == "docked" || h.mode == "mini" {
		z = hwndTopMost
	}
	procSetWindowPos.Call(h.hwnd, z, uintptr(r.X), uintptr(r.Y), uintptr(r.Width), uintptr(r.Height), swpShowWindow|swpFrameChanged)
	h.applyWindowRegion(r.Width, r.Height)
	if h.chromium != nil {
		h.chromium.Resize()
	}
}

func (h *WindowsHost) reclampCurrentWindow() {
	if h.hwnd == 0 {
		return
	}
	if h.mode == "docked" {
		h.applyMode("docked")
		return
	}
	var cur rect
	if ok, _, _ := procGetWindowRect.Call(h.hwnd, uintptr(unsafe.Pointer(&cur))); ok == 0 {
		return
	}
	wa := h.activeMonitorWorkArea()
	clamped := ClampWindowToWorkArea(WindowRect{
		X:      cur.Left,
		Y:      cur.Top,
		Width:  cur.Right - cur.Left,
		Height: cur.Bottom - cur.Top,
	}, wa)
	if clamped.X != cur.Left || clamped.Y != cur.Top || clamped.Width != (cur.Right-cur.Left) || clamped.Height != (cur.Bottom-cur.Top) {
		procSetWindowPos.Call(h.hwnd, 0, uintptr(clamped.X), uintptr(clamped.Y), uintptr(clamped.Width), uintptr(clamped.Height), swpNoZOrder|swpNoActivate)
		h.applyWindowRegion(clamped.Width, clamped.Height)
		if h.chromium != nil {
			h.chromium.Resize()
		}
	}
}

func (h *WindowsHost) persistCurrentFloatingPosition() {
	if h.hwnd == 0 || (h.mode != "floating" && h.mode != "mini") {
		return
	}
	var cur rect
	if ok, _, _ := procGetWindowRect.Call(h.hwnd, uintptr(unsafe.Pointer(&cur))); ok == 0 {
		return
	}
	wa := h.activeMonitorWorkArea()
	clamped := ClampWindowToWorkArea(WindowRect{
		X:      cur.Left,
		Y:      cur.Top,
		Width:  cur.Right - cur.Left,
		Height: cur.Bottom - cur.Top,
	}, wa)
	if clamped.X != cur.Left || clamped.Y != cur.Top {
		procSetWindowPos.Call(h.hwnd, 0, uintptr(clamped.X), uintptr(clamped.Y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	}
	if h.store != nil {
		_ = h.store.Update(func(c *AppConfig) {
			c.FloatingX = clamped.X
			c.FloatingY = clamped.Y
			c.HasFloatingPos = true
		})
	}
}

func (h *WindowsHost) shouldUseFrameless() bool {
	if h.mode == "docked" || h.mode == "mini" {
		return true
	}
	return h.frameless && h.mode == "floating"
}

func (h *WindowsHost) applyWindowRegion(w, ht int32) {
	if h.hwnd == 0 {
		return
	}
	if h.mode == "mini" {
		rgn, _, _ := procCreateEllipticRgn.Call(0, 0, uintptr(w), uintptr(ht))
		if rgn != 0 {
			procSetWindowRgn.Call(h.hwnd, rgn, 1)
			return
		}
	}
	procSetWindowRgn.Call(h.hwnd, 0, 1)
}

func (h *WindowsHost) applyWindowChrome() {
	if h.hwnd == 0 {
		return
	}
	var style uintptr
	if h.mode == "mini" {
		style = wsPopup | wsVisible
	} else if h.shouldUseFrameless() {
		style = wsPopup | wsThickFrame | wsVisible
	} else {
		style = wsOverlappedWindow | wsVisible
	}
	procSetWindowLongPtrW.Call(h.hwnd, gwlStyle, style)
	var round uint32 = 2
	procDwmSetWindowAttribute.Call(h.hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	procSetWindowPos.Call(h.hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpFrameChanged)
}

func (h *WindowsHost) applyOpacity() {
	if h.hwnd == 0 {
		return
	}
	ex, _, _ := procGetWindowLongPtrW.Call(h.hwnd, gwlExStyle)
	if h.opacity >= 100 {
		procSetWindowLongPtrW.Call(h.hwnd, gwlExStyle, ex&^uintptr(wsExLayered))
		return
	}
	procSetWindowLongPtrW.Call(h.hwnd, gwlExStyle, ex|wsExLayered)
	alpha := byte(h.opacity * 255 / 100)
	if alpha < 110 {
		alpha = 110
	}
	procSetLayeredWindowAttributes.Call(h.hwnd, 0, uintptr(alpha), lwaAlpha)
}

func (h *WindowsHost) applyTopMost() {
	if h.hwnd == 0 {
		return
	}
	z := hwndNoTopMost
	if h.alwaysOnTop {
		z = hwndTopMost
	}
	procSetWindowPos.Call(h.hwnd, z, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

func (h *WindowsHost) applyMode(mode string) {
	h.mode = NormalizeWindowMode(mode)
	if h.hwnd == 0 {
		return
	}
	h.applyWindowChrome()
	x, y, w, ht := h.positionForMode(h.mode)
	z := hwndNoTopMost
	if h.alwaysOnTop || h.mode == "docked" || h.mode == "mini" {
		z = hwndTopMost
	}
	procSetWindowPos.Call(h.hwnd, z, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), swpShowWindow|swpFrameChanged)
	h.applyWindowRegion(w, ht)
	if h.chromium != nil {
		h.chromium.Resize()
	}
}

func (h *WindowsHost) registerCopilotHotkeys() {
	if h.hwnd == 0 {
		return
	}
	procUnregisterHotKey.Call(h.hwnd, hotkeyCopilotC)
	procUnregisterHotKey.Call(h.hwnd, hotkeyCopilotHw)
	r1, _, _ := procRegisterHotKey.Call(h.hwnd, hotkeyCopilotC, modWin|modNoRepeat, uintptr('C'))
	r2, _, _ := procRegisterHotKey.Call(h.hwnd, hotkeyCopilotHw, modWin|modShift|modNoRepeat, vkF23)
	h.winCRegistered = r1 != 0
	h.copilotKeyRegistered = r2 != 0
}

func (h *WindowsHost) unregisterCopilotHotkeys() {
	if h.hwnd == 0 {
		return
	}
	procUnregisterHotKey.Call(h.hwnd, hotkeyCopilotC)
	procUnregisterHotKey.Call(h.hwnd, hotkeyCopilotHw)
	h.winCRegistered = false
	h.copilotKeyRegistered = false
}

func (h *WindowsHost) SetMode(mode string) { h.dispatch(func() { h.applyMode(mode) }) }
func (h *WindowsHost) SetTopMost(top bool) {
	h.dispatch(func() { h.alwaysOnTop = top; h.applyTopMost() })
}
func (h *WindowsHost) SetOpacity(percent int) {
	h.dispatch(func() { h.opacity = percent; h.applyOpacity() })
}
func (h *WindowsHost) SnapWindow(corner string) {
	h.dispatch(func() { h.applySnap(corner) })
}
func (h *WindowsHost) HideToTray() {
	h.dispatch(func() {
		if h.hwnd != 0 {
			procShowWindow.Call(h.hwnd, swHide)
		}
	})
}
func (h *WindowsHost) Quit() {
	h.dispatch(func() {
		if h.hwnd != 0 {
			procDestroyWindow.Call(h.hwnd)
		}
	})
}

func (h *WindowsHost) SetFrameless(frameless bool) {
	h.dispatch(func() {
		h.frameless = frameless
		h.applyWindowChrome()
		if h.chromium != nil {
			h.chromium.Resize()
		}
	})
}

func (h *WindowsHost) StartDrag() {
	h.dispatch(func() {
		if h.hwnd != 0 {
			procReleaseCapture.Call()
			procSendMessageW.Call(h.hwnd, wmNCLButtonDown, htCaption, 0)
		}
	})
}

func (h *WindowsHost) ToggleVisible() {
	if h.hwnd == 0 {
		return
	}
	vis, _, _ := procIsWindowVisible.Call(h.hwnd)
	if vis != 0 {
		procShowWindow.Call(h.hwnd, swHide)
	} else {
		procShowWindow.Call(h.hwnd, swRestore)
		procShowWindow.Call(h.hwnd, swShow)
		procSetForegroundWindow.Call(h.hwnd)
		h.applyTopMost()
	}
}

func (h *WindowsHost) addTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = h.hwnd
	nid.uID = 1
	nid.uFlags = nifMsg | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = h.hIcon
	tip, _ := windows.UTF16FromString("Lavisto Desktop Agent (Win+C / Ctrl+Shift+L)")
	copy(nid.szTip[:], tip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (h *WindowsHost) removeTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = h.hwnd
	nid.uID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (h *WindowsHost) showTrayMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	addItem := func(flags uintptr, id uintptr, label string) {
		p, _ := windows.UTF16PtrFromString(label)
		procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(p)))
	}

	vis, _, _ := procIsWindowVisible.Call(h.hwnd)
	if vis != 0 {
		addItem(mfString, idTrayToggle, "Hide Lavisto  (Win+C / Ctrl+Shift+L)")
	} else {
		addItem(mfString, idTrayToggle, "Show Lavisto  (Win+C / Ctrl+Shift+L)")
	}
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	floatFlags, miniFlags, dockFlags, studioFlags := uintptr(mfString), uintptr(mfString), uintptr(mfString), uintptr(mfString)
	switch h.mode {
	case "mini":
		miniFlags |= mfChecked
	case "docked":
		dockFlags |= mfChecked
	case "studio":
		studioFlags |= mfChecked
	default:
		floatFlags |= mfChecked
	}
	addItem(dockFlags, idTrayDocked, "Copilot Side-Dock (Right Edge)")
	addItem(floatFlags, idTrayFloating, "Floating Companion")
	addItem(miniFlags, idTrayMini, "Mini Floating Bubble")
	addItem(studioFlags, idTrayStudio, "Expanded Studio View")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	topFlags := uintptr(mfString)
	if h.alwaysOnTop {
		topFlags |= mfChecked
	}
	addItem(topFlags, idTrayTopMost, "Always on Top")

	flFlags := uintptr(mfString)
	if h.frameless {
		flFlags |= mfChecked
	}
	addItem(flFlags, idTrayFrameless, "Borderless Floating Window")
	addItem(mfString, idTraySnapReset, "Snap Back to Corner (Reset Position)")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	addItem(mfString, idTrayPrivacy, "Toggle Privacy Pause  (Ctrl+Shift+P)")
	addItem(mfString, idTrayEmergencyStop, "Emergency Stop Automation  (Ctrl+Shift+X)")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	addItem(mfString, idTrayQuit, "Quit Lavisto Agent")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(h.hwnd)
	procTrackPopupMenu.Call(menu, tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, h.hwnd, 0)
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	h := activeHost
	if h != nil && hwnd == h.hwnd {
		if h.msgTaskbarCreated != 0 && msg == h.msgTaskbarCreated {
			h.addTrayIcon()
			return 0
		}
		switch msg {
		case wmAppDispatch:
			h.drainDispatch()
			return 0
		case wmSize:
			if h.chromium != nil {
				h.chromium.Resize()
			}
			var r rect
			if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
				h.applyWindowRegion(r.Right-r.Left, r.Bottom-r.Top)
			}
			return 0
		case wmMove, wmMoving:
			if h.chromium != nil {
				_ = h.chromium.NotifyParentWindowPositionChanged()
			}
			return 0
		case wmExitSizeMove:
			h.persistCurrentFloatingPosition()
			return 0
		case wmDisplayChange:
			h.reclampCurrentWindow()
			return 0
		case wmDpiChanged:
			if lParam != 0 {
				suggested := (*rect)(osPtr(lParam))
				w := suggested.Right - suggested.Left
				ht := suggested.Bottom - suggested.Top
				clamped := ClampWindowToWorkArea(WindowRect{X: suggested.Left, Y: suggested.Top, Width: w, Height: ht}, h.activeMonitorWorkArea())
				procSetWindowPos.Call(hwnd, 0, uintptr(clamped.X), uintptr(clamped.Y), uintptr(clamped.Width), uintptr(clamped.Height), swpNoZOrder|swpNoActivate)
				h.applyWindowRegion(clamped.Width, clamped.Height)
				if h.chromium != nil {
					h.chromium.Resize()
				}
			} else {
				h.reclampCurrentWindow()
			}
			return 0
		case wmPowerBroadcast:
			if wParam == pbtApmResumeAutomatic || wParam == pbtApmResumeSuspend {
				h.reclampCurrentWindow()
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoSystemResume && window.__lavistoSystemResume()`)
				}
			}
			return 1
		case wmQueryEndSession:
			return 1
		case wmEndSession:
			if wParam != 0 {
				h.UpdateSubtitleOverlay(false, "", "")
				h.ClearCanvasGuide()
				h.removeTrayIcon()
			}
			return 0
		case wmActivate:
			if wParam != 0 && h.chromium != nil {
				h.chromium.Focus()
			}
		case wmGetMinMax:
			mmi := (*minMaxInfo)(osPtr(lParam))
			if h.mode == "mini" {
				mmi.PtMinTrackSize = point{X: 160, Y: 160}
			} else {
				mmi.PtMinTrackSize = point{X: 210, Y: 260}
			}
			return 0
		case wmHotKey:
			switch wParam {
			case hotkeyToggle, hotkeyCopilotC, hotkeyCopilotHw:
				h.ToggleVisible()
			case hotkeyMic:
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoGlobalMicHotkey && window.__lavistoGlobalMicHotkey()`)
				}
			case hotkeySnip:
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoGlobalSnipHotkey && window.__lavistoGlobalSnipHotkey()`)
				}
			case hotkeyPrivacy:
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoGlobalPrivacyHotkey && window.__lavistoGlobalPrivacyHotkey()`)
				}
			case hotkeyEmergencyStop:
				// Immediately halt native automation in Go before waiting on WebView JS.
				h.EmergencyStopAutomation()
				h.emergencyMu.Lock()
				cb := h.onEmergencyStop
				h.emergencyMu.Unlock()
				if cb != nil {
					go cb()
				}
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoGlobalEmergencyStop && window.__lavistoGlobalEmergencyStop()`)
				}
			}
			return 0
		case wmTrayCallback:
			switch lParam {
			case wmLButtonUp, wmLButtonDblClk:
				h.ToggleVisible()
			case wmRButtonUp:
				h.showTrayMenu()
			}
			return 0
		case wmCommand:
			id := wParam & 0xFFFF
			switch id {
			case idTrayToggle:
				h.ToggleVisible()
			case idTrayDocked:
				h.applyMode("docked")
				_ = h.store.Update(func(c *AppConfig) { c.WindowMode = "docked" })
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoSyncMode && window.__lavistoSyncMode("docked")`)
				}
			case idTrayFloating:
				h.applyMode("floating")
				_ = h.store.Update(func(c *AppConfig) { c.WindowMode = "floating" })
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoSyncMode && window.__lavistoSyncMode("floating")`)
				}
			case idTrayMini:
				h.applyMode("mini")
				_ = h.store.Update(func(c *AppConfig) { c.WindowMode = "mini" })
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoSyncMode && window.__lavistoSyncMode("mini")`)
				}
			case idTrayStudio:
				h.applyMode("studio")
				_ = h.store.Update(func(c *AppConfig) { c.WindowMode = "studio" })
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoSyncMode && window.__lavistoSyncMode("studio")`)
				}
			case idTrayTopMost:
				h.alwaysOnTop = !h.alwaysOnTop
				h.applyTopMost()
				_ = h.store.Update(func(c *AppConfig) { c.AlwaysOnTop = h.alwaysOnTop })
			case idTrayFrameless:
				h.frameless = !h.frameless
				h.applyWindowChrome()
				if h.chromium != nil {
					h.chromium.Resize()
				}
				_ = h.store.Update(func(c *AppConfig) { c.FramelessFloating = h.frameless })
			case idTraySnapReset:
				_ = h.store.Update(func(c *AppConfig) {
					c.SnapCorner = "bottom-right"
					c.HasFloatingPos = false
					c.FloatingX = 0
					c.FloatingY = 0
				})
				h.applySnap("bottom-right")
			case idTrayPrivacy:
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoGlobalPrivacyHotkey && window.__lavistoGlobalPrivacyHotkey()`)
				}
			case idTrayEmergencyStop:
				h.EmergencyStopAutomation()
				h.emergencyMu.Lock()
				cb := h.onEmergencyStop
				h.emergencyMu.Unlock()
				if cb != nil {
					go cb()
				}
				if h.chromium != nil {
					h.chromium.Eval(`window.__lavistoGlobalEmergencyStop && window.__lavistoGlobalEmergencyStop()`)
				}
			case idTrayQuit:
				procDestroyWindow.Call(hwnd)
			}
			return 0
		case wmClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			procUnregisterHotKey.Call(hwnd, hotkeyToggle)
			procUnregisterHotKey.Call(hwnd, hotkeyMic)
			procUnregisterHotKey.Call(hwnd, hotkeyCopilotC)
			procUnregisterHotKey.Call(hwnd, hotkeyCopilotHw)
			procUnregisterHotKey.Call(hwnd, hotkeySnip)
			procUnregisterHotKey.Call(hwnd, hotkeyPrivacy)
			procUnregisterHotKey.Call(hwnd, hotkeyEmergencyStop)
			h.UpdateSubtitleOverlay(false, "", "")
			h.ClearCanvasGuide()
			h.removeTrayIcon()
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (h *WindowsHost) Run(appURL, sessionToken string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if h.mutexHandle != 0 {
		defer windows.CloseHandle(h.mutexHandle)
	}

	if procSetProcessDpiAwareCtx.Find() == nil {
		procSetProcessDpiAwareCtx.Call(^uintptr(3))
	} else {
		procSetProcessDPIAware.Call()
	}

	procCoInitializeEx.Call(0, 2)

	if tbName, err := windows.UTF16PtrFromString("TaskbarCreated"); err == nil {
		h.msgTaskbarCreated, _, _ = procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbName)))
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsPtr, _ := windows.UTF16PtrFromString(windowClassName)
	titlePtr, _ := windows.UTF16PtrFromString(windowTitle)

	hIcon, _, _ := procLoadImageW.Call(hInst, 1, imageIcon, 0, 0, 0x00000040|0x00008000)
	hIconSm, _, _ := procLoadImageW.Call(hInst, 1, imageIcon, 16, 16, 0x00008000)
	hCursor, _, _ := procLoadCursorW.Call(0, 32512)
	bgBrush, _, _ := procCreateSolidBrush.Call(0x00140D0B)
	h.hIcon = hIcon

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		hIcon:         hIcon,
		hIconSm:       hIconSm,
		hCursor:       hCursor,
		hbrBackground: bgBrush,
		lpszClassName: clsPtr,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	x, y, w, ht := h.positionForMode(h.mode)
	exStyle := uintptr(wsExAppWindow)
	if h.alwaysOnTop || h.mode == "docked" || h.mode == "mini" {
		exStyle |= wsExTopMost
	}
	visFlag := uintptr(wsVisible)
	if h.startMinimized {
		visFlag = 0
	}
	initStyle := uintptr(wsOverlappedWindow) | visFlag
	if h.mode == "mini" {
		initStyle = wsPopup | visFlag
	} else if h.shouldUseFrameless() {
		initStyle = wsPopup | wsThickFrame | visFlag
	}

	activeHost = h
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		initStyle,
		uintptr(x), uintptr(y), uintptr(w), uintptr(ht),
		0, 0, hInst, 0,
	)
	h.hwnd = hwnd

	if hIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIcon)
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIconSm)
	}

	var dark uint32 = 1
	procDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
	procDwmSetWindowAttribute.Call(hwnd, 19, uintptr(unsafe.Pointer(&dark)), 4)
	var round uint32 = 2
	procDwmSetWindowAttribute.Call(hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)

	h.applyOpacity()
	h.applyWindowRegion(w, ht)
	if h.startMinimized {
		procShowWindow.Call(hwnd, swHide)
	} else {
		procShowWindow.Call(hwnd, swShow)
		procUpdateWindow.Call(hwnd)
	}
	h.addTrayIcon()
	procRegisterHotKey.Call(hwnd, hotkeyToggle, modControl|modShift|modNoRepeat, uintptr('L'))
	procRegisterHotKey.Call(hwnd, hotkeyMic, modControl|modShift|modNoRepeat, vkSpace)
	procRegisterHotKey.Call(hwnd, hotkeySnip, modControl|modShift|modNoRepeat, uintptr('S'))
	procRegisterHotKey.Call(hwnd, hotkeyPrivacy, modControl|modShift|modNoRepeat, uintptr('P'))
	procRegisterHotKey.Call(hwnd, hotkeyEmergencyStop, modControl|modShift|modNoRepeat, uintptr('X'))
	if h.replaceCopilot {
		h.registerCopilotHotkeys()
	}

	_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required")

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "LavistoDesktopAgent", "WebView2")
	_ = os.MkdirAll(dataDir, 0o700)

	chromium := edge.NewChromium()
	chromium.DataPath = dataDir
	h.chromium = chromium
	if h.store != nil {
		h.SyncWebViewPermissions(h.store.Get())
	} else {
		chromium.SetPermission(edge.CoreWebView2PermissionKindCamera, edge.CoreWebView2PermissionStateDeny)
		chromium.SetPermission(edge.CoreWebView2PermissionKindMicrophone, edge.CoreWebView2PermissionStateDeny)
		chromium.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, edge.CoreWebView2PermissionStateDeny)
		chromium.SetPermission(edge.CoreWebView2PermissionKindNotifications, edge.CoreWebView2PermissionStateAllow)
	}

	if !chromium.Embed(hwnd) {
		msgText, _ := windows.UTF16PtrFromString("Microsoft Edge WebView2 Runtime is required to run Lavisto Desktop Agent.\n\nClick OK to open Microsoft's WebView2 download page.")
		msgTitle, _ := windows.UTF16PtrFromString("Lavisto Desktop Agent — WebView2 Required")
		procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(msgText)), uintptr(unsafe.Pointer(msgTitle)), 0x10)
		_ = h.OpenTarget("https://developer.microsoft.com/en-us/microsoft-edge/webview2/#download-section", nil)
		procDestroyWindow.Call(hwnd)
		return
	}

	if settings, err := chromium.GetSettings(); err == nil && settings != nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutAreDevToolsEnabled(false)
	}

	// Securely deliver the per-launch session token strictly inside the trusted embedded WebView2 document context.
	// Origin-checked, non-enumerable, one-time readable getter; never placed in URLs, HTML, logs, or persistent files.
	expectedOrigin := strings.TrimRight(appURL, "/")
	tokenInitScript := fmt.Sprintf(`(function(){
		if (window.location.origin !== %q) return;
		var _t = %q;
		Object.defineProperty(window, "__lavistoTakeToken", {
			value: function(){ var v = _t; _t = ""; return v; },
			writable: false,
			enumerable: false,
			configurable: true
		});
	})();`, expectedOrigin, sessionToken)
	chromium.Init(tokenInitScript)

	chromium.Resize()
	chromium.Navigate(appURL)

	var m msgStruct
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (h *WindowsHost) GetCopilotStatus() map[string]any {
	return map[string]any{
		"enabled":              h.replaceCopilot,
		"copilotHidden":        platformGetCopilotTakeover(),
		"winCRegistered":       h.winCRegistered,
		"copilotKeyRegistered": h.copilotKeyRegistered,
	}
}

func (h *WindowsHost) SetCopilotTakeover(enable bool) (map[string]any, error) {
	h.replaceCopilot = enable

	// 1. Toggle Windows taskbar Copilot button (per-user, no admin required)
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced`, registry.SET_VALUE); err == nil {
		if enable {
			_ = k.SetDWordValue("ShowCopilotButton", 0)
		} else {
			_ = k.SetDWordValue("ShowCopilotButton", 1)
		}
		k.Close()
	}

	// 2. Toggle official per-user Windows Copilot policy key (reversible)
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Policies\Microsoft\Windows\WindowsCopilot`, registry.SET_VALUE); err == nil {
		if enable {
			_ = k.SetDWordValue("TurnOffWindowsCopilot", 1)
		} else {
			_ = k.DeleteValue("TurnOffWindowsCopilot")
		}
		k.Close()
	}

	if enable {
		_ = platformSetAutoStart(true)
	}

	done := make(chan struct{})
	h.dispatch(func() {
		if enable {
			h.registerCopilotHotkeys()
		} else {
			h.unregisterCopilotHotkeys()
		}
		close(done)
	})
	<-done

	status := h.GetCopilotStatus()
	status["ok"] = true
	if enable {
		status["message"] = "Lavisto has taken over Windows Copilot (Win+C / Copilot key now summon Lavisto, and Windows Copilot taskbar button is hidden)."
	} else {
		status["message"] = "Restored default Windows Copilot settings."
	}
	return status, nil
}

func platformGetCopilotTakeover() bool {
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Policies\Microsoft\Windows\WindowsCopilot`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetIntegerValue("TurnOffWindowsCopilot"); err == nil && v == 1 {
			return true
		}
	}
	return false
}

func sendWinCombo(vk uintptr) {
	procKeybdEvent.Call(vkLWin, 0, 0, 0)
	procKeybdEvent.Call(vk, 0, 0, 0)
	procKeybdEvent.Call(vk, 0, keyeventfKeyUp, 0)
	procKeybdEvent.Call(vkLWin, 0, keyeventfKeyUp, 0)
}

func setWindowsTheme(dark bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	var val uint32 = 1
	if dark {
		val = 0
	}
	_ = k.SetDWordValue("AppsUseLightTheme", val)
	_ = k.SetDWordValue("SystemUsesLightTheme", val)
	param, _ := windows.UTF16PtrFromString("ImmersiveColorSet")
	var res uintptr
	procSendMessageTimeoutW.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(param)), 2, 1000, uintptr(unsafe.Pointer(&res)))
	return nil
}

func (h *WindowsHost) WindowsSystemControl(action string) error {
	openURI := func(uri string) error {
		verb, _ := windows.UTF16PtrFromString("open")
		file, _ := windows.UTF16PtrFromString(uri)
		r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShow)
		if r <= 32 {
			return errors.New("Windows could not open " + uri)
		}
		return nil
	}

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "dark_mode":
		return setWindowsTheme(true)
	case "light_mode":
		return setWindowsTheme(false)
	case "lock_screen":
		procLockWorkStation.Call()
		return nil
	case "show_desktop", "minimize_all":
		sendWinCombo(uintptr('D'))
		return nil
	case "snap_left":
		sendWinCombo(vkLeft)
		return nil
	case "snap_right":
		sendWinCombo(vkRight)
		return nil
	case "quick_settings":
		sendWinCombo(uintptr('A'))
		return nil
	case "notifications":
		sendWinCombo(uintptr('N'))
		return nil
	case "snip_screenshot":
		return openURI("ms-screenclip:")
	case "open_wifi":
		return openURI("ms-settings:network-wifi")
	case "open_bluetooth":
		return openURI("ms-settings:bluetooth")
	case "open_display":
		return openURI("ms-settings:display")
	case "open_sound":
		return openURI("ms-settings:sound")
	case "open_windows_update":
		return openURI("ms-settings:windowsupdate")
	case "open_copilot_key_settings":
		return openURI("ms-settings:personalization-textinput")
	default:
		return errors.New("unsupported Windows system action: " + action)
	}
}

func readWindowTitle(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func (h *WindowsHost) sampleExternalFocus() (uintptr, string, string) {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg != 0 && fg != h.hwnd {
		app := getWindowProcessName(fg)
		if !strings.EqualFold(app, "LavistoAgent") {
			title := readWindowTitle(fg)
			h.extMu.Lock()
			h.lastExternalHwnd = fg
			if title != "" {
				h.lastExternalTitle = title
			}
			if app != "" {
				h.lastExternalApp = app
			}
			h.extMu.Unlock()
			return fg, title, app
		}
	}
	h.extMu.Lock()
	defer h.extMu.Unlock()
	return h.lastExternalHwnd, h.lastExternalTitle, h.lastExternalApp
}

func (h *WindowsHost) GetActiveWindow() string {
	_, title, _ := h.sampleExternalFocus()
	return title
}

func (h *WindowsHost) IsMeetingActive() (bool, string) {
	title := strings.ToLower(h.GetActiveWindow())
	if title == "" {
		return false, ""
	}
	meetings := []struct{ match, label string }{
		{"zoom meeting", "Zoom"},
		{"zoom workplace", "Zoom"},
		{"microsoft teams", "Microsoft Teams"},
		{"meet - ", "Google Meet"},
		{"google meet", "Google Meet"},
		{"webex", "Webex"},
		{"huddle", "Slack Huddle"},
		{"discord", "Discord"},
		{"skype", "Skype"},
	}
	for _, m := range meetings {
		if strings.Contains(title, m.match) {
			return true, m.label
		}
	}
	return false, ""
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
}

func getMonitorRectForWindowOrPoint(hwnd uintptr, px, py int, usePoint bool) ScreenBounds {
	var hMon uintptr
	if usePoint {
		// Pack POINT(x, y) into 64-bit register argument on x64 Windows
		packed := uintptr(uint32(px)) | (uintptr(uint32(py)) << 32)
		hMon, _, _ = procMonitorFromPoint.Call(packed, 2) // MONITOR_DEFAULTTONEAREST
	} else if hwnd != 0 {
		hMon, _, _ = procMonitorFromWindow.Call(hwnd, 2)
	}
	if hMon != 0 {
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if ok, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			w := int(mi.rcMonitor.Right - mi.rcMonitor.Left)
			ht := int(mi.rcMonitor.Bottom - mi.rcMonitor.Top)
			if w > 0 && ht > 0 {
				return ScreenBounds{Left: int(mi.rcMonitor.Left), Top: int(mi.rcMonitor.Top), Width: w, Height: ht}
			}
		}
	}
	sw, _, _ := procGetSystemMetrics.Call(smCXScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCYScreen)
	return ScreenBounds{Left: 0, Top: 0, Width: int(sw), Height: int(sh)}
}

func (h *WindowsHost) CaptureActiveMonitorJPEG() (string, ScreenBounds, error) {
	extHwnd, _, _ := h.sampleExternalFocus()
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	var bounds ScreenBounds
	if extHwnd != 0 && extHwnd != h.hwnd {
		bounds = getMonitorRectForWindowOrPoint(extHwnd, 0, 0, false)
	} else {
		bounds = getMonitorRectForWindowOrPoint(0, int(pt.X), int(pt.Y), true)
	}
	b64, err := h.captureMonitorRegionJPEG(bounds, -1, -1, false)
	return b64, bounds, err
}

func (h *WindowsHost) CaptureDesktopJPEG() (string, error) {
	b64, _, err := h.CaptureActiveMonitorJPEG()
	return b64, err
}

func (h *WindowsHost) captureMonitorRegionJPEG(bounds ScreenBounds, markScreenX, markScreenY int, drawRing bool) (string, error) {
	srcW, srcH := bounds.Width, bounds.Height
	if srcW <= 0 || srcH <= 0 {
		return "", errors.New("could not read monitor dimensions")
	}

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return "", errors.New("GetDC failed")
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return "", errors.New("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(hdcMem)

	hBmp, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(srcW), uintptr(srcH))
	if hBmp == 0 {
		return "", errors.New("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBmp)
	bitOK, _, _ := procBitBlt.Call(hdcMem, 0, 0, uintptr(srcW), uintptr(srcH), hdcScreen, uintptr(int32(bounds.Left)), uintptr(int32(bounds.Top)), srccopy)
	// Win32 GetDIBits requires hBmp NOT be selected into any DC when called.
	procSelectObject.Call(hdcMem, oldObj)
	if bitOK == 0 {
		return "", errors.New("BitBlt screen capture failed")
	}

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(srcW)
	bi.bmiHeader.biHeight = -int32(srcH)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	buf := make([]byte, srcW*srcH*4)
	r, _, _ := procGetDIBits.Call(hdcMem, hBmp, 0, uintptr(srcH), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), dibRGBColors)
	if r == 0 {
		return "", errors.New("GetDIBits failed")
	}

	dstW, dstH := srcW, srcH
	if dstW > 896 {
		dstH = dstH * 896 / dstW
		if dstH < 1 {
			dstH = 1
		}
		dstW = 896
	}
	img := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := y * srcH / dstH
		for x := 0; x < dstW; x++ {
			sx := x * srcW / dstW
			off := (sy*srcW + sx) * 4
			img.SetRGBA(x, y, color.RGBA{R: buf[off+2], G: buf[off+1], B: buf[off], A: 255})
		}
	}

	if drawRing {
		relMX := markScreenX - bounds.Left
		relMY := markScreenY - bounds.Top
		if relMX >= 0 && relMY >= 0 && relMX < srcW && relMY < srcH {
			cx := relMX * dstW / srcW
			cy := relMY * dstH / srcH
			ringCol := color.RGBA{R: 255, G: 115, B: 0, A: 255}
			innerCol := color.RGBA{R: 255, G: 230, B: 120, A: 255}
			for dy := -18; dy <= 18; dy++ {
				for dx := -18; dx <= 18; dx++ {
					d2 := dx*dx + dy*dy
					px, py := cx+dx, cy+dy
					if px < 0 || py < 0 || px >= dstW || py >= dstH {
						continue
					}
					if d2 >= 144 && d2 <= 256 {
						img.SetRGBA(px, py, ringCol)
					} else if d2 <= 16 {
						img.SetRGBA(px, py, innerCol)
					}
				}
			}
		}
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 70}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

func (h *WindowsHost) OpenTarget(target string, extraApproved []string) error {
	resolved, kind, _, err := ValidateLaunchTarget(target, extraApproved)
	if err != nil {
		return err
	}
	if kind == "folder" {
		home, _ := os.UserHomeDir()
		switch resolved {
		case "documents":
			resolved = filepath.Join(home, "Documents")
		case "downloads":
			resolved = filepath.Join(home, "Downloads")
		case "desktop":
			resolved = filepath.Join(home, "Desktop")
		case "notes_folder":
			resolved = filepath.Join(home, "Documents", "Lavisto Notes")
			_ = os.MkdirAll(resolved, 0o755)
		case "art_folder":
			resolved = filepath.Join(home, "Pictures", "Lavisto Art")
			_ = os.MkdirAll(resolved, 0o755)
		}
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return errors.New("invalid launch verb")
	}
	file, err := windows.UTF16PtrFromString(resolved)
	if err != nil {
		return errors.New("invalid launch target encoding")
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShow)
	if r <= 32 {
		return errors.New("Windows could not open requested target")
	}
	return nil
}

func (h *WindowsHost) OpenInPaint(filePath string) error {
	cleanPath, err := ValidateOpenInPaintPath(filePath)
	if err != nil {
		return err
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return errors.New("invalid Paint launch verb")
	}
	exe, err := windows.UTF16PtrFromString("mspaint.exe")
	if err != nil {
		return errors.New("invalid Paint executable")
	}
	params, err := windows.UTF16PtrFromString(`"` + cleanPath + `"`)
	if err != nil {
		return errors.New("invalid Paint file parameter")
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(exe)), uintptr(unsafe.Pointer(params)), 0, swShow)
	if r <= 32 {
		return errors.New("could not open image in Paint")
	}
	return nil
}

func (h *WindowsHost) CopyClipboard(text string) error {
	utf16, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	sizeBytes := uintptr(len(utf16) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, sizeBytes)
	if hMem == 0 {
		return errors.New("GlobalAlloc failed")
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("GlobalLock failed")
	}
	dst := unsafe.Slice((*uint16)(osPtr(ptr)), len(utf16))
	copy(dst, utf16)
	procGlobalUnlock.Call(hMem)

	if ok, _, _ := procOpenClipboard.Call(0); ok == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		procGlobalFree.Call(hMem)
		return errors.New("SetClipboardData failed")
	}
	return nil
}

func (h *WindowsHost) SyncWebViewPermissions(cfg AppConfig) {
	if h.chromium == nil {
		return
	}
	allowCam := edge.CoreWebView2PermissionStateDeny
	allowMic := edge.CoreWebView2PermissionStateDeny
	allowClip := edge.CoreWebView2PermissionStateDeny
	if cfg.PrivacyOnboardingCompleted && !cfg.PrivacyPaused {
		if cfg.AllowCamera {
			allowCam = edge.CoreWebView2PermissionStateAllow
		}
		if cfg.AllowMicrophone {
			allowMic = edge.CoreWebView2PermissionStateAllow
		}
		if cfg.AllowClipboard && cfg.ClipboardMonitorConsent {
			allowClip = edge.CoreWebView2PermissionStateAllow
		}
	}
	h.chromium.SetPermission(edge.CoreWebView2PermissionKindCamera, allowCam)
	h.chromium.SetPermission(edge.CoreWebView2PermissionKindMicrophone, allowMic)
	h.chromium.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, allowClip)
	h.chromium.SetPermission(edge.CoreWebView2PermissionKindNotifications, edge.CoreWebView2PermissionStateAllow)
}

var (
	enumVisibleOnce sync.Once
	enumVisibleCB   uintptr
	enumVisibleMu   sync.Mutex
	enumVisibleSelf uintptr
	enumVisibleOut  []VisibleWindowInfo
)

func enumVisibleWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	const dwmwaCloaked = 14
	if hwnd == 0 || hwnd == enumVisibleSelf {
		return 1
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return 1
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		return 1
	}
	var cloaked uint32
	if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked)); hr == 0 && cloaked != 0 {
		return 1
	}
	var r rect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return 1
	}
	w := int(r.Right - r.Left)
	hPx := int(r.Bottom - r.Top)
	if w < 40 || hPx < 40 {
		return 1
	}
	var titleBuf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
	title := ""
	if n > 0 {
		title = strings.TrimSpace(windows.UTF16ToString(titleBuf[:n]))
	}
	appName := strings.TrimSpace(getWindowProcessName(hwnd))
	if title == "" && appName == "" {
		return 1
	}
	enumVisibleOut = append(enumVisibleOut, VisibleWindowInfo{
		AppName: appName,
		Title:   title,
		Bounds: ScreenBounds{
			Left:   int(r.Left),
			Top:    int(r.Top),
			Width:  w,
			Height: hPx,
		},
	})
	return 1
}

func (h *WindowsHost) ListVisibleWindows() []VisibleWindowInfo {
	enumVisibleOnce.Do(func() {
		enumVisibleCB = syscall.NewCallback(enumVisibleWindowsProc)
	})
	enumVisibleMu.Lock()
	defer enumVisibleMu.Unlock()
	enumVisibleSelf = h.hwnd
	enumVisibleOut = nil
	procEnumWindows.Call(enumVisibleCB, 0)
	out := make([]VisibleWindowInfo, len(enumVisibleOut))
	copy(out, enumVisibleOut)
	enumVisibleOut = nil
	return out
}

func isClipboardFormatConcealed() bool {
	// Standard Windows password-manager concealment formats (1Password, Bitwarden, KeePass, Windows Clipboard History)
	for _, fmtName := range []string{
		"ExcludeClipboardContentFromMonitorProcessing",
		"Clipboard Viewer Ignore",
	} {
		p, err := windows.UTF16PtrFromString(fmtName)
		if err != nil {
			continue
		}
		id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
		if id != 0 {
			if avail, _, _ := procIsClipboardFormatAvailable.Call(id); avail != 0 {
				return true
			}
		}
	}
	// CanIncludeInClipboardHistory / CanUploadToCloudClipboard carry a 4-byte DWORD == 0 when secret
	for _, fmtName := range []string{
		"CanIncludeInClipboardHistory",
		"CanUploadToCloudClipboard",
	} {
		p, err := windows.UTF16PtrFromString(fmtName)
		if err != nil {
			continue
		}
		id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
		if id == 0 {
			continue
		}
		if avail, _, _ := procIsClipboardFormatAvailable.Call(id); avail == 0 {
			continue
		}
		hMem, _, _ := procGetClipboardData.Call(id)
		if hMem == 0 {
			continue
		}
		sz, _, _ := procGlobalSize.Call(hMem)
		if sz >= 4 {
			ptr, _, _ := procGlobalLock.Call(hMem)
			if ptr != 0 {
				val := *(*uint32)(osPtr(ptr))
				procGlobalUnlock.Call(hMem)
				if val == 0 {
					return true
				}
			}
		}
	}
	return false
}

func (h *WindowsHost) ReadClipboard() (string, error) {
	if ok, _, _ := procOpenClipboard.Call(0); ok == 0 {
		return "", errors.New("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()

	// P0 Privacy: Never read clipboard entries flagged concealed by password managers (1Password, Bitwarden, KeePass).
	if isClipboardFormatConcealed() {
		return "", ErrClipboardConcealed
	}

	hMem, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if hMem == 0 {
		return "", nil
	}
	byteLen, _, _ := procGlobalSize.Call(hMem)
	maxChars := int(byteLen / 2)
	if maxChars <= 0 {
		return "", nil
	}
	if maxChars > 16000 {
		maxChars = 16000
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return "", nil
	}
	defer procGlobalUnlock.Call(hMem)

	src := unsafe.Slice((*uint16)(osPtr(ptr)), maxChars)
	length := 0
	for length < maxChars && src[length] != 0 {
		length++
	}
	return windows.UTF16ToString(src[:length]), nil
}

func (h *WindowsHost) MediaControl(action string) error {
	tap := func(vk uintptr, times int) {
		for i := 0; i < times; i++ {
			procKeybdEvent.Call(vk, 0, 0, 0)
			procKeybdEvent.Call(vk, 0, keyeventfKeyUp, 0)
		}
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "play_pause", "play", "pause":
		tap(vkMediaPlayPause, 1)
	case "next_track", "next":
		tap(vkMediaNextTrack, 1)
	case "prev_track", "previous", "prev":
		tap(vkMediaPrevTrack, 1)
	case "volume_up":
		tap(vkVolumeUp, 4)
	case "volume_down":
		tap(vkVolumeDown, 4)
	case "volume_mute", "mute":
		tap(vkVolumeMute, 1)
	default:
		return errors.New("unsupported media action")
	}
	return nil
}

func platformGetAutoStart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue("LavistoDesktopAgent")
	return err == nil && strings.TrimSpace(val) != ""
}

func platformSetAutoStart(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		_ = k.DeleteValue("LavistoDesktopAgent")
		return nil
	}
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue("LavistoDesktopAgent", `"`+exePath+`"`)
}

func getWindowProcessName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(hProc)
	buf := make([]uint16, 512)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(hProc, 0, &buf[0], &size); err != nil {
		return ""
	}
	base := filepath.Base(windows.UTF16ToString(buf[:size]))
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func (h *WindowsHost) GetActiveAppName() string {
	_, _, app := h.sampleExternalFocus()
	return app
}

func (h *WindowsHost) captureAnnotatedJPEG(fg uintptr, markX, markY int) (string, error) {
	var bounds ScreenBounds
	if markX >= 0 && markY >= 0 {
		bounds = getMonitorRectForWindowOrPoint(0, markX, markY, true)
	} else {
		bounds = getMonitorRectForWindowOrPoint(fg, 0, 0, false)
	}
	b64, err := h.captureMonitorRegionJPEG(bounds, markX, markY, markX >= 0 && markY >= 0)
	if err != nil || b64 == "" || h.store == nil {
		return b64, err
	}
	cfg := h.store.Get()
	wins := h.ListVisibleWindows()
	if !HasVisibleSensitiveWindow(bounds, wins, cfg.NeverWatchApps, cfg.SensitiveWindowMask) {
		return b64, nil
	}
	raw, decErr := base64.StdEncoding.DecodeString(b64)
	if decErr != nil {
		return "", fmt.Errorf("privacy redaction failed decoding screenshot: %w", decErr)
	}
	redacted, _, redErr := RedactSensitiveRegionsInJPEG(raw, bounds, wins, cfg.NeverWatchApps, cfg.SensitiveWindowMask)
	if redErr != nil || len(redacted) == 0 {
		return "", fmt.Errorf("privacy redaction failed obscuring private window: %w", redErr)
	}
	return base64.StdEncoding.EncodeToString(redacted), nil
}

func isKeyDown(vk uintptr) bool {
	r, _, _ := procGetAsyncKeyState.Call(vk)
	return (r & 0x8000) != 0
}

func (h *WindowsHost) WatchUserSteps(stopCh <-chan struct{}, onStep func(RecordedAction)) {
	ticker := time.NewTicker(55 * time.Millisecond)
	defer ticker.Stop()

	var prevL, prevR bool
	var lastClickAt time.Time
	var lastClickX, lastClickY int32
	var lastHotkeyAt time.Time
	var lastTitleAt time.Time
	lastWindowTitle := ""

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			var neverWatch []string
			if h.store != nil {
				cfg := h.store.Get()
				if cfg.PrivacyPaused || !cfg.AllowScreenCapture {
					prevL = isKeyDown(0x01)
					prevR = isKeyDown(0x02)
					continue
				}
				neverWatch = cfg.NeverWatchApps
			}
			fg, _, _ := procGetForegroundWindow.Call()
			if fg == 0 || fg == h.hwnd {
				prevL = isKeyDown(0x01)
				prevR = isKeyDown(0x02)
				continue
			}

			appName := getWindowProcessName(fg)
			if strings.EqualFold(appName, "LavistoAgent") {
				continue
			}
			title := h.GetActiveWindow()
			// Never capture screenshots or steps from user "Never watch" apps, password managers, banking pages, private browsers, or admin shells.
			if blocked, _ := IsBlockedAutomationAppWithCustom(appName, title, neverWatch); blocked {
				prevL = isKeyDown(0x01)
				prevR = isKeyDown(0x02)
				continue
			}
			var wr rect
			procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&wr)))
			winW := float64(wr.Right - wr.Left)
			winH := float64(wr.Bottom - wr.Top)
			if winW < 10 {
				winW = 1
			}
			if winH < 10 {
				winH = 1
			}

			now := time.Now()
			ts := now.Format("15:04:05")

			// 1. Detect Left, Double-Click, and Right Mouse Clicks across any monitor
			curL := isKeyDown(0x01)
			curR := isKeyDown(0x02)
			if (curL && !prevL) || (curR && !prevR) {
				var pt point
				procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
				isRight := curR && !prevR
				isDbl := !isRight && now.Sub(lastClickAt) <= 380*time.Millisecond &&
					math.Abs(float64(pt.X-lastClickX)) <= 14 && math.Abs(float64(pt.Y-lastClickY)) <= 14

				if isDbl || now.Sub(lastClickAt) > 260*time.Millisecond {
					lastClickAt = now
					lastClickX, lastClickY = pt.X, pt.Y
					relX := float64(pt.X-wr.Left) / winW
					relY := float64(pt.Y-wr.Top) / winH
					if relX >= -0.05 && relX <= 1.05 && relY >= -0.05 && relY <= 1.05 {
						kind := "click"
						if isRight {
							kind = "right_click"
						} else if isDbl {
							kind = "double_click"
						}
						shot, _ := h.captureAnnotatedJPEG(fg, int(pt.X), int(pt.Y))
						onStep(RecordedAction{
							Timestamp:   ts,
							Kind:        kind,
							AppName:     appName,
							WindowTitle: title,
							RelX:        relX,
							RelY:        relY,
							ScreenX:     int(pt.X),
							ScreenY:     int(pt.Y),
							Screenshot:  shot,
						})
						lastWindowTitle = title
						lastTitleAt = now
					}
				}
			}
			prevL, prevR = curL, curR

			// 2. Detect Modifier Shortcuts ONLY (Ctrl+..., Alt+...) — never raw passwords/typing
			if now.Sub(lastHotkeyAt) > 400*time.Millisecond {
				ctrl := isKeyDown(0x11)
				alt := isKeyDown(0x12)
				shift := isKeyDown(0x10)
				if ctrl || alt {
					for vk := uintptr('A'); vk <= uintptr('Z'); vk++ {
						if isKeyDown(vk) {
							parts := []string{}
							if ctrl {
								parts = append(parts, "Ctrl")
							}
							if alt {
								parts = append(parts, "Alt")
							}
							if shift {
								parts = append(parts, "Shift")
							}
							parts = append(parts, string(rune(vk)))
							shortcut := strings.Join(parts, "+")
							lastHotkeyAt = now
							if IsDangerousShortcut(shortcut) {
								break
							}
							shot, _ := h.captureAnnotatedJPEG(fg, -1, -1)
							onStep(RecordedAction{
								Timestamp:   ts,
								Kind:        "hotkey",
								AppName:     appName,
								WindowTitle: title,
								Shortcut:    shortcut,
								Screenshot:  shot,
							})
							break
						}
					}
				}
			}

			// 3. Detect meaningful App/Tab/Dialog switch
			if title != "" && title != lastWindowTitle && now.Sub(lastTitleAt) > 1500*time.Millisecond {
				lastWindowTitle = title
				lastTitleAt = now
				shot, _ := h.captureAnnotatedJPEG(fg, -1, -1)
				onStep(RecordedAction{
					Timestamp:   ts,
					Kind:        "window_switch",
					AppName:     appName,
					WindowTitle: title,
					Screenshot:  shot,
				})
			}
		}
	}
}

func sendShortcutCombo(shortcut string) {
	parts := strings.Split(strings.ToUpper(shortcut), "+")
	var vks []uintptr
	for _, p := range parts {
		p = strings.TrimSpace(p)
		switch p {
		case "CTRL":
			vks = append(vks, 0x11)
		case "ALT":
			vks = append(vks, 0x12)
		case "SHIFT":
			vks = append(vks, 0x10)
		default:
			if len(p) == 1 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= '0' && p[0] <= '9')) {
				vks = append(vks, uintptr(p[0]))
			}
		}
	}
	for _, vk := range vks {
		procKeybdEvent.Call(vk, 0, 0, 0)
	}
	time.Sleep(40 * time.Millisecond)
	for i := len(vks) - 1; i >= 0; i-- {
		procKeybdEvent.Call(vks[i], 0, keyeventfKeyUp, 0)
	}
}

var (
	focusAppOnce       sync.Once
	focusAppCB         uintptr
	focusAppMu         sync.Mutex
	focusAppSelf       uintptr
	focusAppTargetApp  string
	focusAppTargetHint string
	focusAppFound      uintptr
)

func focusAppEnumProc(hwnd, _ uintptr) uintptr {
	if hwnd == 0 || hwnd == focusAppSelf {
		return 1
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return 1
	}
	procName := strings.ToLower(getWindowProcessName(hwnd))
	if procName == "" || procName == "lavistoagent" {
		return 1
	}
	var buf [256]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	winTitle := strings.ToLower(windows.UTF16ToString(buf[:n]))
	if winTitle == "" {
		return 1
	}
	if (focusAppTargetApp != "" && (strings.Contains(procName, focusAppTargetApp) || strings.Contains(focusAppTargetApp, procName))) ||
		(focusAppTargetHint != "" && strings.Contains(winTitle, focusAppTargetHint)) {
		focusAppFound = hwnd
		return 0
	}
	return 1
}

func (h *WindowsHost) focusAppWindow(appName, titleHint string) uintptr {
	targetApp := strings.ToLower(strings.TrimSpace(appName))
	targetHint := strings.ToLower(strings.TrimSpace(titleHint))
	if targetApp == "" && targetHint == "" {
		return 0
	}
	focusAppOnce.Do(func() {
		focusAppCB = syscall.NewCallback(focusAppEnumProc)
	})
	focusAppMu.Lock()
	focusAppSelf = h.hwnd
	focusAppTargetApp = targetApp
	focusAppTargetHint = targetHint
	focusAppFound = 0
	procEnumWindows.Call(focusAppCB, 0)
	found := focusAppFound
	focusAppMu.Unlock()
	if found != 0 {
		procShowWindow.Call(found, swRestore)
		procSetForegroundWindow.Call(found)
	}
	return found
}

// Click-through transparent pulsing golden spotlight overlay ("Show Me Where to Click")
const spotlightClassName = "LavistoSpotlightOverlay"

var (
	spotlightOnce  sync.Once
	spotlightPhase atomic.Int32
)

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

func spotlightWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	const wmPaint = 0x000F
	if msg == wmPaint {
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			nullBrush, _, _ := procGetStockObject.Call(5) // NULL_BRUSH
			oldBrush, _, _ := procSelectObject.Call(hdc, nullBrush)

			// Outer pulsing amber halo (BGR: 0x002488FF)
			pad := 6 + int(spotlightPhase.Load()%4)*3
			penOuter, _, _ := procCreatePen.Call(0, 5, 0x002488FF)
			oldPen, _, _ := procSelectObject.Call(hdc, penOuter)
			procEllipse.Call(hdc, uintptr(pad), uintptr(pad), uintptr(96-pad), uintptr(96-pad))

			// Bright inner golden ring (BGR: 0x0000D5FF)
			penInner, _, _ := procCreatePen.Call(0, 3, 0x0000D5FF)
			procSelectObject.Call(hdc, penInner)
			procEllipse.Call(hdc, 22, 22, 74, 74)

			procSelectObject.Call(hdc, oldPen)
			procSelectObject.Call(hdc, oldBrush)
			procDeleteObject.Call(penOuter)
			procDeleteObject.Call(penInner)
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (h *WindowsHost) ShowSpotlight(screenX, screenY int) {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		clsPtr, _ := windows.UTF16PtrFromString(spotlightClassName)

		spotlightOnce.Do(func() {
			blackBrush, _, _ := procCreateSolidBrush.Call(0x00000000)
			wc := wndClassExW{
				cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
				lpfnWndProc:   syscall.NewCallback(spotlightWndProc),
				hInstance:     hInst,
				hbrBackground: blackBrush,
				lpszClassName: clsPtr,
			}
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		const size = 96
		exStyle := uintptr(wsExLayered | wsExTransparent | wsExTopMost | wsExToolWindow)
		hwnd, _, _ := procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(clsPtr)),
			0,
			wsPopup|wsVisible,
			uintptr(screenX-size/2), uintptr(screenY-size/2), size, size,
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			return
		}
		defer procDestroyWindow.Call(hwnd)

		// Pure black pixels become 100% transparent, rings stay glowing & click-through
		procSetLayeredWindowAttributes.Call(hwnd, 0x00000000, 240, lwaColorKey|lwaAlpha)
		procShowWindow.Call(hwnd, 4) // SW_SHOWNOACTIVATE

		var m msgStruct
		for step := int32(0); step < 18; step++ {
			spotlightPhase.Store(step)
			procInvalidateRect.Call(hwnd, 0, 1)
			procUpdateWindow.Call(hwnd)
			for {
				hasMsg, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0, 1) // PM_REMOVE
				if hasMsg == 0 {
					break
				}
				procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
				procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
}

func (h *WindowsHost) ClickAt(screenX, screenY int, doubleClick bool) error {
	if h.automationAborted.Load() || isKeyDown(0x1B) {
		return errors.New("click aborted by Emergency Stop")
	}
	h.ShowSpotlight(screenX, screenY)
	time.Sleep(240 * time.Millisecond)
	if h.automationAborted.Load() || isKeyDown(0x1B) {
		return errors.New("click aborted by Emergency Stop")
	}
	procSetCursorPos.Call(uintptr(screenX), uintptr(screenY))
	time.Sleep(120 * time.Millisecond)
	if h.automationAborted.Load() || isKeyDown(0x1B) {
		return errors.New("click aborted by Emergency Stop")
	}
	procMouseEvent.Call(0x0002, 0, 0, 0, 0)
	procMouseEvent.Call(0x0004, 0, 0, 0, 0)
	if doubleClick {
		time.Sleep(60 * time.Millisecond)
		if h.automationAborted.Load() || isKeyDown(0x1B) {
			return errors.New("click aborted by Emergency Stop")
		}
		procMouseEvent.Call(0x0002, 0, 0, 0, 0)
		procMouseEvent.Call(0x0004, 0, 0, 0, 0)
	}
	return nil
}

func sleepInterruptible(d time.Duration, stopCh <-chan struct{}, aborted *atomic.Bool) error {
	deadline := time.Now().Add(d)
	for {
		select {
		case <-stopCh:
			return errors.New("replay stopped")
		default:
		}
		if aborted.Load() || isKeyDown(0x1B) {
			return errors.New("replay aborted by Emergency Stop")
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil
		}
		step := 40 * time.Millisecond
		if rem < step {
			step = rem
		}
		t := time.NewTimer(step)
		select {
		case <-stopCh:
			t.Stop()
			return errors.New("replay stopped")
		case <-t.C:
		}
	}
}

func (h *WindowsHost) ReplayWorkflowActions(wf LearnedWorkflow, stopCh <-chan struct{}, onProgress func(string)) error {
	if h.automationAborted.Load() {
		return errors.New("replay halted by Emergency Stop")
	}
	if err := ValidateWorkflowForReplay(wf); err != nil {
		return err
	}
	// Automatically bring the learned app window into focus first!
	targetHwnd := h.focusAppWindow(wf.AppName, wf.WindowHint)
	if targetHwnd != 0 {
		onProgress("Focused " + wf.AppName + " — starting replay (ESC or Ctrl+Shift+X to stop)")
		if err := sleepInterruptible(700*time.Millisecond, stopCh, &h.automationAborted); err != nil {
			return err
		}
	} else {
		onProgress("Starting replay in 1.2s — click target app (ESC or Ctrl+Shift+X to stop)")
		if err := sleepInterruptible(1200*time.Millisecond, stopCh, &h.automationAborted); err != nil {
			return err
		}
	}

	for i, act := range wf.Actions {
		select {
		case <-stopCh:
			return errors.New("replay stopped")
		default:
		}
		if h.automationAborted.Load() || isKeyDown(0x1B) {
			return errors.New("replay aborted by Emergency Stop")
		}
		if act.Kind == "window_switch" {
			continue
		}
		// Never replay clicks or hotkeys if a user "Never watch" app, password manager, banking window, or admin shell gained focus.
		var neverWatch []string
		if h.store != nil {
			neverWatch = h.store.Get().NeverWatchApps
		}
		if blocked, label := IsBlockedAutomationAppWithCustom(h.GetActiveAppName(), h.GetActiveWindow(), neverWatch); blocked {
			return fmt.Errorf("replay halted: focused window is protected (%s)", label)
		}

		onProgress("Step " + strconv.Itoa(i+1) + "/" + strconv.Itoa(len(wf.Actions)) + ": " + act.Kind + " in " + act.AppName + " (ESC / Ctrl+Shift+X to stop)")

		if act.Kind == "hotkey" && act.Shortcut != "" {
			if IsDangerousShortcut(act.Shortcut) {
				return fmt.Errorf("replay halted: blocked shortcut %s", act.Shortcut)
			}
			sendShortcutCombo(act.Shortcut)
		} else if act.Kind == "click" || act.Kind == "double_click" || act.Kind == "right_click" {
			fg, _, _ := procGetForegroundWindow.Call()
			if (fg == 0 || fg == h.hwnd) && targetHwnd != 0 {
				fg = targetHwnd
			}
			var wr rect
			if fg != 0 && fg != h.hwnd {
				procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&wr)))
			}
			tx := int32(act.ScreenX)
			ty := int32(act.ScreenY)
			if wr.Right-wr.Left > 50 && wr.Bottom-wr.Top > 50 && act.RelX >= 0 && act.RelX <= 1 && act.RelY >= 0 && act.RelY <= 1 {
				tx = wr.Left + int32(act.RelX*float64(wr.Right-wr.Left))
				ty = wr.Top + int32(act.RelY*float64(wr.Bottom-wr.Top))
			}
			h.ShowSpotlight(int(tx), int(ty))
			procSetCursorPos.Call(uintptr(tx), uintptr(ty))
			if err := sleepInterruptible(220*time.Millisecond, stopCh, &h.automationAborted); err != nil {
				return err
			}
			if act.Kind == "right_click" {
				procMouseEvent.Call(0x0008, 0, 0, 0, 0)
				procMouseEvent.Call(0x0010, 0, 0, 0, 0)
			} else {
				procMouseEvent.Call(0x0002, 0, 0, 0, 0)
				procMouseEvent.Call(0x0004, 0, 0, 0, 0)
				if act.Kind == "double_click" {
					if err := sleepInterruptible(60*time.Millisecond, stopCh, &h.automationAborted); err != nil {
						return err
					}
					procMouseEvent.Call(0x0002, 0, 0, 0, 0)
					procMouseEvent.Call(0x0004, 0, 0, 0, 0)
				}
			}
		}

		if err := sleepInterruptible(1000*time.Millisecond, stopCh, &h.automationAborted); err != nil {
			return err
		}
	}
	return nil
}

// =========================================================================
// Click-Through Transparent Canvas Tracing Guide Overlay (for Paint / Art Apps)
// =========================================================================
const guideClassName = "LavistoCanvasGuideOverlay"

var (
	guideOnce   sync.Once
	guideMu     sync.Mutex
	guideHwnd   uintptr
	guideShapes []GuideShape
	guideBounds ScreenBounds
	guideStopCh chan struct{}
)

// High-contrast vivid colors in Win32 COLORREF (0x00BBGGRR) so tracing guides
// pop crisply on Microsoft Paint's pure white canvas as well as dark creative apps.
func guideColorBGR(name string) uint32 {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "cyan", "blue":
		return 0x00FF6600 // electric royal blue (#0066FF)
	case "pink", "magenta":
		return 0x008700D6 // vivid magenta (#D60087)
	case "green":
		return 0x00449900 // deep emerald (#009944)
	default:
		return 0x00004EE8 // vibrant orange-red (#E84E00)
	}
}

func guideWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	const (
		wmPaint        = 0x000F
		psGeometric    = 0x00010000
		psDash         = 0x00000001
		psEndCapRound  = 0x00000000
		bsSolid        = 0
		bkOpaque       = 2
		labelBgColor   = 0x00281C18 // dark slate pill (non-black so never color-keyed out)
		labelTextColor = 0x00FFFFFF // crisp white text
	)
	if msg == wmPaint {
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			guideMu.Lock()
			shapes := make([]GuideShape, len(guideShapes))
			copy(shapes, guideShapes)
			b := guideBounds
			guideMu.Unlock()

			nullBrush, _, _ := procGetStockObject.Call(5) // NULL_BRUSH
			oldBrush, _, _ := procSelectObject.Call(hdc, nullBrush)
			procSetBkMode.Call(hdc, bkOpaque)
			procSetBkColor.Call(hdc, labelBgColor)
			procSetTextColor.Call(hdc, labelTextColor)

			fw := float64(b.Width)
			fh := float64(b.Height)
			minDim := fw
			if fh < minDim {
				minDim = fh
			}

			for _, sh := range shapes {
				col := guideColorBGR(sh.Color)
				lb := logBrush{lbStyle: bsSolid, lbColor: col}
				// ExtCreatePen renders true thick 3px dashed lines (unlike CreatePen which forces solid when width > 1)
				pen, _, _ := procExtCreatePen.Call(psGeometric|psDash|psEndCapRound, 3, uintptr(unsafe.Pointer(&lb)), 0, 0)
				if pen == 0 {
					pen, _, _ = procCreatePen.Call(psDash, 1, uintptr(col))
				}
				oldPen, _, _ := procSelectObject.Call(hdc, pen)

				lx, ly := int(sh.X*fw), int(sh.Y*fh)
				switch strings.ToLower(sh.Type) {
				case "circle":
					r := int(sh.Radius * minDim)
					if r < 8 {
						r = 24
					}
					procEllipse.Call(hdc, uintptr(lx-r), uintptr(ly-r), uintptr(lx+r), uintptr(ly+r))
					ly = ly - r - 20
				case "rect":
					x2, y2 := int(sh.X2*fw), int(sh.Y2*fh)
					procRectangle.Call(hdc, uintptr(lx), uintptr(ly), uintptr(x2), uintptr(y2))
					ly = ly - 20
				case "line":
					x2, y2 := int(sh.X2*fw), int(sh.Y2*fh)
					procMoveToEx.Call(hdc, uintptr(lx), uintptr(ly), 0)
					procLineTo.Call(hdc, uintptr(x2), uintptr(y2))
				case "polyline":
					if len(sh.Points) >= 2 {
						p0x, p0y := int(sh.Points[0].X*fw), int(sh.Points[0].Y*fh)
						lx, ly = p0x, p0y-20
						procMoveToEx.Call(hdc, uintptr(p0x), uintptr(p0y), 0)
						for _, pt := range sh.Points[1:] {
							procLineTo.Call(hdc, uintptr(int(pt.X*fw)), uintptr(int(pt.Y*fh)))
						}
					}
				}
				if sh.Label != "" {
					if ly < 8 {
						ly = 8
					}
					if lx < 8 {
						lx = 8
					}
					u16, _ := windows.UTF16FromString(" " + sh.Label + " ")
					if len(u16) > 1 {
						procTextOutW.Call(hdc, uintptr(lx), uintptr(ly), uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1))
					}
				}
				procSelectObject.Call(hdc, oldPen)
				procDeleteObject.Call(pen)
			}

			procSelectObject.Call(hdc, oldBrush)
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (h *WindowsHost) ClearCanvasGuide() {
	guideMu.Lock()
	if guideStopCh != nil {
		close(guideStopCh)
		guideStopCh = nil
	}
	guideShapes = nil
	hwnd := guideHwnd
	guideMu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

func (h *WindowsHost) ShowCanvasGuide(shapes []GuideShape, bounds ScreenBounds, durationSec int) {
	h.ClearCanvasGuide()
	if len(shapes) == 0 || bounds.Width <= 0 || bounds.Height <= 0 {
		return
	}
	if durationSec < 10 {
		durationSec = 45
	}
	if durationSec > 180 {
		durationSec = 180
	}

	stopCh := make(chan struct{})
	guideMu.Lock()
	guideShapes = shapes
	guideBounds = bounds
	guideStopCh = stopCh
	guideMu.Unlock()

	go func(stop <-chan struct{}) {
		select {
		case <-stop:
			return
		default:
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		clsPtr, _ := windows.UTF16PtrFromString(guideClassName)

		guideOnce.Do(func() {
			blackBrush, _, _ := procCreateSolidBrush.Call(0x00000000)
			wc := wndClassExW{
				cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
				lpfnWndProc:   syscall.NewCallback(guideWndProc),
				hInstance:     hInst,
				hbrBackground: blackBrush,
				lpszClassName: clsPtr,
			}
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		exStyle := uintptr(wsExLayered | wsExTransparent | wsExTopMost | wsExToolWindow)
		hwnd, _, _ := procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(clsPtr)),
			0,
			wsPopup|wsVisible,
			uintptr(bounds.Left), uintptr(bounds.Top), uintptr(bounds.Width), uintptr(bounds.Height),
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			return
		}
		guideMu.Lock()
		guideHwnd = hwnd
		guideMu.Unlock()

		defer func() {
			guideMu.Lock()
			if guideHwnd == hwnd {
				guideHwnd = 0
			}
			guideMu.Unlock()
			procDestroyWindow.Call(hwnd)
		}()

		procSetLayeredWindowAttributes.Call(hwnd, 0x00000000, 235, lwaColorKey|lwaAlpha)
		procShowWindow.Call(hwnd, 4) // SW_SHOWNOACTIVATE
		procInvalidateRect.Call(hwnd, 0, 1)
		procUpdateWindow.Call(hwnd)

		timer := time.NewTimer(time.Duration(durationSec) * time.Second)
		defer timer.Stop()

		var m msgStruct
		go func() {
			select {
			case <-stop:
			case <-timer.C:
			}
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		}()

		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0)
			if int32(r) <= 0 || m.Message == wmClose || m.Message == wmDestroy {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}(stopCh)
}

// DrawMouseStroke smoothly drags a brush stroke on the active canvas (ESC or Ctrl+Shift+X aborts immediately).
func (h *WindowsHost) DrawMouseStroke(points []NormPoint, bounds ScreenBounds) error {
	if h.automationAborted.Load() {
		return errors.New("stroke halted by Emergency Stop")
	}
	if len(points) < 2 {
		return errors.New("need at least 2 points for a stroke")
	}
	toScreen := func(p NormPoint) (int, int) {
		sx := bounds.Left + int(p.X*float64(bounds.Width))
		sy := bounds.Top + int(p.Y*float64(bounds.Height))
		return sx, sy
	}

	x0, y0 := toScreen(points[0])
	procSetCursorPos.Call(uintptr(x0), uintptr(y0))
	time.Sleep(120 * time.Millisecond)
	if h.automationAborted.Load() || isKeyDown(0x1B) {
		return errors.New("stroke aborted by Emergency Stop")
	}
	procMouseEvent.Call(0x0002, 0, 0, 0, 0)       // MOUSEEVENTF_LEFTDOWN
	defer procMouseEvent.Call(0x0004, 0, 0, 0, 0) // Always release button safely

	for i := 1; i < len(points); i++ {
		ax, ay := toScreen(points[i-1])
		bx, by := toScreen(points[i])
		const steps = 16
		for s := 1; s <= steps; s++ {
			if h.automationAborted.Load() || isKeyDown(0x1B) {
				return errors.New("stroke aborted by Emergency Stop")
			}
			nx := ax + (bx-ax)*s/steps
			ny := ay + (by-ay)*s/steps
			procSetCursorPos.Call(uintptr(nx), uintptr(ny))
			time.Sleep(14 * time.Millisecond)
		}
	}
	return nil
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// inputStruct matches Win32 x64 INPUT (40 bytes: 4-byte type + 4-byte pad + 24-byte KEYBDINPUT + 8-byte union tail).
type inputStruct struct {
	itype uint32
	_     uint32
	ki    keybdInput
	_     [8]byte
}

// TypeTextIntoActiveApp types arbitrary Unicode text (English, Persian, Arabic, etc.)
// directly into the active Windows app using SendInput without clobbering the clipboard.
func (h *WindowsHost) TypeTextIntoActiveApp(text string, pressEnter bool) error {
	if h.automationAborted.Load() {
		return errors.New("voice typing halted by Emergency Stop")
	}
	if text == "" && !pressEnter {
		return errors.New("text is empty")
	}
	// Restore focus to the user's last external app if Lavisto itself is currently focused
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 || fg == h.hwnd {
		extHwnd, _, _ := h.sampleExternalFocus()
		if extHwnd != 0 && extHwnd != h.hwnd {
			procSetForegroundWindow.Call(extHwnd)
			time.Sleep(180 * time.Millisecond)
		}
	}

	const (
		inputKeyboard    = 1
		keyeventfUnicode = 0x0004
		vkReturn         = 0x0D
	)

	sendPair := func(vk, scan uint16, flags uint32) {
		ev := [2]inputStruct{
			{itype: inputKeyboard, ki: keybdInput{wVk: vk, wScan: scan, dwFlags: flags}},
			{itype: inputKeyboard, ki: keybdInput{wVk: vk, wScan: scan, dwFlags: flags | keyeventfKeyUp}},
		}
		procSendInput.Call(2, uintptr(unsafe.Pointer(&ev[0])), unsafe.Sizeof(ev[0]))
	}
	sendSurrogatePair := func(high, low uint16) {
		ev := [4]inputStruct{
			{itype: inputKeyboard, ki: keybdInput{wScan: high, dwFlags: keyeventfUnicode}},
			{itype: inputKeyboard, ki: keybdInput{wScan: low, dwFlags: keyeventfUnicode}},
			{itype: inputKeyboard, ki: keybdInput{wScan: high, dwFlags: keyeventfUnicode | keyeventfKeyUp}},
			{itype: inputKeyboard, ki: keybdInput{wScan: low, dwFlags: keyeventfUnicode | keyeventfKeyUp}},
		}
		procSendInput.Call(4, uintptr(unsafe.Pointer(&ev[0])), unsafe.Sizeof(ev[0]))
	}

	// Cap by Unicode runes (not raw UTF-8 bytes) so Persian, Arabic, and CJK text is never cut off or corrupted.
	runes := NormalizeTypedTextRunes(text, 4000)

	for i, r := range runes {
		if h.automationAborted.Load() || (i%8 == 0 && isKeyDown(0x1B)) {
			return errors.New("voice typing aborted by Emergency Stop")
		}
		if r == '\n' {
			sendPair(vkReturn, 0, 0)
			time.Sleep(10 * time.Millisecond)
			continue
		}
		units := utf16.Encode([]rune{r})
		if len(units) == 2 {
			sendSurrogatePair(units[0], units[1])
		} else if len(units) == 1 {
			sendPair(0, units[0], keyeventfUnicode)
		}
		time.Sleep(3 * time.Millisecond)
	}
	if pressEnter {
		time.Sleep(30 * time.Millisecond)
		sendPair(vkReturn, 0, 0)
	}
	return nil
}

// =========================================================================
// Interactive Snip-to-Ask Region Capture Overlay (Ctrl+Shift+S)
// =========================================================================
const snipClassName = "LavistoSnipOverlay"

type snipState struct {
	dragging bool
	done     bool
	canceled bool
	startX   int32
	startY   int32
	curX     int32
	curY     int32
	hwnd     uintptr
}

var (
	snipOnce   sync.Once
	snipMu     sync.Mutex
	activeSnip *snipState
)

func snipWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	const (
		wmPaint       = 0x000F
		wmKeyDown     = 0x0100
		wmLButtonDown = 0x0201
		wmLButtonUp   = 0x0202
		wmMouseMove   = 0x0200
		wmRButtonDown = 0x0204
		vkEscape      = 0x1B
	)
	x := int32(int16(lParam & 0xFFFF))
	y := int32(int16((lParam >> 16) & 0xFFFF))

	snipMu.Lock()
	st := activeSnip
	snipMu.Unlock()

	if st != nil && hwnd == st.hwnd {
		switch msg {
		case wmKeyDown:
			if wParam == vkEscape {
				st.canceled = true
				st.done = true
				procDestroyWindow.Call(hwnd)
				return 0
			}
		case wmRButtonDown:
			st.canceled = true
			st.done = true
			procDestroyWindow.Call(hwnd)
			return 0
		case wmLButtonDown:
			st.dragging = true
			st.startX, st.startY = x, y
			st.curX, st.curY = x, y
			procInvalidateRect.Call(hwnd, 0, 1)
			return 0
		case wmMouseMove:
			if st.dragging {
				st.curX, st.curY = x, y
				procInvalidateRect.Call(hwnd, 0, 1)
			}
			return 0
		case wmLButtonUp:
			if st.dragging {
				st.curX, st.curY = x, y
				st.dragging = false
				st.done = true
				procDestroyWindow.Call(hwnd)
			}
			return 0
		case wmPaint:
			var ps paintStruct
			hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			if hdc != 0 {
				if st.dragging {
					x1, x2 := st.startX, st.curX
					if x1 > x2 {
						x1, x2 = x2, x1
					}
					y1, y2 := st.startY, st.curY
					if y1 > y2 {
						y1, y2 = y2, y1
					}
					nullBrush, _, _ := procGetStockObject.Call(5)
					oldBrush, _, _ := procSelectObject.Call(hdc, nullBrush)
					pen, _, _ := procCreatePen.Call(0, 3, 0x0052B4FF) // golden amber border
					oldPen, _, _ := procSelectObject.Call(hdc, pen)
					procRectangle.Call(hdc, uintptr(x1), uintptr(y1), uintptr(x2), uintptr(y2))
					procSelectObject.Call(hdc, oldPen)
					procSelectObject.Call(hdc, oldBrush)
					procDeleteObject.Call(pen)
				} else {
					hint := "Drag a box around anything on screen to ask Lavisto  (ESC to cancel)"
					u16, _ := windows.UTF16FromString(hint)
					procSetBkMode.Call(hdc, 2)
					procSetBkColor.Call(hdc, 0x00241812)
					procSetTextColor.Call(hdc, 0x00FFFFFF)
					if len(u16) > 1 {
						procTextOutW.Call(hdc, 36, 28, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1))
					}
				}
				procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			}
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (h *WindowsHost) captureMonitorRawBGRA(bounds ScreenBounds) ([]byte, error) {
	srcW, srcH := bounds.Width, bounds.Height
	if srcW <= 0 || srcH <= 0 {
		return nil, errors.New("invalid monitor dimensions")
	}
	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, errors.New("GetDC failed")
	}
	defer procReleaseDC.Call(0, hdcScreen)
	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, errors.New("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(hdcMem)
	hBmp, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(srcW), uintptr(srcH))
	if hBmp == 0 {
		return nil, errors.New("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hBmp)
	oldObj, _, _ := procSelectObject.Call(hdcMem, hBmp)
	bitOK, _, _ := procBitBlt.Call(hdcMem, 0, 0, uintptr(srcW), uintptr(srcH), hdcScreen, uintptr(int32(bounds.Left)), uintptr(int32(bounds.Top)), srccopy)
	// Win32 GetDIBits requires hBmp NOT be selected into any DC when called.
	procSelectObject.Call(hdcMem, oldObj)
	if bitOK == 0 {
		return nil, errors.New("BitBlt screen capture failed")
	}

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(srcW)
	bi.bmiHeader.biHeight = -int32(srcH)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB
	buf := make([]byte, srcW*srcH*4)
	r, _, _ := procGetDIBits.Call(hdcMem, hBmp, 0, uintptr(srcH), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), dibRGBColors)
	if r == 0 {
		return nil, errors.New("GetDIBits failed")
	}
	return buf, nil
}

// CaptureScreenRegionInteractive opens a translucent crosshair snip overlay on the active monitor,
// lets the user drag a rectangle around anything on screen, and returns the cropped JPEG base64.
func (h *WindowsHost) CaptureScreenRegionInteractive() (string, error) {
	extHwnd, _, _ := h.sampleExternalFocus()
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	var bounds ScreenBounds
	if extHwnd != 0 && extHwnd != h.hwnd {
		bounds = getMonitorRectForWindowOrPoint(extHwnd, 0, 0, false)
	} else {
		bounds = getMonitorRectForWindowOrPoint(0, int(pt.X), int(pt.Y), true)
	}

	rawBGRA, err := h.captureMonitorRawBGRA(bounds)
	if err != nil {
		return "", err
	}

	resCh := make(chan snipState, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		clsPtr, _ := windows.UTF16PtrFromString(snipClassName)
		snipOnce.Do(func() {
			dimBrush, _, _ := procCreateSolidBrush.Call(0x0018120C)
			crossCursor, _, _ := procLoadCursorW.Call(0, 32515) // IDC_CROSS
			wc := wndClassExW{
				cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
				lpfnWndProc:   syscall.NewCallback(snipWndProc),
				hInstance:     hInst,
				hCursor:       crossCursor,
				hbrBackground: dimBrush,
				lpszClassName: clsPtr,
			}
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		st := &snipState{}
		hwnd, _, _ := procCreateWindowExW.Call(
			wsExLayered|wsExTopMost|wsExToolWindow,
			uintptr(unsafe.Pointer(clsPtr)),
			0,
			wsPopup|wsVisible,
			uintptr(bounds.Left), uintptr(bounds.Top), uintptr(bounds.Width), uintptr(bounds.Height),
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			st.canceled = true
			resCh <- *st
			return
		}
		st.hwnd = hwnd
		snipMu.Lock()
		activeSnip = st
		snipMu.Unlock()
		defer func() {
			snipMu.Lock()
			if activeSnip == st {
				activeSnip = nil
			}
			snipMu.Unlock()
		}()

		procSetLayeredWindowAttributes.Call(hwnd, 0, 82, lwaAlpha)
		procShowWindow.Call(hwnd, swShow)
		procSetForegroundWindow.Call(hwnd)
		procInvalidateRect.Call(hwnd, 0, 1)
		procUpdateWindow.Call(hwnd)

		var m msgStruct
		for !st.done {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		resCh <- *st
	}()

	st := <-resCh
	if st.canceled {
		return "", errors.New("snip cancelled")
	}

	x1, x2 := int(st.startX), int(st.curX)
	if x1 > x2 {
		x1, x2 = x2, x1
	}
	y1, y2 := int(st.startY), int(st.curY)
	if y1 > y2 {
		y1, y2 = y2, y1
	}
	if x1 < 0 {
		x1 = 0
	}
	if y1 < 0 {
		y1 = 0
	}
	if x2 > bounds.Width {
		x2 = bounds.Width
	}
	if y2 > bounds.Height {
		y2 = bounds.Height
	}
	cw, ch := x2-x1, y2-y1
	if cw < 16 || ch < 16 {
		return "", errors.New("selection too small — drag a wider box")
	}

	dstW, dstH := cw, ch
	if dstW > 1200 {
		dstH = dstH * 1200 / dstW
		dstW = 1200
	}
	img := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := y1 + y*ch/dstH
		for x := 0; x < dstW; x++ {
			sx := x1 + x*cw/dstW
			off := (sy*bounds.Width + sx) * 4
			img.SetRGBA(x, y, color.RGBA{R: rawBGRA[off+2], G: rawBGRA[off+1], B: rawBGRA[off], A: 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		return "", err
	}
	jpegBytes := out.Bytes()
	if h.store != nil {
		cfg := h.store.Get()
		snipBounds := ScreenBounds{
			Left:   bounds.Left + x1,
			Top:    bounds.Top + y1,
			Width:  cw,
			Height: ch,
		}
		wins := h.ListVisibleWindows()
		if HasVisibleSensitiveWindow(snipBounds, wins, cfg.NeverWatchApps, cfg.SensitiveWindowMask) {
			redacted, _, redErr := RedactSensitiveRegionsInJPEG(jpegBytes, snipBounds, wins, cfg.NeverWatchApps, cfg.SensitiveWindowMask)
			if redErr != nil || len(redacted) == 0 {
				return "", fmt.Errorf("snip privacy redaction failed obscuring private window: %w", redErr)
			}
			jpegBytes = redacted
		}
	}
	return base64.StdEncoding.EncodeToString(jpegBytes), nil
}

// =========================================================================
// Live Click-Through Floating Subtitle & Translation Bar Overlay
// =========================================================================
const subtitleClassName = "LavistoSubtitleOverlay"

var (
	subOnce    sync.Once
	subMu      sync.Mutex
	subHwnd    uintptr
	subRunning bool
	subSpeaker string
	subText    string
	subFont    uintptr
)

func subtitleWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	const (
		wmPaint     = 0x000F
		dtCenter    = 0x0001
		dtWordBreak = 0x0010
		dtEndEllip  = 0x8000
	)
	if msg == wmPaint {
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			var wr rect
			procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
			w := wr.Right - wr.Left
			ht := wr.Bottom - wr.Top

			subMu.Lock()
			sp := subSpeaker
			txt := subText
			fnt := subFont
			subMu.Unlock()

			// Rounded dark slate subtitle pill with warm amber rim
			bgBrush, _, _ := procCreateSolidBrush.Call(0x00221612)
			borderPen, _, _ := procCreatePen.Call(0, 2, 0x0062A9F5)
			oldBrush, _, _ := procSelectObject.Call(hdc, bgBrush)
			oldPen, _, _ := procSelectObject.Call(hdc, borderPen)
			procRoundRect.Call(hdc, 2, 2, uintptr(w-2), uintptr(ht-2), 20, 20)
			procSelectObject.Call(hdc, oldPen)
			procSelectObject.Call(hdc, oldBrush)
			procDeleteObject.Call(borderPen)
			procDeleteObject.Call(bgBrush)

			var oldFont uintptr
			if fnt != 0 {
				oldFont, _, _ = procSelectObject.Call(hdc, fnt)
			}
			procSetBkMode.Call(hdc, 1) // TRANSPARENT
			display := strings.TrimSpace(txt)
			if sp != "" && display != "" {
				display = sp + ": " + display
			}
			if display == "" {
				display = "Lavisto Live Subtitles Active..."
			}
			procSetTextColor.Call(hdc, 0x00FAFAFF)
			u16, _ := windows.UTF16FromString(display)
			if len(u16) > 1 {
				rc := rect{Left: 20, Top: 14, Right: w - 20, Bottom: ht - 12}
				procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rc)), dtCenter|dtWordBreak|dtEndEllip)
			}
			if oldFont != 0 {
				procSelectObject.Call(hdc, oldFont)
			}
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (h *WindowsHost) UpdateSubtitleOverlay(enabled bool, speaker, text string) {
	subMu.Lock()
	subSpeaker = speaker
	subText = text
	hwnd := subHwnd
	running := subRunning
	if !enabled {
		subRunning = false
		subMu.Unlock()
		if hwnd != 0 {
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		}
		return
	}
	if running {
		subMu.Unlock()
		if hwnd != 0 {
			procInvalidateRect.Call(hwnd, 0, 1)
		}
		return
	}
	subRunning = true
	subMu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		clsPtr, _ := windows.UTF16PtrFromString(subtitleClassName)

		subOnce.Do(func() {
			blackBrush, _, _ := procCreateSolidBrush.Call(0x00000000)
			face, _ := windows.UTF16PtrFromString("Segoe UI Semibold")
			// CreateFontW(height=-24, ..., weight=600, ..., face)
			subFont, _, _ = procCreateFontW.Call(
				^uintptr(23), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0,
				uintptr(unsafe.Pointer(face)),
			)
			wc := wndClassExW{
				cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
				lpfnWndProc:   syscall.NewCallback(subtitleWndProc),
				hInstance:     hInst,
				hbrBackground: blackBrush,
				lpszClassName: clsPtr,
			}
			procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		var wa rect
		if r, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); r == 0 {
			wa = rect{0, 0, 1920, 1040}
		}
		barW := int32(float64(wa.Right-wa.Left) * 0.62)
		if barW < 520 {
			barW = 520
		}
		if barW > 1100 {
			barW = 1100
		}
		barH := int32(82)
		barX := wa.Left + (wa.Right-wa.Left-barW)/2
		barY := wa.Bottom - barH - 22

		hwnd, _, _ := procCreateWindowExW.Call(
			wsExLayered|wsExTransparent|wsExTopMost|wsExToolWindow,
			uintptr(unsafe.Pointer(clsPtr)),
			0,
			wsPopup|wsVisible,
			uintptr(barX), uintptr(barY), uintptr(barW), uintptr(barH),
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			subMu.Lock()
			subRunning = false
			subMu.Unlock()
			return
		}
		subMu.Lock()
		subHwnd = hwnd
		stillWanted := subRunning
		subMu.Unlock()
		if !stillWanted {
			procDestroyWindow.Call(hwnd)
			return
		}
		defer func() {
			subMu.Lock()
			if subHwnd == hwnd {
				subHwnd = 0
			}
			subRunning = false
			subMu.Unlock()
			procDestroyWindow.Call(hwnd)
		}()

		procSetLayeredWindowAttributes.Call(hwnd, 0x00000000, 228, lwaColorKey|lwaAlpha)
		procShowWindow.Call(hwnd, 4) // SW_SHOWNOACTIVATE
		procInvalidateRect.Call(hwnd, 0, 1)
		procUpdateWindow.Call(hwnd)

		var m msgStruct
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0)
			if int32(r) <= 0 || m.Message == wmClose || m.Message == wmDestroy {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
}
