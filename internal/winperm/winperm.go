// Package winperm reads and changes the shares, the local groups and the NTFS permissions of the folders of the computer
// that TimeVault runs on (ADR 0024). Windows is the only record of them: nothing is kept in the database, every page reads
// Windows again, and a change is written straight back. The pages that use it are for administrators only.
//
// The calls to Windows are in system_windows.go; Fake is a computer in memory for the tests of the pages.
package winperm

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Errors of the operations. The calls wrap them, so errors.Is finds them; the text after them is for the administrator.
var (
	// ErrUnsupported: the computer is not Windows.
	ErrUnsupported = errors.New("shares and permissions can only be managed on Windows")
	// ErrNotAdmin: Windows refused because the service does not run with administrator rights.
	ErrNotAdmin = errors.New("Windows refused: the service does not run with administrator rights")
	// ErrNotFound: the share, the folder, the group or the member does not exist.
	ErrNotFound = errors.New("not found")
	// ErrExists: a share or a group of that name exists already, or the account is a member already.
	ErrExists = errors.New("exists already")
	// ErrInvalid: what was typed cannot be used; the text says why.
	ErrInvalid = errors.New("not accepted")
	// ErrUnknownAccount: Windows knows no account or group of that name.
	ErrUnknownAccount = errors.New("Windows knows no account or group of that name")
	// ErrBuiltin: the group belongs to Windows itself (Administrators, Users and the like); its members are not changed here.
	ErrBuiltin = errors.New("a group of Windows itself is not changed here")
	// ErrChanged: the permissions changed after the page was opened; nothing was written.
	ErrChanged = errors.New("the permissions were changed by somebody else after the page was opened")
	// ErrBusy: the permissions of a folder are being written; one change at a time.
	ErrBusy = errors.New("the permissions of a folder are being written; try again when that has finished")
	// ErrDraining: the service waits to restart for a new version and starts no change.
	ErrDraining = errors.New("the service is about to restart for a new version; try again in a minute")
	// ErrNotEditable: the permissions hold something TimeVault does not write back (entries of a kind it does not know,
	// or no list at all); they are shown but have to be changed in Windows.
	ErrNotEditable = errors.New("these permissions hold entries that TimeVault cannot keep; change them in Windows")
)

// WindowsError is a refusal of Windows that has no error of its own above, with the number and the text of Windows.
type WindowsError struct {
	Op   string
	Code uint32
	Text string
}

func (e *WindowsError) Error() string {
	return fmt.Sprintf("Windows refused %s: %s (%d)", e.Op, e.Text, e.Code)
}

// Kind is what Windows says an account is.
type Kind string

const (
	KindUser      Kind = "user"
	KindGroup     Kind = "group"      // a group of the domain
	KindAlias     Kind = "alias"      // a local group, also a group of Windows itself (BUILTIN)
	KindWellKnown Kind = "well_known" // Everyone, Authenticated Users, CREATOR OWNER and the like
	KindComputer  Kind = "computer"
	KindDeleted   Kind = "deleted"
	KindUnknown   Kind = "unknown" // Windows cannot name the SID any more
)

// Principal is an account or a group, by its SID and the name Windows gives it.
type Principal struct {
	SID  string
	Name string // DOMAIN\name, or the SID when Windows cannot name it
	Kind Kind
}

// Well-known SIDs that have a meaning here.
const (
	SIDSystem             = "S-1-5-18"
	SIDAdministrators     = "S-1-5-32-544"
	SIDAuthenticatedUsers = "S-1-5-11"
	SIDEveryone           = "S-1-1-0"
	sidBuiltinPrefix      = "S-1-5-32-"
)

// Protected says whether a SID keeps full control of every folder whatever is typed: the system and the administrators,
// which TimeVault itself needs to read the folders and to change their permissions again.
func Protected(sid string) bool { return sid == SIDSystem || sid == SIDAdministrators }

// IsBuiltin says whether a SID is one of the groups of Windows itself (BUILTIN\...).
func IsBuiltin(sid string) bool { return strings.HasPrefix(sid, sidBuiltinPrefix) }

// Inheritance flags of an entry, as Windows has them.
const (
	FlagObjectInherit    uint8 = 0x01 // OI: files below get the entry
	FlagContainerInherit uint8 = 0x02 // CI: folders below get the entry
	FlagNoPropagate      uint8 = 0x04 // NP: only the level just below
	FlagInheritOnly      uint8 = 0x08 // IO: not for the folder itself
	FlagInherited        uint8 = 0x10 // ID: comes from a folder above
)

// FlagsStandard is what every entry that the editor writes has: this folder, its subfolders and its files.
const FlagsStandard = FlagObjectInherit | FlagContainerInherit

// Access masks of the three levels. They are the masks Windows writes itself for "Read & execute", "Modify" and "Full
// control" of a folder, and for "Read", "Change" and "Full control" of a share.
const (
	MaskRead   uint32 = 0x1200A9
	MaskModify uint32 = 0x1301BF
	MaskFull   uint32 = 0x1F01FF
	// maskReadNoExecute is "Read" of the security page of a folder, without "Read & execute"; it is shown as Read.
	maskReadNoExecute uint32 = 0x120089
)

// Level is one of the three levels of the editors, or custom for an entry that is none of them.
type Level string

const (
	LevelRead   Level = "read"
	LevelModify Level = "modify" // "Modify" of a folder, "Change" of a share
	LevelFull   Level = "full"
	LevelCustom Level = "custom"
)

// Levels are the levels an entry can be given, lowest first.
var Levels = []Level{LevelRead, LevelModify, LevelFull}

// Mask is the access mask of a level; 0 for custom or an unknown level.
func (l Level) Mask() uint32 {
	switch l {
	case LevelRead:
		return MaskRead
	case LevelModify:
		return MaskModify
	case LevelFull:
		return MaskFull
	}
	return 0
}

// ParseLevel reads a level as the forms send it.
func ParseLevel(s string) (Level, bool) {
	l := Level(strings.TrimSpace(s))
	return l, slices.Contains(Levels, l)
}

// Entry is an entry of the permissions of a folder or of a share.
type Entry struct {
	Principal Principal
	Deny      bool
	Mask      uint32
	Flags     uint8
	// Other is the type of an entry that is neither "allow" nor "deny" (an object entry, a callback entry); such an entry
	// is shown but cannot be written back, see ErrNotEditable. 0 for allow and deny.
	Other uint8
}

// Inherited says whether the entry comes from a folder above.
func (e Entry) Inherited() bool { return e.Flags&FlagInherited != 0 }

// FolderLevel is the level of an entry of a folder: an "allow" entry for this folder, its subfolders and files with one of
// the three masks; LevelCustom for anything else.
func (e Entry) FolderLevel() Level {
	if e.Deny || e.Other != 0 || e.Flags&^FlagInherited != FlagsStandard {
		return LevelCustom
	}
	return levelOfMask(e.Mask)
}

// ShareLevel is the level of an entry of a share (a share has no inheritance).
func (e Entry) ShareLevel() Level {
	if e.Deny || e.Other != 0 || e.Flags != 0 {
		return LevelCustom
	}
	return levelOfMask(e.Mask)
}

func levelOfMask(m uint32) Level {
	switch m {
	case MaskRead, maskReadNoExecute:
		return LevelRead
	case MaskModify:
		return LevelModify
	case MaskFull:
		return LevelFull
	}
	return LevelCustom
}

// FullControl says whether the entry gives full control to the folder and everything below it.
func (e Entry) FullControl() bool {
	return !e.Deny && e.Other == 0 && e.Mask&MaskFull == MaskFull && e.Flags&^FlagInherited == FlagsStandard
}

// Rights names what a mask allows, for an entry that is none of the three levels. The names are the keys of the texts of
// the pages (perm.right.<name>).
func Rights(mask uint32) []string {
	const (
		genericAll     = 0x10000000
		genericExecute = 0x20000000
		genericWrite   = 0x40000000
		genericRead    = 0x80000000
	)
	if mask&genericAll != 0 || mask&MaskFull == MaskFull {
		return []string{"full"}
	}
	var out []string
	has := func(bits uint32) bool { return mask&bits == bits }
	if mask&genericRead != 0 || has(0x1) { // read data / list folder
		out = append(out, "read")
	}
	if mask&genericExecute != 0 || has(0x20) { // execute / traverse
		out = append(out, "execute")
	}
	if mask&genericWrite != 0 || mask&0x6 != 0 { // write data / create files, append data / create folders
		out = append(out, "write")
	}
	if has(0x10000) {
		out = append(out, "delete")
	}
	if has(0x40) {
		out = append(out, "delete_children")
	}
	if has(0x40000) {
		out = append(out, "change_permissions")
	}
	if has(0x80000) {
		out = append(out, "take_ownership")
	}
	if len(out) == 0 {
		out = append(out, "special")
	}
	return out
}

// AppliesTo names where an entry of a folder applies (perm.applies.<name>).
func (e Entry) AppliesTo() string {
	f := e.Flags & (FlagObjectInherit | FlagContainerInherit | FlagInheritOnly)
	switch f {
	case 0:
		return "this"
	case FlagObjectInherit | FlagContainerInherit:
		return "this_sub_files"
	case FlagContainerInherit:
		return "this_sub"
	case FlagObjectInherit:
		return "this_files"
	case FlagInheritOnly | FlagObjectInherit | FlagContainerInherit:
		return "sub_files"
	case FlagInheritOnly | FlagContainerInherit:
		return "sub"
	case FlagInheritOnly | FlagObjectInherit:
		return "files"
	}
	return "this"
}

// sddl is the entry in the security descriptor language of Windows. Only "allow" and "deny" entries are written.
func (e Entry) sddl() string {
	t := "A"
	if e.Deny {
		t = "D"
	}
	var flags strings.Builder
	for _, f := range []struct {
		bit  uint8
		name string
	}{{FlagObjectInherit, "OI"}, {FlagContainerInherit, "CI"}, {FlagNoPropagate, "NP"}, {FlagInheritOnly, "IO"}, {FlagInherited, "ID"}} {
		if e.Flags&f.bit != 0 {
			flags.WriteString(f.name)
		}
	}
	return fmt.Sprintf("(%s;%s;0x%x;;;%s)", t, flags.String(), e.Mask, e.Principal.SID)
}

// ACL is the list of permissions of a folder or a share as Windows has it now.
type ACL struct {
	// Protected says that the folder does not take the permissions of the folder above it (inheritance is off).
	Protected bool
	// Entries in the order of Windows: the folder's own, then the inherited ones.
	Entries []Entry
	// NoList says that there is no list at all, which Windows reads as "everybody may do everything".
	NoList bool
}

// Explicit are the entries of the folder itself.
func (a ACL) Explicit() []Entry {
	var out []Entry
	for _, e := range a.Entries {
		if !e.Inherited() {
			out = append(out, e)
		}
	}
	return out
}

// Inherited are the entries that come from the folders above.
func (a ACL) Inherited() []Entry {
	var out []Entry
	for _, e := range a.Entries {
		if e.Inherited() {
			out = append(out, e)
		}
	}
	return out
}

// Editable says whether TimeVault can write the list back without losing anything.
func (a ACL) Editable() bool {
	if a.NoList {
		return false
	}
	for _, e := range a.Entries {
		if e.Other != 0 {
			return false
		}
	}
	return true
}

// Rev is a digest of the list: a form remembers the one it was made from, and a change is refused (ErrChanged) when
// Windows no longer has that list.
func (a ACL) Rev() string {
	h := sha256.New()
	fmt.Fprintf(h, "p=%t n=%t\n", a.Protected, a.NoList)
	for _, e := range a.Entries {
		fmt.Fprintf(h, "%s o=%d\n", e.sddl(), e.Other)
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// Canonical orders entries as Windows wants them: the "deny" entries before the "allow" entries, each kept in its order.
func Canonical(entries []Entry) []Entry {
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Deny {
			out = append(out, e)
		}
	}
	for _, e := range entries {
		if !e.Deny {
			out = append(out, e)
		}
	}
	return out
}

// DACL is the list of entries in the security descriptor language: "D:" with P when protected, then each entry. Only the
// entries of the folder itself are written; Windows adds the inherited ones.
func DACL(protected bool, entries []Entry) (string, error) {
	var b strings.Builder
	b.WriteString("D:")
	if protected {
		b.WriteString("P")
	}
	for _, e := range Canonical(entries) {
		if e.Other != 0 {
			return "", ErrNotEditable
		}
		if e.Inherited() {
			return "", fmt.Errorf("%w: an inherited entry cannot be written", ErrInvalid)
		}
		if !strings.HasPrefix(e.Principal.SID, "S-1-") {
			return "", fmt.Errorf("%w: %q is not a SID", ErrInvalid, e.Principal.SID)
		}
		b.WriteString(e.sddl())
	}
	return b.String(), nil
}

// Share is a disk share of the computer.
type Share struct {
	Name   string
	Path   string
	Remark string
	// Uses is the number of connections to the share now.
	Uses int
	// Permissions are the share permissions (who may connect, and to do what); NoList means everybody may do everything.
	Permissions ACL
}

// Hidden says whether the share is left out of the lists of the network (its name ends with $).
func (s Share) Hidden() bool { return strings.HasSuffix(s.Name, "$") }

// Group is a local group of the computer.
type Group struct {
	Name    string
	Comment string
	SID     string
	// Builtin says that the group belongs to Windows itself (Administrators, Users, Remote Desktop Users and so on).
	Builtin bool
}

// System is the computer: what the pages read and change. Every method asks Windows; nothing is cached but names of SIDs.
type System interface {
	// Domain is the short (NetBIOS) name of the domain of the computer, "" when it is in none.
	Domain() string
	// Lookup finds an account or a group by name: DOMAIN\name, name@domain, or a bare name (local accounts and groups
	// first, then the domain). ErrUnknownAccount when Windows knows none.
	Lookup(name string) (Principal, error)

	// Shares are the disk shares that people made: not IPC$, ADMIN$, the shares of the drives (C$ ...) and not printers.
	Shares() ([]Share, error)
	// Share is one share by name (ErrNotFound).
	Share(name string) (Share, error)
	// AddShare shares a folder; its share permissions give full control to Authenticated Users.
	AddShare(name, path, remark string) error
	// SetShare changes the remark and the share permissions of a share; nil perms keeps the permissions as they are.
	SetShare(name, remark string, perms []Entry) error
	// DeleteShare stops sharing the folder; the folder and its files stay.
	DeleteShare(name string) error

	// FolderACL is the list of permissions of a folder.
	FolderACL(path string) (ACL, error)
	// SetFolderACL writes the entries of the folder itself and whether it takes those of the folder above. Windows passes
	// the change on to everything below the folder, which can take minutes for a large one.
	SetFolderACL(path string, protected bool, explicit []Entry) error

	// Groups are the local groups.
	Groups() ([]Group, error)
	// Group is one local group by name (ErrNotFound).
	Group(name string) (Group, error)
	// Members are the members of a local group.
	Members(group string) ([]Principal, error)
	AddGroup(name, comment string) error
	DeleteGroup(name string) error
	AddMember(group, sid string) error
	RemoveMember(group, sid string) error
}

// CheckShareName refuses a name Windows would refuse or that would be taken for a share of Windows itself.
func CheckShareName(name string) error {
	if name == "" || len([]rune(name)) > 80 {
		return fmt.Errorf("%w: a share name has 1 to 80 characters", ErrInvalid)
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("%w: a share name does not start or end with a space", ErrInvalid)
	}
	if strings.ContainsAny(name, `\/[]:|<>+=;,?*"`) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
		return fmt.Errorf(`%w: a share name cannot hold \ / [ ] : | < > + = ; , ? * " or control characters`, ErrInvalid)
	}
	if special(name) {
		return fmt.Errorf("%w: %s is a share of Windows itself", ErrInvalid, name)
	}
	return nil
}

// special says whether a share belongs to Windows itself: IPC$, ADMIN$, PRINT$, the drives (C$) and the like.
func special(name string) bool {
	u := strings.ToUpper(name)
	switch u {
	case "IPC$", "ADMIN$", "PRINT$", "FAX$", "$":
		return true
	}
	return len(u) == 2 && u[1] == '$' && u[0] >= 'A' && u[0] <= 'Z'
}

// CheckGroupName refuses a name Windows would refuse for a local group.
func CheckGroupName(name string) error {
	if name == "" || len([]rune(name)) > 256 {
		return fmt.Errorf("%w: a group name has 1 to 256 characters", ErrInvalid)
	}
	if strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") {
		return fmt.Errorf("%w: a group name does not start or end with a space or end with a dot", ErrInvalid)
	}
	if strings.ContainsAny(name, `"/\[]:|<>+=;,?*@`) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
		return fmt.Errorf(`%w: a group name cannot hold " / \ [ ] : | < > + = ; , ? * @ or control characters`, ErrInvalid)
	}
	return nil
}

// CheckRemark refuses a remark that is too long.
func CheckRemark(s string) error {
	if len([]rune(s)) > 256 || strings.ContainsFunc(s, func(r rune) bool { return r < 32 }) {
		return fmt.Errorf("%w: a remark has at most 256 characters and no control characters", ErrInvalid)
	}
	return nil
}
