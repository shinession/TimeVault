//go:build !windows

package vss

import (
	"context"
	"errors"
)

// Open is only available on Windows.
func Open(context.Context, string) (*Snapshot, error) {
	return nil, errors.New("vss: snapshots need Windows")
}

func (s *Snapshot) close() {}
