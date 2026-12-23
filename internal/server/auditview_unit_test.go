package server

import (
	"slices"
	"strings"
	"testing"

	"timevault/internal/audit"
)

func TestAuditDetailsAreLinesAndALongOneIsFolded(t *testing.T) {
	p := &Page{loc: &Locale{lang: "en"}}
	if p.AuditDetail(audit.Event{}) != nil {
		t.Fatal("an event without details has a detail line")
	}
	short := p.AuditDetail(audit.Event{Detail: map[string]any{"method": "password", "n": float64(3), "ok": true}})
	if short == nil || short.Fold || short.Count != 3 {
		t.Fatalf("short = %+v", short)
	}
	if four := p.AuditDetail(audit.Event{Detail: map[string]any{"a": "1", "b": "2", "c": "3", "d": "4"}}); !four.Fold {
		t.Fatal("details of more than 3 lines are not folded")
	}
	if got := []string{short.Lines[0].Key, short.Lines[1].Key, short.Lines[2].Key}; !slices.Equal(got, []string{"method", "n", "ok"}) {
		t.Fatalf("keys are not sorted: %v", got)
	}
	if short.Lines[1].Values[0] != "3" || short.Lines[2].Values[0] != "true" {
		t.Fatalf("values = %+v", short.Lines)
	}
	long := p.AuditDetail(audit.Event{Detail: map[string]any{
		"after":  []any{`CO\E1001: modify`, `BUILTIN\Administrators: full`, `NT AUTHORITY\SYSTEM: full`},
		"before": []any{},
		"share":  "01_Common",
		"extra":  map[string]any{"a": float64(1)},
	}})
	if !long.Fold || long.Count != 6 || !strings.HasPrefix(long.First, `after: CO\E1001: modify, BUILTIN`) {
		t.Fatalf("long = %+v", long)
	}
	if len(long.Lines[0].Values) != 3 || long.Lines[1].Values[0] != "[]" || long.Lines[2].Values[0] != `{"a":1}` {
		t.Fatalf("lines = %+v", long.Lines)
	}
	if one := p.AuditDetail(audit.Event{Detail: map[string]any{"error": strings.Repeat("x", auditFoldChars+1)}}); !one.Fold || len([]rune(one.First)) > 121 {
		t.Fatalf("a very long value is not folded: fold %t, first %d", one.Fold, len(one.First))
	}
	if p.AuditTargetLabel("win_folder") != "Folder permissions" || p.AuditTargetLabel("odd") != "odd" {
		t.Fatal("target labels")
	}
}
