package winperm

import (
	"fmt"
	"slices"
	"strings"
)

// EntryChange is what the editor does with one entry of the folder or share itself, by its place in ACL.Explicit():
// take it away, give it another level, or (neither) keep it as it is.
type EntryChange struct {
	Index  int
	Remove bool
	Level  Level // "" keeps the entry as it is
}

// Edit is a change of the permissions of a folder or a share, as the editor sends it.
type Edit struct {
	// Rev is ACL.Rev of the list the form was made from.
	Rev     string
	Changes []EntryChange
	// Add, when its Principal has a SID, is a new "allow" entry with AddLevel.
	Add      Principal
	AddLevel Level
	// Inherit says that the folder takes the permissions of the folder above it; not used for a share.
	Inherit bool
}

// Plan is what a change writes.
type Plan struct {
	Protected bool
	// Explicit are the entries of the folder or share itself, in the order Windows wants them.
	Explicit []Entry
	// Kept are SYSTEM and Administrators entries that the plan added because they would not have had full control
	// otherwise (ADR 0024).
	Kept []Entry
	// Changed says whether the plan differs from what Windows has now.
	Changed bool
}

// PlanFolder works out what a change of the permissions of a folder writes. It refuses (ErrChanged) when Windows no
// longer has the list the form was made from, and (ErrInvalid) a change that would leave SYSTEM or Administrators without
// full control of the folder; when they would lose it otherwise, it adds an entry that gives it to them (Plan.Kept).
// Switching inheritance off copies the inherited entries into the folder's own, as Windows does.
func PlanFolder(cur ACL, e Edit) (Plan, error) {
	if !cur.Editable() {
		return Plan{}, ErrNotEditable
	}
	if e.Rev != cur.Rev() {
		return Plan{}, ErrChanged
	}
	explicit, err := applyChanges(cur.Explicit(), e, true)
	if err != nil {
		return Plan{}, err
	}
	protected := !e.Inherit
	if protected && !cur.Protected {
		for _, in := range cur.Inherited() {
			in.Flags &^= FlagInherited
			if !slices.ContainsFunc(explicit, func(x Entry) bool { return x.sddl() == in.sddl() }) {
				explicit = append(explicit, in)
			}
		}
	}
	p := Plan{Protected: protected}
	for _, sid := range []string{SIDSystem, SIDAdministrators} {
		covered := slices.ContainsFunc(explicit, func(x Entry) bool { return x.Principal.SID == sid && x.FullControl() })
		// The inherited entries stay what they are when the folder keeps taking them; a folder that starts taking them
		// again gets those of the folder above, which this plan does not read, so it does not count on them.
		if !covered && !protected && !cur.Protected {
			covered = slices.ContainsFunc(cur.Inherited(), func(x Entry) bool { return x.Principal.SID == sid && x.FullControl() })
		}
		if !covered {
			kept := Entry{Principal: protectedPrincipal(sid, cur), Mask: MaskFull, Flags: FlagsStandard}
			explicit = append(explicit, kept)
			p.Kept = append(p.Kept, kept)
		}
	}
	p.Explicit = Canonical(explicit)
	p.Changed = protected != cur.Protected || !sameEntries(p.Explicit, Canonical(cur.Explicit()))
	return p, nil
}

// PlanShare works out what a change of the share permissions writes. A share has no inheritance; it needs at least one
// "allow" entry, or nobody could connect. A share without any list (everybody may do everything) starts from an empty one.
func PlanShare(cur ACL, e Edit) (Plan, error) {
	if !cur.NoList && !cur.Editable() {
		return Plan{}, ErrNotEditable
	}
	if e.Rev != cur.Rev() {
		return Plan{}, ErrChanged
	}
	explicit, err := applyChanges(cur.Explicit(), e, false)
	if err != nil {
		return Plan{}, err
	}
	if !slices.ContainsFunc(explicit, func(x Entry) bool { return !x.Deny }) {
		return Plan{}, fmt.Errorf("%w: a share needs at least one entry that allows something, or nobody can connect", ErrInvalid)
	}
	p := Plan{Explicit: Canonical(explicit)}
	p.Changed = cur.NoList || !sameEntries(p.Explicit, Canonical(cur.Explicit()))
	return p, nil
}

func protectedPrincipal(sid string, cur ACL) Principal {
	for _, x := range cur.Entries {
		if x.Principal.SID == sid {
			return x.Principal
		}
	}
	if sid == SIDSystem {
		return Principal{SID: sid, Name: `NT AUTHORITY\SYSTEM`, Kind: KindWellKnown}
	}
	return Principal{SID: sid, Name: `BUILTIN\Administrators`, Kind: KindAlias}
}

// applyChanges changes the entries of a folder (folder true: new entries are passed on to everything below) or a share.
func applyChanges(entries []Entry, e Edit, folder bool) ([]Entry, error) {
	flags := uint8(0)
	if folder {
		flags = FlagsStandard
	}
	levelOf := func(x Entry) Level {
		if folder {
			return x.FolderLevel()
		}
		return x.ShareLevel()
	}
	remove := map[int]bool{}
	level := map[int]Level{}
	for _, c := range e.Changes {
		if c.Index < 0 || c.Index >= len(entries) {
			return nil, fmt.Errorf("%w: the list has no entry %d", ErrInvalid, c.Index)
		}
		x := entries[c.Index]
		if c.Remove {
			if folder && Protected(x.Principal.SID) {
				return nil, fmt.Errorf("%w: %s keeps full control of every folder", ErrInvalid, x.Principal.Name)
			}
			remove[c.Index] = true
			continue
		}
		if c.Level == "" {
			continue
		}
		if _, ok := ParseLevel(string(c.Level)); !ok {
			return nil, fmt.Errorf("%w: unknown level %q", ErrInvalid, c.Level)
		}
		if x.Deny && c.Level != levelOf(x) {
			return nil, fmt.Errorf("%w: an entry that denies can only be kept or taken away", ErrInvalid)
		}
		if folder && Protected(x.Principal.SID) && c.Level != LevelFull && c.Level != levelOf(x) {
			return nil, fmt.Errorf("%w: %s keeps full control of every folder", ErrInvalid, x.Principal.Name)
		}
		level[c.Index] = c.Level
	}
	out := make([]Entry, 0, len(entries)+1)
	for i, x := range entries {
		if remove[i] {
			continue
		}
		if l, ok := level[i]; ok && l != levelOf(x) {
			x.Mask, x.Flags = l.Mask(), flags
		}
		out = append(out, x)
	}
	if e.Add.SID != "" {
		l, ok := ParseLevel(string(e.AddLevel))
		if !ok {
			return nil, fmt.Errorf("%w: choose the level of %s", ErrInvalid, e.Add.Name)
		}
		if slices.ContainsFunc(out, func(x Entry) bool { return x.Principal.SID == e.Add.SID && !x.Deny }) {
			return nil, fmt.Errorf("%w: %s is in the list already; change its level there", ErrInvalid, e.Add.Name)
		}
		out = append(out, Entry{Principal: e.Add, Mask: l.Mask(), Flags: flags})
	}
	return out, nil
}

func sameEntries(a, b []Entry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].sddl() != b[i].sddl() {
			return false
		}
	}
	return true
}

// Describe is an entry in a line of the audit log: who, and what it allows or denies, and where for a folder entry that is
// not one of the three levels.
func Describe(e Entry, folder bool) string {
	var b strings.Builder
	if e.Deny {
		b.WriteString("deny ")
	}
	b.WriteString(e.Principal.Name)
	b.WriteString(": ")
	l := e.ShareLevel()
	if folder {
		l = e.FolderLevel()
	}
	if l != LevelCustom {
		b.WriteString(string(l))
		return b.String()
	}
	fmt.Fprintf(&b, "%s (0x%x", strings.Join(Rights(e.Mask), "+"), e.Mask)
	if folder {
		fmt.Fprintf(&b, ", %s", e.AppliesTo())
	}
	b.WriteString(")")
	return b.String()
}

// DescribeAll describes a list for the audit log.
func DescribeAll(entries []Entry, folder bool) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, Describe(e, folder))
	}
	return out
}
