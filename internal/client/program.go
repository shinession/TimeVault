package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"timevault/internal/clientapi"
	"timevault/internal/update"
)

// ProgramSource is the program that the host offers to its computers, as an update.Source: the computer downloads it with
// update.Download, which checks its size and SHA-256, and puts it in place with update.Swap (docs/client-plan.md, 3.7).
type ProgramSource struct {
	Conn *Conn
}

var _ update.Source = ProgramSource{}

// Address is the host, without the sign-in.
func (p ProgramSource) Address() string {
	return strings.TrimRight(p.Conn.Base, "/") + clientapi.Path + clientapi.OpProgram
}

// Manifest asks the host which program it offers.
func (p ProgramSource) Manifest(ctx context.Context) (update.Manifest, error) {
	var a clientapi.ProgramAnswer
	if err := p.Conn.Call(ctx, clientapi.OpProgram, struct{}{}, &a); err != nil {
		return update.Manifest{}, err
	}
	raw, err := json.Marshal(update.Manifest{LatestVersion: a.Version, SHA256: a.SHA256, Size: a.Size, PackageURL: clientapi.OpProgramDownload})
	if err != nil {
		return update.Manifest{}, err
	}
	// The manifest is checked as a release manifest is: the version, the hash and the size.
	return update.ParseManifest(raw)
}

// Open downloads the program.
func (p ProgramSource) Open(ctx context.Context, m update.Manifest) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.Conn.Base, "/")+clientapi.Path+clientapi.OpProgramDownload,
		bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Conn.Token)
	resp, err := p.Conn.http().Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("client: download the program: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, 0, apiError(resp)
	}
	if got := resp.Header.Get("X-Content-SHA256"); got != "" && !strings.EqualFold(got, m.SHA256) {
		resp.Body.Close()
		return nil, 0, fmt.Errorf("%w: the host changed its program while it was asked for", update.ErrMismatch)
	}
	return resp.Body, resp.ContentLength, nil
}
