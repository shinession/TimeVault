// Package vss makes a snapshot of a volume with the Volume Shadow Copy Service, so that a backup can read files that
// programs have open and finds every file as it was at one moment.
//
// The snapshot is made for this process alone (VSS_CTX_FILE_SHARE_BACKUP, auto-release): Windows removes it when the process lets go
// of it or ends, whatever the way. Nothing is ever deleted through vssadmin or WMI, which security software takes for the
// work of ransomware.
package vss

import "sync"

// Snapshot is a snapshot of the volume of one folder.
type Snapshot struct {
	path string
	once sync.Once
	done func()
}

// Path is the folder in the snapshot.
func (s *Snapshot) Path() string { return s.path }

// Close removes the snapshot. It is safe to call more than once.
func (s *Snapshot) Close() { s.once.Do(s.close) }
