// Package clientapi is the protocol between the client on a person's computer and its host, the server that keeps it
// (docs/client-plan.md, 3.4). Both sides use these paths and bodies, so that they cannot drift apart.
//
// Every call is a POST below Path with a JSON body and a JSON answer. A call other than Hello and SignIn carries the
// sign-in of the client as "Authorization: Bearer <token>". The body must be sent as application/json, so that a web page
// in a browser cannot send it without the browser asking first (CORS), and the host never answers that question.
package clientapi

import (
	"encoding/json"
	"time"

	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/restore"
)

const (
	// Path is where the calls are, below the base path of the host.
	Path = "/api/client/v1/"
	// Version is the number of this protocol. Hello says which one the host speaks.
	Version = 1
	// SyncEvery is how often a client asks its host with Sync, unless the host says otherwise.
	SyncEvery = 15
	// ListenHold is how long the host holds a listen that has nothing for the computer before it answers it empty
	// (seconds); MaxAnswerBody bounds the body of an answer (a folder of very many items).
	ListenHold    = 25
	MaxAnswerBody = 32 << 20
)

// The operations: the part of the path below Path.
const (
	OpHello        = "hello"
	OpSignIn       = "signin"
	OpSync         = "sync"
	OpRevoke       = "revoke"
	OpSSOStart     = "sso/start"
	OpSSOPoll      = "sso/poll"
	OpSetup        = "setup"
	OpSources      = "sources"
	OpSourceAdd    = "sources/add"
	OpSourceUpdate = "sources/update"
	OpJobStart     = "jobs/start"
	OpJobClaim     = "jobs/claim"
	OpJobReport    = "jobs/report"
	OpJobFinish    = "jobs/finish"
	OpJobItems     = "jobs/items"
	// OpProgram says which program the host offers to its computers (ProgramAnswer), OpProgramDownload sends it, with
	// Range. A computer whose version is not the one of its host replaces itself with it (docs/client-plan.md, 3.7).
	OpProgram         = "program"
	OpProgramDownload = "program/download"
	// OpListen is held by the host until it has something for the computer (1.5.0, docs/client-plan.md 3.8): requests of
	// the pages (ListenAnswer.Requests) or a job to start at once (Wake); OpAnswer sends the outcome of a request back.
	OpListen = "listen"
	OpAnswer = "answer"

	// The catalog of the client, for the backup engine on the computer while it runs a job (CatalogRequest). Every call
	// names the job; the host answers only for the folder of that job, under the source lock it holds for it.
	OpCatalogSource   = "catalog/source"   // the folder of the job: catalog.Source
	OpCatalogLatest   = "catalog/latest"   // its newest committed recovery point: catalog.Point, or not_found
	OpCatalogPoint    = "catalog/point"    // a recovery point of the folder (PointID): catalog.Point
	OpCatalogRoot     = "catalog/root"     // the root node of the folder: CatalogRootAnswer, or not_found before the first backup
	OpCatalogChildren = "catalog/children" // the entries below Parent at Seq: map[string]catalog.Entry
	OpCatalogWalk     = "catalog/walk"     // everything below Parent at Seq, as JSON lines (CatalogWalkLine)
	OpCatalogBegin    = "catalog/begin"    // starts the recovery point of the job: CatalogBeginAnswer
	OpCatalogApply    = "catalog/apply"    // the changes of one folder (Parent): catalog.ApplyResult
	OpCatalogCommit   = "catalog/commit"   // commits the recovery point (Stats, Manifest)
	OpCatalogFail     = "catalog/fail"     // marks the recovery point failed or aborted (State, Reason)
	OpCatalogDiscard  = "catalog/discard"  // removes the recovery point, which found nothing to record
	OpCatalogResolve  = "catalog/resolve"  // the entry at Rel at Seq, for a restore: catalog.Entry, or not_found
	OpCatalogSources  = "catalog/sources"  // the folders of the computer, for a restore: []catalog.SourceSummary
	// For the jobs on the computer's own shared folder (1.5.1): a verification (manifest, verified) and a cleanup
	// (unreferenced, forget).
	OpCatalogManifest     = "catalog/manifest"     // the digest of a recovery point (Seq) as the catalog gives it: CatalogManifestAnswer
	OpCatalogVerified     = "catalog/verified"     // what the verification of the recovery point PointID found (State)
	OpCatalogUnreferenced = "catalog/unreferenced" // objects that no version needs, after Hash, at most Limit: []catalog.ObjectRef
	OpCatalogForget       = "catalog/forget"       // the content Hash is deleted, so its record goes: CatalogForgetAnswer

	// The content of a client whose content is on its host, for the backup engine on the computer while it runs a job, and
	// for a restore. Hashes are SHA-256 in lower-case hex. object, piece and list take the bytes themselves as
	// application/octet-stream, with job and hash in the query string; the others take JSON.
	OpContentMissing  = "content/missing"  // which objects and pieces the host does not have: ContentMissingRequest
	OpContentObject   = "content/object"   // a whole file smaller than ChunkThreshold: ContentPutAnswer
	OpContentPiece    = "content/piece"    // a piece of a larger file: ContentPutAnswer
	OpContentList     = "content/list"     // the list of the pieces of a larger file, as the repository encodes it: ContentPutAnswer
	OpContentStat     = "content/stat"     // the sizes of the objects the host has whole: ContentStatRequest
	OpContentBarrier  = "content/barrier"  // makes what was stored for the job durable: JobContentRequest
	OpContentHealth   = "content/health"   // whether the host can take content now: JobContentRequest, ContentHealthAnswer
	OpContentDownload = "content/download" // the bytes of an object, with Range: ContentDownloadRequest
)

// Limits of the content. A file of ChunkThreshold bytes and more is sent in pieces of at most MaxPiece bytes, then its list.
const (
	ChunkThreshold = 8 << 20
	MaxPiece       = 4 << 20
	// MaxContentList is the most hashes in one content/missing or content/stat.
	MaxContentList = 10000
	// MaxListBody bounds the body of content/list: a list of about 4 TiB of content.
	MaxListBody = 160 << 20
)

// ContentPieceRef is a piece of a file: its hash and its size.
type ContentPieceRef struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

// ContentMissingRequest asks which objects and pieces the host does not have.
type ContentMissingRequest struct {
	Job     int64             `json:"job"`
	Objects []string          `json:"objects,omitempty"`
	Pieces  []ContentPieceRef `json:"pieces,omitempty"`
}

// ContentMissingAnswer lists what the host does not have; the computer sends that.
type ContentMissingAnswer struct {
	Objects []string `json:"objects"`
	Pieces  []string `json:"pieces"`
}

// ContentPutAnswer says whether the content was new.
type ContentPutAnswer struct {
	Created bool `json:"created"`
}

// ContentStatRequest asks for the sizes of objects.
type ContentStatRequest struct {
	Job     int64    `json:"job"`
	Objects []string `json:"objects"`
}

// ContentStatAnswer has the size of each object that the host has with all of its pieces; the others are not in it.
type ContentStatAnswer struct {
	Sizes map[string]int64 `json:"sizes"`
}

// JobContentRequest names the job of a call of the content.
type JobContentRequest struct {
	Job int64 `json:"job"`
}

// ContentHealthAnswer says whether the host can take content; Detail says why not.
type ContentHealthAnswer struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
	// Key is ErrQuota or ErrNoSpace when that is why.
	Key string `json:"key,omitempty"`
}

// ContentDownloadRequest asks for the bytes of an object of the computer. The answer takes a Range header, so that a broken
// restore of a large file goes on where it stopped.
type ContentDownloadRequest struct {
	Hash string `json:"hash"`
}

// MaxCatalogBody bounds the body of a call of the catalog; the other calls have the 1 MiB of every request. A folder with
// more changes than MaxApplyChanges is sent in several calls of catalog/apply.
const (
	MaxCatalogBody  = 32 << 20
	MaxApplyChanges = 5000
)

// CatalogRequest is the body of every call of the catalog: Job and what the operation takes. The catalog's own structures
// travel as they are (both sides are this program); a change to them that is not additive raises Version.
type CatalogRequest struct {
	Job      int64               `json:"job"`
	PointID  int64               `json:"point_id,omitempty"`
	PrevSeq  int                 `json:"prev_seq,omitempty"`
	Parent   int64               `json:"parent,omitempty"`
	Seq      int                 `json:"seq,omitempty"`
	Rel      string              `json:"rel,omitempty"`
	Changes  []catalog.Change    `json:"changes,omitempty"`
	Objects  []catalog.ObjectRef `json:"objects,omitempty"`
	Stats    *catalog.Stats      `json:"stats,omitempty"`
	Manifest []byte              `json:"manifest,omitempty"`
	State    string              `json:"state,omitempty"`
	Reason   string              `json:"reason,omitempty"`
	// Hash and Limit are for the cleanup of the computer's own shared folder.
	Hash  []byte `json:"hash,omitempty"`
	Limit int    `json:"limit,omitempty"`
	// Call names a call that writes (1.5.1). The host keeps the answer to the last one of a job, so that a call that is sent
	// again because its answer was lost is answered the same way and not done twice.
	Call string `json:"call,omitempty"`
}

// CatalogManifestAnswer is the digest of a recovery point as the catalog gives it now.
type CatalogManifestAnswer struct {
	Manifest []byte `json:"manifest"`
}

// CatalogForgetAnswer says whether the record of the content went: not while a version needs it.
type CatalogForgetAnswer struct {
	Forgotten bool `json:"forgotten"`
}

// CatalogRootAnswer is the root node of the folder of the job.
type CatalogRootAnswer struct {
	Node int64 `json:"node"`
}

// CatalogBeginAnswer is the recovery point the job builds, and the newest committed one before it (0 for the first).
type CatalogBeginAnswer struct {
	Point   catalog.Point `json:"point"`
	PrevSeq int           `json:"prev_seq"`
}

// CatalogWalkLine is one line of the answer of catalog/walk: an entry, or at the end End, or Error when the walk failed
// on the way. A walk without its End line was cut off.
type CatalogWalkLine struct {
	Rel   string         `json:"rel,omitempty"`
	Entry *catalog.Entry `json:"entry,omitempty"`
	End   bool           `json:"end,omitempty"`
	Error *Error         `json:"error,omitempty"`
}

// Where the content of a client is (SetupRequest.Storage).
const (
	// StorageServer: in a repository folder of the host, for this client alone.
	StorageServer = "server"
	// StorageFolder: in a shared folder or NAS (\\server\share\folder) that the client writes and reads itself.
	StorageFolder = "folder"
)

// SetupRequest chooses where the content of the client is. It can change only while the client has no backup.
type SetupRequest struct {
	Storage     string `json:"storage"`
	StoragePath string `json:"storage_path,omitempty"`
}

// SetupAnswer is where the content of the client is now.
type SetupAnswer struct {
	Storage     string `json:"storage"`
	StoragePath string `json:"storage_path,omitempty"`
}

// Source is a folder of the computer that the client backs up.
type Source struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	RootPath string   `json:"root_path"`
	Excludes []string `json:"excludes"`
	Enabled  bool     `json:"enabled"`
	// ScheduleMinutes is the time between automatic backups; absent: only when asked.
	ScheduleMinutes *int `json:"schedule_minutes,omitempty"`
	// MaxVersions is the most versions of one file that are kept, KeepDeletedDays how many days the versions of a deleted
	// file are kept; absent: no limit.
	MaxVersions     *int `json:"max_versions,omitempty"`
	KeepDeletedDays *int `json:"keep_deleted_days,omitempty"`
}

// SourcesAnswer lists the folders of the client.
type SourcesAnswer struct {
	Sources []Source `json:"sources"`
}

// SourceRequest adds a folder (sources/add). The client checks on its disk that the folder is there; the host checks the
// path and that it overlaps no other folder of the computer and not its restore folder. A limit of 0 means none.
type SourceRequest struct {
	Name            string   `json:"name"`
	RootPath        string   `json:"root_path"`
	Excludes        []string `json:"excludes,omitempty"`
	ScheduleMinutes *int     `json:"schedule_minutes,omitempty"`
	MaxVersions     *int     `json:"max_versions,omitempty"`
	KeepDeletedDays *int     `json:"keep_deleted_days,omitempty"`
}

// SourceUpdateRequest changes a folder (sources/update): all of its settings are sent, as in SourceRequest, with whether
// it is on. The folder itself can change only before its first backup. A lower limit (a lower number, or a limit on a
// folder that had none) deletes the backups beyond it, so it needs ConfirmPrune (limit_lowered otherwise); they are deleted
// right after.
type SourceUpdateRequest struct {
	ID int64 `json:"id"`
	SourceRequest
	Enabled      bool `json:"enabled"`
	ConfirmPrune bool `json:"confirm_prune,omitempty"`
}

// HelloAnswer says who the host is. It needs no sign-in.
type HelloAnswer struct {
	// API is the number of the protocol the host speaks (Version).
	API int `json:"api"`
	// Host is the name of the host in the register of the servers, Version the version of its program.
	Host    string `json:"host"`
	Version string `json:"version"`
	// Accepts is false when the server keeps no clients (no TIMEVAULT_CLIENT_ROOT, or it is not in the register).
	Accepts bool `json:"accepts"`
}

// SignInRequest signs a computer in with a company account. A computer that the register does not know yet becomes a new
// client, unless TakeOver names a client of the same account that this computer takes over (docs/client-plan.md, 3.6).
type SignInRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
	// Computer is the name of the computer, Machine the SHA-256 of its id (cluster.MachineHash), Version the version of
	// the program on it.
	Computer string `json:"computer"`
	Machine  string `json:"machine"`
	Version  string `json:"version"`
	TakeOver string `json:"take_over,omitempty"`
}

// SignInAnswer is the sign-in of the client. The token is shown once; the host keeps only its SHA-256.
type SignInAnswer struct {
	Client    string `json:"client"`
	Token     string `json:"token"`
	Host      string `json:"host"`
	Owner     string `json:"owner"`
	OwnerName string `json:"owner_name"`
	// TookOver is true when the computer took the client over from another one: every folder of the client is then
	// switched off and has to be checked before it is switched on again.
	TookOver bool `json:"took_over,omitempty"`
}

// SSOStartAnswer starts a single sign-on of a computer (sso/start): the program opens URL in the browser of the person, who
// is signed in to Windows, and asks with sso/poll, at most once a second, until the status is not pending.
type SSOStartAnswer struct {
	Token     string `json:"token"`
	URL       string `json:"url"`
	ExpiresIn int    `json:"expires_in"`
}

// SSOPollRequest asks how a single sign-on went, with what signin takes but the account and its password.
type SSOPollRequest struct {
	Token    string `json:"token"`
	Computer string `json:"computer"`
	Machine  string `json:"machine"`
	Version  string `json:"version"`
	TakeOver string `json:"take_over,omitempty"`
}

// SSOPollAnswer says how a single sign-on went: pending (ask again), ok (SignIn is the sign-in of the computer), or a final
// failure: expired, mismatch (the browser was opened from another address), no_user (Windows did not say who it was),
// denied (no active account) or unavailable (try again later). A refusal of the sign-in itself (not_allowed, machine_taken,
// ...) is an Error, as for signin.
type SSOPollAnswer struct {
	Status string        `json:"status"`
	SignIn *SignInAnswer `json:"sign_in,omitempty"`
}

// SyncRequest tells the host that the client is there.
type SyncRequest struct {
	Version  string `json:"version"`
	Computer string `json:"computer,omitempty"`
	// RestoreRoot is the folder on the computer below which restores are written.
	RestoreRoot string `json:"restore_root,omitempty"`
	// Idle says that the computer runs no job now (1.5.1): a job that the host still holds for it belongs to a program that
	// ended without a word (the computer was switched off), so the host ends it at once instead of waiting for a report.
	Idle bool `json:"idle,omitempty"`
	// Checked are the folders whose schedule asked for a backup and that the index of the computer saw no change in since
	// the last scan, so that they were not scanned (1.5.1): the host records that the schedule ran.
	Checked []int64 `json:"checked,omitempty"`
}

// SyncAnswer is what the host has for the client.
type SyncAnswer struct {
	// Every is how many seconds the client waits before the next Sync.
	Every int `json:"every"`
	// QuotaBytes and UsedBytes are the limit of space of the account and what its clients use together.
	QuotaBytes int64 `json:"quota_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
	// Jobs are the jobs that wait for the computer to run them, oldest first: the ones it started itself and the ones
	// asked for on the pages. It claims one at a time (jobs/claim).
	Jobs []Job `json:"jobs"`
	// Storage and StoragePath are where the content of the computer is (as setup answers).
	Storage     string `json:"storage"`
	StoragePath string `json:"storage_path,omitempty"`
	// Version is the version of the program of the host; Program says that the host offers it (OpProgram), and Signed that
	// it is a signed release, the only kind that a computer takes (1.5.1).
	Version string `json:"version"`
	Program bool   `json:"program,omitempty"`
	Signed  bool   `json:"signed,omitempty"`
}

// The requests that a host makes of a computer through listen (Request.Op).
const (
	// RequestLive asks for one folder of a monitored folder as it is on the disk now (LiveRequest → LiveDir).
	RequestLive = "live"
	// RequestSearch asks the search of the computer for the current files of a monitored folder (SearchRequest →
	// SearchAnswer).
	RequestSearch = "search"
)

// ListenAnswer is what the host has for the computer: requests to answer (OpAnswer), and Wake when a job waits that is to
// start now (the computer syncs at once). Empty after ListenHold seconds without anything.
type ListenAnswer struct {
	Requests []Request `json:"requests"`
	Wake     bool      `json:"wake,omitempty"`
}

// Request is one request of the host; exactly the field of its Op is set.
type Request struct {
	ID     string         `json:"id"`
	Op     string         `json:"op"`
	Live   *LiveRequest   `json:"live,omitempty"`
	Search *SearchRequest `json:"search,omitempty"`
}

// LiveRequest names a folder: the monitored folder by its number, and the path below it ("" for its root).
type LiveRequest struct {
	SourceID int64  `json:"source_id"`
	Path     string `json:"path"`
}

// LiveDir is a folder as it is on the disk of the computer: its items, and how many it left out because a backup could
// not store their names. The host marks them against the newest recovery point.
type LiveDir struct {
	Path    string     `json:"path"`
	Entries []LiveItem `json:"entries"`
	Hidden  int        `json:"hidden,omitempty"`
}

// LiveItem is one item of a LiveDir. Size is known for a file, and for a folder when the search of the computer knows it.
type LiveItem struct {
	Name      string    `json:"name"`
	IsDir     bool      `json:"is_dir,omitempty"`
	Special   bool      `json:"special,omitempty"`
	Size      int64     `json:"size,omitempty"`
	SizeKnown bool      `json:"size_known,omitempty"`
	ModTime   time.Time `json:"mtime"`
}

// SearchRequest searches the current files of a monitored folder.
type SearchRequest struct {
	SourceID int64  `json:"source_id"`
	Text     string `json:"text"`
	Offset   int    `json:"offset"`
	Limit    int    `json:"limit"`
}

// SearchAnswer is one page of the search of the computer, with paths relative to the monitored folder.
type SearchAnswer struct {
	Hits       []SearchHit `json:"hits"`
	Total      int         `json:"total"`
	NextOffset int         `json:"next_offset"`
	Dropped    int         `json:"dropped,omitempty"`
}

// SearchHit is one result of a SearchAnswer.
type SearchHit struct {
	Name    string    `json:"name"`
	Rel     string    `json:"rel"`
	IsDir   bool      `json:"is_dir,omitempty"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mtime"`
}

// AnswerRequest is the outcome of a request: Result (the answer of its Op, as JSON) or Error.
type AnswerRequest struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// ProgramAnswer is the program that the host offers to its computers: its version, the SHA-256 of the file and its size.
type ProgramAnswer struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	// Signed says that the program carries the signature of a release (update.ReadSignature): a computer takes no other.
	Signed bool `json:"signed,omitempty"`
}

// The kinds of job that a computer runs (Job.Kind).
const (
	KindBackup  = "backup"
	KindRestore = "restore"
	// KindVerify checks a recovery point and KindPrune deletes the content that no version needs any more, both in the
	// computer's own shared folder, which the host does not reach (1.5.1).
	KindVerify = "verify"
	KindPrune  = "prune"
)

// Job is a job of the client.
type Job struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	SourceID int64  `json:"source_id"`
	// Rehash reads every file again instead of trusting its size and time; Scheduled says that the schedule of the
	// computer asked for it, and that a backup that finds nothing new records nothing (unchanged in jobs/finish).
	Rehash      bool      `json:"rehash,omitempty"`
	Scheduled   bool      `json:"scheduled,omitempty"`
	RequestedBy string    `json:"requested_by"`
	CreatedAt   time.Time `json:"created_at"`
	// Restore is what a restore restores: the computer runs it with restore.Manager.Execute, below its restore folder.
	Restore *restore.Request `json:"restore,omitempty"`
	// PointID is the recovery point that a verification checks, and Deep says that it reads every object again.
	PointID int64 `json:"point_id,omitempty"`
	Deep    bool  `json:"deep,omitempty"`
}

// JobItemsRequest records the outcome of items of a restore that the computer runs (jobs/items), at most 1,000 at a time.
type JobItemsRequest struct {
	ID    int64                `json:"id"`
	Items []restore.StoredItem `json:"items"`
	// Call names the call, so that items that are sent again are recorded once (1.5.1).
	Call string `json:"call,omitempty"`
}

// JobStartRequest queues a backup of a folder (jobs/start). A folder that has one queued or running gets that one back.
type JobStartRequest struct {
	SourceID  int64 `json:"source_id"`
	Rehash    bool  `json:"rehash,omitempty"`
	Scheduled bool  `json:"scheduled,omitempty"`
}

// JobStartAnswer is the queued job; Created is false when it was queued already.
type JobStartAnswer struct {
	Job     Job  `json:"job"`
	Created bool `json:"created"`
}

// JobRequest names a job (jobs/claim).
type JobRequest struct {
	ID int64 `json:"id"`
	// Call names the call (1.5.1): a claim that is sent again because its answer was lost gets the same answer.
	Call string `json:"call,omitempty"`
}

// JobClaimAnswer gives the job to the computer, with its folder. From now on the computer reports at least every
// ReportWithin seconds (jobs/report), or the host ends the job as failed.
type JobClaimAnswer struct {
	Job          Job    `json:"job"`
	Source       Source `json:"source"`
	ReportWithin int    `json:"report_within"`
}

// JobEvent is a line of the log of a job: Level is info, warn or error.
type JobEvent struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

// JobReportRequest says how a running job goes (jobs/report). Phase and Progress (the progress of a backup, as the
// engine reports it) are left as they were when absent. At most 100 lines of the log in one report.
type JobReportRequest struct {
	ID       int64           `json:"id"`
	Phase    string          `json:"phase,omitempty"`
	Progress json.RawMessage `json:"progress,omitempty"`
	Events   []JobEvent      `json:"events,omitempty"`
}

// JobReportAnswer is the answer to a report: Cancel says that somebody stopped the job on the pages, so the computer stops
// it and finishes it as canceled.
type JobReportAnswer struct {
	Cancel bool `json:"cancel,omitempty"`
}

// How a job ends (JobFinishRequest.State).
const (
	// JobSucceeded: the backup committed its recovery point, PointID.
	JobSucceeded = "succeeded"
	// JobUnchanged: a backup found nothing new and recorded nothing; the job is forgotten.
	JobUnchanged = "unchanged"
	// JobFailed: the job failed; Error says why.
	JobFailed = "failed"
	// JobCanceled: the person stopped the job on the computer.
	JobCanceled = "canceled"
)

// JobFinishRequest says how a job ended (jobs/finish). The host removes a recovery point that the job left unfinished and
// gives back the lock of the folder.
type JobFinishRequest struct {
	ID      int64  `json:"id"`
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	PointID int64  `json:"point_id,omitempty"`
	// Restore is what a restore did, Verify what a verification found and Sweep what a cleanup of the shared folder freed.
	Restore *restore.Result      `json:"restore,omitempty"`
	Verify  *backup.VerifyResult `json:"verify,omitempty"`
	Sweep   *backup.SweepStats   `json:"sweep,omitempty"`
}

// Error is the answer to a call that failed: Key says why, for the program; Message says it for a person.
type Error struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

// The keys of Error.
const (
	// ErrNotAHost: the server keeps no clients.
	ErrNotAHost = "not_a_host"
	// ErrInvalidRequest: the body is not what the operation takes.
	ErrInvalidRequest = "invalid_request"
	// ErrInvalidCredentials: the account or the password is wrong, or the account is not active.
	ErrInvalidCredentials = "invalid_credentials"
	// ErrThrottled: too many sign-in attempts; the answer has Retry-After.
	ErrThrottled = "throttled"
	// ErrDirectoryUnavailable: the user directory could not be asked; try again later.
	ErrDirectoryUnavailable = "directory_unavailable"
	// ErrNotAllowed: the account may not use a client; an administrator allows accounts one by one.
	ErrNotAllowed = "not_allowed"
	// ErrMachineTaken: the computer is the client of another account, or the computer that TakeOver would move to is
	// a client already.
	ErrMachineTaken = "machine_taken"
	// ErrNotOwner: TakeOver names a client of another account, or one that does not exist.
	ErrNotOwner = "not_owner"
	// ErrOtherHost: the client is kept by another server of the group.
	ErrOtherHost = "other_host"
	// ErrUnauthenticated: the call has no sign-in, or one that is not known or has ended; sign in again.
	ErrUnauthenticated = "unauthenticated"
	// ErrNotFound: the client has no folder with that number.
	ErrNotFound = "not_found"
	// ErrStorageFixed: the client has backups already, so where its content is cannot change.
	ErrStorageFixed = "storage_fixed"
	// ErrLimitLowered: a lower limit of versions or days deletes backups, and the change did not confirm it (confirm_prune).
	ErrLimitLowered = "limit_lowered"
	// ErrBusy: a backup of the folder runs, the computer runs another job, or the repository is being cleaned up; try
	// again with the next sync.
	ErrBusy = "busy"
	// ErrSourceOff: the folder is switched off, so it is not backed up.
	ErrSourceOff = "source_off"
	// ErrNotQueued: the job does not wait to be run by the computer (it runs already, or it ended).
	ErrNotQueued = "not_queued"
	// ErrJobNotRunning: the host does not run that job for the computer any more (it ended, it was not reported for too
	// long, or the host restarted): stop it.
	ErrJobNotRunning = "job_not_running"
	// ErrQuota (507): the account has used its space.
	ErrQuota = "quota"
	// ErrNoSpace (507): the disk of the host has too little free space.
	ErrNoSpace = "no_space"
	// ErrNotOnHost: the content of the computer is in its own shared folder.
	ErrNotOnHost = "not_on_host"
	// ErrMissing: content that the call relies on is not on the host (a piece of a list, or what is to be downloaded).
	ErrMissing = "missing"
	// ErrSSOOff: single sign-on is not set up on the host; sign in with the password.
	ErrSSOOff = "sso_off"
	// The keys of an AnswerRequest that failed: the monitored folder cannot be read now (ErrSourceUnavailable), the
	// computer has no search or it does not answer (ErrSearchUnavailable), the search text is not one (ErrBadQuery).
	ErrSourceUnavailable = "source_unavailable"
	ErrSearchUnavailable = "search_unavailable"
	ErrBadQuery          = "bad_query"
	// ErrInternal: the host failed; its log has the details.
	ErrInternal = "internal"
)
