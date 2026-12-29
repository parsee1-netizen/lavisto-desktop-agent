//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	windowClassName = "LavistoDesktopAgentWindow"
	windowTitle     = "Lavisto Desktop Agent"

	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsExTopMost        = 0x00000008
	wsExAppWindow      = 0x00040000

	swHide    = 0
	swShow    = 5
	swRestore = 9

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010
	swpShowWindow = 0x0040

	hwndTopMost   = ^uintptr(0) // -1
	hwndNoTopMost = ^uintptr(1) // -2

	wmDestroy      = 0x0002
	wmMove         = 0x0003
	wmSize         = 0x0005
	wmActivate     = 0x0006
	wmClose        = 0x0010
	wmGetMinMax    = 0x0024
	wmSetIcon      = 0x0080
	wmCommand      = 0x0111
	wmHotKey       = 0x0312
	wmMoving       = 0x0216
	wmApp          = 0x8000
	wmTrayCallback = wmApp + 1
	wmAppDispatch  = wmApp + 10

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

	modControl = 0x0002
	modShift   = 0x0004
	hotkeyID   = 1

	spiGetWorkArea = 0x0030
	smCXScreen     = 0
	smCYScreen     = 1
	srccopy        = 0x00CC0020
	dibRGBColors   = 0
	biRGB          = 0
	cfUnicodeText  = 13
	gmemMoveable   = 0x0002

	idTrayToggle   = 1001
	idTrayFloating = 1002
	idTrayMini     = 1003
	idTrayStudio   = 1004
	idTrayTopMost  = 1005
	idTrayQuit     = 1006
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	modDwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	modOle32    = windows.NewLazySystemDLL("ole32.dll")

	procRegisterClassExW        = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW         = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW          = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow           = modUser32.NewProc("DestroyWindow")
	procShowWindow              = modUser32.NewProc("ShowWindow")
	procUpdateWindow            = modUser32.NewProc("UpdateWindow")
	procSetWindowPos            = modUser32.NewProc("SetWindowPos")
	procSetForegroundWindow     = modUser32.NewProc("SetForegroundWindow")
	procIsWindowVisible         = modUser32.NewProc("IsWindowVisible")
	procFindWindowW             = modUser32.NewProc("FindWindowW")
	procGetMessageW             = modUser32.NewProc("GetMessageW")
	procTranslateMessage        = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW        = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage         = modUser32.NewProc("PostQuitMessage")
	procPostMessageW            = modUser32.NewProc("PostMessageW")
	procSendMessageW            = modUser32.NewProc("SendMessageW")
	procLoadImageW              = modUser32.NewProc("LoadImageW")
	procLoadCursorW             = modUser32.NewProc("LoadCursorW")
	procMessageBoxW             = modUser32.NewProc("MessageBoxW")
	procSystemParametersInfoW   = modUser32.NewProc("SystemParametersInfoW")
	procGetSystemMetrics        = modUser32.NewProc("GetSystemMetrics")
	procGetForegroundWindow     = modUser32.NewProc("GetForegroundWindow")
	procGetWindowTextW          = modUser32.NewProc("GetWindowTextW")
	procRegisterHotKey          = modUser32.NewProc("RegisterHotKey")
	procUnregisterHotKey        = modUser32.NewProc("UnregisterHotKey")
	procCreatePopupMenu         = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW             = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu          = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu             = modUser32.NewProc("DestroyMenu")
	procGetCursorPos            = modUser32.NewProc("GetCursorPos")
	procGetDC                   = modUser32.NewProc("GetDC")
	procReleaseDC               = modUser32.NewProc("ReleaseDC")
	procOpenClipboard           = modUser32.NewProc("OpenClipboard")
	procEmptyClipboard          = modUser32.NewProc("EmptyClipboard")
	procSetClipboardData        = modUser32.NewProc("SetClipboardData")
	procCloseClipboard          = modUser32.NewProc("CloseClipboard")
	procSetProcessDpiAwareCtx   = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware      = modUser32.NewProc("SetProcessDPIAware")

	procGetModuleHandleW = modKernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = modKernel32.NewProc("GlobalAlloc")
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

type point struct {
	X int32
	Y int32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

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

type WindowsHost struct {
	store       *ConfigStore
	hwnd        uintptr
	hIcon       uintptr
	chromium    *edge.Chromium
	alwaysOnTop bool
	mode        string
	mutexHandle windows.Handle

	dispatchMu sync.Mutex
	dispatchQ  []func()
}

var activeHost *WindowsHost

func newPlatformHost(store *ConfigStore) *WindowsHost {
	// Single-instance mutex so clicking the desktop icon twice focuses the existing companion
	mutexName, _ := windows.UTF16PtrFromString("LavistoDesktopAgent_SingleInstance_v1")
	h, err := windows.CreateMutex(nil, false, mutexName)
	if err == windows.ERROR_ALREADY_EXISTS {
		cls, _ := windows.UTF16PtrFromString(windowClassName)
		existing, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
		if existing != 0 {
			procShowWindow.Call(existing, swRestore)
			procSetForegroundWindow.Call(existing)
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil
	}

	cfg := store.Get()
	return &WindowsHost{
		store:       store,
		alwaysOnTop: cfg.AlwaysOnTop,
		mode:        cfg.WindowMode,
		mutexHandle: h,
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

func modeDimensions(mode string) (int32, int32) {
	switch mode {
	case "mini":
		return 240, 310
	case "studio":
		return 940, 680
	default:
		return 376, 580
	}
}

func (h *WindowsHost) positionForMode(mode string) (int32, int32, int32, int32) {
	w, ht := modeDimensions(mode)
	var wa rect
	r, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
	if r == 0 {
		wa = rect{0, 0, 1280, 720}
	}
	if mode == "studio" {
		x := wa.Left + (wa.Right-wa.Left-w)/2
		y := wa.Top + (wa.Bottom-wa.Top-ht)/2
		if x < wa.Left {
			x = wa.Left + 20
		}
		if y < wa.Top {
			y = wa.Top + 20
		}
		return x, y, w, ht
	}
	// Dock neatly in bottom-right corner of the desktop work area
	margin := int32(20)
	x := wa.Right - w - margin
	y := wa.Bottom - ht - margin
	if x < wa.Left {
		x = wa.Left + 12
	}
	if y < wa.Top {
		y = wa.Top + 12
	}
	return x, y, w, ht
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
	h.mode = mode
	if h.hwnd == 0 {
		return
	}
	x, y, w, ht := h.positionForMode(mode)
	z := hwndNoTopMost
	if h.alwaysOnTop {
		z = hwndTopMost
	}
	procSetWindowPos.Call(h.hwnd, z, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), swpShowWindow)
	if h.chromium != nil {
		h.chromium.Resize()
	}
}

func (h *WindowsHost) SetMode(mode string) {
	h.dispatch(func() {
		h.applyMode(mode)
	})
}

func (h *WindowsHost) SetTopMost(top bool) {
	h.dispatch(func() {
		h.alwaysOnTop = top
		h.applyTopMost()
	})
}

func (h *WindowsHost) HideToTray() {
	h.dispatch(func() {
		if h.hwnd != 0 {
			procShowWindow.Call(h.hwnd, swHide)
		}
	})
}

func (h *WindowsHost) ShowWindow() {
	h.dispatch(func() {
		if h.hwnd != 0 {
			procShowWindow.Call(h.hwnd, swRestore)
			procShowWindow.Call(h.hwnd, swShow)
			procSetForegroundWindow.Call(h.hwnd)
			h.applyTopMost()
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

func (h *WindowsHost) Quit() {
	h.dispatch(func() {
		if h.hwnd != 0 {
			procDestroyWindow.Call(h.hwnd)
		}
	})
}

func (h *WindowsHost) addTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = h.hwnd
	nid.uID = 1
	nid.uFlags = nifMsg | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = h.hIcon
	tip, _ := windows.UTF16FromString("Lavisto Desktop Agent (Ctrl+Shift+L)")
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
		addItem(mfString, idTrayToggle, "Hide Lavisto  (Ctrl+Shift+L)")
	} else {
		addItem(mfString, idTrayToggle, "Show Lavisto  (Ctrl+Shift+L)")
	}
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	floatFlags := uintptr(mfString)
	miniFlags := uintptr(mfString)
	studioFlags := uintptr(mfString)
	switch h.mode {
	case "mini":
		miniFlags |= mfChecked
	case "studio":
		studioFlags |= mfChecked
	default:
		floatFlags |= mfChecked
	}
	addItem(floatFlags, idTrayFloating, "Floating Companion")
	addItem(miniFlags, idTrayMini, "Mini Floating Bubble")
	addItem(studioFlags, idTrayStudio, "Expanded Studio View")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)

	topFlags := uintptr(mfString)
	if h.alwaysOnTop {
		topFlags |= mfChecked
	}
	addItem(topFlags, idTrayTopMost, "Always on Top")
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
		switch msg {
		case wmAppDispatch:
			h.drainDispatch()
			return 0
		case wmSize:
			if h.chromium != nil {
				h.chromium.Resize()
			}
			return 0
		case wmMove, wmMoving:
			if h.chromium != nil {
				_ = h.chromium.NotifyParentWindowPositionChanged()
			}
			return 0
		case wmActivate:
			if wParam != 0 && h.chromium != nil {
				h.chromium.Focus()
			}
		case wmGetMinMax:
			mmi := (*minMaxInfo)(unsafe.Pointer(lParam))
			mmi.PtMinTrackSize = point{X: 220, Y: 280}
			return 0
		case wmHotKey:
			if wParam == hotkeyID {
				h.ToggleVisible()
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
			case idTrayQuit:
				procDestroyWindow.Call(hwnd)
			}
			return 0
		case wmClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			procUnregisterHotKey.Call(hwnd, hotkeyID)
			h.removeTrayIcon()
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (h *WindowsHost) Run(appURL string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if h.mutexHandle != 0 {
		defer windows.CloseHandle(h.mutexHandle)
	}

	// Enable Per-Monitor V2 DPI awareness for crisp HiDPI rendering
	if procSetProcessDpiAwareCtx.Find() == nil {
		procSetProcessDpiAwareCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	} else {
		procSetProcessDPIAware.Call()
	}

	// Initialize COM STA for WebView2
	procCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsPtr, _ := windows.UTF16PtrFromString(windowClassName)
	titlePtr, _ := windows.UTF16PtrFromString(windowTitle)

	// Load embedded app icon (resource ID 1)
	hIcon, _, _ := procLoadImageW.Call(hInst, 1, imageIcon, 0, 0, 0x00000040|0x00008000)
	hIconSm, _, _ := procLoadImageW.Call(hInst, 1, imageIcon, 16, 16, 0x00008000)
	hCursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	bgBrush, _, _ := procCreateSolidBrush.Call(0x00140D0B) // dark obsidian RGB(11,13,20) in BGR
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
	if h.alwaysOnTop {
		exStyle |= wsExTopMost
	}

	activeHost = h
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsOverlappedWindow|wsVisible,
		uintptr(x), uintptr(y), uintptr(w), uintptr(ht),
		0, 0, hInst, 0,
	)
	h.hwnd = hwnd

	if hIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIcon)
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIconSm)
	}

	// Enable native Windows 10/11 dark titlebar
	var dark uint32 = 1
	procDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
	procDwmSetWindowAttribute.Call(hwnd, 19, uintptr(unsafe.Pointer(&dark)), 4)

	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)
	h.addTrayIcon()
	procRegisterHotKey.Call(hwnd, hotkeyID, modControl|modShift, uintptr('L'))

	// Allow autoplay audio inside WebView2 so live companion voice starts cleanly
	_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required")

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "LavistoDesktopAgent", "WebView2")
	_ = os.MkdirAll(dataDir, 0o700)

	chromium := edge.NewChromium()
	chromium.DataPath = dataDir
	chromium.SetPermission(edge.CoreWebView2PermissionKindCamera, edge.CoreWebView2PermissionStateAllow)
	chromium.SetPermission(edge.CoreWebView2PermissionKindMicrophone, edge.CoreWebView2PermissionStateAllow)
	chromium.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, edge.CoreWebView2PermissionStateAllow)
	chromium.SetPermission(edge.CoreWebView2PermissionKindNotifications, edge.CoreWebView2PermissionStateAllow)
	h.chromium = chromium

	if !chromium.Embed(hwnd) {
		msgText, _ := windows.UTF16PtrFromString("Microsoft Edge WebView2 Runtime is required to run Lavisto Desktop Agent.\n\nClick OK to open Microsoft's WebView2 download page.")
		msgTitle, _ := windows.UTF16PtrFromString("Lavisto Desktop Agent — WebView2 Required")
		procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(msgText)), uintptr(unsafe.Pointer(msgTitle)), 0x10)
		_ = h.OpenTarget("https://developer.microsoft.com/en-us/microsoft-edge/webview2/#download-section")
		procDestroyWindow.Call(hwnd)
		return
	}

	if settings, err := chromium.GetSettings(); err == nil && settings != nil {
		_ = settings.PutAreDefaultContextMenusEnabled(false)
		_ = settings.PutAreDevToolsEnabled(false)
	}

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

func (h *WindowsHost) GetActiveWindow() string {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 {
		return ""
	}
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowTextW.Call(fg, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func (h *WindowsHost) CaptureDesktopJPEG() (string, error) {
	sw, _, _ := procGetSystemMetrics.Call(smCXScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCYScreen)
	srcW, srcH := int(sw), int(sh)
	if srcW <= 0 || srcH <= 0 {
		return "", errors.New("could not read desktop dimensions")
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
	defer procSelectObject.Call(hdcMem, oldObj)

	procBitBlt.Call(hdcMem, 0, 0, uintptr(srcW), uintptr(srcH), hdcScreen, 0, 0, srccopy)

	var bi bitmapInfo
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(srcW)
	bi.bmiHeader.biHeight = -int32(srcH) // top-down DIB
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = biRGB

	buf := make([]byte, srcW*srcH*4)
	r, _, _ := procGetDIBits.Call(hdcMem, hBmp, 0, uintptr(srcH), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bi)), dibRGBColors)
	if r == 0 {
		return "", errors.New("GetDIBits failed")
	}

	// Downscale to max 768px wide so JPEG stays comfortably under 48 KiB for WebRTC DataChannel
	dstW := srcW
	dstH := srcH
	if dstW > 768 {
		dstH = dstH * 768 / dstW
		dstW = 768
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

	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 68}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

func (h *WindowsHost) OpenTarget(target string) error {
	t := strings.TrimSpace(target)
	if t == "" {
		return errors.New("empty target")
	}
	lower := strings.ToLower(t)
	allowed := strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		lower == "notepad" || lower == "notepad.exe" ||
		lower == "calc" || lower == "calc.exe" ||
		lower == "explorer" || lower == "explorer.exe" ||
		lower == "mspaint" || lower == "mspaint.exe"
	if !allowed {
		return errors.New("for safety, only https:// URLs and notepad, calc, explorer, or mspaint can be launched")
	}
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(t)
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShow)
	if r <= 32 {
		return errors.New("Windows could not open target")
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
		return errors.New("GlobalLock failed")
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(utf16))
	copy(dst, utf16)
	procGlobalUnlock.Call(hMem)

	if ok, _, _ := procOpenClipboard.Call(0); ok == 0 {
		return errors.New("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	procSetClipboardData.Call(cfUnicodeText, hMem)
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
