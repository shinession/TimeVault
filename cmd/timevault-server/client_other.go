//go:build !windows

package main

import (
	"fmt"
	"os"
)

// runClient: the client runs on Windows only.
func runClient([]string) int {
	fmt.Fprintln(os.Stderr, "the TimeVault client runs on Windows only")
	return 2
}
