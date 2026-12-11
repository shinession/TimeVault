package cluster

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// peerPair is two servers, alpha and beta, with their keys: alpha calls beta, whose verifier knows alpha's public key.
type peerPair struct {
	alphaKey, betaKey ed25519.PrivateKey
	now               time.Time
	verifier          *Verifier
	keys              map[string]ed25519.PublicKey
}

func newPeerPair(t *testing.T) *peerPair {
	t.Helper()
	p := &peerPair{now: time.Unix(1_800_000_000, 0)}
	_, p.alphaKey, _ = ed25519.GenerateKey(nil)
	_, p.betaKey, _ = ed25519.GenerateKey(nil)
	p.keys = map[string]ed25519.PublicKey{"alpha": p.alphaKey.Public().(ed25519.PublicKey)}
	p.verifier = NewVerifier("beta", func(_ context.Context, name string) (ed25519.PublicKey, bool, error) {
		k, ok := p.keys[name]
		return k, ok, nil
	}, func() time.Time { return p.now })
	return p
}

// signedRequest is a call of alpha to beta as Client.Do makes it, before it is sent.
func (p *peerPair) signedRequest(t *testing.T, op, person string, body []byte, at time.Time) *http.Request {
	t.Helper()
	return p.signedBy(t, "alpha", p.alphaKey, "beta", op, person, body, at)
}

// signedBy is a call that a server signs with a key for a target, as Client.Do makes it, before it is sent to beta.
func (p *peerPair) signedBy(t *testing.T, caller string, key ed25519.PrivateKey, target, op, person string, body []byte, at time.Time) *http.Request {
	t.Helper()
	c := NewClient(caller, key)
	c.now = func() time.Time { return at }
	var captured *http.Request
	var capturedBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = r.Clone(context.Background())
		capturedBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	var in json.RawMessage = body
	var out map[string]any
	e := Entry{Server: Server{Name: target, APIURL: srv.URL + "/tv", PublicKey: PublicKeyString(p.betaKey), API: PeerAPI}, State: StateOnline}
	if err := c.Do(context.Background(), e, op, person, 5*time.Second, in, &out); err != nil {
		t.Fatal(err)
	}
	if captured.URL.Path != "/tv"+PeerPath+op {
		t.Fatalf("the call went to %s", captured.URL.Path)
	}
	// What the owner sees after its proxy took the address of its pages off.
	captured.URL.Path = PeerPath + op
	captured.Body = io.NopCloser(bytes.NewReader(capturedBody))
	return captured
}

func body(r *http.Request) []byte {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	return b
}

func TestAVerifiedCallSaysWhoCalledAndForWhom(t *testing.T) {
	p := newPeerPair(t)
	r := p.signedRequest(t, OpLive, "E12345", []byte(`{"SourceID":5}`), p.now)
	call, err := p.verifier.Verify(context.Background(), r, body(r))
	if err != nil {
		t.Fatal(err)
	}
	if call.Caller != "alpha" || call.Person != "E12345" {
		t.Fatalf("call = %+v", call)
	}
	// A visitor who is not signed in is the empty person.
	r = p.signedRequest(t, OpSearch, "", []byte(`{}`), p.now)
	if call, err = p.verifier.Verify(context.Background(), r, body(r)); err != nil || call.Person != "" {
		t.Fatalf("call = %+v, %v", call, err)
	}
}

// Everything the signature covers is checked: a call changed on the way, or made up, is refused, and every refusal is the
// same error to the caller.
func TestAChangedOrMadeUpCallIsRefused(t *testing.T) {
	p := newPeerPair(t)
	cases := map[string]func(r *http.Request, b []byte) []byte{
		"another body":            func(r *http.Request, b []byte) []byte { return []byte(`{"SourceID":6}`) },
		"another operation":       func(r *http.Request, b []byte) []byte { r.URL.Path = PeerPath + OpSearch; return b },
		"another method":          func(r *http.Request, b []byte) []byte { r.Method = http.MethodPut; return b },
		"another person":          func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderPerson, "E99999"); return b },
		"no person, as a visitor": func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderPerson, ""); return b },
		"another time":            func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderTime, "1800000001"); return b },
		"another number":          func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderNonce, strings.Repeat("ab", 16)); return b },
		"for another server":      func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderTarget, "gamma"); return b },
		"from an unknown server":  func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderCaller, "gamma"); return b },
		"from the server itself":  func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderCaller, "beta"); return b },
		"without a signature":     func(r *http.Request, b []byte) []byte { r.Header.Del(HeaderSignature); return b },
		"with a signature that is cut": func(r *http.Request, b []byte) []byte {
			r.Header.Set(HeaderSignature, r.Header.Get(HeaderSignature)[:20])
			return b
		},
		"a person with a line break": func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderPerson, "E1\nE2"); return b },
		"a caller that is no name":   func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderCaller, "Alpha One"); return b },
		"a number that is no number": func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderNonce, "x"); return b },
		"a time that is no time":     func(r *http.Request, b []byte) []byte { r.Header.Set(HeaderTime, "soon"); return b },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := p.signedRequest(t, OpLive, "E12345", []byte(`{"SourceID":5}`), p.now)
			b := change(r, body(r))
			if _, err := p.verifier.Verify(context.Background(), r, b); !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("Verify = %v, want ErrUnauthenticated", err)
			}
		})
	}
}

// A call that is rightly signed but is for another server, or that a server makes to itself, is refused as well.
func TestARightlySignedCallForAnotherServerOrFromItselfIsRefused(t *testing.T) {
	p := newPeerPair(t)
	r := p.signedBy(t, "alpha", p.alphaKey, "gamma", OpLive, "", []byte(`{}`), p.now)
	if _, err := p.verifier.Verify(context.Background(), r, body(r)); !errors.Is(err, ErrUnauthenticated) || !strings.Contains(err.Error(), "another server") {
		t.Fatalf("a call for gamma = %v", err)
	}
	p.keys["beta"] = p.betaKey.Public().(ed25519.PublicKey)
	r = p.signedBy(t, "beta", p.betaKey, "beta", OpLive, "", []byte(`{}`), p.now)
	if _, err := p.verifier.Verify(context.Background(), r, body(r)); !errors.Is(err, ErrUnauthenticated) || !strings.Contains(err.Error(), "itself") {
		t.Fatalf("a call of beta to itself = %v", err)
	}
}

func TestACallSignedWithAnotherKeyIsRefused(t *testing.T) {
	p := newPeerPair(t)
	r := p.signedRequest(t, OpLive, "", []byte(`{}`), p.now)
	// The register now says another key for alpha, as after a new key that the owner has read.
	_, other, _ := ed25519.GenerateKey(nil)
	p.keys["alpha"] = other.Public().(ed25519.PublicKey)
	if _, err := p.verifier.Verify(context.Background(), r, body(r)); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Verify = %v", err)
	}
}

func TestACallIsAcceptedOnceAndOnlyWithinTheClockWindow(t *testing.T) {
	p := newPeerPair(t)
	r := p.signedRequest(t, OpLive, "", []byte(`{}`), p.now)
	b := body(r)
	if _, err := p.verifier.Verify(context.Background(), r, b); err != nil {
		t.Fatal(err)
	}
	if _, err := p.verifier.Verify(context.Background(), r, b); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("a repeated call = %v", err)
	}
	for _, skew := range []time.Duration{ClockWindow - time.Second, -(ClockWindow - time.Second)} {
		r := p.signedRequest(t, OpLive, "", []byte(`{}`), p.now.Add(skew))
		if _, err := p.verifier.Verify(context.Background(), r, body(r)); err != nil {
			t.Fatalf("a call %v away = %v", skew, err)
		}
	}
	for _, skew := range []time.Duration{ClockWindow + 2*time.Second, -(ClockWindow + 2*time.Second)} {
		r := p.signedRequest(t, OpLive, "", []byte(`{}`), p.now.Add(skew))
		if _, err := p.verifier.Verify(context.Background(), r, body(r)); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("a call %v away = %v", skew, err)
		}
	}
}

func TestTheMemoryOfTheCallsStaysBounded(t *testing.T) {
	p := newPeerPair(t)
	now := p.now
	for i := 0; i < maxNonces+10; i++ {
		if !p.verifier.remember("alpha "+strconv.Itoa(i), now, now) {
			t.Fatalf("number %d was taken for a repeated one", i)
		}
	}
	if n := len(p.verifier.seen); n > maxNonces {
		t.Fatalf("%d numbers are remembered", n)
	}
}

func TestTheClientSaysWhyItDidNotCall(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(nil)
	c := NewClient("alpha", key)
	online := Server{Name: "beta", APIURL: "http://127.0.0.1:1/tv", PublicKey: PublicKeyString(key), API: PeerAPI}
	cases := []struct {
		name string
		c    *Client
		e    Entry
		want error
	}{
		{"no key", NewClient("alpha", nil), Entry{Server: online, State: StateOnline}, ErrNoKey},
		{"offline", c, Entry{Server: online, State: StateOffline}, ErrPeerOffline},
		{"an earlier version", c, Entry{Server: Server{Name: "beta", APIURL: online.APIURL, PublicKey: online.PublicKey}, State: StateOnline}, ErrPeerNotCallable},
		{"no address", c, Entry{Server: Server{Name: "beta", PublicKey: online.PublicKey, API: PeerAPI}, State: StateOnline}, ErrPeerNotCallable},
		{"no public key", c, Entry{Server: Server{Name: "beta", APIURL: online.APIURL, API: PeerAPI}, State: StateOnline}, ErrPeerNotCallable},
		{"nothing listens", c, Entry{Server: online, State: StateOnline}, ErrPeerUnreachable},
	}
	for _, tc := range cases {
		var out map[string]any
		if err := tc.c.Do(context.Background(), tc.e, OpLive, "", time.Second, map[string]any{}, &out); !errors.Is(err, tc.want) {
			t.Errorf("%s: Do = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestTheClientReadsTheAnswersOfTheOwner(t *testing.T) {
	_, key, _ := ed25519.GenerateKey(nil)
	var status atomic.Int32
	var contentType, answer atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType.Load().(string))
		w.WriteHeader(int(status.Load()))
		_, _ = w.Write([]byte(answer.Load().(string)))
	}))
	defer srv.Close()
	e := Entry{Server: Server{Name: "beta", APIURL: srv.URL, PublicKey: PublicKeyString(key), API: PeerAPI}, State: StateOnline}
	c := NewClient("alpha", key)
	try := func(code int, ct, text string) (map[string]any, error) {
		status.Store(int32(code))
		contentType.Store(ct)
		answer.Store(text)
		var out map[string]any
		err := c.Do(context.Background(), e, OpLive, "", time.Second, map[string]any{}, &out)
		return out, err
	}
	if out, err := try(200, "application/json", `{"Total":3}`); err != nil || out["Total"] != float64(3) {
		t.Fatalf("a success = %v, %v", out, err)
	}
	var pe *PeerError
	if _, err := try(404, "application/json; charset=utf-8", `{"error_key":"errors.not_found"}`); !errors.As(err, &pe) || pe.Status != 404 || pe.Key != "errors.not_found" {
		t.Fatalf("a refusal = %v", err)
	}
	if _, err := try(503, "application/json", `{"error_key":"`+BusyKey+`"}`); !errors.Is(err, ErrPeerBusy) {
		t.Fatalf("a busy owner = %v", err)
	}
	if _, err := try(502, "text/html", `<html>Bad Gateway</html>`); !errors.Is(err, ErrPeerUnreachable) {
		t.Fatalf("an answer of a proxy = %v", err)
	}
	if _, err := try(200, "application/json", `not json`); !errors.Is(err, ErrPeerUnreachable) {
		t.Fatalf("an answer that cannot be read = %v", err)
	}
	if _, err := try(200, "application/json", `"`+strings.Repeat("x", MaxPeerBody+10)+`"`); !errors.Is(err, ErrPeerUnreachable) || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("an answer that is too large = %v", err)
	}
}

func TestKeysAreWrittenAndReadAsTheRegisterHoldsThem(t *testing.T) {
	private, public, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	seed, err := base64.StdEncoding.DecodeString(private)
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatalf("private key %d bytes, %v", len(seed), err)
	}
	key := ed25519.NewKeyFromSeed(seed)
	if PublicKeyString(key) != public {
		t.Fatal("the public key does not belong to the private key")
	}
	if k, ok := ParsePublicKey(public); !ok || !k.Equal(key.Public()) {
		t.Fatal("the public key cannot be read back")
	}
	for _, bad := range []string{"", "not base64", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if _, ok := ParsePublicKey(bad); ok {
			t.Errorf("ParsePublicKey(%q) was accepted", bad)
		}
	}
}
