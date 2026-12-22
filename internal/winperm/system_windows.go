//go:build windows

package winperm

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The share and local group functions of Windows (netapi32). They answer with a status number of their own instead of
// setting the last error.
var (
	netapi32                    = windows.NewLazySystemDLL("netapi32.dll")
	procNetShareEnum            = netapi32.NewProc("NetShareEnum")
	procNetShareGetInfo         = netapi32.NewProc("NetShareGetInfo")
	procNetShareAdd             = netapi32.NewProc("NetShareAdd")
	procNetShareSetInfo         = netapi32.NewProc("NetShareSetInfo")
	procNetShareDel             = netapi32.NewProc("NetShareDel")
	procNetLocalGroupEnum       = netapi32.NewProc("NetLocalGroupEnum")
	procNetLocalGroupGetInfo    = netapi32.NewProc("NetLocalGroupGetInfo")
	procNetLocalGroupGetMembers = netapi32.NewProc("NetLocalGroupGetMembers")
	procNetLocalGroupAdd        = netapi32.NewProc("NetLocalGroupAdd")
	procNetLocalGroupDel        = netapi32.NewProc("NetLocalGroupDel")
	procNetLocalGroupAddMembers = netapi32.NewProc("NetLocalGroupAddMembers")
	procNetLocalGroupDelMembers = netapi32.NewProc("NetLocalGroupDelMembers")
)

const (
	maxPreferredLength = 0xFFFFFFFF
	stypeDiskTree      = 0
	stypeMask          = 0xFF
	stypeSpecial       = 0x80000000
	shiUsesUnlimited   = 0xFFFFFFFF

	errAccessDenied = 5
	// errTrustedDomainFailure and errTrustedRelationshipFailure: a name was not found here nor in the domain, and a trusted
	// domain could not be asked.
	errTrustedDomainFailure       = 1788
	errTrustedRelationshipFailure = 1789
	errBadNetName                 = 67
	errMoreData                   = 234
	errNoSuchAlias                = 1376
	errMemberNotInAlias           = 1377
	errMemberInAlias              = 1378
	errAliasExists                = 1379
	errNoSuchMember               = 1387
	errInvalidMember              = 1388
	nerrUnknownDevDir             = 2116
	nerrDuplicateShare            = 2118
	nerrGroupNotFound             = 2220
	nerrGroupExists               = 2223
	nerrUserExists                = 2224
	nerrNetNameNotFound           = 2310
)

// The structures of the functions above, as Windows lays them out on amd64.
type shareInfo502 struct {
	netname     *uint16
	typ         uint32
	remark      *uint16
	permissions uint32
	maxUses     uint32
	currentUses uint32
	path        *uint16
	passwd      *uint16
	reserved    uint32
	sd          *windows.SECURITY_DESCRIPTOR
}

type shareInfo1501 struct {
	reserved uint32
	sd       *windows.SECURITY_DESCRIPTOR
}

type shareInfo1004 struct{ remark *uint16 }

type localGroupInfo1 struct{ name, comment *uint16 }

type localGroupMembersInfo0 struct{ sid *windows.SID }

type localGroupMembersInfo2 struct {
	sid           *windows.SID
	sidUsage      uint32
	domainAndName *uint16
}

// native is the System of the computer the program runs on.
type native struct {
	domainOnce sync.Once
	domain     string

	mu    sync.Mutex
	names map[string]namedSID // SID -> name; a name that Windows could not give is asked again after a while
}

type namedSID struct {
	p  Principal
	at time.Time
}

// Native is the System of this computer.
func Native() System { return &native{names: map[string]namedSID{}} }

func netCall(p *windows.LazyProc, args ...uintptr) uint32 {
	r, _, _ := p.Call(args...)
	return uint32(r)
}

func netFree(buf *byte) {
	if buf != nil {
		_ = windows.NetApiBufferFree(buf)
	}
}

// netErr turns a status of netapi32 into an error of this package.
func netErr(op string, code uint32) error {
	switch code {
	case 0:
		return nil
	case errAccessDenied:
		return fmt.Errorf("%s: %w", op, ErrNotAdmin)
	case nerrNetNameNotFound, errBadNetName, nerrGroupNotFound, errNoSuchAlias, errMemberNotInAlias:
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	case nerrDuplicateShare, nerrGroupExists, nerrUserExists, errAliasExists, errMemberInAlias:
		return fmt.Errorf("%s: %w", op, ErrExists)
	case nerrUnknownDevDir:
		return fmt.Errorf("%s: %w: the folder does not exist", op, ErrInvalid)
	case errNoSuchMember, errInvalidMember:
		return fmt.Errorf("%s: %w", op, ErrUnknownAccount)
	}
	return &WindowsError{Op: op, Code: code, Text: errnoText(code)}
}

func errnoText(code uint32) string {
	text := syscall.Errno(code).Error()
	if strings.HasPrefix(text, "winapi error") || text == "" {
		return "error"
	}
	return strings.TrimRight(text, ". \r\n")
}

// winErr turns an error of an advapi32 call into an error of this package.
func winErr(op string, err error) error {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND:
			return fmt.Errorf("%s: %w", op, ErrNotFound)
		case windows.ERROR_NONE_MAPPED:
			return fmt.Errorf("%s: %w", op, ErrUnknownAccount)
		}
		return &WindowsError{Op: op, Code: uint32(errno), Text: errnoText(uint32(errno))}
	}
	return fmt.Errorf("%s: %w", op, err)
}

func utf16(s string) (*uint16, error) {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return nil, fmt.Errorf("%w: the text holds a NUL character", ErrInvalid)
	}
	return p, nil
}

func (n *native) Domain() string {
	n.domainOnce.Do(func() {
		var name *uint16
		var typ uint32
		if err := windows.NetGetJoinInformation(nil, &name, &typ); err == nil {
			if typ == windows.NetSetupDomainName {
				n.domain = windows.UTF16PtrToString(name)
			}
			netFree((*byte)(unsafe.Pointer(name)))
		}
	})
	return n.domain
}

func kindOf(use uint32) Kind {
	switch use {
	case windows.SidTypeUser:
		return KindUser
	case windows.SidTypeGroup:
		return KindGroup
	case windows.SidTypeAlias:
		return KindAlias
	case windows.SidTypeWellKnownGroup:
		return KindWellKnown
	case windows.SidTypeComputer:
		return KindComputer
	case windows.SidTypeDeletedAccount:
		return KindDeleted
	}
	return KindUnknown
}

// principal names a SID. Names are kept for the life of the program; a SID that Windows could not name (a deleted
// account, or a domain controller that does not answer) is asked again after five minutes.
func (n *native) principal(sid *windows.SID) Principal {
	key := sid.String()
	n.mu.Lock()
	if c, ok := n.names[key]; ok && (c.p.Kind != KindUnknown || time.Since(c.at) < 5*time.Minute) {
		n.mu.Unlock()
		return c.p
	}
	n.mu.Unlock()
	p := Principal{SID: key, Name: key, Kind: KindUnknown}
	if account, domain, use, err := sid.LookupAccount(""); err == nil {
		p.Name, p.Kind = account, kindOf(use)
		if domain != "" {
			p.Name = domain + `\` + account
		}
	}
	n.mu.Lock()
	if len(n.names) > 10000 {
		clear(n.names)
	}
	n.names[key] = namedSID{p: p, at: time.Now()}
	n.mu.Unlock()
	return p
}

func (n *native) Lookup(name string) (Principal, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Principal{}, fmt.Errorf("%w: no name was given", ErrInvalid)
	}
	if strings.HasPrefix(strings.ToUpper(name), "S-1-") {
		sid, err := windows.StringToSid(name)
		if err != nil {
			return Principal{}, fmt.Errorf("%w: %q is not a SID", ErrInvalid, name)
		}
		p := n.principal(sid)
		if p.Kind == KindUnknown {
			return Principal{}, fmt.Errorf("%w: %s", ErrUnknownAccount, name)
		}
		return p, nil
	}
	sid, _, _, err := windows.LookupSID("", name)
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			switch errno {
			case windows.ERROR_NONE_MAPPED:
				return Principal{}, fmt.Errorf("%w: %s", ErrUnknownAccount, name)
			case errTrustedDomainFailure, errTrustedRelationshipFailure:
				// Not found here nor in the domain; a trusted domain that would have been asked next did not answer.
				return Principal{}, fmt.Errorf("%w: %s (%s)", ErrUnknownAccount, name, errnoText(uint32(errno)))
			}
		}
		return Principal{}, winErr("the lookup of "+name, err)
	}
	return n.principal(sid), nil
}

// readACL reads the list of a security descriptor.
func (n *native) readACL(sd *windows.SECURITY_DESCRIPTOR) (ACL, error) {
	control, _, err := sd.Control()
	if err != nil {
		return ACL{}, winErr("reading the permissions", err)
	}
	out := ACL{Protected: control&windows.SE_DACL_PROTECTED != 0}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil { // no list, or a NULL list: Windows lets everybody do everything
		out.NoList = true
		return out, nil
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return ACL{}, winErr("reading an entry of the permissions", err)
		}
		e := Entry{Mask: uint32(ace.Mask), Flags: ace.Header.AceFlags}
		switch ace.Header.AceType {
		case windows.ACCESS_ALLOWED_ACE_TYPE:
		case windows.ACCESS_DENIED_ACE_TYPE:
			e.Deny = true
		default: // its SID is not where the SID of an allow entry is: do not read it
			e.Other = ace.Header.AceType
			e.Principal = Principal{Name: fmt.Sprintf("(entry of type %d)", ace.Header.AceType), Kind: KindUnknown}
			out.Entries = append(out.Entries, e)
			continue
		}
		e.Principal = n.principal((*windows.SID)(unsafe.Pointer(&ace.SidStart)))
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

func (n *native) FolderACL(path string) (ACL, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return ACL{}, winErr("reading the permissions of "+path, err)
	}
	return n.readACL(sd)
}

func (n *native) SetFolderACL(path string, protected bool, explicit []Entry) error {
	text, err := DACL(protected, explicit)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(text)
	if err != nil {
		return winErr("building the permissions", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return winErr("building the permissions", err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if protected {
		info |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	} else {
		info |= windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info, nil, nil, dacl, nil); err != nil {
		return winErr("writing the permissions of "+path, err)
	}
	return nil
}

// share reads an entry of NetShareEnum or NetShareGetInfo.
func (n *native) share(it *shareInfo502) (Share, error) {
	s := Share{
		Name: windows.UTF16PtrToString(it.netname), Path: windows.UTF16PtrToString(it.path),
		Remark: windows.UTF16PtrToString(it.remark), Uses: int(it.currentUses),
	}
	if it.sd == nil {
		s.Permissions = ACL{NoList: true}
		return s, nil
	}
	acl, err := n.readACL(it.sd)
	if err != nil {
		return Share{}, err
	}
	s.Permissions = acl
	return s, nil
}

func ordinaryShare(it *shareInfo502) bool {
	return it.typ&stypeMask == stypeDiskTree && it.typ&stypeSpecial == 0 && !special(windows.UTF16PtrToString(it.netname))
}

func (n *native) Shares() ([]Share, error) {
	var buf *byte
	var read, total, resume uint32
	r := netCall(procNetShareEnum, 0, 502, uintptr(unsafe.Pointer(&buf)), maxPreferredLength,
		uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&resume)))
	defer netFree(buf)
	if r != 0 && r != errMoreData {
		return nil, netErr("listing the shares", r)
	}
	if buf == nil || read == 0 {
		return []Share{}, nil
	}
	items := unsafe.Slice((*shareInfo502)(unsafe.Pointer(buf)), read)
	out := make([]Share, 0, read)
	for i := range items {
		if !ordinaryShare(&items[i]) {
			continue
		}
		s, err := n.share(&items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Share) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

func (n *native) Share(name string) (Share, error) {
	p, err := utf16(name)
	if err != nil {
		return Share{}, err
	}
	var buf *byte
	r := netCall(procNetShareGetInfo, 0, uintptr(unsafe.Pointer(p)), 502, uintptr(unsafe.Pointer(&buf)))
	defer netFree(buf)
	if r != 0 {
		return Share{}, netErr("reading the share "+name, r)
	}
	it := (*shareInfo502)(unsafe.Pointer(buf))
	if !ordinaryShare(it) {
		return Share{}, fmt.Errorf("the share %s: %w", name, ErrNotFound)
	}
	return n.share(it)
}

func (n *native) AddShare(name, path, remark string) error {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;0x1f01ff;;;AU)") // Authenticated Users: full control (ADR 0024)
	if err != nil {
		return winErr("building the share permissions", err)
	}
	pn, err := utf16(name)
	if err != nil {
		return err
	}
	pp, err := utf16(path)
	if err != nil {
		return err
	}
	pr, err := utf16(remark)
	if err != nil {
		return err
	}
	info := shareInfo502{netname: pn, typ: stypeDiskTree, remark: pr, maxUses: shiUsesUnlimited, path: pp, sd: sd}
	var parmErr uint32
	r := netCall(procNetShareAdd, 0, 502, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&parmErr)))
	return netErr("sharing "+path+" as "+name, r)
}

func (n *native) SetShare(name, remark string, perms []Entry) error {
	pn, err := utf16(name)
	if err != nil {
		return err
	}
	var parmErr uint32
	if perms != nil {
		text, err := DACL(false, perms)
		if err != nil {
			return err
		}
		sd, err := windows.SecurityDescriptorFromString(text)
		if err != nil {
			return winErr("building the share permissions", err)
		}
		info := shareInfo1501{sd: sd}
		if r := netCall(procNetShareSetInfo, 0, uintptr(unsafe.Pointer(pn)), 1501, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&parmErr))); r != 0 {
			return netErr("changing the share permissions of "+name, r)
		}
	}
	pr, err := utf16(remark)
	if err != nil {
		return err
	}
	rinfo := shareInfo1004{remark: pr}
	r := netCall(procNetShareSetInfo, 0, uintptr(unsafe.Pointer(pn)), 1004, uintptr(unsafe.Pointer(&rinfo)), uintptr(unsafe.Pointer(&parmErr)))
	return netErr("changing the remark of "+name, r)
}

func (n *native) DeleteShare(name string) error {
	pn, err := utf16(name)
	if err != nil {
		return err
	}
	return netErr("removing the share "+name, netCall(procNetShareDel, 0, uintptr(unsafe.Pointer(pn)), 0))
}

// groupSID finds the SID of a local group: of this computer first, then of Windows itself.
func (n *native) groupSID(name string) string {
	tries := []string{`BUILTIN\` + name, name}
	if computer, err := windows.ComputerName(); err == nil {
		tries = append([]string{computer + `\` + name}, tries...)
	}
	for _, t := range tries {
		if sid, _, use, err := windows.LookupSID("", t); err == nil && use == windows.SidTypeAlias {
			return sid.String()
		}
	}
	return ""
}

func (n *native) Groups() ([]Group, error) {
	var buf *byte
	var read, total uint32
	var resume uintptr
	r := netCall(procNetLocalGroupEnum, 0, 1, uintptr(unsafe.Pointer(&buf)), maxPreferredLength,
		uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&resume)))
	defer netFree(buf)
	if r != 0 && r != errMoreData {
		return nil, netErr("listing the local groups", r)
	}
	if buf == nil || read == 0 {
		return []Group{}, nil
	}
	items := unsafe.Slice((*localGroupInfo1)(unsafe.Pointer(buf)), read)
	out := make([]Group, 0, read)
	for _, it := range items {
		g := Group{Name: windows.UTF16PtrToString(it.name), Comment: windows.UTF16PtrToString(it.comment)}
		g.SID = n.groupSID(g.Name)
		g.Builtin = IsBuiltin(g.SID)
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b Group) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

func (n *native) Group(name string) (Group, error) {
	pn, err := utf16(name)
	if err != nil {
		return Group{}, err
	}
	var buf *byte
	r := netCall(procNetLocalGroupGetInfo, 0, uintptr(unsafe.Pointer(pn)), 1, uintptr(unsafe.Pointer(&buf)))
	defer netFree(buf)
	if r != 0 {
		return Group{}, netErr("reading the group "+name, r)
	}
	it := (*localGroupInfo1)(unsafe.Pointer(buf))
	g := Group{Name: windows.UTF16PtrToString(it.name), Comment: windows.UTF16PtrToString(it.comment)}
	g.SID = n.groupSID(g.Name)
	g.Builtin = IsBuiltin(g.SID)
	return g, nil
}

func (n *native) Members(group string) ([]Principal, error) {
	pn, err := utf16(group)
	if err != nil {
		return nil, err
	}
	var buf *byte
	var read, total uint32
	var resume uintptr
	r := netCall(procNetLocalGroupGetMembers, 0, uintptr(unsafe.Pointer(pn)), 2, uintptr(unsafe.Pointer(&buf)), maxPreferredLength,
		uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&resume)))
	defer netFree(buf)
	if r != 0 && r != errMoreData {
		return nil, netErr("listing the members of "+group, r)
	}
	if buf == nil || read == 0 {
		return []Principal{}, nil
	}
	items := unsafe.Slice((*localGroupMembersInfo2)(unsafe.Pointer(buf)), read)
	out := make([]Principal, 0, read)
	for _, it := range items {
		p := Principal{SID: it.sid.String(), Name: windows.UTF16PtrToString(it.domainAndName), Kind: kindOf(it.sidUsage)}
		if p.Name == "" || p.Kind == KindUnknown || p.Kind == KindDeleted {
			p = n.principal(it.sid)
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Principal) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

func (n *native) AddGroup(name, comment string) error {
	pn, err := utf16(name)
	if err != nil {
		return err
	}
	pc, err := utf16(comment)
	if err != nil {
		return err
	}
	info := localGroupInfo1{name: pn, comment: pc}
	var parmErr uint32
	return netErr("adding the group "+name, netCall(procNetLocalGroupAdd, 0, 1, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&parmErr))))
}

func (n *native) DeleteGroup(name string) error {
	pn, err := utf16(name)
	if err != nil {
		return err
	}
	return netErr("deleting the group "+name, netCall(procNetLocalGroupDel, 0, uintptr(unsafe.Pointer(pn))))
}

func (n *native) members(proc *windows.LazyProc, op, group, sidText string) error {
	pn, err := utf16(group)
	if err != nil {
		return err
	}
	sid, err := windows.StringToSid(sidText)
	if err != nil {
		return fmt.Errorf("%w: %q is not a SID", ErrInvalid, sidText)
	}
	info := localGroupMembersInfo0{sid: sid}
	return netErr(op, netCall(proc, 0, uintptr(unsafe.Pointer(pn)), 0, uintptr(unsafe.Pointer(&info)), 1))
}

func (n *native) AddMember(group, sid string) error {
	return n.members(procNetLocalGroupAddMembers, "adding a member to "+group, group, sid)
}

func (n *native) RemoveMember(group, sid string) error {
	return n.members(procNetLocalGroupDelMembers, "removing a member from "+group, group, sid)
}
