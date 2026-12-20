package backup

import (
	"context"
	"os"
	"testing"

	"timevault/internal/catalog"
)

// The files that a cloud service keeps elsewhere look like ordinary ones; only their attributes tell. A test cannot make such
// a file, so it says which ones have the attributes.
func TestFilesThatAreOnlyInTheCloudAreNotRead(t *testing.T) {
	e := newEnv(t)
	e.put(e.srcDir, "here.txt", "here")
	e.put(e.srcDir, "was-here.txt", "backed up before it went to the cloud")
	e.put(e.srcDir, "cloud.txt", "never here")
	away := map[string]bool{"cloud.txt": true}
	var read []string
	real := e.eng.attrsOf
	e.eng.attrsOf = func(info os.FileInfo) uint32 {
		if away[info.Name()] {
			return real(info) | 0x400000
		}
		return real(info)
	}
	e.eng.hook = func(what, rel string) {
		if what == "opened" {
			read = append(read, rel)
		}
	}
	opened := func(name string) bool {
		for _, r := range read {
			if r == name {
				return true
			}
		}
		return false
	}

	// A server reads every file, as it always did.
	e.eng.skipCloud = false
	p := e.backup()
	if !opened("cloud.txt") || p.SkippedCount != 0 {
		t.Fatalf("without the rule: read %v, %d skipped", read, p.SkippedCount)
	}

	e = newEnv(t)
	e.put(e.srcDir, "here.txt", "here")
	e.put(e.srcDir, "was-here.txt", "backed up before it went to the cloud")
	e.put(e.srcDir, "cloud.txt", "never here")
	e.eng.attrsOf = func(info os.FileInfo) uint32 {
		if away[info.Name()] {
			return real(info) | 0x400000
		}
		return real(info)
	}
	e.eng.hook = func(what, rel string) {
		if what == "opened" {
			read = append(read, rel)
		}
	}
	e.eng.skipCloud, read = true, nil
	p = e.backup()
	if opened("cloud.txt") || !opened("here.txt") {
		t.Fatalf("read %v; want everything but the file in the cloud", read)
	}
	if en := e.entry(p.Seq, "cloud.txt"); en.State != catalog.VersionSkipped || en.SkipReason != "only in the cloud, not on this computer" || p.SkippedCount != 1 {
		t.Fatalf("the file in the cloud = %+v, %d skipped", en, p.SkippedCount)
	}

	// A file that goes to the cloud later keeps its version, and nothing changed.
	away["was-here.txt"], read = true, nil
	if _, err := e.eng.Run(context.Background(), e.src.ID, RunOptions{SkipUnchanged: true}, nil); err != ErrUnchanged {
		t.Fatalf("a backup after a file went to the cloud = %v, want ErrUnchanged", err)
	}
	p = e.backup()
	if en := e.entry(p.Seq, "was-here.txt"); en.State != catalog.VersionOK || e.content(en) != "backed up before it went to the cloud" || len(read) != 0 {
		t.Fatalf("the file that went to the cloud = %+v, read %v", en, read)
	}
	// Changed there, its last version stays, and the backup says that something is missing.
	e.put(e.srcDir, "was-here.txt", "changed in the cloud")
	p = e.backup()
	if en := e.entry(p.Seq, "was-here.txt"); en.State != catalog.VersionOK || e.content(en) != "backed up before it went to the cloud" || p.SkippedCount != 2 || len(read) != 0 {
		t.Fatalf("the file that changed in the cloud = %+v, %d skipped, read %v", en, p.SkippedCount, read)
	}
}
