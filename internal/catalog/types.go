// Package catalog is TimeVault's historian: sources, recovery points and the
// per-path version history stored in PostgreSQL.
//
// Every read is made "as of" a committed recovery point sequence number, so a
// recovery point that is still being built, or that failed, is never visible.
package catalog

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"timevault/internal/access"
)

var (
	// ErrNotFound means the source, point or path does not exist (at that point).
	ErrNotFound = errors.New("catalog: not found")
	// ErrBusy means another backup of the same source is running.
	ErrBusy = errors.New("catalog: source is busy")
	// ErrConflict means a unique constraint (source name or root) was violated.
	ErrConflict = errors.New("catalog: already exists")
)

// Point states.
const (
	StateBuilding  = "building"
	StateCommitted = "committed"
	StateFailed    = "failed"
	StateAborted   = "aborted"
)

// Verification states of a recovery point.
const (
	VerificationPending   = "pending"
	VerificationValidated = "validated"
	VerificationVerified  = "verified"
	VerificationFailed    = "failed"
)

// Consistency modes of a recovery point.
const (
	ConsistencyLiveScan = "live_scan"
	ConsistencyVSS      = "vss"
)

// Version states.
const (
	VersionOK      = "ok"
	VersionSkipped = "skipped"
)

// Source is a registered directory tree that TimeVault backs up.
type Source struct {
	ID        int64
	Name      string
	RootPath  string
	Excludes  []string
	Enabled   bool
	CreatedBy string
	CreatedAt time.Time
	// ScheduleMinutes is the interval between automatic backups; nil means manual only.
	ScheduleMinutes *int
	// LastRunAt is when the last backup run of the source ended, whatever its outcome.
	LastRunAt *time.Time
	// DisplayPath is the network path users know the folder by, such as \\server\share\folder, in its normalised
	// form; empty when the source has none. RootPath is the physical folder and is not for ordinary users.
	DisplayPath string
	// MaxVersions is the most versions of one file that are kept; nil means unlimited.
	MaxVersions *int
	// KeepDeletedDays is how many days the versions of a file are kept after a backup found it deleted; nil means
	// for good. It is also nil for a folder of another server whose schema does not have the setting yet.
	KeepDeletedDays *int
	// LastRunMS is how long the last backup run took, in milliseconds; nil before the first run.
	LastRunMS *int64
	// LastWalkAt is when the last complete scan of the folder started; nil before the first one.
	LastWalkAt *time.Time
	// LastWalkItems is how many entries the search engine held below the folder when that scan started; nil when
	// it was not asked or did not know the folder.
	LastWalkItems *int64
	// Access is who may do what with the folder. Only the code that decides what a visitor sees reads it; it is
	// not a setting to show to everybody.
	Access access.List
}

// SourceSummary is a source with its newest committed recovery point.
type SourceSummary struct {
	Source
	Latest *Point
}

// Point is one recovery point.
type Point struct {
	ID          int64
	SourceID    int64
	Seq         int
	Kind        string
	State       string
	Consistency string
	CapturedAt  time.Time
	CommittedAt *time.Time

	FileCount      int64
	DirCount       int64
	TotalBytes     int64
	AddedCount     int64
	ModifiedCount  int64
	DeletedCount   int64
	NewObjectCount int64
	NewObjectBytes int64
	SkippedCount   int64

	ManifestSHA256 []byte
	Verification   string
	VerifiedAt     *time.Time
	FailureReason  string
	// Partial is true when versions that belong to the point were deleted to keep the source within its
	// version limit, so the point no longer shows the whole folder as it was.
	Partial bool
}

// Restorable reports whether files can be restored from the point.
func (p Point) Restorable() bool {
	return p.State == StateCommitted && p.Verification != VerificationFailed
}

// ManifestHex is the manifest digest in hex, or "" when there is none.
func (p Point) ManifestHex() string { return hex.EncodeToString(p.ManifestSHA256) }

// Stats are the totals recorded when a point is committed.
type Stats struct {
	FileCount      int64
	DirCount       int64
	TotalBytes     int64
	AddedCount     int64
	ModifiedCount  int64
	DeletedCount   int64
	NewObjectCount int64
	NewObjectBytes int64
	SkippedCount   int64
	// Consistency says how the files were read (ConsistencyVSS); empty leaves what BeginPoint recorded, a live scan.
	Consistency string
}

// NowStatus compares an entry of a historical listing with the newest point.
type NowStatus string

const (
	NowUnknown  NowStatus = ""
	NowSame     NowStatus = "same"
	NowModified NowStatus = "modified"
	NowDeleted  NowStatus = "deleted"
)

// Entry is one path as it existed at a recovery point.
type Entry struct {
	NodeID     int64
	VersionID  int64
	Name       string
	IsDir      bool
	State      string
	SkipReason string
	Size       int64
	MTimeNS    int64
	Attrs      uint32
	SHA256     []byte
	FirstPoint int
	LastPoint  *int
	Now        NowStatus
}

// ModTime is the file's modification time (zero for folders).
func (e Entry) ModTime() time.Time {
	if e.MTimeNS == 0 {
		return time.Time{}
	}
	return time.Unix(0, e.MTimeNS)
}

// Cursor is the keyset position after the last entry of a page.
type Cursor struct {
	Key  string `json:"k"`
	Name string `json:"n"`
}

// Encode returns an opaque, URL-safe token.
func (c Cursor) Encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor parses a token produced by Encode.
func DecodeCursor(s string) (Cursor, error) {
	var c Cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, errors.New("catalog: invalid cursor")
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, errors.New("catalog: invalid cursor")
	}
	return c, nil
}

// Listing is one page of directory entries.
type Listing struct {
	Entries []Entry
	// Next is nil when the page is the last one.
	Next *Cursor
}

// VersionInfo is one state a path went through, with the points that bound it.
type VersionInfo struct {
	Entry
	FirstPointID int64
	FirstAt      time.Time
	LastAt       *time.Time
	// StillCurrent is true while the version is the newest committed state of the path.
	StillCurrent bool
}
