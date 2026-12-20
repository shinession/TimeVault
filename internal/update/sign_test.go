package update

import (
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestASignedReleaseIsToldFromEverythingElse(t *testing.T) {
	text, _, err := NewReleaseKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := ParseReleaseKey("# a note\r\n\r\n" + text)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ParseReleaseKey(mustKey(t))
	if err != nil {
		t.Fatal(err)
	}
	keys := []ed25519.PublicKey{other.Public().(ed25519.PublicKey), key.Public().(ed25519.PublicKey)}
	dir := t.TempDir()
	plain, out := filepath.Join(dir, "plain.exe"), filepath.Join(dir, "signed.exe")
	if err := os.WriteFile(plain, []byte("the program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyFile(plain, "1.5.1", keys); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("a program without a signature = %v", err)
	}
	if err := SignFile(plain, out, "v1.5.1", key); err != nil {
		t.Fatal(err)
	}
	if err := VerifyFile(out, "1.5.1", keys); err != nil {
		t.Fatalf("a signed release = %v", err)
	}
	raw, _ := os.ReadFile(out)
	if string(raw[:len("the program")]) != "the program" || len(raw) != len("the program")+trailerSize {
		t.Fatalf("the signed program is %d bytes and does not begin with the program", len(raw))
	}
	for what, check := range map[string]func() error{
		"another version": func() error { return VerifyFile(out, "1.5.2", keys) },
		"another key":     func() error { return VerifyFile(out, "1.5.1", keys[:1]) },
		"no key":          func() error { return VerifyFile(out, "1.5.1", nil) },
		"a changed program": func() error {
			p := filepath.Join(dir, "changed.exe")
			_ = os.WriteFile(p, append([]byte("The program"), raw[len("the program"):]...), 0o755)
			return VerifyFile(p, "1.5.1", keys)
		},
		"more bytes in the program": func() error {
			p := filepath.Join(dir, "longer.exe")
			_ = os.WriteFile(p, append([]byte("the program!"), raw[len("the program"):]...), 0o755)
			return VerifyFile(p, "1.5.1", keys)
		},
	} {
		if err := check(); !errors.Is(err, ErrSignature) {
			t.Errorf("%s = %v, want ErrSignature", what, err)
		}
	}
	// Signed again, the program has one signature, and an existing file is not written over.
	again := filepath.Join(dir, "again.exe")
	if err := SignFile(out, again, "1.5.2", key); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(again); st.Size() != int64(len(raw)) || VerifyFile(again, "1.5.2", keys) != nil {
		t.Fatalf("signed again: %d bytes, %v", st.Size(), VerifyFile(again, "1.5.2", keys))
	}
	if err := SignFile(plain, out, "1.5.1", key); err == nil {
		t.Fatal("an existing file was written over")
	}
	if err := SignFile(plain, filepath.Join(dir, "x.exe"), "not a version", key); err == nil {
		t.Fatal("a text that is not a version was signed")
	}
}

func mustKey(t *testing.T) string {
	t.Helper()
	text, _, err := NewReleaseKey()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestTheReleaseKeysOfTheProgram(t *testing.T) {
	if got := ReleaseKeys(); len(got) != len(releaseKeys) || len(got) == 0 {
		t.Fatalf("%d of %d public keys in the program can be used", len(got), len(releaseKeys))
	}
	for _, bad := range []string{"", "# only a note\n", "short\n", "AAAA\n"} {
		if _, err := ParseReleaseKey(bad); !errors.Is(err, ErrReleaseKey) {
			t.Errorf("ParseReleaseKey(%q) = %v", bad, err)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"1.5.1", "1.5.0", true}, {"1.5.0", "1.5.1", false}, {"1.5.1", "1.5.1", false}, {"1.10.0", "1.9.9", true}, {"v2", "1.9", true},
		{"1.5", "1.5.0", false}, {"1.5.0.1", "1.5", true}, {"test", "1.0.0", false}, {"1.0.0", "test", false}, {"", "1.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
