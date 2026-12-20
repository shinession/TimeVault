package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"
	"time"
)

func openChunked(t *testing.T) *Store {
	t.Helper()
	s, err := OpenWith(filepath.Join(t.TempDir(), "repo"), Options{Chunked: true})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func noise(seed int64, n int) []byte {
	b := make([]byte, n)
	_, _ = rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func put(t *testing.T, s *Store, data []byte) (Info, bool) {
	t.Helper()
	info, created, err := s.Put(context.Background(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if info.Hash != Hash(sha256.Sum256(data)) || info.Size != int64(len(data)) {
		t.Fatalf("Put = %+v for %d bytes", info, len(data))
	}
	return info, created
}

func filesIn(t *testing.T, s *Store, dir string) (n int) {
	t.Helper()
	err := s.each(context.Background(), dir, func(Hash, string, os.DirEntry) error { n++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestALargeFileIsStoredInPiecesAndReadBack(t *testing.T) {
	ctx := context.Background()
	s := openChunked(t)
	for _, n := range []int{0, 1, ChunkThreshold - 1} {
		info, created := put(t, s, noise(int64(n), n))
		if !created || info.Added != int64(n) {
			t.Fatalf("%d bytes: created %v, added %d", n, created, info.Added)
		}
	}
	if lists, chunks := filesIn(t, s, listsDir), filesIn(t, s, chunksDir); lists != 0 || chunks != 0 {
		t.Fatalf("files below the threshold made %d lists and %d pieces", lists, chunks)
	}

	for _, n := range []int{ChunkThreshold, ChunkThreshold + 1, 30<<20 + 17} {
		data := noise(int64(n), n)
		before := filesIn(t, s, objectsDir)
		info, created := put(t, s, data)
		if !created || info.Added != int64(n) || filesIn(t, s, objectsDir) != before {
			t.Fatalf("%d bytes: created %v, added %d", n, created, info.Added)
		}
		if again, created := put(t, s, data); created || again.Added != 0 {
			t.Fatalf("%d bytes again: created %v, added %d", n, created, again.Added)
		}
		for name, f := range map[string]func(Hash) (int64, error){"Stat": s.Stat, "Check": s.Check} {
			if size, err := f(info.Hash); err != nil || size != int64(n) {
				t.Fatalf("%s = %d, %v", name, size, err)
			}
		}
		if err := s.Verify(ctx, info.Hash, int64(n)); err != nil {
			t.Fatal(err)
		}
		f, err := s.Open(info.Hash)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(iotest.OneByteReader(io.LimitReader(f, 1000)))
		if err != nil || !bytes.Equal(got, data[:1000]) {
			t.Fatalf("the beginning: %v", err)
		}
		// Anywhere in the file, also across the border of two pieces.
		for _, off := range []int64{0, 1, int64(n) / 2, int64(n) - 100, int64(n)} {
			if pos, err := f.Seek(off, io.SeekStart); err != nil || pos != off {
				t.Fatal(pos, err)
			}
			got, err := io.ReadAll(f)
			if err != nil || !bytes.Equal(got, data[off:]) {
				t.Fatalf("from %d: %d bytes, %v", off, len(got), err)
			}
		}
		if pos, _ := f.Seek(0, io.SeekEnd); pos != int64(n) {
			t.Errorf("the end is at %d", pos)
		}
		_ = f.Close()
	}
	if err := s.Barrier(); err != nil {
		t.Fatal(err)
	}
}

func TestANewVersionStoresOnlyWhatChanged(t *testing.T) {
	s := openChunked(t)
	data := noise(1, 64<<20)
	put(t, s, data)
	copy(data[40<<20:], "changed")
	info, created := put(t, s, data)
	if !created || info.Added == 0 || info.Added > 8<<20 {
		t.Errorf("created %v, %d bytes added for a small change of 64 MiB", created, info.Added)
	}
	used, err := s.Usage(context.Background())
	if err != nil || used < 64<<20 || used > 73<<20 {
		t.Errorf("usage = %d, %v", used, err)
	}
}

func TestPiecesAreSweptWhenNoListNamesThem(t *testing.T) {
	ctx := context.Background()
	s := openChunked(t)
	data := noise(5, 40<<20)
	first, _ := put(t, s, data)
	copy(data[20<<20:], "changed")
	second, _ := put(t, s, data)
	all := filesIn(t, s, chunksDir)
	if st, err := s.SweepChunks(ctx, 0); err != nil || st.Ran {
		t.Fatalf("a sweep without a reason = %+v, %v", st, err)
	}

	if err := s.Delete(first.Hash); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stat(first.Hash); !errors.Is(err, ErrMissing) {
		t.Fatalf("Stat after Delete = %v", err)
	}
	if err := s.Delete(first.Hash); err != nil {
		t.Fatalf("deleting it again = %v", err)
	}
	// Young pieces stay: an interrupted backup may go on with them. The reason to look stays too.
	st, err := s.SweepChunks(ctx, time.Hour)
	if err != nil || !st.Ran || st.Chunks != 0 || st.Kept == 0 || filesIn(t, s, chunksDir) != all {
		t.Fatalf("sweep of young pieces = %+v, %v", st, err)
	}
	st, err = s.SweepChunks(ctx, 0)
	if err != nil || st.Chunks == 0 || st.Chunks > 4 || st.Bytes == 0 || filesIn(t, s, chunksDir) != all-int(st.Chunks) {
		t.Fatalf("sweep = %+v, %v", st, err)
	}
	if err := s.Verify(ctx, second.Hash, second.Size); err != nil {
		t.Fatalf("the other version lost a piece: %v", err)
	}
	if st, _ := s.SweepChunks(ctx, 0); st.Ran {
		t.Error("the reason to look was not cleared")
	}

	// A list that cannot be read stops the sweep before anything goes.
	if err := s.MarkChunks(); err != nil {
		t.Fatal(err)
	}
	third, _ := put(t, s, noise(6, 10<<20))
	_ = os.Chmod(s.listPath(third.Hash), 0o666)
	if err := os.WriteFile(s.listPath(third.Hash), []byte("TVL1 damaged"), 0o666); err != nil {
		t.Fatal(err)
	}
	left := filesIn(t, s, chunksDir)
	if _, err := s.SweepChunks(ctx, 0); !errors.Is(err, ErrCorrupt) || filesIn(t, s, chunksDir) != left {
		t.Fatalf("a sweep with a damaged list = %v, %d of %d pieces left", err, filesIn(t, s, chunksDir), left)
	}
	if _, err := s.Stat(third.Hash); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Stat of a damaged list = %v", err)
	}
}

func TestMissingAndDamagedPiecesAreFound(t *testing.T) {
	ctx := context.Background()
	s := openChunked(t)
	info, _ := put(t, s, noise(9, 20<<20))
	l, err := s.ReadList(info.Hash)
	if err != nil || len(l) < 2 || l.Size() != info.Size {
		t.Fatalf("list = %d pieces, %v", len(l), err)
	}
	path := s.chunkPath(l[1].Hash)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(path, 0o666)

	damaged := bytes.Clone(good)
	damaged[100] ^= 1
	_ = os.WriteFile(path, damaged, 0o666)
	if err := s.Verify(ctx, info.Hash, info.Size); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a changed byte: %v", err)
	}
	_ = os.WriteFile(path, good[:50], 0o666)
	if _, err := s.Check(info.Hash); !errors.Is(err, ErrMissing) {
		t.Errorf("a short piece: Check = %v", err)
	}
	if err := s.Verify(ctx, info.Hash, info.Size); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a short piece: Verify = %v", err)
	}
	_ = os.Remove(path)
	if size, err := s.Stat(info.Hash); err != nil || size != info.Size {
		t.Errorf("Stat only reads the list: %d, %v", size, err)
	}
	if _, err := s.Check(info.Hash); !errors.Is(err, ErrMissing) {
		t.Errorf("a missing piece: Check = %v", err)
	}
	if err := s.Verify(ctx, info.Hash, info.Size); !errors.Is(err, ErrMissing) {
		t.Errorf("a missing piece: Verify = %v", err)
	}
	if _, err := s.PutList(Hash{1}, l); !errors.Is(err, ErrMissing) {
		t.Errorf("a list of a piece that is not there = %v", err)
	}
	// The next backup of the file heals it.
	if added, err := s.PutChunk(l[1].Hash, good); err != nil || !added {
		t.Errorf("PutChunk = %v, %v", added, err)
	}
	if err := s.Verify(ctx, info.Hash, info.Size); err != nil {
		t.Errorf("after the piece was stored again: %v", err)
	}
}

func TestContentThatDoesNotHaveItsHashIsRefused(t *testing.T) {
	s := openChunked(t)
	if _, err := s.PutChunk(Hash{1}, []byte("x")); !errors.Is(err, ErrCorrupt) {
		t.Errorf("PutChunk = %v", err)
	}
	if _, err := s.PutChunk(Hash(sha256.Sum256(nil)), nil); !errors.Is(err, ErrCorrupt) {
		t.Errorf("an empty piece = %v", err)
	}
	if _, err := s.PutBytes(Hash{1}, []byte("x")); !errors.Is(err, ErrCorrupt) {
		t.Errorf("PutBytes = %v", err)
	}
	if _, err := s.PutList(Hash{1}, nil); !errors.Is(err, ErrCorrupt) {
		t.Errorf("an empty list = %v", err)
	}
	data := []byte("small")
	h := Hash(sha256.Sum256(data))
	if added, err := s.PutBytes(h, data); err != nil || !added {
		t.Errorf("PutBytes = %v, %v", added, err)
	}
	if added, err := s.PutBytes(h, data); err != nil || added {
		t.Errorf("PutBytes again = %v, %v", added, err)
	}
	if n := filesIn(t, s, objectsDir) + filesIn(t, s, chunksDir) + filesIn(t, s, listsDir); n != 1 {
		t.Errorf("%d files, want the one that was right", n)
	}
}

func TestAListIsReadBackOrRefused(t *testing.T) {
	l := List{{Hash: Hash{1}, Size: 10}, {Hash: Hash{2}, Size: 4 << 20}, {Hash: Hash{1}, Size: 10}}
	b := l.Encode()
	got, err := DecodeList(b)
	if err != nil || len(got) != 3 || got[1] != l[1] || got.Size() != 4<<20+20 {
		t.Fatalf("DecodeList = %+v, %v", got, err)
	}
	for i := range b {
		bad := bytes.Clone(b)
		bad[i] ^= 0x40
		if _, err := DecodeList(bad); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("a changed byte at %d was not noticed: %v", i, err)
		}
	}
	for _, n := range []int{0, 3, listHeader, len(b) - 1} {
		if _, err := DecodeList(b[:n]); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%d bytes of the list = %v", n, err)
		}
	}
	if _, err := DecodeList(List{{Hash: Hash{1}, Size: 5 << 20}}.Encode()); !errors.Is(err, ErrCorrupt) {
		t.Error("a piece that is too large was accepted")
	}
}

// A repository that is opened without the option still reads what is stored in pieces, and stores large files whole.
func TestAPlainRepositoryReadsPieces(t *testing.T) {
	s := openChunked(t)
	info, _ := put(t, s, noise(3, 12<<20))
	plain, err := Open(s.Root())
	if err != nil {
		t.Fatal(err)
	}
	if err := plain.Verify(context.Background(), info.Hash, info.Size); err != nil {
		t.Error(err)
	}
	put(t, plain, noise(4, 12<<20))
	if n := filesIn(t, plain, objectsDir); n != 1 {
		t.Errorf("%d whole objects, want 1", n)
	}
}

func TestAFileThatCannotBeReadIsASourceError(t *testing.T) {
	s := openChunked(t)
	broken := errors.New("broken")
	for _, n := range []int{100, ChunkThreshold + 5<<20} {
		_, _, err := s.Put(context.Background(), io.MultiReader(bytes.NewReader(noise(1, n)), iotest.ErrReader(broken)))
		var src *SourceError
		if !errors.As(err, &src) || !errors.Is(err, broken) {
			t.Errorf("after %d bytes: %v", n, err)
		}
	}
	if n := filesIn(t, s, objectsDir) + filesIn(t, s, listsDir); n != 0 {
		t.Errorf("%d objects of files that were not read to the end", n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.Put(ctx, bytes.NewReader(noise(1, 10<<20))); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}
