// Package client is the side of the client on a person's computer that talks to its host (docs/client-plan.md, 3.4 and
// 3.7): the calls of the protocol (internal/clientapi), and the catalog of the computer over HTTP, so that the backup
// engine of internal/backup runs on the computer against the catalog that the host keeps. The program around it (the
// runner of the jobs, the rights, the window, the update) is still to come.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"timevault/internal/catalog"
	"timevault/internal/clientapi"
	"timevault/internal/repository"
)

// Conn is the connection of a computer to its host: the address of the host's pages (such as http://server/tv) and the
// sign-in of the computer.
type Conn struct {
	Base  string
	Token string
	// HTTP makes the calls; nil means http.DefaultClient.
	HTTP *http.Client
}

// APIError is a call that the host refused or failed: Key is one of the keys of clientapi.Error. An error with the key
// not_found is also catalog.ErrNotFound, so that the engine reads it as it reads the catalog of its own process.
type APIError struct {
	Status       int
	Key, Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("client: the host answered %d %s: %s", e.Status, e.Key, e.Message)
}

// Unwrap makes an answer not_found catalog.ErrNotFound.
func (e *APIError) Unwrap() error {
	if e.Key == clientapi.ErrNotFound {
		return catalog.ErrNotFound
	}
	return nil
}

func (c *Conn) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// post sends one call and returns the answer when the host accepted it; the caller closes its body.
func (c *Conn) post(ctx context.Context, op string, in any) (*http.Response, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("client: encode the call %s: %w", op, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.Base, "/")+clientapi.Path+op, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: call %s: %w", op, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	return resp, nil
}

// apiError reads the refusal in an answer that is not 200.
func apiError(resp *http.Response) error {
	var e clientapi.Error
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(raw, &e) != nil || e.Key == "" {
		e = clientapi.Error{Key: clientapi.ErrInternal, Message: strings.TrimSpace(string(raw))}
	}
	return &APIError{Status: resp.StatusCode, Key: e.Key, Message: e.Message}
}

// decode reads a JSON answer.
func decode(r io.Reader, out any) error { return json.NewDecoder(r).Decode(out) }

// Download reads an object of the computer from the host, from the byte from on (Range), so that a restore of a large file
// that broke goes on where it stopped. The caller closes the reader.
func (c *Conn) Download(ctx context.Context, hash repository.Hash, from int64) (io.ReadCloser, error) {
	body, err := json.Marshal(clientapi.ContentDownloadRequest{Hash: hash.String()})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.Base, "/")+clientapi.Path+clientapi.OpContentDownload, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if from > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(from, 10)+"-")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: download %s: %w", hash, err)
	}
	want := http.StatusOK
	if from > 0 {
		want = http.StatusPartialContent
	}
	if resp.StatusCode != want {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	return resp.Body, nil
}

// Call sends one call of the protocol and decodes the answer into out (nil: the answer is not read).
func (c *Conn) Call(ctx context.Context, op string, in, out any) error {
	resp, err := c.post(ctx, op, in)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := decode(resp.Body, out); err != nil {
		return fmt.Errorf("client: the answer to %s is not what it should be: %w", op, err)
	}
	return nil
}
