package vss

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// envTest has to be set to 1 for the tests that make a real snapshot. They never run by themselves: to the security
// software of a company a test program that makes snapshots looks like ransomware or like somebody who reads the password
// store, and it may end the programs around it too. Ask whoever looks after that software before setting it.
const envTest = "TIMEVAULT_TEST_VSS"

func needAdmin(t *testing.T) {
	t.Helper()
	if os.Getenv(envTest) != "1" {
		t.Skipf("%s is not 1: no real snapshot is made", envTest)
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("snapshots need administrator rights")
	}
}

// A file that a program has open without sharing it is read from the snapshot, as it was when the snapshot was made.
func TestALockedFileIsReadFromTheSnapshot(t *testing.T) {
	needAdmin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "locked file.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if _, err := os.ReadFile(path); err == nil {
		t.Fatal("the file should be locked")
	}

	started := time.Now()
	s, err := Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("snapshot %s in %s", s.Path(), time.Since(started).Round(time.Millisecond))
	defer s.Close()
	var n uint32
	if err := windows.WriteFile(h, []byte("AFTER!"), &n, nil); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.Open(filepath.Join("sub", "locked file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil || string(b) != "before" {
		t.Fatalf("the snapshot holds %q, %v", b, err)
	}
	d, err := root.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("ReadDir = %v, %v", entries, err)
	}
	_ = root.Close()

	s.Close()
	s.Close()
	if _, err := os.Stat(s.Path()); err == nil {
		t.Error("the snapshot is still there after Close")
	}
}

func TestAFolderThatCannotHaveASnapshot(t *testing.T) {
	if _, err := Open(context.Background(), `\\localhost\share\folder`); err == nil {
		t.Error("a network folder was accepted")
	}
	needAdmin(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled = %v", err)
	}
}
