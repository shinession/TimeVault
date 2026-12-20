//go:build windows

package main

import (
	"os"

	"timevault/internal/clientui"
)

// runClient runs the client on a person's computer: its icon, its window and its work.
func runClient(args []string) int {
	exe, err := os.Executable()
	if err != nil {
		clientui.ShowMessage("TimeVault", err.Error(), true)
		return 1
	}
	background := false
	for _, a := range args {
		if a == "--background" {
			background = true
		}
	}
	return clientui.Run(clientui.Options{Version: version, Background: background, Exe: exe, Args: append([]string{"client"}, args...)})
}
