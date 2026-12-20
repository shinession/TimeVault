package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"timevault/internal/chunk"
)

// A large file can be stored in pieces (internal/chunk), so that a new version of it stores only the pieces that
// changed. The object of such a file is a list under lists/, named by the SHA-256 of the whole file like every object,
// that names the pieces under chunks/, each by its own SHA-256. Whoever reads an object does not have to know which of the
// two forms it has: Open, Stat, Check, Verify and Delete take both.
//
// A repository opened with Options.Chunked stores files of ChunkThreshold and more in pieces; smaller files stay whole.
// The repositories of the servers are not opened that way, the ones of the clients are (docs/client-plan.md).

const (
	listsDir  = "lists"
	chunksDir = "chunks"
	// dirtyFile exists while pieces may be there that no list names any more: SweepChunks looks for them and removes it.
	dirtyFile = "chunks.dirty"

	// ChunkThreshold is the size from which a file is stored in pieces.
	ChunkThreshold = 8 << 20

	listMagic  = "TVL1"
	listHeader = len(listMagic) + 8 + 4
	listEntry  = sha256.Size + 4
	// MaxListBytes bounds an encoded list: about 4 TiB of content.
	MaxListBytes = 160 << 20
)

// Piece is one piece of a file.
type Piece struct {
	Hash Hash
	Size uint32
}

// List names the pieces of a file in order.
type List []Piece

// Size is the size of the file.
func (l List) Size() (n int64) {
	for _, p := range l {
		n += int64(p.Size)
	}
	return n
}

// Encode is the stored form of the list: a magic, the size of the file, the number of pieces, the pieces, and the SHA-256
// of all that, so that a damaged list is never taken for another one.
func (l List) Encode() []byte {
	b := make([]byte, 0, listHeader+len(l)*listEntry+sha256.Size)
	b = append(b, listMagic...)
	b = binary.LittleEndian.AppendUint64(b, uint64(l.Size()))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(l)))
	for _, p := range l {
		b = append(b, p.Hash[:]...)
		b = binary.LittleEndian.AppendUint32(b, p.Size)
	}
	sum := sha256.Sum256(b)
	return append(b, sum[:]...)
}

// DecodeList is the opposite of Encode. A text that is not a list gives an error that wraps ErrCorrupt.
func DecodeList(b []byte) (List, error) {
	bad := func(what string) (List, error) { return nil, fmt.Errorf("%w: list of pieces: %s", ErrCorrupt, what) }
	if len(b) < listHeader+sha256.Size || string(b[:len(listMagic)]) != listMagic {
		return bad("no header")
	}
	body := b[:len(b)-sha256.Size]
	if sum := sha256.Sum256(body); !bytes.Equal(sum[:], b[len(body):]) {
		return bad("checksum")
	}
	size := binary.LittleEndian.Uint64(body[len(listMagic):])
	count := int(binary.LittleEndian.Uint32(body[len(listMagic)+8:]))
	entries := body[listHeader:]
	if len(entries) != count*listEntry {
		return bad("length")
	}
	l := make(List, count)
	for i := range l {
		e := entries[i*listEntry:]
		copy(l[i].Hash[:], e)
		l[i].Size = binary.LittleEndian.Uint32(e[sha256.Size:])
		if l[i].Size == 0 || l[i].Size > chunk.Max {
			return bad("size of a piece")
		}
	}
	if uint64(l.Size()) != size {
		return bad("size")
	}
	return l, nil
}

func (s *Store) fanout(dir string, h Hash) string {
	hexed := h.String()
	return filepath.Join(s.root, dir, hexed[0:2], hexed[2:4], hexed)
}

func (s *Store) listPath(h Hash) string  { return s.fanout(listsDir, h) }
func (s *Store) chunkPath(h Hash) string { return s.fanout(chunksDir, h) }

// store writes data under its final name unless a file of the same size is there already, and reports whether it did.
func (s *Store) store(path string, prefix byte, data []byte) (bool, error) {
	name, err := newTempName()
	if err != nil {
		return false, err
	}
	lock := &s.publish[prefix]
	lock.Lock()
	defer lock.Unlock()
	if st, err := os.Stat(path); err == nil {
		if st.Size() == int64(len(data)) {
			return false, nil
		}
		_ = os.Chmod(path, 0o666)
		_ = os.Remove(path)
	}
	tmpPath := filepath.Join(s.root, tmpDir, name)
	if err := writeSynced(tmpPath, data); err != nil {
		_ = os.Remove(tmpPath)
		return false, fmt.Errorf("repository: write object: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		_ = os.Remove(tmpPath)
		return false, fmt.Errorf("repository: create object directory: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return false, fmt.Errorf("repository: publish object: %w", err)
	}
	_ = os.Chmod(path, 0o444)
	s.markDirty(filepath.Dir(path))
	return true, nil
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func checkHash(h Hash, data []byte) error {
	if got := Hash(sha256.Sum256(data)); got != h {
		return fmt.Errorf("%w: content hashes to %s, not to %s", ErrCorrupt, got, h)
	}
	return nil
}

// PutBytes stores a whole object whose content and hash the caller has, and reports whether it was new. Content that does
// not have the hash is refused (ErrCorrupt).
func (s *Store) PutBytes(h Hash, data []byte) (bool, error) {
	if err := checkHash(h, data); err != nil {
		return false, err
	}
	if _, err := os.Stat(s.listPath(h)); err == nil {
		return false, nil
	}
	return s.store(s.ObjectPath(h), h[0], data)
}

// PutChunk stores a piece and reports whether it was new. Content that does not have the hash is refused (ErrCorrupt).
func (s *Store) PutChunk(h Hash, data []byte) (bool, error) {
	if len(data) == 0 || len(data) > chunk.Max {
		return false, fmt.Errorf("%w: a piece of %d bytes", ErrCorrupt, len(data))
	}
	if err := checkHash(h, data); err != nil {
		return false, err
	}
	return s.store(s.chunkPath(h), h[0], data)
}

// PutList stores the list of the pieces of the file with the hash h and reports whether it was new. Every piece must be in
// the repository (ErrMissing otherwise). That the pieces together have the hash h is the claim of the caller: Verify
// checks it.
func (s *Store) PutList(h Hash, l List) (bool, error) {
	if len(l) == 0 {
		return false, fmt.Errorf("%w: a list without pieces", ErrCorrupt)
	}
	if err := s.checkPieces(l); err != nil {
		return false, err
	}
	if _, err := os.Stat(s.ObjectPath(h)); err == nil {
		return false, nil
	}
	return s.store(s.listPath(h), h[0], l.Encode())
}

func (s *Store) checkPieces(l List) error {
	seen := make(map[Hash]uint32, len(l))
	for _, p := range l {
		if size, done := seen[p.Hash]; done && size == p.Size {
			continue
		}
		if !s.HasChunk(p.Hash, int64(p.Size)) {
			return fmt.Errorf("%w: piece %s", ErrMissing, p.Hash)
		}
		seen[p.Hash] = p.Size
	}
	return nil
}

// HasChunk reports whether a piece is stored; size < 0 takes any size.
func (s *Store) HasChunk(h Hash, size int64) bool {
	st, err := os.Stat(s.chunkPath(h))
	return err == nil && (size < 0 || st.Size() == size)
}

// ReadList returns the list of a file that is stored in pieces. ErrMissing when there is none.
func (s *Store) ReadList(h Hash) (List, error) {
	b, err := os.ReadFile(s.listPath(h))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrMissing, h)
	}
	if err != nil {
		return nil, err
	}
	l, err := DecodeList(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", h, err)
	}
	return l, nil
}

// listSize reads the size of a file that is stored in pieces from the head of its list.
func (s *Store) listSize(h Hash) (int64, error) {
	f, err := os.Open(s.listPath(h))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, fmt.Errorf("%w: %s", ErrMissing, h)
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	head := make([]byte, listHeader)
	if _, err := io.ReadFull(f, head); err != nil || string(head[:len(listMagic)]) != listMagic {
		return 0, fmt.Errorf("%w: list of %s", ErrCorrupt, h)
	}
	return int64(binary.LittleEndian.Uint64(head[len(listMagic):])), nil
}

// Check is Stat that also looks whether every piece of a file that is stored in pieces is there.
func (s *Store) Check(h Hash) (int64, error) {
	size, err := s.Stat(h)
	if err != nil {
		return size, err
	}
	if _, err := os.Stat(s.ObjectPath(h)); err == nil {
		return size, nil
	}
	l, err := s.ReadList(h)
	if err != nil {
		return 0, err
	}
	return size, s.checkPieces(l)
}

// putChunked stores the file of which head is the beginning and r the rest.
func (s *Store) putChunked(ctx context.Context, head []byte, r io.Reader) (info Info, created bool, err error) {
	whole := sha256.New()
	c := chunk.New(io.TeeReader(io.MultiReader(bytes.NewReader(head), &ctxReader{ctx: ctx, r: r}), whole))
	var l List
	for {
		piece, err := c.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return info, false, fmt.Errorf("repository: write object: %w", err)
		}
		h := Hash(sha256.Sum256(piece))
		added, err := s.PutChunk(h, piece)
		if err != nil {
			return info, false, err
		}
		if added {
			info.Added += int64(len(piece))
		}
		l = append(l, Piece{Hash: h, Size: uint32(len(piece))})
	}
	copy(info.Hash[:], whole.Sum(nil))
	info.Size = l.Size()
	created, err = s.PutList(info.Hash, l)
	return info, created, err
}

// listReader reads a file that is stored in pieces.
type listReader struct {
	s    *Store
	l    List
	ends []int64 // the offset at which each piece ends
	off  int64
	open int // the piece that f is, -1 for none
	f    *os.File
}

func newListReader(s *Store, l List) *listReader {
	r := &listReader{s: s, l: l, ends: make([]int64, len(l)), open: -1}
	var end int64
	for i, p := range l {
		end += int64(p.Size)
		r.ends[i] = end
	}
	return r
}

func (r *listReader) size() int64 {
	if len(r.ends) == 0 {
		return 0
	}
	return r.ends[len(r.ends)-1]
}

func (r *listReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.off >= r.size() {
		return 0, io.EOF
	}
	i := sort.Search(len(r.ends), func(i int) bool { return r.ends[i] > r.off })
	if i != r.open {
		r.closePiece()
		f, err := os.Open(r.s.chunkPath(r.l[i].Hash))
		if errors.Is(err, fs.ErrNotExist) {
			return 0, fmt.Errorf("%w: piece %s", ErrMissing, r.l[i].Hash)
		}
		if err != nil {
			return 0, err
		}
		r.f, r.open = f, i
	}
	left := r.ends[i] - r.off
	if int64(len(p)) > left {
		p = p[:left]
	}
	n, err := r.f.ReadAt(p, int64(r.l[i].Size)-left)
	r.off += int64(n)
	if errors.Is(err, io.EOF) && n < len(p) {
		return n, fmt.Errorf("%w: piece %s is too short", ErrCorrupt, r.l[i].Hash)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return n, err
	}
	return n, nil
}

func (r *listReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.off
	case io.SeekEnd:
		offset += r.size()
	}
	if offset < 0 {
		return 0, errors.New("repository: seek before the start")
	}
	r.off = offset
	return offset, nil
}

func (r *listReader) closePiece() {
	if r.f != nil {
		_ = r.f.Close()
	}
	r.f, r.open = nil, -1
}

func (r *listReader) Close() error {
	r.closePiece()
	return nil
}

// --- Pieces that nothing needs any more ------------------------------------------------------------------------------

// MarkChunks says that pieces may be there that no list names: a backup that stored pieces ended without its list. Delete
// does it by itself.
func (s *Store) MarkChunks() error {
	return os.WriteFile(filepath.Join(s.root, dirtyFile), []byte("SweepChunks looks for pieces that no list names and removes this file.\n"), 0o644)
}

// ChunkSweep tells what SweepChunks did.
type ChunkSweep struct {
	// Ran is false when there was no reason to look.
	Ran bool
	// Chunks and Bytes are what was removed.
	Chunks, Bytes int64
	// Kept is the number of pieces that no list names but that are younger than the time asked for.
	Kept int64
}

// SweepChunks removes the pieces that no list names any more and that were stored longer than keep ago: the younger ones
// may belong to a backup that was interrupted and goes on with them next time. It reads every list of the repository, and
// does nothing unless something was deleted since the last time (see MarkChunks). A list that cannot be read stops it
// before anything is removed.
//
// The caller must know that no backup is storing anything at the moment (see backup.Engine.SweepObjects).
func (s *Store) SweepChunks(ctx context.Context, keep time.Duration) (ChunkSweep, error) {
	var st ChunkSweep
	marker := filepath.Join(s.root, dirtyFile)
	if _, err := os.Stat(marker); errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	st.Ran = true
	needed := map[Hash]struct{}{}
	err := s.each(ctx, listsDir, func(h Hash, path string, _ fs.DirEntry) error {
		l, err := s.ReadList(h)
		if err != nil {
			return err
		}
		for _, p := range l {
			needed[p.Hash] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return st, fmt.Errorf("repository: read the lists of pieces: %w", err)
	}
	young := time.Now().Add(-keep)
	err = s.each(ctx, chunksDir, func(h Hash, path string, d fs.DirEntry) error {
		if _, ok := needed[h]; ok {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.ModTime().After(young) {
			st.Kept++
			return nil
		}
		_ = os.Chmod(path, 0o666)
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("repository: delete piece %s: %w", h, err)
		}
		st.Chunks++
		st.Bytes += info.Size()
		return nil
	})
	if err != nil {
		return st, err
	}
	if st.Kept == 0 {
		if err := os.Remove(marker); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return st, err
		}
	}
	return st, nil
}

// each calls fn for every object file below one of the folders of the repository.
func (s *Store) each(ctx context.Context, dir string, fn func(h Hash, path string, d fs.DirEntry) error) error {
	root := filepath.Join(s.root, dir)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		h, err := ParseHash(d.Name())
		if err != nil {
			return nil // not an object
		}
		return fn(h, path, d)
	})
	return err
}

// Usage is how many bytes the objects of the repository take. It looks at every file.
func (s *Store) Usage(ctx context.Context) (int64, error) {
	var total int64
	for _, dir := range []string{objectsDir, listsDir, chunksDir} {
		err := s.each(ctx, dir, func(_ Hash, _ string, d fs.DirEntry) error {
			info, err := d.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			total += info.Size()
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}
