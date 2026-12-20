//go:build windows

package clientui

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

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

// The start with Windows is a task that runs the client with the highest rights when the person signs in. The test only
// looks at the arguments: it sets nothing up.
func TestTheStartWithWindows(t *testing.T) {
	var ran [][]string
	a := &Autostart{Exe: `C:\Program Files\TimeVault\timevault-server.exe`, run: func(args ...string) (string, error) {
		ran = append(ran, args)
		return "", nil
	}}
	got := strings.Join(a.CreateArgs(), " ")
	for _, want := range []string{"/SC ONLOGON", "/RL HIGHEST", "/TN " + TaskName, `"C:\Program Files\TimeVault\timevault-server.exe" client --background`} {
		if !strings.Contains(got, want) {
			t.Errorf("the arguments %q miss %q", got, want)
		}
	}
	if err := a.Set(false); err != nil || len(ran) != 2 || ran[1][0] != "/Delete" {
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
