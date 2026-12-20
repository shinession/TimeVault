package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// A release is signed, so that a person's computer can take a new program from its host over http as well: the program runs
// with administrator rights there, and its hash comes from the same host as the program, so only a signature tells it from a
// program that somebody on the way put in its place (docs/adr/0023-signed-releases.md). The signature is made with the
// release key, which stays with whoever releases, over the version and the SHA-256 of the program; the public key is in the
// program (ReleaseKeys). It is written behind the end of the program file, where Windows ignores it, so it goes wherever the
// file goes, also through the automatic update of a server that knows nothing of it.

const (
	// signMark ends a signed program.
	signMark    = "TimeVaultSigned1"
	trailerSize = ed25519.SignatureSize + len(signMark)
)

var (
	// ErrUnsigned: the program carries no signature.
	ErrUnsigned = errors.New("update: the program is not signed")
	// ErrSignature: the signature is not one of the release key for this version of this program.
	ErrSignature = errors.New("update: the signature of the program is not valid")
	// ErrReleaseKey: a text is not a release key.
	ErrReleaseKey = errors.New("update: that is not a release key")
)

// releaseKeys are the public keys whose signatures are accepted, in base64. A new key is added before the old one is taken
// out, so that the programs that know only the old one still take the release that brings the new one.
var releaseKeys = []string{
	"/HKrJOZr76lrk2o5safI93HSnA9AW76f+p9KtokiiqI=",
}

// ReleaseKeys are the public keys whose signatures a computer accepts.
func ReleaseKeys() []ed25519.PublicKey {
	var out []ed25519.PublicKey
	for _, k := range releaseKeys {
		if raw, err := base64.StdEncoding.DecodeString(k); err == nil && len(raw) == ed25519.PublicKeySize {
			out = append(out, ed25519.PublicKey(raw))
		}
	}
	return out
}

// NewReleaseKey makes a release key: the text of the key file, and the public key for releaseKeys.
func NewReleaseKey() (file, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Seed()) + "\n", base64.StdEncoding.EncodeToString(pub), nil
}

// ParseReleaseKey reads the text of a key file. Lines that start with # are notes.
func ParseReleaseKey(text string) (ed25519.PrivateKey, error) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\xef\xbb\xbf"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		seed, err := base64.StdEncoding.DecodeString(line)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, ErrReleaseKey
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	return nil, ErrReleaseKey
}

// signed is what a signature covers: the version too, so that the signature of one release is not one of another.
func signed(version string, sum []byte) []byte {
	return []byte("TimeVault release\x00" + NormalizeVersion(version) + "\x00" + hex.EncodeToString(sum))
}

// readSigned reads a program: the SHA-256 and the length of it without its signature, and the signature (nil: none).
func readSigned(f *os.File) (sum []byte, size int64, signature []byte, err error) {
	st, err := f.Stat()
	if err != nil {
		return nil, 0, nil, err
	}
	size = st.Size()
	if size >= int64(trailerSize) {
		trailer := make([]byte, trailerSize)
		if _, err := f.ReadAt(trailer, size-int64(trailerSize)); err != nil {
			return nil, 0, nil, err
		}
		if string(trailer[ed25519.SignatureSize:]) == signMark {
			size -= int64(trailerSize)
			signature = trailer[:ed25519.SignatureSize]
		}
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, size)); err != nil {
		return nil, 0, nil, err
	}
	return h.Sum(nil), size, signature, nil
}

// SignFile writes the program from with the signature for a version to the new file to. A signature that from has already is
// replaced.
func SignFile(from, to, version string, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize {
		return ErrReleaseKey
	}
	if v := NormalizeVersion(version); !versionPattern.MatchString(v) {
		return fmt.Errorf("update: %q is not a version", version)
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	sum, size, _, err := readSigned(in)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.NewSectionReader(in, 0, size))
	if err == nil {
		_, err = out.Write(append(ed25519.Sign(key, signed(version, sum)), signMark...))
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(to)
	}
	return err
}

// VerifyFile checks that a program carries the signature of one of the keys for a version.
func VerifyFile(path, version string, keys []ed25519.PublicKey) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return VerifyOpen(f, version, keys)
}

// VerifyOpen is VerifyFile for a file that is open; the place where it is read does not change.
func VerifyOpen(f *os.File, version string, keys []ed25519.PublicKey) error {
	sum, _, signature, err := readSigned(f)
	if err != nil {
		return err
	}
	if signature == nil {
		return ErrUnsigned
	}
	for _, k := range keys {
		if len(k) == ed25519.PublicKeySize && ed25519.Verify(k, signed(version, sum), signature) {
			return nil
		}
	}
	return ErrSignature
}

// Newer says whether version a is newer than b: their numbers are compared one by one. A text that is not a version of
// numbers is newer than nothing, and nothing is newer than it.
func Newer(a, b string) bool {
	x, okA := numbers(a)
	y, okB := numbers(b)
	if !okA || !okB {
		return false
	}
	for i := 0; i < max(len(x), len(y)); i++ {
		var n, m int
		if i < len(x) {
			n = x[i]
		}
		if i < len(y) {
			m = y[i]
		}
		if n != m {
			return n > m
		}
	}
	return false
}

func numbers(v string) ([]int, bool) {
	var out []int
	for _, part := range strings.Split(NormalizeVersion(v), ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, len(out) > 0
}
