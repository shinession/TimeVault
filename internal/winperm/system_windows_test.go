//go:build windows

package winperm

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// These tests ask the real Windows. They read the accounts, groups and shares and change the permissions of folders of
// the test's own temporary folder only: they do not make shares or groups (ADR 0024: that part is tested by hand).

func currentUser(t *testing.T) Principal {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Native().Lookup(u.User.Sid.String())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLookupNamesAccountsAndGroups(t *testing.T) {
	sys := Native()
	p, err := sys.Lookup(SIDAdministrators)
	if err != nil || p.Kind != KindAlias || p.SID != SIDAdministrators {
		t.Fatalf("administrators = %+v %v", p, err)
	}
	byName, err := sys.Lookup(p.Name)
	if err != nil || byName.SID != SIDAdministrators {
		t.Fatalf("by the name %q = %+v %v", p.Name, byName, err)
	}
	if p, err := sys.Lookup(SIDSystem); err != nil || p.Kind != KindWellKnown {
		t.Fatalf("system = %+v %v", p, err)
	}
	if _, err := sys.Lookup("no-such-account-tv-0024"); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("unknown: err = %v", err)
	}
	if _, err := sys.Lookup(" "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty: err = %v", err)
	}
}

func TestThePermissionsOfAFolderAreReadAndWritten(t *testing.T) {
	sys := Native()
	me := currentUser(t)
	root := filepath.Join(t.TempDir(), "team")
	child := filepath.Join(root, "sub")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	before, err := sys.FolderACL(root)
	if err != nil {
		t.Fatal(err)
	}
	if before.Protected || len(before.Inherited()) == 0 {
		t.Fatalf("a new folder takes the permissions of its parent: %+v", before)
	}
	everyone, err := sys.Lookup(SIDEveryone)
	if err != nil {
		t.Fatal(err)
	}
	own := []Entry{
		{Principal: me, Mask: MaskFull, Flags: FlagsStandard},
		{Principal: Principal{SID: SIDSystem}, Mask: MaskFull, Flags: FlagsStandard},
		{Principal: Principal{SID: SIDAdministrators}, Mask: MaskFull, Flags: FlagsStandard},
		{Principal: everyone, Mask: MaskRead, Flags: FlagsStandard},
	}
	if err := sys.SetFolderACL(root, true, own); err != nil {
		t.Fatal(err)
	}
	after, err := sys.FolderACL(root)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Protected || len(after.Inherited()) != 0 || len(after.Explicit()) != 4 || after.Rev() == before.Rev() {
		t.Fatalf("after = %+v", after)
	}
	levels := map[string]Level{}
	for _, e := range after.Explicit() {
		levels[e.Principal.SID] = e.FolderLevel()
	}
	if levels[me.SID] != LevelFull || levels[SIDEveryone] != LevelRead || levels[SIDSystem] != LevelFull {
		t.Fatalf("levels = %v", levels)
	}
	// Windows passed the change on to the folder below.
	below, err := sys.FolderACL(child)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(below.Inherited(), func(e Entry) bool { return e.Principal.SID == SIDEveryone && e.FolderLevel() == LevelRead }) {
		t.Fatalf("the folder below did not get the entry of Everyone: %+v", below)
	}
	// The plan of the editor reads what Windows has, and writes it back.
	plan, err := PlanFolder(after, Edit{Rev: after.Rev(), Changes: []EntryChange{{Index: indexOf(after.Explicit(), SIDEveryone), Remove: true}}, Inherit: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := sys.SetFolderACL(root, plan.Protected, plan.Explicit); err != nil {
		t.Fatal(err)
	}
	again, err := sys.FolderACL(root)
	if err != nil {
		t.Fatal(err)
	}
	if again.Protected || len(again.Inherited()) == 0 || slices.ContainsFunc(again.Explicit(), func(e Entry) bool { return e.Principal.SID == SIDEveryone }) {
		t.Fatalf("again = %+v", again)
	}
	if _, err := sys.FolderACL(filepath.Join(root, "missing")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing folder: err = %v", err)
	}
}

func indexOf(entries []Entry, sid string) int {
	return slices.IndexFunc(entries, func(e Entry) bool { return e.Principal.SID == sid })
}

// Listing is open to every account for the local groups; the shares with their permissions need administrator rights,
// which a test run usually does not have.
func TestTheGroupsAndSharesOfTheComputerAreListed(t *testing.T) {
	sys := Native()
	groups, err := sys.Groups()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(groups, func(g Group) bool { return g.SID == SIDAdministrators })
	if i < 0 || !groups[i].Builtin {
		t.Fatalf("no builtin Administrators among %+v", groups)
	}
	if g, err := sys.Group(groups[i].Name); err != nil || g.SID != SIDAdministrators {
		t.Fatalf("group = %+v %v", g, err)
	}
	if _, err := sys.Group("no-such-group-tv-0024"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing group: err = %v", err)
	}
	if members, err := sys.Members(groups[i].Name); err != nil && !errors.Is(err, ErrNotAdmin) {
		t.Fatalf("members: %v", err)
	} else if err == nil && len(members) == 0 {
		t.Fatal("Administrators has no member")
	}
	shares, err := sys.Shares()
	switch {
	case errors.Is(err, ErrNotAdmin):
		t.Log("not an administrator: the shares were not listed")
	case err != nil:
		t.Fatal(err)
	default:
		for _, s := range shares {
			if special(s.Name) {
				t.Errorf("a share of Windows itself is listed: %s", s.Name)
			}
		}
	}
	if _, err := sys.Share("ADMIN$"); err == nil {
		t.Fatal("ADMIN$ is read as an ordinary share")
	}
	_ = sys.Domain()
}
