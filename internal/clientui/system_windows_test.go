//go:build windows

package clientui

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	utf16enc "unicode/utf16"

	"timevault/internal/clientapi"
	"timevault/internal/clientapp"
)

func TestTheSignInIsSealedForThisAccount(t *testing.T) {
	sealed, err := DPAPI{}.Protect([]byte("the-token"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("the-token")) {
		t.Fatal("the sealed sign-in contains the sign-in")
	}
	plain, err := DPAPI{}.Unprotect(sealed)
	if err != nil || string(plain) != "the-token" {
		t.Fatalf("Unprotect = %q, %v", plain, err)
	}
	sealed[len(sealed)-1] ^= 0xff
	if _, err := (DPAPI{}).Unprotect(sealed); err == nil {
		t.Fatal("a changed seal was opened")
	}
}

// The start with Windows is a task that runs the client with the highest rights when the person signs in, on battery too and
// without an end. The test only looks at the description that schtasks.exe would get: it sets nothing up.
func TestTheStartWithWindows(t *testing.T) {
	var ran [][]string
	var text string
	a := &Autostart{Exe: `C:\Program Files\R&D\timevault.exe`, run: func(args ...string) (string, error) {
		ran = append(ran, args)
		if args[0] == "/Create" {
			raw, err := os.ReadFile(args[len(args)-1])
			if err != nil || len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xfe {
				t.Fatalf("the description of the task is not a file in UTF-16: %v", err)
			}
			units := make([]uint16, 0, len(raw)/2)
			for i := 2; i+1 < len(raw); i += 2 {
				units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
			}
			text = string(utf16enc.Decode(units))
		}
		return "", nil
	}}
	if err := a.Set(true); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ran[0][:5], " "); got != "/Create /F /TN "+TaskName+" /XML" {
		t.Fatalf("the task is set up with %q", got)
	}
	if _, err := os.Stat(ran[0][5]); !os.IsNotExist(err) {
		t.Fatalf("the description stays on the disk: %v", err)
	}
	var task struct {
		Trigger struct {
			UserID string `xml:"UserId"`
		} `xml:"Triggers>LogonTrigger"`
		Principal struct {
			RunLevel, LogonType string
			SID                 string `xml:"UserId"`
		} `xml:"Principals>Principal"`
		Settings struct {
			DisallowStartIfOnBatteries, StopIfGoingOnBatteries bool
			ExecutionTimeLimit                                 string
		}
		Exec struct{ Command, Arguments string } `xml:"Actions>Exec"`
	}
	dec := xml.NewDecoder(strings.NewReader(text))
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := dec.Decode(&task); err != nil {
		t.Fatalf("the description is not XML: %v", err)
	}
	if task.Settings.DisallowStartIfOnBatteries || task.Settings.StopIfGoingOnBatteries || task.Settings.ExecutionTimeLimit != "PT0S" {
		t.Errorf("the task does not run on battery, or has an end: %+v", task.Settings)
	}
	if !strings.HasPrefix(task.Principal.SID, "S-1-") || task.Trigger.UserID != task.Principal.SID || task.Principal.RunLevel != "HighestAvailable" ||
		task.Principal.LogonType != "InteractiveToken" {
		t.Errorf("the task runs as %+v at the sign-in of %q", task.Principal, task.Trigger.UserID)
	}
	if task.Exec.Command != a.Exe || task.Exec.Arguments != "client --background" {
		t.Errorf("the task starts %+v", task.Exec)
	}
	if err := a.Set(false); err != nil || len(ran) != 3 || ran[2][0] != "/Delete" {
		t.Fatalf("Set(false) ran %v, %v", ran, err)
	}
}

func TestTheRightsCanBeRead(t *testing.T) {
	r, err := CurrentRights()
	if err != nil {
		t.Fatal(err)
	}
	if r.Elevated && !r.Member {
		t.Fatalf("%+v: elevated but not a member", r)
	}
}

// Every message that the program or its host can give has a text in both languages of the window.
func TestTheWindowSaysEveryMessage(t *testing.T) {
	keys := []string{clientapp.MsgConnected, clientapp.MsgSignedIn, clientapp.MsgSignedOut, clientapp.MsgEnded, clientapp.MsgSaved,
		clientapp.MsgStarted, clientapp.MsgStopped, clientapp.MsgUnreachable, clientapp.MsgOldHost, clientapp.MsgNoFolder, clientapp.MsgBusy,
		clientapp.MsgSSOFailed, clientapp.MsgInvalid, clientapp.MsgFailed,
		clientapi.ErrNotAHost, clientapi.ErrInvalidCredentials, clientapi.ErrThrottled, clientapi.ErrDirectoryUnavailable, clientapi.ErrNotAllowed,
		clientapi.ErrMachineTaken, clientapi.ErrNotOwner, clientapi.ErrOtherHost, clientapi.ErrUnauthenticated, clientapi.ErrNotFound,
		clientapi.ErrStorageFixed, clientapi.ErrLimitLowered, clientapi.ErrBusy, clientapi.ErrSourceOff, clientapi.ErrQuota, clientapi.ErrNoSpace,
		clientapi.ErrSSOOff, clientapi.ErrInternal}
	en, zh, ok := strings.Cut(indexHTML, "\n  zh: {")
	if !ok {
		t.Fatal("the page has no Chinese texts")
	}
	zh, _, _ = strings.Cut(zh, "\n};")
	for _, k := range keys {
		re := regexp.MustCompile(`\bm_` + regexp.QuoteMeta(k) + `:`)
		if !re.MatchString(en) {
			t.Errorf("no English text for %q", k)
		}
		if !re.MatchString(zh) {
			t.Errorf("no Chinese text for %q", k)
		}
	}
}
