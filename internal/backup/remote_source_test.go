package backup

import (
	"errors"
	"testing"

	"timevault/internal/catalog"
)

// A folder of another computer is checked as a path: the host of a client cannot look at that disk.
func TestAFolderOfAnotherComputerIsCheckedAsAPath(t *testing.T) {
	others := []catalog.SourceSummary{{Source: catalog.Source{ID: 1, Name: "Documents", RootPath: `C:\Users\ann\Documents`}}}
	protected := []string{`D:\Restores`}
	prepare := func(root string) (catalog.NewSource, error) {
		return PrepareRemoteSource(SourceRequest{Name: "A folder", RootPath: root}, "E100", nil, others, protected)
	}

	// The folder does not exist on this computer; that is the client's to check.
	ns, err := prepare(` C:/Users/ann/Pictures/ `)
	if err != nil || ns.RootPath != `C:\Users\ann\Pictures` || ns.CreatedBy != "E100" {
		t.Fatalf("a folder of the other computer = %+v, %v", ns, err)
	}
	for what, root := range map[string]string{
		"a relative path":                 `Users\ann`,
		"a network share":                 `\\nas\share\ann`,
		"no drive":                        `\Users\ann`,
		"a line break":                    "C:\\Users\\ann\nx",
		"a folder inside another folder":  `c:\users\ANN\documents\work`,
		"a folder around another folder":  `C:\Users`,
		"the same folder written as such": `C:\Users\ann\Documents\`,
		"the restore folder":              `D:\Restores\old`,
		"empty":                           ``,
	} {
		if _, err := prepare(root); !errors.Is(err, ErrInvalidSource) {
			t.Errorf("%s (%q) = %v, want ErrInvalidSource", what, root, err)
		}
	}

	// A change keeps the folder when it is the same or left out, and does not overlap itself.
	cur := others[0].Source
	for _, root := range []string{"", `c:\users\ann\documents`} {
		ns, err := PrepareRemoteSource(SourceRequest{Name: "Docs", RootPath: root}, "E100", &cur, others, protected)
		if err != nil || ns.RootPath != cur.RootPath || ns.Name != "Docs" || ns.CreatedBy != "E100" {
			t.Errorf("a change with the folder %q = %+v, %v", root, ns, err)
		}
	}
	if ns, err := PrepareRemoteSource(SourceRequest{Name: "Docs", RootPath: `C:\Users\ann\Documents\Work`}, "E100", &cur, others, protected); err != nil || ns.RootPath != `C:\Users\ann\Documents\Work` {
		t.Errorf("moving a folder inside itself = %+v, %v", ns, err)
	}
	// The rest is checked as for a folder of the server.
	if _, err := PrepareRemoteSource(SourceRequest{Name: " ", RootPath: `E:\Data`}, "E100", nil, others, protected); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("a folder without a name = %v", err)
	}
}
