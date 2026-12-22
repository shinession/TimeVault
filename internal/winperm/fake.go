package winperm

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Fake is a computer in memory for the tests of the pages: shares, local groups, accounts and the permissions of folders.
// Inheritance is kept simple: a folder that is not protected gets the entries of the folder above it that are passed on
// to folders (CI). It is safe for concurrent use.
type Fake struct {
	mu       sync.Mutex
	DomainOf string
	accounts map[string]Principal // lower-case name -> account
	shares   map[string]*Share    // lower-case name
	folders  map[string]*fakeFolder
	groups   map[string]*fakeGroup
	// Gate, when set, holds every SetFolderACL until it can receive from it: a test sees a write that runs.
	Gate chan struct{}
	// Writes counts the calls of SetFolderACL that wrote.
	Writes int
	// Fail, when set, is returned by every call that changes something.
	Fail error
	// ReadErr, when set, is returned by Shares and Groups (a service without administrator rights).
	ReadErr error
}

type fakeFolder struct {
	protected bool
	explicit  []Entry
}

type fakeGroup struct {
	g       Group
	members []Principal
}

// NewFake makes a computer of the domain CO with SYSTEM, Administrators, Authenticated Users and Everyone, and the
// builtin group Administrators.
func NewFake() *Fake {
	f := &Fake{DomainOf: "CO", accounts: map[string]Principal{}, shares: map[string]*Share{}, folders: map[string]*fakeFolder{},
		groups: map[string]*fakeGroup{}}
	f.AddAccount(Principal{SID: SIDSystem, Name: `NT AUTHORITY\SYSTEM`, Kind: KindWellKnown})
	f.AddAccount(Principal{SID: SIDAdministrators, Name: `BUILTIN\Administrators`, Kind: KindAlias})
	f.AddAccount(Principal{SID: SIDAuthenticatedUsers, Name: `NT AUTHORITY\Authenticated Users`, Kind: KindWellKnown})
	f.AddAccount(Principal{SID: SIDEveryone, Name: `Everyone`, Kind: KindWellKnown})
	f.groups["administrators"] = &fakeGroup{g: Group{Name: "Administrators", SID: SIDAdministrators, Builtin: true, Comment: "Administrators have complete and unrestricted access"}}
	return f
}

// AddAccount makes an account or a group known by its name; the part after the backslash is a name too.
func (f *Fake) AddAccount(p Principal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts[strings.ToLower(p.Name)] = p
	if _, short, ok := strings.Cut(p.Name, `\`); ok {
		if _, taken := f.accounts[strings.ToLower(short)]; !taken {
			f.accounts[strings.ToLower(short)] = p
		}
	}
}

// AddFolder makes a folder with its own entries.
func (f *Fake) AddFolder(path string, protected bool, explicit ...Entry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.folders[key(path)] = &fakeFolder{protected: protected, explicit: slices.Clone(explicit)}
}

// SetUses sets the number of connections of a share.
func (f *Fake) SetUses(name string, uses int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.shares[strings.ToLower(name)]; ok {
		s.Uses = uses
	}
}

func key(path string) string { return strings.ToLower(filepath.Clean(path)) }

func (f *Fake) Domain() string { return f.DomainOf }

func (f *Fake) Lookup(name string) (Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range f.accounts {
		if strings.EqualFold(p.SID, n) {
			return p, nil
		}
	}
	if p, ok := f.accounts[n]; ok {
		return p, nil
	}
	return Principal{}, fmt.Errorf("%w: %s", ErrUnknownAccount, name)
}

func (f *Fake) byName(sid string) Principal {
	for _, p := range f.accounts {
		if p.SID == sid {
			return p
		}
	}
	return Principal{SID: sid, Name: sid, Kind: KindUnknown}
}

func (f *Fake) Shares() ([]Share, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ReadErr != nil {
		return nil, f.ReadErr
	}
	out := []Share{}
	for _, s := range f.shares {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b Share) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

func (f *Fake) Share(name string) (Share, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.shares[strings.ToLower(name)]
	if !ok {
		return Share{}, fmt.Errorf("the share %s: %w", name, ErrNotFound)
	}
	return *s, nil
}

func (f *Fake) AddShare(name, path, remark string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	if _, ok := f.shares[strings.ToLower(name)]; ok {
		return fmt.Errorf("sharing %s: %w", name, ErrExists)
	}
	f.shares[strings.ToLower(name)] = &Share{Name: name, Path: path, Remark: remark, Permissions: ACL{Entries: []Entry{
		{Principal: f.byName(SIDAuthenticatedUsers), Mask: MaskFull},
	}}}
	return nil
}

func (f *Fake) SetShare(name, remark string, perms []Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	s, ok := f.shares[strings.ToLower(name)]
	if !ok {
		return fmt.Errorf("the share %s: %w", name, ErrNotFound)
	}
	s.Remark = remark
	if perms == nil {
		return nil
	}
	if _, err := DACL(false, perms); err != nil {
		return err
	}
	s.Permissions = ACL{Entries: f.named(Canonical(perms))}
	return nil
}

// named gives the entries the names the fake knows, as Windows would when they are read back.
func (f *Fake) named(entries []Entry) []Entry {
	out := slices.Clone(entries)
	for i := range out {
		if out[i].Other == 0 {
			out[i].Principal = f.byName(out[i].Principal.SID)
		}
	}
	return out
}

func (f *Fake) DeleteShare(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	if _, ok := f.shares[strings.ToLower(name)]; !ok {
		return fmt.Errorf("the share %s: %w", name, ErrNotFound)
	}
	delete(f.shares, strings.ToLower(name))
	return nil
}

// acl is the list of a folder: its own entries, then those it takes from the folders above.
func (f *Fake) acl(path string) (ACL, bool) {
	fo, ok := f.folders[key(path)]
	if !ok {
		return ACL{}, false
	}
	out := ACL{Protected: fo.protected, Entries: f.named(fo.explicit)}
	if fo.protected {
		return out, true
	}
	parent := filepath.Dir(filepath.Clean(path))
	if parent == filepath.Clean(path) {
		return out, true
	}
	if up, ok := f.acl(parent); ok {
		for _, e := range up.Entries {
			if e.Flags&FlagContainerInherit == 0 {
				continue
			}
			e.Flags = (e.Flags &^ FlagInheritOnly) | FlagInherited
			out.Entries = append(out.Entries, e)
		}
	}
	return out, true
}

func (f *Fake) FolderACL(path string) (ACL, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.acl(path)
	if !ok {
		return ACL{}, fmt.Errorf("reading the permissions of %s: %w", path, ErrNotFound)
	}
	return a, nil
}

func (f *Fake) SetFolderACL(path string, protected bool, explicit []Entry) error {
	if f.Gate != nil {
		<-f.Gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	fo, ok := f.folders[key(path)]
	if !ok {
		return fmt.Errorf("writing the permissions of %s: %w", path, ErrNotFound)
	}
	if _, err := DACL(protected, explicit); err != nil {
		return err
	}
	fo.protected, fo.explicit = protected, Canonical(slices.Clone(explicit))
	f.Writes++
	return nil
}

// AddGroupWith makes a local group with members (a test's starting point).
func (f *Fake) AddGroupWith(g Group, members ...Principal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.groups[strings.ToLower(g.Name)] = &fakeGroup{g: g, members: slices.Clone(members)}
}

func (f *Fake) Groups() ([]Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ReadErr != nil {
		return nil, f.ReadErr
	}
	out := []Group{}
	for _, g := range f.groups {
		out = append(out, g.g)
	}
	slices.SortFunc(out, func(a, b Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

func (f *Fake) Group(name string) (Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[strings.ToLower(name)]
	if !ok {
		return Group{}, fmt.Errorf("the group %s: %w", name, ErrNotFound)
	}
	return g.g, nil
}

func (f *Fake) Members(group string) ([]Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[strings.ToLower(group)]
	if !ok {
		return nil, fmt.Errorf("the group %s: %w", group, ErrNotFound)
	}
	return slices.Clone(g.members), nil
}

func (f *Fake) AddGroup(name, comment string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	if _, ok := f.groups[strings.ToLower(name)]; ok {
		return fmt.Errorf("adding the group %s: %w", name, ErrExists)
	}
	sid := fmt.Sprintf("S-1-5-21-1-2-3-%d", 1000+len(f.groups))
	f.groups[strings.ToLower(name)] = &fakeGroup{g: Group{Name: name, Comment: comment, SID: sid}}
	p := Principal{SID: sid, Name: "TESTPC\\" + name, Kind: KindAlias}
	f.accounts[strings.ToLower(p.Name)] = p
	f.accounts[strings.ToLower(name)] = p
	return nil
}

func (f *Fake) DeleteGroup(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	if _, ok := f.groups[strings.ToLower(name)]; !ok {
		return fmt.Errorf("deleting the group %s: %w", name, ErrNotFound)
	}
	delete(f.groups, strings.ToLower(name))
	return nil
}

func (f *Fake) AddMember(group, sid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	g, ok := f.groups[strings.ToLower(group)]
	if !ok {
		return fmt.Errorf("adding a member to %s: %w", group, ErrNotFound)
	}
	if slices.ContainsFunc(g.members, func(p Principal) bool { return p.SID == sid }) {
		return fmt.Errorf("adding a member to %s: %w", group, ErrExists)
	}
	g.members = append(g.members, f.byName(sid))
	return nil
}

func (f *Fake) RemoveMember(group, sid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail != nil {
		return f.Fail
	}
	g, ok := f.groups[strings.ToLower(group)]
	if !ok {
		return fmt.Errorf("removing a member from %s: %w", group, ErrNotFound)
	}
	i := slices.IndexFunc(g.members, func(p Principal) bool { return p.SID == sid })
	if i < 0 {
		return fmt.Errorf("removing a member from %s: %w", group, ErrNotFound)
	}
	g.members = slices.Delete(g.members, i, i+1)
	return nil
}
