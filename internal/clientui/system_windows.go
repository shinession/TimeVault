//go:build windows

package clientui

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	utf16enc "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Rights is what the account of the program may do (docs/client-plan.md, 3.7).
type Rights struct {
	// Elevated: the program runs with administrator rights. Member: the account is a member of the local administrators,
	// so Windows can start it again with them.
	Elevated bool
	Member   bool
}

// CurrentRights says what the program may do.
func CurrentRights() (Rights, error) {
	token := windows.GetCurrentProcessToken()
	if token.IsElevated() {
		return Rights{Elevated: true, Member: true}, nil
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return Rights{}, err
	}
	// A member of the administrators that runs without the rights has a filtered token; the linked one has them.
	if linked, err := token.GetLinkedToken(); err == nil {
		defer linked.Close()
		if member, err := linked.IsMember(admins); err == nil && member {
			return Rights{Member: true}, nil
		}
	}
	member, err := token.IsMember(admins)
	if err != nil {
		return Rights{}, err
	}
	return Rights{Member: member}, nil
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       uintptr
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instApp    uintptr
	idList     uintptr
	class      *uint16
	keyClass   uintptr
	hotKey     uint32
	icon       uintptr
	process    windows.Handle
}

// ErrDeclined: the person said no when Windows asked for administrator rights.
var ErrDeclined = errors.New("administrator rights were not given")

// StartElevated starts the program again with administrator rights; Windows asks the person.
func StartElevated(exe string, args []string) error {
	params := windows.ComposeCommandLine(args)
	info := shellExecuteInfo{verb: utf16("runas"), file: utf16(exe), show: swShow}
	if params != "" {
		info.parameters = utf16(params)
	}
	info.size = uint32(unsafe.Sizeof(info))
	r, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return ErrDeclined
		}
		return fmt.Errorf("start the program with administrator rights: %w", err)
	}
	return nil
}

// Relaunch starts the program again in the same way, after it was replaced with a newer one; the new one waits for the
// lock of this one.
func Relaunch(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// DataDir is the folder of the program's data: %ProgramData%\TimeVault\Client, which only the system and the
// administrators may open. It is made when it is missing.
func DataDir() (string, error) {
	base := os.Getenv("ProgramData")
	if base == "" {
		return "", errors.New("%ProgramData% is not set")
	}
	dir := filepath.Join(base, "TimeVault", "Client")
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return "", err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err := windows.CreateDirectory(utf16(dir), sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return "", fmt.Errorf("make %s: %w", dir, err)
	}
	return dir, nil
}

// DPAPI keeps the sign-in of the computer with the data protection of the Windows account of the person: another account
// cannot read it, and neither can another computer.
type DPAPI struct{}

var dpapiEntropy = []byte("TimeVault client sign-in")

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func (DPAPI) Protect(plain []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(plain), utf16("TimeVault"), blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func (DPAPI) Unprotect(sealed []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(sealed), nil, blob(dpapiEntropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

// TaskName is the scheduled task that starts the program with Windows.
const TaskName = `TimeVault\Client`

// Autostart is the start of the program with Windows: a scheduled task that starts it with the highest rights when the
// person signs in to Windows, so that Windows does not ask every time. The task is described in full (TaskXML), because what
// schtasks.exe leaves to the defaults of Windows is wrong for a notebook: such a task does not start on battery, is ended when
// the power is unplugged, and is ended after three days.
type Autostart struct {
	Exe string
	// run runs schtasks.exe; tests replace it.
	run func(args ...string) (string, error)
}

// NewAutostart is the start with Windows of the program at exe.
func NewAutostart(exe string) *Autostart { return &Autostart{Exe: exe, run: schtasks} }

func schtasks(args ...string) (string, error) {
	cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "schtasks.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TaskXML describes the task for the Task Scheduler: at the sign-in of the account with the SID, with the highest rights, on
// battery too, and for as long as it runs.
func (a *Autostart) TaskXML(sid string) string {
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Starts the TimeVault client, which backs up this computer.</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>` + esc(sid) + `</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>` + esc(sid) + `</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + esc(a.Exe) + `</Command>
      <Arguments>client --background</Arguments>
    </Exec>
  </Actions>
</Task>
`
}

// create sets the task up from its description, which schtasks.exe reads from a file in UTF-16.
func (a *Autostart) create() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", fmt.Errorf("read the account of the program: %w", err)
	}
	f, err := os.CreateTemp("", "timevault-task-*.xml")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	text := []byte{0xff, 0xfe}
	for _, u := range utf16enc.Encode([]rune(a.TaskXML(user.User.Sid.String()))) {
		text = append(text, byte(u), byte(u>>8))
	}
	_, err = f.Write(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return a.run("/Create", "/F", "/TN", TaskName, "/XML", f.Name())
}

// Enabled says whether the task is there.
func (a *Autostart) Enabled() bool {
	_, err := a.run("/Query", "/TN", TaskName)
	return err == nil
}

// Set sets the task up or removes it.
func (a *Autostart) Set(on bool) error {
	var out string
	var err error
	if on {
		out, err = a.create()
	} else {
		if !a.Enabled() {
			return nil
		}
		out, err = a.run("/Delete", "/F", "/TN", TaskName)
	}
	if err != nil {
		return fmt.Errorf("the scheduled task %s: %s (%w)", TaskName, strings.TrimSpace(out), err)
	}
	return nil
}
