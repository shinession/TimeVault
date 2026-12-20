package main

import (
	"os"
	"path/filepath"
	"strings"
)

// startsAsClient says whether the program was started as the client on a person's computer (docs/client-plan.md, 3.1):
// without arguments, and with no setting of a server anywhere: no TIMEVAULT_* variable in the environment and no .env file
// in the working directory or next to the program. A server that misses its settings is then not taken for a client only
// when it has none at all.
func startsAsClient(args []string, environ []string, exe, wd string) bool {
	if len(args) > 1 {
		return false
	}
	for _, kv := range environ {
		if strings.HasPrefix(strings.ToUpper(kv), "TIMEVAULT_") {
			return false
		}
	}
	for _, dir := range []string{wd, filepath.Dir(exe)} {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, ".env")); err == nil {
			return false
		}
	}
	return true
}
