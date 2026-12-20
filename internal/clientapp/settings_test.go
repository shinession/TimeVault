package clientapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type reverse struct{}

func (reverse) Protect(p []byte) ([]byte, error) { return []byte("x" + string(p)), nil }
func (reverse) Unprotect(p []byte) ([]byte, error) {
	return []byte(strings.TrimPrefix(string(p), "x")), nil
}

// A key that this version does not know stays in the file when the settings are written again, so that an older program
// does not lose what a newer one wrote; a broken file is refused instead of being overwritten.
func TestTheSettingsKeepWhatTheyDoNotKnow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, SettingsFile)
	if err := os.WriteFile(path, []byte(`{"host":"https://server/tv","from_the_future":{"a":1},"language":"zh"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(dir, reverse{})
	if err != nil {
		t.Fatal(err)
	}
	if s := st.Get(); s.Host != "https://server/tv" || s.Language != "zh" {
		t.Fatalf("read %+v", s)
	}
	sealed, err := st.SealToken("the-token")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(s *Settings) { s.Token, s.RestoreRoot = sealed, `C:\Restores` }); err != nil {
		t.Fatal(err)
	}
	st.SetLastBackup(7, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	var future map[string]int
	if err := json.Unmarshal(all["from_the_future"], &future); err != nil || future["a"] != 1 || strings.Contains(string(raw), "the-token") ||
		strings.Contains(string(raw), "update_at") {
		t.Fatalf("the file after writing: %s", raw)
	}
	again, err := OpenStore(dir, reverse{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Token() != "the-token" || again.Get().RestoreRoot != `C:\Restores` {
		t.Fatalf("read again: %+v, token %q", again.Get(), again.Token())
	}
	if at, ok := again.LastBackup(7); !ok || at.Hour() != 10 {
		t.Fatalf("the last backup = %v, %v", at, ok)
	}
	if err := os.WriteFile(path, []byte(`{"host":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(dir, reverse{}); err == nil {
		t.Fatal("a broken settings file was taken")
	}
	// Without a way to seal it, no sign-in is kept.
	plain, _ := OpenStore(t.TempDir(), nil)
	if _, err := plain.SealToken("t"); err == nil {
		t.Fatal("a sign-in was kept without a Protector")
	}
}

func TestTheAddressOfAHost(t *testing.T) {
	for in, want := range map[string]string{
		"server/tv":                "https://server/tv",
		" http://server:8080/ ":    "http://server:8080",
		"https://server/tv/":       "https://server/tv",
		"HTTPS://Server/TimeVault": "https://Server/TimeVault",
	} {
		if got, err := normalizeHost(in); err != nil || got != want {
			t.Errorf("normalizeHost(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ftp://server", "https://user:pw@server", "https://server/?a=1", "https://"} {
		if got, err := normalizeHost(in); err == nil {
			t.Errorf("normalizeHost(%q) = %q; want an error", in, got)
		}
	}
}

// A restore of a large file or of many files takes as long as it takes: an http.Client with a Timeout would end it.
func TestTheCallsOfTheProgramHaveNoTotalTimeout(t *testing.T) {
	store, err := OpenStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := New(Options{Store: store}); a.o.HTTP.Timeout != 0 {
		t.Fatalf("the calls of the program end after %v, with the file that they read", a.o.HTTP.Timeout)
	}
}
