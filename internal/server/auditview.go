package server

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"timevault/internal/audit"
)

// The details of an audit event as the Audit page shows them (ADR 0025): on a line of their own under the event, one
// line per key and one per item of a list, so that a long one is readable; a long one is folded behind its first line.
// The API keeps giving the details as they are stored.

// auditFoldLines and auditFoldChars decide when the details of an event are folded: more lines than this, or a value
// longer than this.
const (
	auditFoldLines = 3
	auditFoldChars = 240
)

type auditDetailLine struct {
	Key    string
	Values []string
}

type auditDetailView struct {
	Lines []auditDetailLine
	// Count is how many lines the details have when they are open.
	Count int
	// Fold says that the details are long: the page shows First and opens the rest on a click.
	Fold  bool
	First string
}

// AuditDetail is the details of an event for the Audit page; nil when it has none.
func (p *Page) AuditDetail(e audit.Event) *auditDetailView {
	if len(e.Detail) == 0 {
		return nil
	}
	keys := make([]string, 0, len(e.Detail))
	for k := range e.Detail {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	v := &auditDetailView{}
	for _, k := range keys {
		vals := detailValues(e.Detail[k])
		v.Lines = append(v.Lines, auditDetailLine{Key: k, Values: vals})
		v.Count += len(vals)
		for _, s := range vals {
			if len([]rune(s)) > auditFoldChars {
				v.Fold = true
			}
		}
	}
	if v.Count > auditFoldLines {
		v.Fold = true
	}
	first := v.Lines[0]
	v.First = first.Key + ": " + strings.Join(first.Values, ", ")
	if r := []rune(v.First); len(r) > 120 {
		v.First = string(r[:120]) + "…"
	}
	return v
}

// detailValues writes a value of the details as lines: a list gives a line per item, anything else one line.
func detailValues(v any) []string {
	switch x := v.(type) {
	case []any:
		if len(x) == 0 {
			return []string{"[]"}
		}
		out := make([]string, 0, len(x))
		for _, item := range x {
			out = append(out, detailScalar(item))
		}
		return out
	case []string:
		if len(x) == 0 {
			return []string{"[]"}
		}
		return slices.Clone(x)
	}
	return []string{detailScalar(v)}
}

func detailScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		if x == "" {
			return `""`
		}
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64: // numbers read back from the database
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case int, int32, int64, uint, uint32, uint64, float32:
		return fmt.Sprint(x)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// AuditTargetLabel names the kind of thing an event is about (a folder, a job, a share ...); a kind without a text is
// shown as it is stored.
func (p *Page) AuditTargetLabel(v string) string { return p.label("audit.target.", v) }
