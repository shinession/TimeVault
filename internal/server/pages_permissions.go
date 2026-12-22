package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"timevault/internal/audit"
	"timevault/internal/auth"
	"timevault/internal/platform"
	"timevault/internal/winperm"
)

// The Permissions pages: the shares, local groups and NTFS permissions of this server, for administrators (ADR 0024).
// Windows is the only record of them: every page reads Windows again, and a change is written straight back to it. A
// change of the permissions of a folder is written in the background (winperm.Manager), because Windows passes it on to
// every file below the folder; the page waits permWait for it and otherwise says that it is being written.

// permWait is how long a request waits for the permissions of a folder to be written before it answers that they are
// being written in the background.
var permWait = 3 * time.Second

// maxSubfolders is the most subfolders a folder page lists.
const maxSubfolders = 1000

// permissionsOn wraps a handler of the Permissions pages: a server without the Windows part (Options.Windows) has none.
func (s *Server) permissionsOn(next sessionHandler) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, sess auth.Session) {
		if s.opts.Windows == nil {
			s.handleNotFound(w, r)
			return
		}
		next(w, r, sess)
	}
}

func (s *Server) winSys() winperm.System { return s.opts.Windows.System() }

// monitoredFolder is a monitored folder of this server by name and its folder on the disk.
type monitoredFolder struct {
	ID   int64
	Name string
	Root string
}

// monitoredBelow lists the monitored folders at or below path.
func monitoredBelow(all []monitoredFolder, path string) []monitoredFolder {
	var out []monitoredFolder
	for _, f := range all {
		if within(f.Root, path) {
			out = append(out, f)
		}
	}
	return out
}

func (s *Server) monitoredFolders(ctx context.Context, sess auth.Session) []monitoredFolder {
	srcs, err := s.visibleSources(ctx, sess)
	if err != nil {
		s.log.Warn("the monitored folders could not be read for the Permissions page", "error", err)
		return nil
	}
	out := make([]monitoredFolder, 0, len(srcs))
	for _, src := range srcs {
		out = append(out, monitoredFolder{ID: src.ID, Name: src.Name, Root: src.RootPath})
	}
	return out
}

// within says whether path is dir or below it, without regard to case.
func within(path, dir string) bool {
	path, dir = filepath.Clean(path), filepath.Clean(dir)
	if strings.EqualFold(path, dir) {
		return true
	}
	return len(path) > len(dir) && strings.EqualFold(path[:len(dir)], dir) &&
		(strings.HasSuffix(dir, `\`) || path[len(dir)] == '\\')
}

// driveRoot says whether path is the top of a drive (D:\), whose permissions are not changed here: the change would be
// passed on to every file of the drive.
func driveRoot(path string) bool {
	v := filepath.VolumeName(path)
	return v != "" && strings.EqualFold(filepath.Clean(path), v+`\`)
}

// systemFolderName says whether a name is one of the folders that Windows keeps at the top of a drive.
func systemFolderName(name string) bool {
	return strings.EqualFold(name, "System Volume Information") || strings.EqualFold(name, "$RECYCLE.BIN") ||
		strings.EqualFold(name, "$Recycle.Bin")
}

// permErrText is what the page says when a part of Windows cannot be read.
func permErrText(p *Page, err error) string {
	_, key := classify(err)
	if key != "" {
		return p.T(key)
	}
	return err.Error()
}

// --- The overview ------------------------------------------------------------

type permShareRow struct {
	winperm.Share
	Folders []monitoredFolder
}

type permissionsData struct {
	Shares    []permShareRow
	SharesErr string
	Groups    []winperm.Group
	GroupsErr string
	// Domain is the domain of the computer, whose accounts an employee ID stands for.
	Domain  string
	Writing *winperm.Write
	// SystemRoot is the Windows folder, under which no folder is shared from here.
	SystemRoot string
}

func (s *Server) handlePermissions(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	sys := s.winSys()
	p := s.newPage(r, sess, "perm.title", "permissions")
	d := &permissionsData{Domain: sys.Domain(), SystemRoot: systemRoot()}
	folders := s.monitoredFolders(r.Context(), sess)
	if shares, err := sys.Shares(); err != nil {
		d.SharesErr = permErrText(p, err)
	} else {
		for _, sh := range shares {
			d.Shares = append(d.Shares, permShareRow{Share: sh, Folders: monitoredBelow(folders, sh.Path)})
		}
	}
	if groups, err := sys.Groups(); err != nil {
		d.GroupsErr = permErrText(p, err)
	} else {
		d.Groups = groups
	}
	if wr, ok := s.opts.Windows.Current(); ok {
		d.Writing = &wr
	}
	p.Data = d
	s.render(w, r, "permissions", http.StatusOK, p)
}

// systemRoot is the Windows folder.
func systemRoot() string {
	if v := os.Getenv("SystemRoot"); v != "" {
		return filepath.Clean(v)
	}
	return `C:\Windows`
}

// checkSharePath accepts a folder of a fixed drive of this computer to share: not a network path, not the top of a drive
// and nothing in the Windows folder.
func checkSharePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	v := filepath.VolumeName(path)
	if len(v) != 2 || v[1] != ':' || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: give the folder on this server with its drive, such as D:\\Data", winperm.ErrInvalid)
	}
	clean := filepath.Clean(path)
	if driveRoot(clean) {
		return "", fmt.Errorf("%w: a whole drive is not shared from here", winperm.ErrInvalid)
	}
	if within(clean, systemRoot()) {
		return "", fmt.Errorf("%w: nothing in the Windows folder is shared from here", winperm.ErrInvalid)
	}
	return clean, nil
}

func (s *Server) handleWinShareAdd(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	remark := strings.TrimSpace(r.PostFormValue("remark"))
	create := r.PostFormValue("create") == "1"
	err := winperm.CheckShareName(name)
	if err == nil {
		err = winperm.CheckRemark(remark)
	}
	var path string
	if err == nil {
		path, err = checkSharePath(r.PostFormValue("path"))
	}
	made := false
	if err == nil {
		info, statErr := os.Stat(path)
		switch {
		case statErr == nil && !info.IsDir():
			err = fmt.Errorf("%w: %s is a file, not a folder", winperm.ErrInvalid, path)
		case errors.Is(statErr, fs.ErrNotExist) && create:
			// The new folder takes the permissions of the folder it is made in, as a folder made in Explorer does.
			if err = os.MkdirAll(path, 0o755); err == nil {
				made = true
			}
		case errors.Is(statErr, fs.ErrNotExist):
			err = fmt.Errorf("%w: the folder %s does not exist; tick \"Make the folder\" to make it", winperm.ErrInvalid, path)
		case statErr != nil:
			err = statErr
		}
	}
	if err == nil {
		err = s.winSys().AddShare(name, path, remark)
		if err != nil && made {
			_ = os.Remove(path) // the folder was made for the share only, and it is still empty
		}
	}
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.svc.Audit(r.Context(), audit.Event{Actor: sess.User, Action: audit.ActionShareCreate, TargetType: audit.TargetWinShare, TargetID: name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: map[string]any{"path": path, "remark": remark, "made_folder": made,
			"share_permissions": []string{`NT AUTHORITY\Authenticated Users: full`}}})
	s.setFlash(w, "ok", "flash.share_added")
	http.Redirect(w, r, buildURL("/permissions/folder", "share", name), http.StatusSeeOther)
}

// --- A shared folder and the folders below it ---------------------------------

// permEntryRow is an entry of a list of permissions on the page.
type permEntryRow struct {
	Index     int
	Name      string
	SID       string
	Kind      winperm.Kind
	Deny      bool
	Level     winperm.Level
	Rights    []string
	Applies   string
	Locked    bool // SYSTEM and Administrators on a folder: they keep full control
	Inherited bool
	Other     bool // an entry TimeVault does not write back
}

func permRows(entries []winperm.Entry, folder bool) []permEntryRow {
	out := make([]permEntryRow, 0, len(entries))
	for i, e := range entries {
		row := permEntryRow{Index: i, Name: e.Principal.Name, SID: e.Principal.SID, Kind: e.Principal.Kind, Deny: e.Deny,
			Inherited: e.Inherited(), Other: e.Other != 0, Applies: e.AppliesTo()}
		if folder {
			row.Level, row.Locked = e.FolderLevel(), winperm.Protected(e.Principal.SID)
		} else {
			row.Level = e.ShareLevel()
		}
		if row.Level == winperm.LevelCustom {
			row.Rights = winperm.Rights(e.Mask)
		}
		if !folder {
			row.Applies = "" // a share has no folders below it
		}
		out = append(out, row)
	}
	return out
}

// permChoice is a proposal of the box that names an account or a group.
type permChoice struct {
	Value string
	Label string
}

// permChoices proposes the people of the user directory by employee ID, the local groups and the groups everybody is in.
func (s *Server) permChoices(ctx context.Context) []permChoice {
	var out []permChoice
	if groups, err := s.winSys().Groups(); err == nil {
		for _, g := range groups {
			if !g.Builtin {
				out = append(out, permChoice{Value: g.Name, Label: g.Comment})
			}
		}
	}
	out = append(out, permChoice{Value: "Authenticated Users"}, permChoice{Value: "Everyone"})
	if accounts, ok := s.directoryAccounts(ctx); ok {
		for _, a := range accounts {
			out = append(out, permChoice{Value: a.ID, Label: a.Name})
		}
	}
	return out
}

// resolvePrincipal finds what was typed in the box that names an account or a group: an employee ID that the user
// directory knows stands for the account of that ID in the domain of the computer; anything else is asked of Windows as
// it is (a local group, DOMAIN\name, a group of the domain, Everyone ...).
func (s *Server) resolvePrincipal(ctx context.Context, typed string) (winperm.Principal, error) {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return winperm.Principal{}, fmt.Errorf("%w: name an account or a group", winperm.ErrInvalid)
	}
	sys := s.winSys()
	if !strings.ContainsAny(typed, `\@`) && !strings.HasPrefix(strings.ToUpper(typed), "S-1-") {
		if acct, err := s.auth.FindAccount(ctx, typed); err == nil {
			if d := sys.Domain(); d != "" {
				return sys.Lookup(d + `\` + acct.ID)
			}
			return sys.Lookup(acct.ID)
		}
	}
	return sys.Lookup(typed)
}

// permPath finds a folder of a share: the share, the folder's path below it ("" for the shared folder itself, with
// backslashes) and its path on the disk. A path that would leave the share (.., a junction that points elsewhere) is
// not found.
func (s *Server) permPath(shareName, rel string) (winperm.Share, string, string, error) {
	share, err := s.winSys().Share(strings.TrimSpace(shareName))
	if err != nil {
		return winperm.Share{}, "", "", err
	}
	notFound := fmt.Errorf("the folder: %w", winperm.ErrNotFound)
	rel = strings.Trim(strings.ReplaceAll(rel, "/", `\`), `\`)
	if rel != "" {
		for _, seg := range strings.Split(rel, `\`) {
			if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `:*?"<>|`) || systemFolderName(seg) {
				return winperm.Share{}, "", "", notFound
			}
		}
	}
	full := filepath.Clean(share.Path)
	if rel != "" {
		full = filepath.Join(full, rel)
	}
	if info, err := os.Stat(full); err != nil || !info.IsDir() {
		return winperm.Share{}, "", "", notFound
	}
	if rel != "" {
		root, err1 := platform.ResolvePath(share.Path)
		real, err2 := platform.ResolvePath(full)
		if err1 != nil || err2 != nil || !within(real, root) {
			return winperm.Share{}, "", "", notFound
		}
	}
	return share, rel, full, nil
}

// subfolders lists the folders in a folder by name, without links and junctions and the folders Windows keeps at the
// top of a drive; more is how many were left out beyond maxSubfolders.
func subfolders(full string) (names []string, more int) {
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, 0
	}
	for _, e := range entries {
		if !e.IsDir() || e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || systemFolderName(e.Name()) {
			continue
		}
		names = append(names, e.Name())
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if len(names) > maxSubfolders {
		return names[:maxSubfolders], len(names) - maxSubfolders
	}
	return names, 0
}

type permCrumb struct {
	Name string
	Rel  string
	Last bool
}

type permFolderData struct {
	Share winperm.Share
	// Root says that the page is the shared folder itself, which has the share's settings too.
	Root          bool
	ShareRows     []permEntryRow
	ShareRev      string
	ShareEditable bool
	Rel           string
	Path          string
	Crumbs        []permCrumb
	ACL           winperm.ACL
	Rev           string
	Explicit      []permEntryRow
	Inherited     []permEntryRow
	Editable      bool
	// DriveRoot says that the folder is the top of a drive: shown, not changed.
	DriveRoot   bool
	Subfolders  []string
	MoreFolders int
	Folders     []monitoredFolder
	Choices     []permChoice
	Levels      []winperm.Level
	Writing     *winperm.Write
	Last        *winperm.Write
	LastError   string
	LastTook    string
	// NetPath is how people reach the shared folder over the network.
	NetPath string
}

// netPath is \server\share with the name of this server that people type (Site setting server_host), or the name of
// the computer.
func (s *Server) netPath(share string) string {
	host := s.opts.Deployment.ServerHost
	if host == "" {
		host, _ = os.Hostname()
	}
	return `\\` + host + `\` + share
}

// subpath is the path of a folder in the folder rel of a share.
func subpath(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + `\` + name
}

func (s *Server) handlePermFolder(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	share, rel, full, err := s.permPath(r.FormValue("share"), r.FormValue("path"))
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	acl, err := s.winSys().FolderACL(full)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	d := &permFolderData{Share: share, Root: rel == "", Rel: rel, Path: full, ACL: acl, Rev: acl.Rev(), Editable: acl.Editable(),
		DriveRoot: driveRoot(full), Levels: winperm.Levels}
	d.Explicit = permRows(acl.Explicit(), true)
	d.Inherited = permRows(acl.Inherited(), true)
	if d.Root {
		d.ShareRows = permRows(share.Permissions.Explicit(), false)
		d.ShareRev = share.Permissions.Rev()
		d.ShareEditable = share.Permissions.NoList || share.Permissions.Editable()
	}
	if rel != "" {
		parts := strings.Split(rel, `\`)
		for i, name := range parts {
			d.Crumbs = append(d.Crumbs, permCrumb{Name: name, Rel: strings.Join(parts[:i+1], `\`), Last: i == len(parts)-1})
		}
	}
	d.Subfolders, d.MoreFolders = subfolders(full)
	d.Folders = monitoredBelow(s.monitoredFolders(r.Context(), sess), full)
	d.Choices = s.permChoices(r.Context())
	if wr, ok := s.opts.Windows.Current(); ok {
		d.Writing = &wr
	}
	if wr, ok := s.opts.Windows.Last(full); ok {
		d.Last = &wr
		d.LastTook = wr.Ended.Sub(wr.Started).Round(100 * time.Millisecond).String()
		if wr.Err != nil {
			d.LastError = wr.Err.Error()
		}
	}
	d.NetPath = s.netPath(share.Name)
	p := s.newPage(r, sess, "perm.folder_title", "permissions")
	p.Title = share.Name + " · " + p.Title
	p.Data = d
	s.render(w, r, "permissions_folder", http.StatusOK, p)
}

// entryChanges reads the changes of the entries of a list from a form: <prefix><i>_remove and <prefix><i>_level for the
// count entries the form was made with.
func entryChanges(r *http.Request, prefix string) []winperm.EntryChange {
	n, _ := strconv.Atoi(r.PostFormValue(prefix + "count"))
	if n < 0 || n > 10000 {
		n = 0
	}
	var out []winperm.EntryChange
	for i := range n {
		c := winperm.EntryChange{Index: i, Remove: r.PostFormValue(fmt.Sprintf("%s%d_remove", prefix, i)) == "1"}
		if l := r.PostFormValue(fmt.Sprintf("%s%d_level", prefix, i)); l != "" && l != string(winperm.LevelCustom) {
			c.Level = winperm.Level(l)
		}
		if c.Remove || c.Level != "" {
			out = append(out, c)
		}
	}
	return out
}

func folderURL(share, rel string) string {
	if rel == "" {
		return buildURL("/permissions/folder", "share", share)
	}
	return buildURL("/permissions/folder", "share", share, "path", rel)
}

func (s *Server) handlePermFolderSave(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	ctx := r.Context()
	share, rel, full, err := s.permPath(r.PostFormValue("share"), r.PostFormValue("path"))
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	back := folderURL(share.Name, rel)
	if driveRoot(full) {
		s.handleErr(w, r, fmt.Errorf("%w: the permissions of a whole drive are not changed here", winperm.ErrInvalid))
		return
	}
	sys := s.winSys()
	cur, err := sys.FolderACL(full)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	edit := winperm.Edit{Rev: r.PostFormValue("rev"), Changes: entryChanges(r, "e"), Inherit: r.PostFormValue("inherit") == "1"}
	if who := strings.TrimSpace(r.PostFormValue("add_who")); who != "" {
		if edit.Add, err = s.resolvePrincipal(ctx, who); err != nil {
			s.handleErr(w, r, err)
			return
		}
		edit.AddLevel = winperm.Level(r.PostFormValue("add_level"))
	}
	plan, err := winperm.PlanFolder(cur, edit)
	switch {
	case errors.Is(err, winperm.ErrChanged):
		s.setFlash(w, "error", "flash.perm_changed")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	case err != nil:
		s.handleErr(w, r, err)
		return
	case !plan.Changed:
		s.setFlash(w, "info", "flash.perm_unchanged")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	detail := map[string]any{
		"share": share.Name, "path": rel, "inherit_before": !cur.Protected, "inherit": !plan.Protected,
		"before": winperm.DescribeAll(cur.Explicit(), true), "after": winperm.DescribeAll(plan.Explicit, true),
	}
	if len(plan.Kept) > 0 {
		detail["kept"] = winperm.DescribeAll(plan.Kept, true)
	}
	actor, addr := sess.User, s.clientIP(r)
	wr, err := s.opts.Windows.Begin(full, actor, func() error { return sys.SetFolderACL(full, plan.Protected, plan.Explicit) }, func(done winperm.Write) {
		// The lists are in the event of the start; this one says how it ended.
		ev := audit.Event{Actor: actor, Action: audit.ActionPermissionFinish, TargetType: audit.TargetWinFolder, TargetID: full,
			Result: audit.ResultOK, RemoteAddr: addr, Detail: map[string]any{"share": share.Name, "path": rel}, Duration: done.Ended.Sub(done.Started)}
		if done.Err != nil {
			ev.Result, ev.Detail["error"] = audit.ResultFailed, done.Err.Error()
			s.log.Error("the permissions of a folder could not be written", "path", full, "error", done.Err)
		}
		actx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		s.svc.Audit(actx, ev)
	})
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.svc.Audit(ctx, audit.Event{Actor: actor, Action: audit.ActionPermissionRequest, TargetType: audit.TargetWinFolder, TargetID: full,
		Result: audit.ResultOK, RemoteAddr: addr, Detail: detail})
	select {
	case <-wr.Done():
		if last, ok := s.opts.Windows.Last(full); ok && last.Err != nil {
			s.setFlash(w, "error", "flash.perm_failed")
		} else {
			s.setFlash(w, "ok", "flash.perm_saved")
		}
	case <-time.After(permWait):
		s.setFlash(w, "info", "flash.perm_writing")
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func (s *Server) handleWinShareSave(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	ctx := r.Context()
	sys := s.winSys()
	share, err := sys.Share(strings.TrimSpace(r.PostFormValue("share")))
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	back := folderURL(share.Name, "")
	remark := strings.TrimSpace(r.PostFormValue("remark"))
	if err := winperm.CheckRemark(remark); err != nil {
		s.handleErr(w, r, err)
		return
	}
	edit := winperm.Edit{Rev: r.PostFormValue("rev"), Changes: entryChanges(r, "s")}
	if who := strings.TrimSpace(r.PostFormValue("add_who")); who != "" {
		if edit.Add, err = s.resolvePrincipal(ctx, who); err != nil {
			s.handleErr(w, r, err)
			return
		}
		edit.AddLevel = winperm.Level(r.PostFormValue("add_level"))
	}
	var perms []winperm.Entry // nil keeps the share permissions as they are
	touched := len(edit.Changes) > 0 || edit.Add.SID != ""
	if touched || edit.Rev != share.Permissions.Rev() {
		plan, err := winperm.PlanShare(share.Permissions, edit)
		switch {
		case errors.Is(err, winperm.ErrChanged):
			s.setFlash(w, "error", "flash.perm_changed")
			http.Redirect(w, r, back, http.StatusSeeOther)
			return
		case err != nil:
			s.handleErr(w, r, err)
			return
		case plan.Changed:
			perms = plan.Explicit
		}
	}
	if perms == nil && remark == share.Remark {
		s.setFlash(w, "info", "flash.perm_unchanged")
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	if err := sys.SetShare(share.Name, remark, perms); err != nil {
		s.handleErr(w, r, err)
		return
	}
	detail := map[string]any{"path": share.Path}
	if remark != share.Remark {
		detail["remark_before"], detail["remark"] = share.Remark, remark
	}
	if perms != nil {
		detail["before"] = winperm.DescribeAll(share.Permissions.Explicit(), false)
		if share.Permissions.NoList {
			detail["before"] = []string{"(no list: everybody may do everything)"}
		}
		detail["after"] = winperm.DescribeAll(perms, false)
	}
	s.svc.Audit(ctx, audit.Event{Actor: sess.User, Action: audit.ActionShareUpdate, TargetType: audit.TargetWinShare, TargetID: share.Name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: detail})
	s.setFlash(w, "ok", "flash.share_saved")
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func (s *Server) handleWinShareDelete(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	sys := s.winSys()
	share, err := sys.Share(strings.TrimSpace(r.PostFormValue("share")))
	if err == nil && r.PostFormValue("confirm") != "1" {
		err = fmt.Errorf("%w: tick the box to confirm that the share is to be removed", winperm.ErrInvalid)
	}
	if err == nil {
		err = sys.DeleteShare(share.Name)
	}
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.svc.Audit(r.Context(), audit.Event{Actor: sess.User, Action: audit.ActionShareDelete, TargetType: audit.TargetWinShare, TargetID: share.Name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: map[string]any{"path": share.Path, "remark": share.Remark, "connections": share.Uses,
			"share_permissions": winperm.DescribeAll(share.Permissions.Explicit(), false)}})
	s.setFlash(w, "ok", "flash.share_removed")
	http.Redirect(w, r, "/permissions", http.StatusSeeOther)
}

// --- Local groups -----------------------------------------------------------------

type permGroupData struct {
	Group   winperm.Group
	Members []winperm.Principal
	Choices []permChoice
	Domain  string
}

func (s *Server) handlePermGroup(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	sys := s.winSys()
	g, err := sys.Group(strings.TrimSpace(r.FormValue("name")))
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	members, err := sys.Members(g.Name)
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	d := &permGroupData{Group: g, Members: members, Domain: sys.Domain()}
	if !g.Builtin {
		d.Choices = s.permChoices(r.Context())
	}
	p := s.newPage(r, sess, "perm.group_title", "permissions")
	p.Title = g.Name + " · " + p.Title
	p.Data = d
	s.render(w, r, "permissions_group", http.StatusOK, p)
}

func groupURL(name string) string { return buildURL("/permissions/group", "name", name) }

func (s *Server) handleGroupAdd(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	comment := strings.TrimSpace(r.PostFormValue("comment"))
	err := winperm.CheckGroupName(name)
	if err == nil {
		err = winperm.CheckRemark(comment)
	}
	if err == nil {
		err = s.winSys().AddGroup(name, comment)
	}
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.svc.Audit(r.Context(), audit.Event{Actor: sess.User, Action: audit.ActionGroupCreate, TargetType: audit.TargetWinGroup, TargetID: name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: map[string]any{"comment": comment}})
	s.setFlash(w, "ok", "flash.group_added")
	http.Redirect(w, r, groupURL(name), http.StatusSeeOther)
}

// changeableGroup is a local group whose members may be changed here: not a group of Windows itself.
func (s *Server) changeableGroup(name string) (winperm.Group, error) {
	g, err := s.winSys().Group(strings.TrimSpace(name))
	if err != nil {
		return g, err
	}
	if g.Builtin {
		return g, winperm.ErrBuiltin
	}
	return g, nil
}

func (s *Server) handleMemberAdd(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	g, err := s.changeableGroup(r.PostFormValue("name"))
	var who winperm.Principal
	if err == nil {
		who, err = s.resolvePrincipal(r.Context(), r.PostFormValue("who"))
	}
	if err == nil {
		err = s.winSys().AddMember(g.Name, who.SID)
	}
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.svc.Audit(r.Context(), audit.Event{Actor: sess.User, Action: audit.ActionGroupMember, TargetType: audit.TargetWinGroup, TargetID: g.Name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: map[string]any{"added": who.Name, "sid": who.SID}})
	s.setFlash(w, "ok", "flash.member_added")
	http.Redirect(w, r, groupURL(g.Name), http.StatusSeeOther)
}

func (s *Server) handleMemberRemove(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	sys := s.winSys()
	g, err := s.changeableGroup(r.PostFormValue("name"))
	sid := strings.TrimSpace(r.PostFormValue("sid"))
	var who winperm.Principal
	if err == nil {
		var members []winperm.Principal
		if members, err = sys.Members(g.Name); err == nil {
			i := slices.IndexFunc(members, func(p winperm.Principal) bool { return p.SID == sid })
			if i < 0 {
				err = fmt.Errorf("the member: %w", winperm.ErrNotFound)
			} else {
				who = members[i]
			}
		}
	}
	if err == nil {
		err = sys.RemoveMember(g.Name, sid)
	}
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	s.svc.Audit(r.Context(), audit.Event{Actor: sess.User, Action: audit.ActionGroupMember, TargetType: audit.TargetWinGroup, TargetID: g.Name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: map[string]any{"removed": who.Name, "sid": who.SID}})
	s.setFlash(w, "ok", "flash.member_removed")
	http.Redirect(w, r, groupURL(g.Name), http.StatusSeeOther)
}

func (s *Server) handleGroupDelete(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "errors.generic")
		return
	}
	sys := s.winSys()
	g, err := s.changeableGroup(r.PostFormValue("name"))
	if err == nil && r.PostFormValue("confirm") != "1" {
		err = fmt.Errorf("%w: tick the box to confirm that the group is to be deleted", winperm.ErrInvalid)
	}
	var members []winperm.Principal
	if err == nil {
		members, err = sys.Members(g.Name)
	}
	if err == nil {
		err = sys.DeleteGroup(g.Name)
	}
	if err != nil {
		s.handleErr(w, r, err)
		return
	}
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, m.Name)
	}
	s.svc.Audit(r.Context(), audit.Event{Actor: sess.User, Action: audit.ActionGroupDelete, TargetType: audit.TargetWinGroup, TargetID: g.Name,
		Result: audit.ResultOK, RemoteAddr: s.clientIP(r), Detail: map[string]any{"comment": g.Comment, "members": names, "sid": g.SID}})
	s.setFlash(w, "ok", "flash.group_removed")
	http.Redirect(w, r, "/permissions", http.StatusSeeOther)
}
