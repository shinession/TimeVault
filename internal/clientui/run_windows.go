//go:build windows

// Package clientui is the window of the program on a person's computer (docs/client-plan.md, 3.7): an icon in the
// notification area, a WebView2 window that shows internal/clientapp, the administrator rights, the start with Windows,
// and the data protection of the sign-in. It is Windows only; the work is in internal/clientapp.
package clientui

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"timevault/internal/backup"
	"timevault/internal/clientapp"
	"timevault/internal/ntfsindex"
	"timevault/internal/search"
	"timevault/internal/vss"
)

//go:embed web/index.html
var indexHTML string

// The window class of the icon, by which a second start finds the program that runs.
const trayClass = "TimeVaultClientTray"

const (
	wmTray    = wmApp + 1 // the icon was clicked
	wmOpen    = wmApp + 2 // open the window (also from a second start)
	wmRestart = wmApp + 3 // the program was replaced: end and start again
	wmTip     = wmApp + 4 // the state changed: the text of the icon

	cmdOpen    = 1
	cmdHistory = 2
	cmdQuit    = 3

	logMax = 5 << 20
)

// Options is how the program was started.
type Options struct {
	Version string
	// Background: started with Windows, so the window is not opened at first.
	Background bool
	// Exe is the program, Args its arguments (to start it again).
	Exe  string
	Args []string
}

// Run is the program on the computer; it returns the exit code.
func Run(o Options) int {
	HideOwnConsole()
	if hwnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(utf16(trayClass))), 0); hwnd != 0 {
		if !o.Background {
			procPostMessage.Call(hwnd, wmOpen, 0, 0)
		}
		return 0
	}
	rights, err := CurrentRights()
	switch {
	case err != nil:
		ShowMessage("TimeVault", "The rights of this account could not be read: "+err.Error(), true)
		return 1
	case !rights.Elevated && rights.Member:
		if err := StartElevated(o.Exe, o.Args); err != nil {
			ShowMessage("TimeVault", "TimeVault needs administrator rights to back up this computer.\n\nTimeVault 需要管理员权限才能备份这台电脑。\n\n"+err.Error(), true)
			return 1
		}
		return 0
	case !rights.Elevated:
		ShowMessage("TimeVault", "TimeVault backs up a computer only for a member of its local administrators. Ask the IT department.\n\nTimeVault 只能由本机管理员组的成员使用。请联系 IT 部门。", true)
		return 1
	}

	release, ok := singleInstance()
	if !ok {
		return 0
	}
	defer release()

	dir, err := DataDir()
	if err != nil {
		ShowMessage("TimeVault", "The folder of the program's data could not be made: "+err.Error(), true)
		return 1
	}
	log, closeLog := openLog(filepath.Join(dir, "client.log"))
	defer closeLog()
	store, err := clientapp.OpenStore(dir, DPAPI{})
	if err != nil {
		log.Error("the settings cannot be read", "err", err)
		ShowMessage("TimeVault", err.Error(), true)
		return 1
	}
	machine, err := MachineID()
	if err != nil {
		log.Error("the id of the computer cannot be read", "err", err)
		ShowMessage("TimeVault", "The id of this computer cannot be read: "+err.Error(), true)
		return 1
	}
	computer, _ := os.Hostname()
	home, _ := os.UserHomeDir()

	runtime.LockOSThread()
	enableDPIAwareness()
	u := &ui{opts: o, log: log}
	u.app = clientapp.New(clientapp.Options{
		Store: store, Version: o.Version, Computer: computer, MachineID: machine,
		DefaultRestoreRoot: filepath.Join(home, "TimeVault Restores"),
		OpenURL:            OpenURL,
		Snapshot: func(ctx context.Context, root string) (backup.Snapshot, error) {
			s, err := vss.Open(ctx, root)
			if err != nil {
				return nil, err
			}
			return s, nil
		},
		// The search index of the computer: the NTFS index of the server, over the monitored folders, when the person
		// switched the search on.
		Index: func(ctx context.Context, roots func(context.Context) ([]string, error)) search.Provider {
			index := ntfsindex.New(ntfsindex.Config{Roots: roots, Log: log})
			go index.Run(ctx)
			return search.NewNTFS(index)
		},
		Update:    clientapp.SelfUpdate(store, o.Exe, o.Version),
		Restart:   func() { u.post(wmRestart) },
		Autostart: NewAutostart(o.Exe),
		Log:       log,
		OnChange:  func() { u.post(wmTip) },
	})
	if err := u.makeTray(); err != nil {
		log.Error("the icon cannot be made", "err", err)
		ShowMessage("TimeVault", "The icon of the program cannot be made: "+err.Error(), true)
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.app.Start(ctx)
	log.Info("the program started", "version", o.Version, "computer", computer, "background", o.Background)
	if !o.Background {
		u.post(wmOpen)
	}

	for u.ownLoop() {
		if u.openWindow() {
			u.web.Run() // until the program ends
			break
		}
	}
	u.removeTray()
	cancel()
	u.app.Close(30 * time.Second)
	if u.restart.Load() {
		if err := Relaunch(o.Exe, []string{"client", "--background"}); err != nil {
			log.Error("the new program could not be started", "err", err)
		}
	}
	log.Info("the program ended", "restart", u.restart.Load())
	return 0
}

// singleInstance holds the lock of the program; when another one holds it, it waits a moment (a replaced program that
// ends), and then asks that one to open its window.
func singleInstance() (func(), bool) {
	h, err := windows.CreateMutex(nil, false, utf16(`Global\TimeVault-Client`))
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return func() {}, true
	}
	ev, _ := windows.WaitForSingleObject(h, 15000)
	if ev == windows.WAIT_OBJECT_0 || ev == windows.WAIT_ABANDONED {
		return func() { windows.ReleaseMutex(h); windows.CloseHandle(h) }, true
	}
	windows.CloseHandle(h)
	if hwnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(utf16(trayClass))), 0); hwnd != 0 {
		procPostMessage.Call(hwnd, wmOpen, 0, 0)
	}
	return nil, false
}

// openLog opens the log of the program; one that grew too big is kept as client.log.old.
func openLog(path string) (*slog.Logger, func()) {
	if st, err := os.Stat(path); err == nil && st.Size() > logMax {
		_ = os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil)), func() {}
	}
	return slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo})), func() { f.Close() }
}

type ui struct {
	opts Options
	log  *slog.Logger
	app  *clientapp.App

	tray          uintptr
	taskbarCreate uintptr
	web           webview2.WebView
	webHwnd       uintptr
	webOriginal   uintptr
	quitting      atomic.Bool
	restart       atomic.Bool
	tipMu         sync.Mutex
	tip           string
}

func (u *ui) post(msg uintptr) {
	if u.tray != 0 {
		procPostMessage.Call(u.tray, msg, 0, 0)
	}
}

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	size            uint32
	hwnd            uintptr
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guidItem        windows.GUID
	balloonIcon     uintptr
}

const (
	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
	nifMsg    = 1
	nifIcon   = 2
	nifTip    = 4
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   windows.Handle
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type msgT struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

func (u *ui) makeTray() error {
	var module windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &module)
	wc := wndClassEx{wndProc: windows.NewCallback(u.trayProc), instance: module, className: utf16(trayClass)}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("register the window class: %w", err)
	}
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(utf16(trayClass))), uintptr(unsafe.Pointer(utf16("TimeVault"))), 0,
		0, 0, 0, 0, 0, 0, uintptr(module), 0)
	if hwnd == 0 {
		return fmt.Errorf("make the window of the icon: %w", err)
	}
	u.tray = hwnd
	// A second start runs without administrator rights; it may still ask this one to open its window.
	if procChangeWindowMessageFilt.Find() == nil {
		procChangeWindowMessageFilt.Call(hwnd, wmOpen, msgfltAllow, 0)
	}
	u.taskbarCreate, _, _ = procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	return u.addIcon()
}

func (u *ui) iconData() notifyIconData {
	d := notifyIconData{hwnd: u.tray, id: 1, flags: nifMsg | nifIcon | nifTip, callbackMessage: wmTray, icon: programIcon(smCxSmIcon)}
	d.size = uint32(unsafe.Sizeof(d))
	u.tipMu.Lock()
	tip := u.tip
	u.tipMu.Unlock()
	if tip == "" {
		tip = "TimeVault"
	}
	t, _ := windows.UTF16FromString(tip)
	copy(d.tip[:len(d.tip)-1], t)
	return d
}

func (u *ui) addIcon() error {
	d := u.iconData()
	r, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&d)))
	return lastError(r, err)
}

func (u *ui) removeTray() {
	d := u.iconData()
	procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
}

// updateTip says the state in the text of the icon.
func (u *ui) updateTip() {
	v := u.app.View()
	tip := "TimeVault"
	switch {
	case v.Phase != clientapp.PhaseReady:
		tip = "TimeVault: sign in / 请登录"
	case v.Status.Job != nil:
		tip = "TimeVault: " + v.Status.Job.Kind + "…"
	case !v.Status.Online && !v.Status.LastSync.IsZero():
		tip = "TimeVault: offline / 离线"
	}
	u.tipMu.Lock()
	same := tip == u.tip
	u.tip = tip
	u.tipMu.Unlock()
	if !same {
		d := u.iconData()
		procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	}
}

func (u *ui) trayProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch {
	case msg == wmTray:
		switch lparam & 0xffff {
		case wmLButtonUp:
			u.post(wmOpen)
		case wmRButtonUp, wmContext:
			u.menu()
		}
		return 0
	case msg == wmOpen:
		u.show()
		return 0
	case msg == wmRestart:
		u.restart.Store(true)
		u.quit()
		return 0
	case msg == wmTip:
		u.updateTip()
		return 0
	case msg == wmCommand:
		switch wparam & 0xffff {
		case cmdOpen:
			u.post(wmOpen)
		case cmdHistory:
			_ = u.app.OpenHistory()
		case cmdQuit:
			u.quit()
		}
		return 0
	case u.taskbarCreate != 0 && msg == u.taskbarCreate:
		_ = u.addIcon() // Explorer started again
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return r
}

func (u *ui) menu() {
	zh := u.lang() == "zh"
	pick := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	m, _, _ := procCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer procDestroyMenu.Call(m)
	procAppendMenu.Call(m, mfString, cmdOpen, uintptr(unsafe.Pointer(utf16(pick("Open TimeVault", "打开 TimeVault")))))
	historyFlags := uintptr(mfString)
	if u.app.HistoryURL() == "" {
		historyFlags |= mfGrayed
	}
	procAppendMenu.Call(m, historyFlags, cmdHistory, uintptr(unsafe.Pointer(utf16(pick("Backups on the server", "服务器上的备份")))))
	procAppendMenu.Call(m, mfSeparator, 0, 0)
	procAppendMenu.Call(m, mfString, cmdQuit, uintptr(unsafe.Pointer(utf16(pick("Quit (no more backups)", "退出（不再备份）")))))
	var pt struct{ x, y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(u.tray)
	procTrackPopupMenu.Call(m, tpmRightBtn, uintptr(pt.x), uintptr(pt.y), 0, u.tray, 0)
	procPostMessage.Call(u.tray, 0, 0, 0) // so that the menu closes when the person clicks elsewhere
}

func (u *ui) lang() string {
	if l := u.app.View().Language; l != "" {
		return l
	}
	return UILanguage()
}

// ownLoop runs the messages until the window is to be opened (true) or the program ends (false).
func (u *ui) ownLoop() bool {
	var m msgT
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return false
		}
		if m.hwnd == u.tray && m.message == wmOpen {
			return true
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// quit ends the program: the window is closed for real, and the loop ends.
func (u *ui) quit() {
	u.quitting.Store(true)
	if u.webHwnd != 0 {
		procPostMessage.Call(u.webHwnd, wmClose, 0, 0)
		return
	}
	procPostQuitMessage.Call(0)
}

func (u *ui) show() {
	if u.webHwnd == 0 {
		return
	}
	procShowWindow.Call(u.webHwnd, swRestore)
	procSetForegroundWindow.Call(u.webHwnd)
}

// Sizes of the window at 96 DPI.
const (
	winWidth, winHeight = 600, 780
	minWidth, minHeight = 460, 520
)

// openWindow makes the window. Without the WebView2 Runtime the program goes on with its icon alone.
func (u *ui) openWindow() bool {
	if u.web != nil {
		u.show()
		return true
	}
	dir, _ := DataDir()
	scale := systemScale()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(dir, "WebView2"),
		WindowOptions: webview2.WindowOptions{
			Title: "TimeVault", Width: uint(float64(winWidth+16) * scale), Height: uint(float64(winHeight+39) * scale), Center: true,
		},
	})
	if w == nil {
		u.log.Error("the window cannot be made; the Microsoft Edge WebView2 Runtime may be missing")
		ShowMessage("TimeVault", "The window cannot be opened: the Microsoft Edge WebView2 Runtime may be missing. The backups go on.\n\n窗口无法打开：可能缺少 Microsoft Edge WebView2 Runtime。备份会继续进行。", true)
		return false
	}
	u.web = w
	u.webHwnd = uintptr(w.Window())
	w.SetSize(int(float64(winWidth)*scale), int(float64(winHeight)*scale), webview2.HintNone)
	w.SetSize(int(float64(minWidth)*scale), int(float64(minHeight)*scale), webview2.HintMin)
	procSendMessage.Call(u.webHwnd, wmSetIcon, 0, programIcon(smCxSmIcon))
	procSendMessage.Call(u.webHwnd, wmSetIcon, 1, programIcon(smCxIcon))
	u.webOriginal, _, _ = procSetWindowLongPtr.Call(u.webHwnd, gwlpWndProc, windows.NewCallback(u.webProc))
	if err := u.bind(w); err != nil {
		u.log.Error("the window cannot be connected", "err", err)
	}
	lang, _ := json.Marshal(UILanguage())
	w.Init("window.tvWindowsLang = " + string(lang) + ";")
	w.SetHtml(indexHTML)
	u.show()
	return true
}

// webProc hides the window when the person closes it: the program goes on in the notification area.
func (u *ui) webProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	if msg == wmClose && !u.quitting.Load() {
		procShowWindow.Call(hwnd, swHide)
		return 0
	}
	r, _, _ := procCallWindowProc.Call(u.webOriginal, hwnd, msg, wparam, lparam)
	return r
}

// bind connects the page to the program. The functions run on the thread of the window, so they return at once: the
// actions of clientapp run in the background, and the page asks for the View.
func (u *ui) bind(w webview2.WebView) error {
	a := u.app
	binds := map[string]any{
		"tvView":           func() clientapp.View { return a.View() },
		"tvConnect":        func(address string) error { return a.Connect(address) },
		"tvForgetHost":     func() error { return a.ForgetHost() },
		"tvSignIn":         func(login, password, takeOver string) error { return a.SignIn(login, password, takeOver) },
		"tvSignInWindows":  func(takeOver string) error { return a.SignInWindows(takeOver) },
		"tvSignOut":        func() error { return a.SignOut() },
		"tvAddFolder":      func(f clientapp.Folder) error { return a.AddFolder(f) },
		"tvUpdateFolder":   func(f clientapp.Folder) error { return a.UpdateFolder(f) },
		"tvBackUpNow":      func(id int64) error { return a.BackUpNow(id) },
		"tvStopJob":        func() error { return a.StopJob() },
		"tvSetStorage":     func(kind, path string) error { return a.SetStorage(kind, path) },
		"tvSetRestoreRoot": func(path string) error { return a.SetRestoreRoot(path) },
		"tvSetSnapshots":   func(on bool) error { return a.SetSnapshots(on) },
		"tvSetSearchable":  func(on bool) error { return a.SetSearchable(on) },
		"tvSetAutostart":   func(on bool) error { return a.SetAutostart(on) },
		"tvSetLanguage":    func(lang string) error { return a.SetLanguage(lang) },
		"tvRefresh":        func() { a.Refresh() },
		"tvOpenHistory":    func() error { return a.OpenHistory() },
		"tvPickFolder":     func(title string) string { return PickFolder(u.webHwnd, title) },
		"tvHide":           func() { procShowWindow.Call(u.webHwnd, swHide) },
		"tvQuit":           func() { u.quitLater() },
	}
	for name, f := range binds {
		if err := w.Bind(name, f); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// quitLater ends the program after the page had its answer.
func (u *ui) quitLater() {
	go func() {
		time.Sleep(100 * time.Millisecond)
		procPostMessage.Call(u.tray, wmCommand, cmdQuit, 0)
	}()
}
