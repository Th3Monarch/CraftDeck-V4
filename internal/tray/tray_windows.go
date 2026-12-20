//go:build windows

package tray

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmApp         = 0x8000
	wmTrayIcon    = wmApp + 1
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	nimAdd         = 0x00000000
	nimModify      = 0x00000001
	nimDelete      = 0x00000002
	nifMessage     = 0x00000001
	nifIcon        = 0x00000002
	nifTip         = 0x00000004
	nifInfo        = 0x00000010
	niifInfo       = 0x00000001
	niifUser       = 0x00000004
	niifLargeIcon  = 0x00000020
	wmUser         = 0x0400
	ninBalloonUserClick = wmUser + 5
	// WMTrayQuit is posted by the NSIS installer to request a clean exit even when hidden in the tray.
	WMTrayQuit     = wmApp + 2
	mfString       = 0x00000000
	mfSeparator   = 0x00000800
	tpmRightAlign = 0x0008
	tpmBottomAlign = 0x0020
	tpmReturnCmd  = 0x0100
	idiApplication = 32512

	cmdShowWindow = 1001
	cmdQuitApp    = 1002
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procLoadIconW            = user32.NewProc("LoadIconW")
	procCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	procAppendMenuW          = user32.NewProc("AppendMenuW")
	procDestroyMenu          = user32.NewProc("DestroyMenu")
	procTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procShellNotifyIconW     = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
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
	x, y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize            uint32
	hWnd              uintptr
	uID               uint32
	uFlags            uint32
	uCallbackMessage  uint32
	hIcon             uintptr
	szTip             [128]uint16
	dwState           uint32
	dwStateMask       uint32
	szInfo            [256]uint16
	uTimeoutOrVersion uint32
	szInfoTitle       [64]uint16
	dwInfoFlags       uint32
	guidItem          windows.GUID
	hBalloonIcon      uintptr
}

// Callbacks invoked when the user interacts with the Windows System Tray icon.
type Callbacks struct {
	OnShow func()
	OnQuit func()
}

// Controller manages a zero-CGO Windows System Tray icon.
type Controller struct {
	mu    sync.Mutex
	hwnd  uintptr
	hIcon uintptr
	cb    Callbacks
}

var (
	activeMu sync.Mutex
	active   *Controller
)

// Start launches the Win32 message-only window and installs the tray icon on a dedicated OS thread.
func Start(tooltip string, cb Callbacks) *Controller {
	c := &Controller{cb: cb}
	activeMu.Lock()
	active = c
	activeMu.Unlock()

	go c.run(tooltip)
	return c
}

func (c *Controller) run(tooltip string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("CraftDeckTrayWindowClass")

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}

	c.mu.Lock()
	c.hwnd = hwnd
	c.mu.Unlock()

	// Try loading embedded app icon (resource ID 3 is Wails default), fallback to standard application icon
	hIcon, _, _ := procLoadIconW.Call(hInst, uintptr(3))
	if hIcon == 0 {
		hIcon, _, _ = procLoadIconW.Call(hInst, uintptr(1))
	}
	if hIcon == 0 {
		hIcon, _, _ = procLoadIconW.Call(0, uintptr(idiApplication))
	}

	c.mu.Lock()
	c.hIcon = hIcon
	c.mu.Unlock()

	nid := notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayIcon,
		hIcon:            hIcon,
	}
	tipUTF16, _ := windows.UTF16FromString(tooltip)
	copy(nid.szTip[:len(nid.szTip)-1], tipUTF16)

	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// Notify displays a native Windows balloon/toast notification from the tray icon.
func (c *Controller) Notify(title, message string) {
	if c == nil || message == "" {
		return
	}
	c.mu.Lock()
	hwnd := c.hwnd
	hIcon := c.hIcon
	c.mu.Unlock()
	if hwnd == 0 {
		return
	}

	nid := notifyIconDataW{
		cbSize:      uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:        hwnd,
		uID:         1,
		uFlags:      nifInfo,
		dwInfoFlags: niifInfo,
	}
	if hIcon != 0 {
		nid.dwInfoFlags = niifUser | niifLargeIcon
		nid.hBalloonIcon = hIcon
	}
	if titleUTF16, err := windows.UTF16FromString(title); err == nil {
		copy(nid.szInfoTitle[:len(nid.szInfoTitle)-1], titleUTF16)
	}
	if msgUTF16, err := windows.UTF16FromString(message); err == nil {
		copy(nid.szInfo[:len(nid.szInfo)-1], msgUTF16)
	}

	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

// IsSupported reports whether the Windows system tray controller is active.
func (c *Controller) IsSupported() bool {
	return c != nil
}

// Stop removes the system tray icon and exits the message loop cleanly.
func (c *Controller) Stop() {
	if c == nil {
		return
	}
	c.mu.Lock()
	hwnd := c.hwnd
	c.hwnd = 0
	c.hIcon = 0
	c.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmDestroy, 0, 0)
	}
}

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmTrayIcon:
		ev := uint32(lParam & 0xFFFF)
		switch ev {
		case wmLButtonUp, wmLButtonDbl, ninBalloonUserClick:
			activeMu.Lock()
			c := active
			activeMu.Unlock()
			if c != nil && c.cb.OnShow != nil {
				go c.cb.OnShow()
			}
		case wmRButtonUp:
			showContextMenu(hwnd)
		}
		return 0
	case WMTrayQuit:
		activeMu.Lock()
		c := active
		activeMu.Unlock()
		if c != nil && c.cb.OnQuit != nil {
			go c.cb.OnQuit()
		}
		return 0
	case wmDestroy:
		procDestroyWindow.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func showContextMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	openLbl, _ := windows.UTF16PtrFromString("Abrir CraftDeck")
	quitLbl, _ := windows.UTF16PtrFromString("Detener servidores y salir")

	procAppendMenuW.Call(hMenu, mfString, cmdShowWindow, uintptr(unsafe.Pointer(openLbl)))
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	procAppendMenuW.Call(hMenu, mfString, cmdQuitApp, uintptr(unsafe.Pointer(quitLbl)))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmRightAlign|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.x),
		uintptr(pt.y),
		0,
		hwnd,
		0,
	)

	activeMu.Lock()
	c := active
	activeMu.Unlock()
	if c == nil {
		return
	}
	switch cmd {
	case cmdShowWindow:
		if c.cb.OnShow != nil {
			go c.cb.OnShow()
		}
	case cmdQuitApp:
		if c.cb.OnQuit != nil {
			go c.cb.OnQuit()
		}
	}
}
