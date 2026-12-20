// Package clientapp is the program on a person's computer behind its window (docs/client-plan.md, 3.7): the settings of
// the computer, the sign-in to its host, its folders, and the runner of internal/client that does the work. The window
// (internal/clientui, Windows only) shows View and calls the actions; everything here works without it, so that it can be
// tested against a real host.
package clientapp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"timevault/internal/client"
)

// SettingsFile is the name of the settings file in the folder of the program's data.
const SettingsFile = "client.json"

// Protector keeps the sign-in of the computer unreadable on its disk: on Windows the data protection of the account
// (DPAPI). Protect and Unprotect must be each other's inverse.
type Protector interface {
	Protect(plain []byte) ([]byte, error)
	Unprotect(sealed []byte) ([]byte, error)
}

// Settings are what the program keeps between its runs. A key that this version does not know is kept as it is read, so
// that an older program does not lose what a newer one wrote.
type Settings struct {
	// Host is the address of the pages of the host (such as https://server/tv), HostName its name in the register.
	Host     string `json:"host,omitempty"`
	HostName string `json:"host_name,omitempty"`
	// Client, Owner and OwnerName are the sign-in: the name of the client in the register and the account it belongs to.
	Client    string `json:"client,omitempty"`
	Owner     string `json:"owner,omitempty"`
	OwnerName string `json:"owner_name,omitempty"`
	// Token is the sign-in of the computer, sealed by the Protector and in base64; never the token itself.
	Token string `json:"token,omitempty"`
	// RestoreRoot is the folder below which restores are written.
	RestoreRoot string `json:"restore_root,omitempty"`
	// SearchOff: the person switched the search index of the computer off. Otherwise the computer keeps the NTFS index of
	// its monitored folders, as a server does, so that the pages can search them and show the sizes of folders (1.5.0).
	SearchOff bool `json:"search_off,omitempty"`
	// AutostartSet: the program has set up its start with Windows once; after that it is the person's choice.
	AutostartSet bool `json:"autostart_set,omitempty"`
	// Language of the window: "" (that of Windows), en or zh.
	Language string `json:"language,omitempty"`
	// LastBackup is when each folder (by its number) was backed up last by this computer.
	LastBackup map[string]time.Time `json:"last_backup,omitempty"`
	// Retries are the folders whose last scheduled backup failed, with when it is tried again.
	Retries map[string]client.Retry `json:"retries,omitempty"`
	// Walks are the last complete scans of the folders, for the probe of the index before a scheduled backup.
	Walks map[string]client.Walk `json:"walks,omitempty"`
	// TookOver: the last sign-in took the backups of another computer over, so the folders are off until they are checked.
	TookOver bool `json:"took_over,omitempty"`
	// UpdateVersion and UpdateAt are the last program of the host that was put in place, so that a host whose program
	// is not of the version it says is not downloaded again and again.
	UpdateVersion string    `json:"update_version,omitempty"`
	UpdateAt      time.Time `json:"update_at,omitzero"`

	unknown map[string]json.RawMessage
}

// UnmarshalJSON reads the settings and keeps the keys it does not know.
func (s *Settings) UnmarshalJSON(data []byte) error {
	type plain Settings
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	for _, k := range []string{"host", "host_name", "client", "owner", "owner_name", "token", "restore_root", "search_off",
		"autostart_set", "language", "last_backup", "took_over", "update_version", "update_at", "walks", "retries"} {
		delete(all, k)
	}
	*s = Settings(p)
	if len(all) > 0 {
		s.unknown = all
	}
	return nil
}

// MarshalJSON writes the settings with the keys that were read and not known.
func (s Settings) MarshalJSON() ([]byte, error) {
	type plain Settings
	raw, err := json.Marshal(plain(s))
	if err != nil || len(s.unknown) == 0 {
		return raw, err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	for k, v := range s.unknown {
		if _, ok := all[k]; !ok {
			all[k] = v
		}
	}
	return json.Marshal(all)
}

// Store is the settings file. It is safe for use by several goroutines.
type Store struct {
	path      string
	protector Protector

	mu sync.Mutex
	s  Settings
	// sealed and plain are the last sign-in that was unsealed, so that the window, which asks often, does not unseal it
	// every time.
	sealed, plain string
}

// ErrNoProtector: the settings cannot keep a sign-in without a Protector.
var ErrNoProtector = errors.New("clientapp: there is no way to keep the sign-in unreadable on this computer")

// OpenStore reads the settings in dir, or starts with none when the file is not there.
func OpenStore(dir string, p Protector) (*Store, error) {
	st := &Store{path: filepath.Join(dir, SettingsFile), protector: p}
	raw, err := os.ReadFile(st.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return st, nil
	case err != nil:
		return nil, fmt.Errorf("clientapp: read the settings: %w", err)
	}
	if err := json.Unmarshal(raw, &st.s); err != nil {
		return nil, fmt.Errorf("clientapp: the settings in %s cannot be read: %w", st.path, err)
	}
	return st, nil
}

// Path is where the settings are.
func (st *Store) Path() string { return st.path }

// Get is a copy of the settings.
func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.copyLocked()
}

func (st *Store) copyLocked() Settings {
	s := st.s
	s.LastBackup = make(map[string]time.Time, len(st.s.LastBackup))
	for k, v := range st.s.LastBackup {
		s.LastBackup[k] = v
	}
	s.Retries = make(map[string]client.Retry, len(st.s.Retries))
	for k, v := range st.s.Retries {
		s.Retries[k] = v
	}
	s.Walks = make(map[string]client.Walk, len(st.s.Walks))
	for k, v := range st.s.Walks {
		s.Walks[k] = v
	}
	return s
}

// Update changes the settings and writes them.
func (st *Store) Update(f func(s *Settings)) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.copyLocked()
	f(&next)
	if err := st.write(next); err != nil {
		return err
	}
	st.s = next
	return nil
}

// write puts the settings in place: written to a file of their own and renamed, so that a crash leaves the old ones.
func (st *Store) write(s Settings) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(st.path), 0o700); err != nil {
		return fmt.Errorf("clientapp: write the settings: %w", err)
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("clientapp: write the settings: %w", err)
	}
	if err := os.Rename(tmp, st.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("clientapp: write the settings: %w", err)
	}
	return nil
}

// Token is the sign-in of the computer, or "" when there is none or it cannot be read on this account.
func (st *Store) Token() string {
	st.mu.Lock()
	sealed := st.s.Token
	if sealed != "" && sealed == st.sealed {
		defer st.mu.Unlock()
		return st.plain
	}
	st.mu.Unlock()
	if sealed == "" || st.protector == nil {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return ""
	}
	plain, err := st.protector.Unprotect(raw)
	if err != nil {
		return ""
	}
	st.mu.Lock()
	st.sealed, st.plain = sealed, string(plain)
	st.mu.Unlock()
	return string(plain)
}

// SealToken makes the value of Settings.Token for a sign-in.
func (st *Store) SealToken(token string) (string, error) {
	if st.protector == nil {
		return "", ErrNoProtector
	}
	sealed, err := st.protector.Protect([]byte(token))
	if err != nil {
		return "", fmt.Errorf("clientapp: keep the sign-in: %w", err)
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// LastBackup and SetLastBackup are the client.Schedule of the runner.
func (st *Store) LastBackup(source int64) (time.Time, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	t, ok := st.s.LastBackup[strconv.FormatInt(source, 10)]
	return t, ok
}

// LastWalk, SetLastWalk and ForgetWalk are the client.Walks of the runner.
func (st *Store) LastWalk(source int64) (client.Walk, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	w, ok := st.s.Walks[strconv.FormatInt(source, 10)]
	return w, ok
}

func (st *Store) SetLastWalk(source int64, w client.Walk) {
	w.At = w.At.UTC()
	_ = st.Update(func(s *Settings) {
		if s.Walks == nil {
			s.Walks = map[string]client.Walk{}
		}
		s.Walks[strconv.FormatInt(source, 10)] = w
	})
}

func (st *Store) ForgetWalk(source int64) {
	if _, ok := st.LastWalk(source); !ok {
		return
	}
	_ = st.Update(func(s *Settings) { delete(s.Walks, strconv.FormatInt(source, 10)) })
}

func (st *Store) SetLastBackup(source int64, at time.Time) {
	_ = st.Update(func(s *Settings) {
		if s.LastBackup == nil {
			s.LastBackup = map[string]time.Time{}
		}
		s.LastBackup[strconv.FormatInt(source, 10)] = at.UTC()
		delete(s.Retries, strconv.FormatInt(source, 10))
	})
}

// LastRetry and SetRetry are the rest of the client.Schedule of the runner.
func (st *Store) LastRetry(source int64) (client.Retry, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	r, ok := st.s.Retries[strconv.FormatInt(source, 10)]
	return r, ok
}

func (st *Store) SetRetry(source int64, r client.Retry) {
	r.Next = r.Next.UTC()
	_ = st.Update(func(s *Settings) {
		if s.Retries == nil {
			s.Retries = map[string]client.Retry{}
		}
		s.Retries[strconv.FormatInt(source, 10)] = r
	})
}
