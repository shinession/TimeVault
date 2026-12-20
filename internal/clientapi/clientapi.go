// Package clientapi is the protocol between the client on a person's computer and its host, the server that keeps it
// (docs/client-plan.md, 3.4). Both sides use these paths and bodies, so that they cannot drift apart.
//
// Every call is a POST below Path with a JSON body and a JSON answer. A call other than Hello and SignIn carries the
// sign-in of the client as "Authorization: Bearer <token>". The body must be sent as application/json, so that a web page
// in a browser cannot send it without the browser asking first (CORS), and the host never answers that question.
package clientapi

const (
	// Path is where the calls are, below the base path of the host.
	Path = "/api/client/v1/"
	// Version is the number of this protocol. Hello says which one the host speaks.
	Version = 1
	// SyncEvery is how often a client asks its host with Sync, unless the host says otherwise.
	SyncEvery = 15
)

// The operations: the last part of the path.
const (
	OpHello  = "hello"
	OpSignIn = "signin"
	OpSync   = "sync"
	OpRevoke = "revoke"
)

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

// SyncRequest tells the host that the client is there.
type SyncRequest struct {
	Version  string `json:"version"`
	Computer string `json:"computer,omitempty"`
	// RestoreRoot is the folder on the computer below which restores are written.
	RestoreRoot string `json:"restore_root,omitempty"`
}

// SyncAnswer is what the host has for the client.
type SyncAnswer struct {
	// Every is how many seconds the client waits before the next Sync.
	Every int `json:"every"`
	// QuotaBytes and UsedBytes are the limit of space of the account and what its clients use together.
	QuotaBytes int64 `json:"quota_bytes"`
	UsedBytes  int64 `json:"used_bytes"`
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
	// ErrInternal: the host failed; its log has the details.
	ErrInternal = "internal"
)
