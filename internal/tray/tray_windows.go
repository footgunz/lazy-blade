//go:build windows

package tray

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"lazy-blade/internal/config"
)

const (
	wmNull           = 0x0000
	wmDestroy        = 0x0002
	wmCommand        = 0x0111
	wmPowerBroadcast = 0x0218
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmContextMenu    = 0x007B
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1

	pbtApmResumeSuspend   = 0x0007
	pbtApmResumeAutomatic = 0x0012

	nimAdd    = 0x00000000
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfPopup     = 0x00000010
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmNonotify    = 0x0080
	tpmReturnCmd   = 0x0100

	cmdEditLighting = 1001
	cmdToggleLogo   = 1002
	cmdReapply      = 1003
	cmdAutostart    = 1004
	cmdQuit         = 1005
	cmdProfileBase  = 2000
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetModuleHandleW        = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW        = modUser32.NewProc("RegisterClassExW")
	procRegisterWindowMessageW  = modUser32.NewProc("RegisterWindowMessageW")
	procCreateWindowExW         = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow           = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW          = modUser32.NewProc("DefWindowProcW")
	procGetMessageW             = modUser32.NewProc("GetMessageW")
	procTranslateMessage        = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW        = modUser32.NewProc("DispatchMessageW")
	procPostMessageW            = modUser32.NewProc("PostMessageW")
	procPostQuitMessage         = modUser32.NewProc("PostQuitMessage")
	procCreatePopupMenu         = modUser32.NewProc("CreatePopupMenu")
	procDestroyMenu             = modUser32.NewProc("DestroyMenu")
	procAppendMenuW             = modUser32.NewProc("AppendMenuW")
	procSetMenuDefaultItem      = modUser32.NewProc("SetMenuDefaultItem")
	procTrackPopupMenuEx        = modUser32.NewProc("TrackPopupMenuEx")
	procGetCursorPos            = modUser32.NewProc("GetCursorPos")
	procSetForegroundWindow     = modUser32.NewProc("SetForegroundWindow")
	procCreateIconFromResEx     = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon             = modUser32.NewProc("DestroyIcon")
	procLoadIconW               = modUser32.NewProc("LoadIconW")
	procShellNotifyIconW        = modShell32.NewProc("Shell_NotifyIconW")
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

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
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
	guidItem          [16]byte
	hBalloonIcon      uintptr
}

type Callbacks struct {
	OnEditLighting   func()
	OnSelectProfile  func(profileID string)
	OnToggleLogo     func()
	OnReapply        func()
	OnToggleAuto     func()
	OnPowerResume    func()
	OnQuit           func()
	GetConfig        func() config.Config
	IsAutostartOn    func() bool
}

var (
	activeTray       *App
	wmTaskbarCreated uint32
)

type App struct {
	cb    Callbacks
	hwnd  uintptr
	hIcon uintptr
}

func New(cb Callbacks) *App {
	return &App{cb: cb}
}

func (a *App) Run() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	activeTray = a

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("LazyBladeTrayClass")
	windowName, _ := syscall.UTF16PtrFromString("lazy-blade")

	tbMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbMsgName)))
	wmTaskbarCreated = uint32(tbMsg)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	if r1, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r1 == 0 {
		return fmt.Errorf("RegisterClassExW failed: %w", err)
	}

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowName)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", err)
	}
	a.hwnd = hwnd
	a.hIcon = createTrayIcon()

	a.addTrayIcon()
	defer func() {
		a.removeTrayIcon()
		if a.hIcon != 0 {
			procDestroyIcon.Call(a.hIcon)
		}
		procDestroyWindow.Call(a.hwnd)
	}()

	var m msg
	for {
		r1, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r1) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func (a *App) Quit() {
	if a.hwnd != 0 {
		procPostMessageW.Call(a.hwnd, wmDestroy, 0, 0)
	}
}

func (a *App) addTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = a.hwnd
	nid.uID = 1
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = a.hIcon
	tip, _ := syscall.UTF16FromString("lazy-blade — Razer Blade 14 Lighting")
	copy(nid.szTip[:], tip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
}

func (a *App) removeTrayIcon() {
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = a.hwnd
	nid.uID = 1
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func wndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	a := activeTray
	if a != nil {
		if wmTaskbarCreated != 0 && uMsg == wmTaskbarCreated {
			a.addTrayIcon()
			return 0
		}
		switch uMsg {
		case wmTrayCallback:
			ev := uint32(lParam & 0xFFFF)
			switch ev {
			case wmLButtonUp, wmLButtonDblClk:
				if a.cb.OnEditLighting != nil {
					go a.cb.OnEditLighting()
				}
			case wmRButtonUp, wmContextMenu:
				a.showContextMenu()
			}
			return 0

		case wmPowerBroadcast:
			if wParam == pbtApmResumeAutomatic || wParam == pbtApmResumeSuspend {
				if a.cb.OnPowerResume != nil {
					go a.cb.OnPowerResume()
				}
			}
			return 1

		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r1, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r1
}

func appendMenuItem(menu uintptr, flags uint32, id uintptr, text string) {
	var p *uint16
	if text != "" {
		p, _ = syscall.UTF16PtrFromString(text)
	}
	procAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(p)))
}

func (a *App) showContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	cfg := a.cb.GetConfig()
	activeProf := cfg.Profiles[0]
	for _, p := range cfg.Profiles {
		if p.ID == cfg.ActiveProfileID {
			activeProf = p
			break
		}
	}

	appendMenuItem(hMenu, mfString, cmdEditLighting, "Edit Lighting...")
	procSetMenuDefaultItem.Call(hMenu, cmdEditLighting, 0)
	appendMenuItem(hMenu, mfSeparator, 0, "")

	// Profiles submenu
	hSub, _, _ := procCreatePopupMenu.Call()
	if hSub != 0 {
		for i, p := range cfg.Profiles {
			flags := uint32(mfString)
			if p.ID == cfg.ActiveProfileID {
				flags |= mfChecked
			}
			appendMenuItem(hSub, flags, uintptr(cmdProfileBase+i), p.Name)
		}
		appendMenuItem(hMenu, mfPopup, hSub, fmt.Sprintf("Profile (%s)", activeProf.Name))
	}

	logoFlags := uint32(mfString)
	if activeProf.LogoOn {
		logoFlags |= mfChecked
	}
	appendMenuItem(hMenu, logoFlags, cmdToggleLogo, "Lid Logo")
	appendMenuItem(hMenu, mfString, cmdReapply, "Re-apply Now")
	appendMenuItem(hMenu, mfSeparator, 0, "")

	autoFlags := uint32(mfString)
	if a.cb.IsAutostartOn != nil && a.cb.IsAutostartOn() {
		autoFlags |= mfChecked
	}
	appendMenuItem(hMenu, autoFlags, cmdAutostart, "Start with Windows")
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, cmdQuit, "Quit")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(a.hwnd)

	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmRightButton|tpmReturnCmd|tpmNonotify,
		uintptr(pt.X),
		uintptr(pt.Y),
		a.hwnd,
		0,
	)
	procPostMessageW.Call(a.hwnd, wmNull, 0, 0)

	switch {
	case cmd == cmdEditLighting:
		if a.cb.OnEditLighting != nil {
			go a.cb.OnEditLighting()
		}
	case cmd == cmdToggleLogo:
		if a.cb.OnToggleLogo != nil {
			go a.cb.OnToggleLogo()
		}
	case cmd == cmdReapply:
		if a.cb.OnReapply != nil {
			go a.cb.OnReapply()
		}
	case cmd == cmdAutostart:
		if a.cb.OnToggleAuto != nil {
			go a.cb.OnToggleAuto()
		}
	case cmd == cmdQuit:
		if a.cb.OnQuit != nil {
			a.cb.OnQuit()
		}
		a.Quit()
	case cmd >= cmdProfileBase && int(cmd-cmdProfileBase) < len(cfg.Profiles):
		profID := cfg.Profiles[cmd-cmdProfileBase].ID
		if a.cb.OnSelectProfile != nil {
			go a.cb.OnSelectProfile(profID)
		}
	}
}

// createTrayIcon synthesizes a crisp 32x32 backlit-keycap PNG icon in memory
// and loads it natively via CreateIconFromResourceEx (Vista+).
func createTrayIcon() uintptr {
	const sz = 32
	img := image.NewNRGBA(image.Rect(0, 0, sz, sz))

	bg := color.NRGBA{R: 16, G: 20, B: 28, A: 255}
	border := color.NRGBA{R: 0, G: 229, B: 255, A: 255}
	green := color.NRGBA{R: 68, G: 214, B: 44, A: 255}
	keyDim := color.NRGBA{R: 38, G: 76, B: 180, A: 255}

	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			// Rounded outer bezel
			if (x < 2 || x >= sz-2) && (y < 2 || y >= sz-2) {
				continue
			}
			if x == 1 || x == sz-2 || y == 1 || y == sz-2 {
				img.SetNRGBA(x, y, border)
				continue
			}
			if x >= 2 && x < sz-2 && y >= 2 && y < sz-2 {
				img.SetNRGBA(x, y, bg)
			}
		}
	}

	// Draw 3x2 stylized backlit keycaps (W + ASD highlighted in Razer green/cyan)
	fillRect := func(x0, y0, w, h int, c color.NRGBA) {
		for y := y0; y < y0+h; y++ {
			for x := x0; x < x0+w; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	fillRect(5, 7, 6, 7, keyDim)
	fillRect(13, 7, 6, 7, border) // W
	fillRect(21, 7, 6, 7, keyDim)
	fillRect(5, 17, 6, 7, green)  // A
	fillRect(13, 17, 6, 7, green) // S
	fillRect(21, 17, 6, 7, green) // D

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err == nil {
		b := buf.Bytes()
		hIcon, _, _ := procCreateIconFromResEx.Call(
			uintptr(unsafe.Pointer(&b[0])),
			uintptr(len(b)),
			1,          // fIcon = TRUE
			0x00030000, // dwVer
			sz,
			sz,
			0,
		)
		if hIcon != 0 {
			return hIcon
		}
	}

	// Fallback: standard Windows application icon
	hIcon, _, _ := procLoadIconW.Call(0, 32512)
	return hIcon
}

// OpenBrowserApp launches the local web UI in a clean chromeless Edge/Chrome
// --app window if available, falling back to the default browser.
func OpenBrowserApp(url string) error {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, exe := range candidates {
		if exe == "" {
			continue
		}
		if _, err := os.Stat(exe); err == nil {
			cmd := exec.Command(exe, "--app="+url, "--window-size=1180,800")
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
