package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"timevault/internal/clientapi"
	"timevault/internal/host"
)

// The channel to a computer: a request waits for its listen, only that computer can answer it, a page that gives up takes
// its request back, and a wake-up ends a listen at once.
func TestTheHostAsksAComputerThatListens(t *testing.T) {
	e := newEnv(t)
	a := e.client(e.host, "ann", "machine-ann")
	b := e.client(e.host, "bob", "machine-bob")
	req := clientapi.Request{Op: clientapi.RequestLive, Live: &clientapi.LiveRequest{SourceID: a.docs.ID}}

	if err := e.host.Ask(ctx, a.s.PC, req, nil); !errors.Is(err, host.ErrComputerOffline) {
		t.Fatalf("a request of a computer that never listened = %v", err)
	}

	// A held listen counts as connected; the request reaches it.
	got := make(chan clientapi.ListenAnswer, 1)
	go func() {
		la, err := e.host.Listen(ctx, a.s.Token, 10*time.Second)
		if err != nil {
			t.Error(err)
		}
		got <- la
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !e.host.Connected(a.s.PC.Name) {
		if time.Now().After(deadline) {
			t.Fatal("a computer that listens is not connected")
		}
		time.Sleep(10 * time.Millisecond)
	}
	answered := make(chan error, 1)
	var dir clientapi.LiveDir
	go func() { answered <- e.host.Ask(ctx, a.s.PC, req, &dir) }()
	var la clientapi.ListenAnswer
	select {
	case la = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("the listen did not bring the request")
	}
	if len(la.Requests) != 1 || la.Requests[0].Live == nil || la.Requests[0].ID == "" {
		t.Fatalf("the listen brought %+v", la)
	}
	id := la.Requests[0].ID
	result, _ := json.Marshal(clientapi.LiveDir{Path: "", Entries: []clientapi.LiveItem{{Name: "a.txt"}}})

	// Another computer cannot answer it.
	if err := e.host.Answer(ctx, b.s.Token, clientapi.AnswerRequest{ID: id, Result: result}); !errors.Is(err, host.ErrMissing) {
		t.Fatalf("an answer of another computer = %v", err)
	}
	if err := e.host.Answer(ctx, a.s.Token, clientapi.AnswerRequest{ID: id, Result: result}); err != nil {
		t.Fatal(err)
	}
	if err := <-answered; err != nil || len(dir.Entries) != 1 || dir.Entries[0].Name != "a.txt" {
		t.Fatalf("Ask = %+v, %v", dir, err)
	}
	if err := e.host.Answer(ctx, a.s.Token, clientapi.AnswerRequest{ID: id, Result: result}); !errors.Is(err, host.ErrMissing) {
		t.Fatalf("a second answer = %v", err)
	}

	// A refusal of the computer.
	go func() { la, _ := e.host.Listen(ctx, a.s.Token, 10*time.Second); got <- la }()
	go func() { answered <- e.host.Ask(ctx, a.s.PC, req, nil) }()
	la = <-got
	if err := e.host.Answer(ctx, a.s.Token, clientapi.AnswerRequest{ID: la.Requests[0].ID, Error: &clientapi.Error{Key: clientapi.ErrNotFound, Message: "no"}}); err != nil {
		t.Fatal(err)
	}
	var ae *host.AnswerError
	if err := <-answered; !errors.As(err, &ae) || ae.Key != clientapi.ErrNotFound {
		t.Fatalf("a refusal = %v", err)
	}

	// A page that gives up takes its request back: the next listen does not bring it.
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := e.host.Ask(short, a.s.PC, req, nil); !errors.Is(err, host.ErrComputerOffline) {
		t.Fatalf("a request that was given up = %v", err)
	}
	if la, err := e.host.Listen(ctx, a.s.Token, 100*time.Millisecond); err != nil || len(la.Requests) != 0 {
		t.Fatalf("the listen after a request was given up = %+v, %v", la, err)
	}

	// A wake-up ends a listen at once.
	go func() { la, _ := e.host.Listen(ctx, a.s.Token, 10*time.Second); got <- la }()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	e.host.Wake(a.s.PC.Name)
	select {
	case la = <-got:
		if !la.Wake || time.Since(start) > 2*time.Second {
			t.Fatalf("the listen after a wake-up = %+v after %s", la, time.Since(start))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a wake-up did not end the listen")
	}
	if _, err := e.host.Listen(ctx, "not-a-token", time.Second); err == nil {
		t.Fatal("a listen without a sign-in was taken")
	}
}
