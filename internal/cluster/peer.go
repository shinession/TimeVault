package cluster

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The server-to-server API (step 2 of docs/adr/0019-several-servers-one-database-one-schema-each.md). A server of a group
// calls the server that owns a folder for what only the owner can answer, the live view of its disk, the search of its
// index and whether its repository holds the content of a version, on behalf of the person who looks at the page. The
// call is an HTTP POST of a JSON body to PeerPath+<operation> at the address the owner reports in the register. It is
// signed with the Ed25519 key of the caller: the owner checks the signature against the public key in the register,
// refuses a call that is older than ClockWindow or that it has seen before, and looks the person up in the user directory
// itself. The traffic is not encrypted, like the pages of TimeVault; it carries names, sizes, times and employee IDs,
// never the content of a file.

// PeerAPI is the number of the server-to-server API that this program answers and calls. A server that reports another
// number (0: an earlier version, or a server without a key or an address) is not called.
const PeerAPI = 1

// PeerPath is the path of the server-to-server API, after the address of the server.
const PeerPath = "/api/cluster/v1/"

// The operations of the server-to-server API.
const (
	OpLive    = "live"
	OpSearch  = "search"
	OpPresent = "present"
	// OpClientLive and OpClientSearch ask a host for the live view and the search of a person's computer that it keeps
	// (1.5.0). They are operations of their own, not a field of live and search: a server that does not know them refuses
	// them, instead of answering with a folder of its own that has the same number.
	OpClientLive   = "client-live"
	OpClientSearch = "client-search"
)

// The headers of a signed call.
const (
	HeaderCaller    = "X-TimeVault-Caller"
	HeaderTarget    = "X-TimeVault-Target"
	HeaderTime      = "X-TimeVault-Time"
	HeaderNonce     = "X-TimeVault-Nonce"
	HeaderPerson    = "X-TimeVault-Person"
	HeaderSignature = "X-TimeVault-Signature"
)

const (
	// ClockWindow is how far the time of a call may be from the clock of the server that receives it. The clocks of the
	// servers have to agree within it (NTP).
	ClockWindow = 5 * time.Minute
	// MaxPeerBody bounds the body of a call and of its answer.
	MaxPeerBody = 8 << 20
	// signatureDomain starts the signed text, so a signature of something else can never be taken for a call.
	signatureDomain = "timevault-cluster-v1"
	// maxNonces bounds the memory of the calls seen; when it is full the oldest half is forgotten, which only shortens
	// the time in which a repeated call is recognised for a call that is older than ClockWindow anyway.
	maxNonces = 200_000
)

// Errors of a call to another server. The pages tell the person about each.
var (
	// ErrPeerOffline: the owner has not reported for a couple of minutes, so it is not called.
	ErrPeerOffline = errors.New("cluster: that server is offline")
	// ErrPeerNotCallable: the owner cannot be called: it runs a version before 1.2.0, or it has no key or no address.
	ErrPeerNotCallable = errors.New("cluster: that server cannot be called for its live view")
	// ErrNoKey: this server has no key (TIMEVAULT_CLUSTER_KEY), so it cannot call another one.
	ErrNoKey = errors.New("cluster: this server has no key for calling the other servers")
	// ErrPeerUnreachable: the call did not get an answer (the network, a timeout, or an answer that is not of TimeVault).
	ErrPeerUnreachable = errors.New("cluster: that server did not answer")
	// ErrPeerBusy: the owner is serving as many calls of other servers as it takes at once.
	ErrPeerBusy = errors.New("cluster: that server is busy")
	// ErrUnauthenticated is what the owner answers for a call whose signature, time, number or caller it does not accept.
	ErrUnauthenticated = errors.New("cluster: the call is not signed by a server of the group")
)

// PeerError is an answer of the owner that is not a success: the HTTP status and the message key of the error (the keys of
// the pages, such as errors.not_found), so that the caller can show the same message as the owner would.
type PeerError struct {
	Status int
	Key    string
}

func (e *PeerError) Error() string {
	return fmt.Sprintf("cluster: the other server answered %d (%s)", e.Status, e.Key)
}

// GenerateKey makes a new key pair: the private key as TIMEVAULT_CLUSTER_KEY holds it (the 32-byte seed in base64) and the
// public key as the register holds it.
func GenerateKey() (private, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Seed()), base64.StdEncoding.EncodeToString(pub), nil
}

// PublicKeyString is the public key of a private key, as the register holds it.
func PublicKeyString(priv ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
}

// ParsePublicKey reads a public key of the register.
func ParsePublicKey(s string) (ed25519.PublicKey, bool) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, false
	}
	return ed25519.PublicKey(b), true
}

// signedText is what a call's signature covers: the method, the path, the hash of the body, the time, the one-time number,
// the caller, the server it is for and the person, one per line. None of them may hold a line break (checked).
func signedText(method, path string, body []byte, unix, nonce, caller, target, person string) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{signatureDomain, method, path, hex.EncodeToString(sum[:]), unix, nonce, caller, target, person}, "\n"))
}

func hasLineBreak(values ...string) bool {
	for _, v := range values {
		if strings.ContainsAny(v, "\r\n") {
			return true
		}
	}
	return false
}

// Call is a call that Verifier accepted: the server that made it and the person it is for ("" for a visitor who is not
// signed in).
type Call struct {
	Caller string
	Person string
}

// Verifier checks the calls that this server receives.
type Verifier struct {
	self string
	// key returns the public key of a server of the register, or false when it is not a server that may call.
	key func(ctx context.Context, name string) (ed25519.PublicKey, bool, error)
	now func() time.Time

	mu   sync.Mutex
	seen map[string]time.Time
}

// NewVerifier returns the Verifier of the server called self; key gives the public keys of the register.
func NewVerifier(self string, key func(ctx context.Context, name string) (ed25519.PublicKey, bool, error), now func() time.Time) *Verifier {
	if now == nil {
		now = time.Now
	}
	return &Verifier{self: self, key: key, now: now, seen: map[string]time.Time{}}
}

// Verify checks the signature, the time, the one-time number, the caller and the target of a call with its body. Every
// refusal is ErrUnauthenticated, wrapped with the reason for the log; the reason is not for the caller.
func (v *Verifier) Verify(ctx context.Context, r *http.Request, body []byte) (Call, error) {
	h := r.Header
	caller, target, unix, nonce, person := h.Get(HeaderCaller), h.Get(HeaderTarget), h.Get(HeaderTime), h.Get(HeaderNonce), h.Get(HeaderPerson)
	refuse := func(reason string) (Call, error) { return Call{}, fmt.Errorf("%w: %s", ErrUnauthenticated, reason) }
	switch {
	case caller == "" || ValidName(caller) != nil:
		return refuse("no valid caller")
	case target != v.self:
		return refuse("the call is for another server")
	case caller == v.self:
		return refuse("a server does not call itself")
	case len(nonce) != 32 || !isHex(nonce):
		return refuse("no valid one-time number")
	case len(person) > 128 || hasLineBreak(person, r.URL.Path):
		return refuse("the person or the path is not valid")
	}
	sec, err := strconv.ParseInt(unix, 10, 64)
	if err != nil {
		return refuse("no valid time")
	}
	now := v.now()
	at := time.Unix(sec, 0)
	if at.Before(now.Add(-ClockWindow)) || at.After(now.Add(ClockWindow)) {
		return refuse("the time of the call is too far from the clock of this server")
	}
	sig, err := base64.StdEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return refuse("no valid signature")
	}
	pub, ok, err := v.key(ctx, caller)
	if err != nil {
		return Call{}, err
	}
	if !ok {
		return refuse("the caller is not a server of the group with a key")
	}
	if !ed25519.Verify(pub, signedText(r.Method, r.URL.Path, body, unix, nonce, caller, target, person), sig) {
		return refuse("the signature does not match")
	}
	// The number is remembered only for a call whose signature is right, so nobody can fill the memory with made-up ones.
	if !v.remember(caller+" "+nonce, at, now) {
		return refuse("the call was seen before")
	}
	return Call{Caller: caller, Person: person}, nil
}

// remember notes a one-time number and says whether it is new. A number is kept for twice the clock window, longer than a
// call that carries it can be accepted.
func (v *Verifier) remember(key string, at, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, dup := v.seen[key]; dup {
		return false
	}
	if len(v.seen) >= maxNonces {
		cut := now.Add(-2 * ClockWindow)
		for k, t := range v.seen {
			if t.Before(cut) {
				delete(v.seen, k)
			}
		}
		if len(v.seen) >= maxNonces {
			n := 0
			for k := range v.seen {
				delete(v.seen, k)
				if n++; n >= maxNonces/2 {
					break
				}
			}
		}
	}
	v.seen[key] = at
	return true
}

func isHex(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil
}

// Client calls the other servers of the group in the name of this one.
type Client struct {
	self string
	key  ed25519.PrivateKey
	http *http.Client
	now  func() time.Time
}

// NewClient returns the client of the server called self with its private key. The calls go directly to the other servers,
// never through a proxy of the environment: they are calls inside the intranet.
func NewClient(self string, key ed25519.PrivateKey) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxIdleConnsPerHost = 4
	return &Client{self: self, key: key, http: &http.Client{Transport: transport}, now: time.Now}
}

// Do calls an operation of the server of entry e for person, sends in as JSON and reads the answer into out. timeout bounds
// the whole call. An answer that is not a success is a *PeerError; no answer is ErrPeerUnreachable.
func (c *Client) Do(ctx context.Context, e Entry, op, person string, timeout time.Duration, in, out any) error {
	switch {
	case c == nil || len(c.key) == 0:
		return ErrNoKey
	case e.State != StateOnline:
		return ErrPeerOffline
	case e.API != PeerAPI || e.APIURL == "" || e.PublicKey == "":
		return ErrPeerNotCallable
	case hasLineBreak(person):
		return errors.New("cluster: the person is not valid")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base := strings.TrimRight(e.APIURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+PeerPath+op, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPeerUnreachable, err)
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return err
	}
	unix, nonce := strconv.FormatInt(c.now().Unix(), 10), hex.EncodeToString(nonceBytes)
	// The owner checks the path as it receives it, after its proxy took the address of its pages off: that is PeerPath+op.
	sig := ed25519.Sign(c.key, signedText(http.MethodPost, PeerPath+op, body, unix, nonce, c.self, e.Name, person))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderCaller, c.self)
	req.Header.Set(HeaderTarget, e.Name)
	req.Header.Set(HeaderTime, unix)
	req.Header.Set(HeaderNonce, nonce)
	req.Header.Set(HeaderPerson, person)
	req.Header.Set(HeaderSignature, base64.StdEncoding.EncodeToString(sig))
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPeerUnreachable, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxPeerBody+1))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPeerUnreachable, err)
	}
	if len(raw) > MaxPeerBody {
		return fmt.Errorf("%w: the answer is too large", ErrPeerUnreachable)
	}
	if resp.StatusCode != http.StatusOK {
		var fail struct {
			Key string `json:"error_key"`
		}
		if json.Unmarshal(raw, &fail) != nil || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
			// Not an answer of TimeVault: a proxy in between, or a server that does not have the API.
			return fmt.Errorf("%w: status %d", ErrPeerUnreachable, resp.StatusCode)
		}
		if resp.StatusCode == http.StatusServiceUnavailable && fail.Key == BusyKey {
			return ErrPeerBusy
		}
		return &PeerError{Status: resp.StatusCode, Key: fail.Key}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: the answer cannot be read: %v", ErrPeerUnreachable, err)
	}
	return nil
}

// BusyKey is the message key of the answer of an owner that serves as many calls of other servers as it takes at once.
const BusyKey = "errors.peer_busy"
