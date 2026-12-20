//go:build windows

package clientui

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")

	procRegisterClassEx         = user32.NewProc("RegisterClassExW")
	procCreateWindowEx          = user32.NewProc("CreateWindowExW")
	procDefWindowProc           = user32.NewProc("DefWindowProcW")
	procDestroyWindow           = user32.NewProc("DestroyWindow")
	procGetMessage              = user32.NewProc("GetMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessage         = user32.NewProc("DispatchMessageW")
	procPostMessage             = user32.NewProc("PostMessageW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
	procFindWindow              = user32.NewProc("FindWindowW")
	procShowWindow              = user32.NewProc("ShowWindow")
	procSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	procIsWindowVisible         = user32.NewProc("IsWindowVisible")
	procLoadImage               = user32.NewProc("LoadImageW")
	procLoadIcon                = user32.NewProc("LoadIconW")
	procSendMessage             = user32.NewProc("SendMessageW")
	procSetWindowLongPtr        = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProc          = user32.NewProc("CallWindowProcW")
	procRegisterWindowMessage   = user32.NewProc("RegisterWindowMessageW")
	procChangeWindowMessageFilt = user32.NewProc("ChangeWindowMessageFilterEx")
	procCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	procAppendMenu              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	procDestroyMenu             = user32.NewProc("DestroyMenu")
	procGetCursorPos            = user32.NewProc("GetCursorPos")
	procGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	procSetProcessDpiAwareCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem         = user32.NewProc("GetDpiForSystem")

	procShellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
	procShellExecute          = shell32.NewProc("ShellExecuteW")
	procShellExecuteEx        = shell32.NewProc("ShellExecuteExW")
	procSHBrowseForFolder     = shell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDList   = shell32.NewProc("SHGetPathFromIDListW")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procFreeConsole           = kernel32.NewProc("FreeConsole")
	procGetUserDefaultUILang  = kernel32.NewProc("GetUserDefaultUILanguage")
	procCoTaskMemFree         = ole32.NewProc("CoTaskMemFree")
)

const (
	wmDestroy   = 0x0002
	wmClose     = 0x0010
	wmSetIcon   = 0x0080
	wmCommand   = 0x0111
	wmApp       = 0x8000
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205
	wmContext   = 0x007B

	swHide    = 0
	swShow    = 5
	swRestore = 9

	imageIcon     = 1
	lrDefaultSize = 0x0040
	lrShared      = 0x8000
	smCxSmIcon    = 49
	smCxIcon      = 11
	gwlpWndProc   = ^uintptr(3) // -4

	mfString    = 0x0000
	mfSeparator = 0x0800
	mfGrayed    = 0x0001
	tpmRightBtn = 0x0002
	tpmReturn   = 0x0100

	msgfltAllow = 1
)

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

// ShowMessage tells the person something in a message box: the program has no console.
func ShowMessage(title, text string, isError bool) {
	flags := uint32(windows.MB_OK | windows.MB_ICONINFORMATION | windows.MB_SETFOREGROUND)
	if isError {
		flags = windows.MB_OK | windows.MB_ICONERROR | windows.MB_SETFOREGROUND
	}
	windows.MessageBox(0, utf16(text), utf16(title), flags)
}

// OpenURL opens an http(s) address in the browser of the person.
func OpenURL(address string) error {
	l := strings.ToLower(address)
	if !strings.HasPrefix(l, "https://") && !strings.HasPrefix(l, "http://") {
		return errors.New("only http(s) addresses are opened")
	}
	r, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(utf16("open"))), uintptr(unsafe.Pointer(utf16(address))), 0, 0, swShow)
	if r <= 32 {
		return errors.New("the browser could not be started")
	}
	return nil
}

// browseInfo is BROWSEINFOW.
type browseInfo struct {
	owner       uintptr
	root        uintptr
	displayName *uint16
	title       *uint16
	flags       uint32
	callback    uintptr
	lparam      uintptr
	image       int32
}

const (
	bifReturnOnlyFSDirs = 0x0001
	bifNewDialogStyle   = 0x0040
	bifEditBox          = 0x0010
)

// PickFolder lets the person choose a folder; "" when the dialog was closed.
func PickFolder(owner uintptr, title string) string {
	name := make([]uint16, windows.MAX_PATH)
	bi := browseInfo{owner: owner, displayName: &name[0], title: utf16(title), flags: bifReturnOnlyFSDirs | bifNewDialogStyle | bifEditBox}
	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	idl, _, _ := procSHBrowseForFolder.Call(uintptr(unsafe.Pointer(&bi)))
	if idl == 0 {
		return ""
	}
	defer procCoTaskMemFree.Call(idl)
	path := make([]uint16, 32768)
	if ok, _, _ := procSHGetPathFromIDList.Call(idl, uintptr(unsafe.Pointer(&path[0]))); ok == 0 {
		return ""
	}
	return windows.UTF16ToString(path)
}

// MachineID is the id of the Windows installation (MachineGuid), which the host keeps only as a hash.
func MachineID() (string, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "", err
	}
	defer k.Close()
	id, _, err := k.GetStringValue("MachineGuid")
	return id, err
}

// UILanguage is zh when Windows speaks Chinese to the person, en otherwise.
func UILanguage() string {
	if procGetUserDefaultUILang.Find() != nil {
		return "en"
	}
	lang, _, _ := procGetUserDefaultUILang.Call()
	if lang&0x3ff == 0x04 { // LANG_CHINESE
		return "zh"
	}
	return "en"
}

// HideOwnConsole closes the console window that Windows opened for this program alone (it was started from Explorer or
// the scheduled task, not from a command prompt), since the client shows a window and an icon instead.
func HideOwnConsole() {
	var list [4]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(len(list)))
	if n == 1 {
		procFreeConsole.Call()
	}
}

// enableDPIAwareness makes the window sharp on a scaled display; before any window is made.
func enableDPIAwareness() {
	if procSetProcessDpiAwareCtx.Find() == nil {
		procSetProcessDpiAwareCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	}
}

func systemScale() float64 {
	if procGetDpiForSystem.Find() != nil {
		return 1
	}
	if dpi, _, _ := procGetDpiForSystem.Call(); dpi != 0 {
		return float64(dpi) / 96
	}
	return 1
}

// programIcon loads the icon of the program (the resource APP) in a size, or the icon of Windows for programs.
func programIcon(metric uintptr) uintptr {
	var module windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &module)
	size, _, _ := procGetSystemMetrics.Call(metric)
	if h, _, _ := procLoadImage.Call(uintptr(module), uintptr(unsafe.Pointer(utf16("APP"))), imageIcon, size, size, 0); h != 0 {
		return h
	}
	h, _, _ := procLoadIcon.Call(0, 32512) // IDI_APPLICATION
	return h
}

func lastError(r1 uintptr, err error) error {
	if r1 != 0 {
		return nil
	}
	if errno, ok := err.(syscall.Errno); ok && errno != 0 {
		return errno
	}
	return errors.New("the call failed")
}
