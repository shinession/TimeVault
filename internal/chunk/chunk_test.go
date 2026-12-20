package chunk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math/rand"
	"testing"
	"testing/iotest"
)

func pieces(t *testing.T, r io.Reader) [][]byte {
	t.Helper()
	c := New(r)
	var out [][]byte
	for {
		p, err := c.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bytes.Clone(p))
	}
}

func random(seed int64, n int) []byte {
	b := make([]byte, n)
	_, _ = rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func TestPiecesAreTheFileAndKeepTheirSizes(t *testing.T) {
	for _, n := range []int{0, 1, Min - 1, Min, Min + 1, Max, Max + 1, bufSize, bufSize + 1, 40<<20 + 12345} {
		data := random(int64(n), n)
		got := pieces(t, bytes.NewReader(data))
		if !bytes.Equal(bytes.Join(got, nil), data) {
			t.Fatalf("%d bytes: the pieces together are not the file", n)
		}
		for i, p := range got {
			if len(p) > Max || len(p) == 0 || (len(p) < Min && i != len(got)-1) {
				t.Fatalf("%d bytes: piece %d has %d bytes", n, i, len(p))
			}
		}
	}
	data := random(7, 200<<20)
	if n := len(pieces(t, bytes.NewReader(data))); n < 150 || n > 260 {
		t.Errorf("200 MiB of random bytes are %d pieces, want about one for each MiB", n)
	}
	// Bytes that never give a border are cut at the largest size.
	if got := pieces(t, bytes.NewReader(make([]byte, 10<<20))); len(got) != 3 || len(got[0]) != Max || len(got[1]) != Max {
		t.Errorf("10 MiB of zeros are %d pieces", len(got))
	}
}

// How the reader hands out the bytes must not move a border.
func TestBordersDoNotDependOnTheReader(t *testing.T) {
	data := random(3, 20<<20+77)
	want := pieces(t, bytes.NewReader(data))
	for name, r := range map[string]io.Reader{
		"half reads":     iotest.HalfReader(bytes.NewReader(data)),
		"data with EOF":  iotest.DataErrReader(bytes.NewReader(data)),
		"small pipe end": io.MultiReader(bytes.NewReader(data[:100]), bytes.NewReader(data[100:5<<20]), bytes.NewReader(data[5<<20:])),
	} {
		got := pieces(t, r)
		if len(got) != len(want) {
			t.Fatalf("%s: %d pieces, want %d", name, len(got), len(want))
		}
		for i := range got {
			if !bytes.Equal(got[i], want[i]) {
				t.Fatalf("%s: piece %d differs", name, i)
			}
		}
	}
}

func TestAChangeOnlyChangesThePiecesAroundIt(t *testing.T) {
	data := random(11, 60<<20)
	known := map[[32]byte]bool{}
	for _, p := range pieces(t, bytes.NewReader(data)) {
		known[sha256.Sum256(p)] = true
	}
	fresh := func(changed []byte) (n int) {
		for _, p := range pieces(t, bytes.NewReader(changed)) {
			if !known[sha256.Sum256(p)] {
				n++
			}
		}
		return n
	}
	inserted := append(append(bytes.Clone(data[:30<<20]), "some new bytes"...), data[30<<20:]...)
	overwritten := bytes.Clone(data)
	copy(overwritten[10<<20:], "other bytes")
	for name, changed := range map[string][]byte{
		"inserted": inserted, "overwritten": overwritten, "appended": append(bytes.Clone(data), "tail"...), "cut off": data[5:],
	} {
		if n := fresh(changed); n < 1 || n > 4 {
			t.Errorf("%s: %d new pieces, want a few", name, n)
		}
	}
}

// The borders are part of the stored format: when this test fails, every large file would be stored once more.
func TestTheBordersStayTheSame(t *testing.T) {
	h := sha256.New()
	for _, p := range pieces(t, bytes.NewReader(random(2026, 64<<20))) {
		sum := sha256.Sum256(p)
		h.Write(sum[:])
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != wantBorders {
		t.Errorf("the borders changed: %s", got)
	}
}

func TestAReadErrorIsNotTheEndOfTheFile(t *testing.T) {
	broken := errors.New("broken")
	c := New(io.MultiReader(bytes.NewReader(random(1, 6<<20)), iotest.ErrReader(broken)))
	for range 10 {
		if _, err := c.Next(); err != nil {
			if !errors.Is(err, broken) {
				t.Fatalf("err = %v", err)
			}
			return
		}
	}
	t.Fatal("the error of the reader was lost")
}

func TestResetReusesTheChunker(t *testing.T) {
	a, b := random(1, 9<<20), random(2, 3<<20)
	c := New(bytes.NewReader(a))
	_, _ = c.Next()
	c.Reset(bytes.NewReader(b))
	var got []byte
	for {
		p, err := c.Next()
		if err != nil {
			break
		}
		got = append(got, p...)
	}
	if !bytes.Equal(got, b) {
		t.Error("after Reset the pieces are not those of the new file")
	}
}

func BenchmarkChunker(b *testing.B) {
	data := random(1, 64<<20)
	b.SetBytes(int64(len(data)))
	c := New(nil)
	for b.Loop() {
		c.Reset(bytes.NewReader(data))
		for {
			if _, err := c.Next(); err != nil {
				break
			}
		}
	}
}

const wantBorders = "9e05974fe4ad9d5219019712d8ca834d613faa78588f99e0ac3b856d450a093f"
