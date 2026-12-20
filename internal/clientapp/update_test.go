package clientapp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"timevault/internal/client"
	"timevault/internal/update"
)

// release is a signed program as a host offers it; it counts what it is asked for.
type release struct {
	program          []byte
	manifests, opens int
}

func (*release) Address() string { return "fake" }
func (r *release) Manifest(context.Context) (update.Manifest, error) {
	r.manifests++
	sum := sha256.Sum256(r.program)
	return update.Manifest{LatestVersion: "2.0.0", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(r.program)), PackageURL: "x"}, nil
}
func (r *release) Open(context.Context, update.Manifest) (io.ReadCloser, int64, error) {
	r.opens++
	return io.NopCloser(bytes.NewReader(r.program)), int64(len(r.program)), nil
}

// A program that cannot be put in place now is tried again after a while, not with every sync, and not downloaded again.
func TestAProgramThatCannotBePutInPlaceIsTriedAgainLater(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses to rename a file that is open")
	}
	text, _, err := update.NewReleaseKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := update.ParseReleaseKey(text)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	built, signed, exe := filepath.Join(dir, "built"), filepath.Join(dir, "signed"), filepath.Join(dir, "timevault.exe")
	for path, content := range map[string]string{built: "the new program", exe: "the old program"} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := update.SignFile(built, signed, "2.0.0", key); err != nil {
		t.Fatal(err)
	}
	src := &release{}
	if src.program, err = os.ReadFile(signed); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir, reverse{})
	if err != nil {
		t.Fatal(err)
	}
	keys := []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}
	held, err := os.Open(exe) // somebody reads the running program, so it cannot be moved aside
	if err != nil {
		t.Fatal(err)
	}
	place := SelfUpdate(store, exe, "1.0.0", keys)
	if err := place(context.Background(), src, "2.0.0"); err == nil || errors.Is(err, client.ErrUpdated) {
		t.Fatalf("with the program held = %v, want an error", err)
	}
	if err := place(context.Background(), src, "2.0.0"); err != nil || src.manifests != 1 || src.opens != 1 {
		t.Fatalf("with the next sync = %v after %d looks and %d downloads; want nothing done yet", err, src.manifests, src.opens)
	}
	if got, _ := os.ReadFile(exe); string(got) != "the old program" {
		t.Fatalf("the program is %q", got)
	}

	held.Close()
	// Later (here: a program that was started again).
	if err := SelfUpdate(store, exe, "1.0.0", keys)(context.Background(), src, "2.0.0"); !errors.Is(err, client.ErrUpdated) {
		t.Fatalf("with nothing in the way = %v", err)
	}
	if err := update.VerifyFile(exe, "2.0.0", keys); err != nil || src.opens != 1 {
		t.Fatalf("the program after the update: %v, %d downloads; want the one that was there", err, src.opens)
	}
	for _, left := range []string{update.StagedPath(exe), update.NextPath(exe)} {
		if _, err := os.Stat(left); err == nil {
			t.Errorf("%s is still there", filepath.Base(left))
		}
	}
}
