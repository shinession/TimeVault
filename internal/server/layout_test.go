package server_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The header (ADR 0025, 0026): the main tabs, the menu Manage, the text size button, and the theme, the language and the
// sign-out button, which are at hand and in no menu.
func TestTheHeaderGroupsTheRarePagesInAMenu(t *testing.T) {
	h := newHarness(t)
	h.login()
	_, body := h.get("/audit")
	nav := body[strings.Index(body, `<nav class="tv-nav"`):strings.Index(body, `</nav>`)]
	tabs := regexp.MustCompile(`class="tv-nav-link[^"]*" data-nav="([a-z]+)"`).FindAllStringSubmatch(nav, -1)
	var names []string
	for _, m := range tabs {
		names = append(names, m[1])
	}
	if strings.Join(names, ",") != "explorer,history,backups" {
		t.Fatalf("the tabs of the header are %v", names)
	}
	manage := nav[strings.Index(nav, `id="tv-manage-menu"`):]
	for _, want := range []string{`data-nav="audit"`, `data-nav="settings"`, `data-nav="status"`} {
		if !strings.Contains(manage, want) {
			t.Errorf("the menu Manage has no %s", want)
		}
	}
	if !regexp.MustCompile(`class="tv-nav-link tv-menu-toggle is-active"`).MatchString(nav) || !strings.Contains(manage, `class="tv-menu-item is-active" role="menuitem" data-nav="audit"`) {
		t.Error("on the Audit page the menu Manage and its entry Audit are not marked")
	}
	if _, explorer := h.get("/explorer"); strings.Contains(explorer, "tv-menu-toggle is-active") {
		t.Error("the menu Manage is marked on the Explorer")
	}
	if !strings.Contains(body, `<meta name="tv-text-sizes" content="50,75,90,100,110,125,150,175,200">`) ||
		!strings.Contains(body, `data-textsize-value="200"`) || !strings.Contains(body, `<span>100% (default)</span>`) {
		t.Error("the text size button or its levels are missing")
	}
	header := body[strings.Index(body, `<header class="tv-header"`):strings.Index(body, `</header>`)]
	outside := regexp.MustCompile(`(?s)<div class="tv-menu-list.*?</div>\s*</div>`).ReplaceAllString(header, "")
	if strings.Contains(outside, `tv-menu-item`) {
		t.Fatal("the test did not take the menus out of the header")
	}
	for _, want := range []string{`class="tv-iconbtn" data-theme-toggle`, `class="tv-lang"`, `data-tour="account"`, `<span class="tv-user"`,
		`<button class="tv-iconbtn" type="submit" title="Sign out"`} {
		if strings.Count(outside, want) != 1 {
			t.Errorf("the header has %d times %s outside its menus, want 1", strings.Count(outside, want), want)
		}
	}
	if strings.Contains(header, "tv-account-menu") || strings.Count(header, `aria-haspopup="menu"`) != 2 {
		t.Error("the header has another menu than Manage and the text size")
	}

	// A visitor has no menu Manage and no account, but the theme, the language and the text size at hand.
	res, visitor := h.visitor().get("/explorer")
	if res.StatusCode != http.StatusOK || strings.Contains(visitor, "tv-manage-menu") || strings.Contains(visitor, `action="/logout"`) {
		t.Fatal("a visitor gets the menu Manage or the sign-out button of an account")
	}
	for _, want := range []string{`data-theme-toggle`, `class="tv-lang"`, `data-textsize-value`, `tv-signin`} {
		if !strings.Contains(visitor, want) {
			t.Errorf("the page of a visitor has no %s", want)
		}
	}
	// The sign-in page keeps the text size, the theme and the language.
	if _, login := h.visitor().get("/login"); !strings.Contains(login, "data-textsize-value") || !strings.Contains(login, "data-theme-toggle") {
		t.Error("the sign-in page has no text size or theme button")
	}
}

// The Audit page shows the details of an event under it, a key per line, instead of a column of JSON.
func TestTheAuditPageShowsDetailsAsLines(t *testing.T) {
	h := newHarness(t)
	h.login()
	_, body := h.get("/audit")
	if strings.Contains(body, `<th>Details</th>`) || strings.Contains(body, `<code>{`) {
		t.Fatal("the audit page still has a column of JSON")
	}
	if !strings.Contains(body, `class="tv-audit-detail"`) || !strings.Contains(body, `<dt>method</dt><dd>password</dd>`) {
		t.Fatal("the details of the sign-in are not shown as lines")
	}
	assertCSPClean(t, "/audit", body)
}
