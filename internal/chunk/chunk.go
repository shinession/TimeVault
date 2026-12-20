// Package chunk cuts the content of a file into pieces whose borders follow from the content itself (content-defined
// chunking, the FastCDC way with a gear hash). A change in the middle of a large file therefore changes the pieces around
// it only, also when bytes were inserted, and everything else is found again under the hash it already has.
//
// The sizes and the table are part of what is stored: a repository finds the pieces of an earlier version only as long as
// they are cut the same way. Changing them is allowed at any time, but every large file is then stored once more.
package chunk

import (
	"errors"
	"io"
)

const (
	// Min, Avg and Max are the smallest, the usual and the largest size of a piece in bytes. The last piece of a file can
	// be smaller than Min.
	Min = 256 << 10
	Avg = 1 << 20
	Max = 4 << 20

	// Before the usual size a border needs two more zero bits than the average asks for, and after it two fewer, which
	// keeps most pieces near the usual size. The bits are the upper ones: they depend on the last 64 bytes read.
	maskEarly = uint64((1<<22)-1) << (64 - 22)
	maskLate  = uint64((1<<18)-1) << (64 - 18)

	bufSize = 2 * Max
)

// gear maps a byte to a random-looking number. It is made by splitmix64 from a fixed seed, so it is the same in every build.
var gear = func() (t [256]uint64) {
	x := uint64(0x54696d655661756c) // "TimeVaul"
	for i := range t {
		x += 0x9e3779b97f4a7c15
		z := x
		z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
		z = (z ^ z>>27) * 0x94d049bb133111eb
		t[i] = z ^ z>>31
	}
	return t
}()

// cut is the length of the first piece of data, which holds at least Max bytes unless the file ends with it.
func cut(data []byte) int {
	n := len(data)
	if n <= Min {
		return n
	}
	n = min(n, Max)
	normal := min(n, Avg)
	var h uint64
	i := Min
	for ; i < normal; i++ {
		h = h<<1 + gear[data[i]]
		if h&maskEarly == 0 {
			return i + 1
		}
	}
	for ; i < n; i++ {
		h = h<<1 + gear[data[i]]
		if h&maskLate == 0 {
			return i + 1
		}
	}
	return n
}

// Chunker reads a file piece by piece.
type Chunker struct {
	r          io.Reader
	buf        []byte
	start, end int
	err        error
}

// New returns a Chunker for r. It holds a buffer of 8 MiB; Reset reuses it for another file.
func New(r io.Reader) *Chunker { return &Chunker{r: r, buf: make([]byte, bufSize)} }

// Reset makes the Chunker read r from its beginning.
func (c *Chunker) Reset(r io.Reader) { c.r, c.start, c.end, c.err = r, 0, 0, nil }

// Next returns the next piece, which is valid until the next call, and io.EOF after the last one. An empty file has no
// piece. An error of the reader is returned as it is; what was read before it is not returned as a piece.
func (c *Chunker) Next() ([]byte, error) {
	if c.end-c.start < Max && c.err == nil {
		copy(c.buf, c.buf[c.start:c.end])
		c.start, c.end = 0, c.end-c.start
		for c.end < len(c.buf) && c.err == nil {
			var n int
			n, c.err = c.r.Read(c.buf[c.end:])
			c.end += n
		}
	}
	if c.err != nil && !errors.Is(c.err, io.EOF) {
		return nil, c.err
	}
	if c.start == c.end {
		return nil, io.EOF
	}
	n := cut(c.buf[c.start:c.end])
	piece := c.buf[c.start : c.start+n]
	c.start += n
	return piece, nil
}
