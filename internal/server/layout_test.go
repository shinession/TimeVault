package server_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// The header of 1.5.4 (ADR 0025): the main tabs, the menu Manage, the text size button and the menu of the account.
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
	account := body[strings.Index(body, `id="tv-account-menu"`):]
	for _, want := range []string{`data-theme-toggle`, `class="tv-lang-link`, `action="/logout"`} {
		if !strings.Contains(account, want) {
			t.Errorf("the menu of the account has no %s", want)
		}
	}
	if i := strings.Index(body, `action="/logout"`); i < strings.Index(body, `id="tv-account-menu"`) {
		t.Error("the sign-out button is outside the menu of the account")
	}

	// A visitor has no menu Manage and no account, but the theme, the language and the text size at hand.
	res, visitor := h.visitor().get("/explorer")
	if res.StatusCode != http.StatusOK || strings.Contains(visitor, "tv-manage-menu") || strings.Contains(visitor, "tv-account-menu") {
		t.Fatal("a visitor gets the menus of an account")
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
