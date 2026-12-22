package server

import "time"

// SetPermWait changes how long a change of the permissions of a folder is waited for, for the tests of the Permissions
// pages; the returned function puts it back.
func SetPermWait(d time.Duration) (restore func()) {
	old := permWait
	permWait = d
	return func() { permWait = old }
}
