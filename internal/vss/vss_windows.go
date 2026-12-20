package vss

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modvssapi = windows.NewLazySystemDLL("vssapi.dll")
	// The name that vsbackup.h gives CreateVssBackupComponents is a macro for this export.
	procCreate = modvssapi.NewProc("CreateVssBackupComponentsInternal")
	procFree   = modvssapi.NewProc("VssFreeSnapshotPropertiesInternal")

	modole32       = windows.NewLazySystemDLL("ole32.dll")
	procCoSecurity = modole32.NewProc("CoInitializeSecurity")
)

// The methods of IVssBackupComponents (vsbackup.h) and IVssAsync (vss.h) by their place in the table of the interface.
const (
	vtRelease             = 2
	vtInitializeForBackup = 5
	vtAbortBackup         = 15
	vtSetContext          = 35
	vtStartSnapshotSet    = 36
	vtAddToSnapshotSet    = 37
	vtDoSnapshotSet       = 38
	vtGetSnapshotProps    = 42
	vtIsVolumeSupported   = 44

	asyncWait   = 4
	asyncCancel = 3
	asyncStatus = 5
)

const (
	// A snapshot for one process that Windows removes by itself, made without asking the programs (the writers) to bring
	// their files in order first: that takes ten seconds and more, and is of use to databases only. The files are as they
	// would be after a power failure at that moment.
	ctxFileShareBackup = 0x10
	hrFinished         = 0x0004230A // VSS_S_ASYNC_FINISHED
	hrPending          = 0x00042309 // VSS_S_ASYNC_PENDING
	hrInProgress       = 0x80042316 // VSS_E_SNAPSHOT_SET_IN_PROGRESS
	rpcTooLate         = 0x80010119 // RPC_E_TOO_LATE: the security of the process was set before
	authnPktPrivacy    = 6
	impIdentify        = 2
	inProgressTries    = 12
	inProgressPause    = 5 * time.Second
	waitSlice          = 200 // milliseconds
	createTimeout      = 5 * time.Minute
	devicePathPrefix   = `\\?\GLOBALROOT\Device\`
)

// Error is a failure of a step of the service.
type Error struct {
	Step string
	Code uint32
}

var codeNames = map[uint32]string{
	0x80070005: "access denied: administrator rights are needed",
	0x80042301: "the service is in a wrong state",
	0x80042306: "the snapshot provider refused it",
	0x80042308: "the volume does not exist",
	0x8004230C: "the volume cannot have snapshots",
	0x8004230F: "the snapshot provider failed",
	0x80042313: "writing to the volume could not be held back long enough",
	0x80042316: "another snapshot is being made",
	0x80042317: "the volume has the most snapshots it can have",
	0x8004231F: "there is not enough space for a snapshot",
}

func (e *Error) Error() string {
	if name := codeNames[e.Code]; name != "" {
		return fmt.Sprintf("%s: %s (0x%08X)", e.Step, name, e.Code)
	}
	return fmt.Sprintf("%s failed (0x%08X)", e.Step, e.Code)
}

// com is a COM object: a pointer to the table of its methods.
type com struct{ vt *[64]uintptr }

func (c *com) call(step string, method int, args ...uintptr) error {
	all := append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)
	r, _, _ := syscall.SyscallN(c.vt[method], all...)
	if hr := uint32(r); hr != 0 && hr&0x80000000 != 0 {
		return &Error{Step: step, Code: hr}
	}
	return nil
}

func (c *com) release() { _, _, _ = syscall.SyscallN(c.vt[vtRelease], uintptr(unsafe.Pointer(c))) }

// async runs a step that works in the background and waits for its end.
func (c *com) async(ctx context.Context, step string, method int) error {
	var a *com
	if err := c.call(step, method, uintptr(unsafe.Pointer(&a))); err != nil {
		return err
	}
	if a == nil {
		return nil
	}
	defer a.release()
	for {
		if err := a.call(step, asyncWait, waitSlice); err != nil {
			return err
		}
		var hr uint32
		if err := a.call(step, asyncStatus, uintptr(unsafe.Pointer(&hr)), 0); err != nil {
			return err
		}
		switch {
		case hr == hrFinished:
			return nil
		case hr != hrPending:
			return &Error{Step: step, Code: hr}
		}
		if err := ctx.Err(); err != nil {
			_ = a.call(step, asyncCancel)
			return err
		}
	}
}

// properties is VSS_SNAPSHOT_PROP.
type properties struct {
	id, setID         windows.GUID
	count             int32
	device            *uint16
	originalVolume    *uint16
	originatingMach   *uint16
	serviceMach       *uint16
	exposedName       *uint16
	exposedPath       *uint16
	providerID        windows.GUID
	attributes        int32
	creationTimestamp int64
	status            int32
}

// Open makes a snapshot of the volume that holds folder, an absolute path on a local disk, and returns where the folder is
// in it. It needs administrator rights.
func Open(ctx context.Context, folder string) (*Snapshot, error) {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return nil, err
	}
	mount, volume, err := volumeOf(folder)
	if err != nil {
		return nil, err
	}
	rest, err := filepath.Rel(mount, folder)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	// The object belongs to the thread that made it, so one thread makes it, keeps it and lets go of it.
	type result struct {
		device string
		err    error
	}
	ready := make(chan result, 1)
	finish := make(chan struct{})
	gone := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(gone)
		device, release, err := create(ctx, volume)
		ready <- result{device, err}
		if err != nil {
			return
		}
		<-finish
		release()
	}()
	r := <-ready
	if r.err != nil {
		return nil, r.err
	}
	s := &Snapshot{path: r.device + `\`, done: func() { close(finish); <-gone }}
	if rest != "." {
		s.path += rest
	}
	return s, nil
}

func (s *Snapshot) close() {
	if s.done != nil {
		s.done()
	}
}

// volumeOf returns the folder that the volume of path is mounted at (C:\) and the name of the volume (\\?\Volume{...}\).
func volumeOf(path string) (mount, volume string, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", "", err
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(p, &buf[0], uint32(len(buf))); err != nil {
		return "", "", fmt.Errorf("vss: find the volume of the folder: %w", err)
	}
	mount = windows.UTF16ToString(buf)
	m, err := windows.UTF16PtrFromString(mount)
	if err != nil {
		return "", "", err
	}
	if windows.GetDriveType(m) != windows.DRIVE_FIXED {
		return "", "", errors.New("vss: the folder is not on a local disk")
	}
	name := make([]uint16, 64)
	if err := windows.GetVolumeNameForVolumeMountPoint(m, &name[0], uint32(len(name))); err != nil {
		return "", "", fmt.Errorf("vss: name the volume of the folder: %w", err)
	}
	return mount, windows.UTF16ToString(name), nil
}

// create makes the snapshot on the calling thread, which must stay the same until release has been called.
func create(ctx context.Context, volume string) (device string, release func(), err error) {
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return "", nil, fmt.Errorf("vss: start COM: %w", err)
	}
	// The service calls back into this process; a program that set its security before keeps it.
	r, _, _ := procCoSecurity.Call(0, ^uintptr(0), 0, 0, authnPktPrivacy, impIdentify, 0, 0, 0)
	if hr := uint32(r); hr&0x80000000 != 0 && hr != rpcTooLate {
		windows.CoUninitialize()
		return "", nil, &Error{Step: "set the security of the process", Code: hr}
	}
	for try := 1; ; try++ {
		device, release, err = attempt(ctx, volume)
		var e *Error
		if errors.As(err, &e) && e.Code == hrInProgress && try < inProgressTries {
			select {
			case <-time.After(inProgressPause):
				continue
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		if err != nil {
			windows.CoUninitialize()
			return "", nil, err
		}
		letGo := release
		return device, func() { letGo(); windows.CoUninitialize() }, nil
	}
}

func attempt(ctx context.Context, volume string) (device string, release func(), err error) {
	if err := procCreate.Find(); err != nil {
		return "", nil, fmt.Errorf("vss: %w", err)
	}
	var c *com
	if r, _, _ := procCreate.Call(uintptr(unsafe.Pointer(&c))); uint32(r)&0x80000000 != 0 {
		return "", nil, &Error{Step: "open the snapshot service", Code: uint32(r)}
	}
	started := false
	defer func() {
		if err != nil {
			if started {
				_ = c.call("give up", vtAbortBackup)
			}
			c.release()
		}
	}()
	vol, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return "", nil, err
	}
	if err := c.call("start a backup", vtInitializeForBackup, 0); err != nil {
		return "", nil, err
	}
	if err := c.call("choose the kind of snapshot", vtSetContext, ctxFileShareBackup); err != nil {
		return "", nil, err
	}
	var none windows.GUID
	var supported int32
	// On amd64 a GUID is passed by the address of a copy.
	if err := c.call("look at the volume", vtIsVolumeSupported, uintptr(unsafe.Pointer(&none)), uintptr(unsafe.Pointer(vol)), uintptr(unsafe.Pointer(&supported))); err != nil {
		return "", nil, err
	}
	if supported == 0 {
		return "", nil, &Error{Step: "look at the volume", Code: 0x8004230C}
	}
	var set, snap windows.GUID
	if err := c.call("start a snapshot", vtStartSnapshotSet, uintptr(unsafe.Pointer(&set))); err != nil {
		return "", nil, err
	}
	started = true
	provider := none
	if err := c.call("add the volume", vtAddToSnapshotSet, uintptr(unsafe.Pointer(vol)), uintptr(unsafe.Pointer(&provider)), uintptr(unsafe.Pointer(&snap))); err != nil {
		return "", nil, err
	}
	if err := c.async(ctx, "make the snapshot", vtDoSnapshotSet); err != nil {
		return "", nil, err
	}
	var p properties
	id := snap
	if err := c.call("read the snapshot", vtGetSnapshotProps, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&p))); err != nil {
		return "", nil, err
	}
	device = windows.UTF16PtrToString(p.device)
	_, _, _ = procFree.Call(uintptr(unsafe.Pointer(&p)))
	if !strings.HasPrefix(device, devicePathPrefix) {
		return "", nil, fmt.Errorf("vss: unexpected name of the snapshot: %q", device)
	}
	return device, c.release, nil
}
