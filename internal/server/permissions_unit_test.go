package server

import (
	"errors"
	"testing"

	"timevault/internal/winperm"
)

func TestWithinComparesWholeFoldersWithoutCase(t *testing.T) {
	for _, c := range []struct {
		path, dir string
		want      bool
	}{
		{`D:\Data`, `D:\Data`, true},
		{`d:\data\Team`, `D:\Data`, true},
		{`D:\Data2`, `D:\Data`, false},
		{`D:\Dat`, `D:\Data`, false},
		{`E:\x`, `E:\`, true},
		{`D:\Data\..\Other`, `D:\Data`, false},
	} {
		if got := within(c.path, c.dir); got != c.want {
			t.Errorf("within(%q, %q) = %t", c.path, c.dir, got)
		}
	}
}

func TestOnlyFoldersOfFixedDrivesAreShared(t *testing.T) {
	if !driveRoot(`E:\`) || !driveRoot(`e:`+`\`) || driveRoot(`E:\Data`) {
		t.Fatal("driveRoot")
	}
	for _, bad := range []string{`\\server\share\x`, `Data`, `E:\`, `C:\Windows\Temp`, systemRoot(), `E:`} {
		if _, err := checkSharePath(bad); !errors.Is(err, winperm.ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", bad, err)
		}
	}
	if got, err := checkSharePath(` E:\Data\Team\ `); err != nil || got != `E:\Data\Team` {
		t.Fatalf("got %q %v", got, err)
	}
	if subpath("", "a") != "a" || subpath(`a\b`, "c") != `a\b\c` {
		t.Fatal("subpath")
	}
}
