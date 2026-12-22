package winperm

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	pSystem  = Principal{SID: SIDSystem, Name: `NT AUTHORITY\SYSTEM`, Kind: KindWellKnown}
	pAdmins  = Principal{SID: SIDAdministrators, Name: `BUILTIN\Administrators`, Kind: KindAlias}
	pEvery   = Principal{SID: SIDEveryone, Name: "Everyone", Kind: KindWellKnown}
	pIQA     = Principal{SID: "S-1-5-21-9-9-9-1008", Name: `PROD_ENG\IQA`, Kind: KindAlias}
	pSPC     = Principal{SID: "S-1-5-21-9-9-9-1009", Name: `PROD_ENG\SPC`, Kind: KindAlias}
	pOwner   = Principal{SID: "S-1-3-0", Name: "CREATOR OWNER", Kind: KindWellKnown}
	pPerson  = Principal{SID: "S-1-5-21-7-7-7-1234", Name: `CO\MES16A60`, Kind: KindUser}
	stdFull  = func(p Principal) Entry { return Entry{Principal: p, Mask: MaskFull, Flags: FlagsStandard} }
	stdLevel = func(p Principal, m uint32) Entry { return Entry{Principal: p, Mask: m, Flags: FlagsStandard} }
)

// s1's 01_Common as it is: Everyone reads, IQA and SectionLeaderAbove have full control, SPC a set of its own, and the
// creator of a file owns it.
func common() ACL {
	return ACL{Protected: true, Entries: []Entry{
		stdLevel(pEvery, MaskRead),
		{Principal: pOwner, Mask: 0x10000000, Flags: FlagsStandard | FlagInheritOnly},
		stdFull(pSystem), stdFull(pAdmins), stdFull(pIQA),
		{Principal: pSPC, Mask: 0x1201FF, Flags: FlagsStandard}, // read, write, delete children, no delete
	}}
}

func TestAChangeKeepsWhatItDoesNotTouchExactly(t *testing.T) {
	cur := common()
	p, err := PlanFolder(cur, Edit{Rev: cur.Rev(), Changes: []EntryChange{{Index: 4, Level: LevelModify}, {Index: 0, Level: LevelRead}},
		Add: pPerson, AddLevel: LevelFull})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Changed || !p.Protected || len(p.Kept) != 0 {
		t.Fatalf("plan = %+v", p)
	}
	want := []string{
		"(A;OICI;0x1200a9;;;S-1-1-0)", "(A;OICIIO;0x10000000;;;S-1-3-0)", "(A;OICI;0x1f01ff;;;S-1-5-18)", "(A;OICI;0x1f01ff;;;S-1-5-32-544)",
		"(A;OICI;0x1301bf;;;S-1-5-21-9-9-9-1008)", "(A;OICI;0x1201ff;;;S-1-5-21-9-9-9-1009)", "(A;OICI;0x1f01ff;;;S-1-5-21-7-7-7-1234)",
	}
	var got []string
	for _, e := range p.Explicit {
		got = append(got, e.sddl())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("entries\n got %v\nwant %v", got, want)
	}
}

func TestNothingIsWrittenWhenNothingChanges(t *testing.T) {
	cur := common()
	p, err := PlanFolder(cur, Edit{Rev: cur.Rev(), Changes: []EntryChange{{Index: 2, Level: LevelFull}, {Index: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Changed {
		t.Fatalf("a form that changed nothing would write: %+v", p)
	}
}

func TestAListThatChangedMeanwhileIsNotWritten(t *testing.T) {
	cur := common()
	rev := cur.Rev()
	cur.Entries = append(cur.Entries, stdLevel(pPerson, MaskRead))
	if _, err := PlanFolder(cur, Edit{Rev: rev}); !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v, want ErrChanged", err)
	}
	if _, err := PlanShare(cur, Edit{Rev: rev}); !errors.Is(err, ErrChanged) {
		t.Fatalf("share: err = %v, want ErrChanged", err)
	}
}

func TestSystemAndAdministratorsKeepFullControl(t *testing.T) {
	cur := common()
	for _, c := range []EntryChange{{Index: 2, Remove: true}, {Index: 3, Remove: true}, {Index: 3, Level: LevelRead}, {Index: 2, Level: LevelModify}} {
		if _, err := PlanFolder(cur, Edit{Rev: cur.Rev(), Changes: []EntryChange{c}}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v, want ErrInvalid", c, err)
		}
	}
	// A folder whose own list lacks them, and that does not take them from above, gets them back.
	bare := ACL{Protected: true, Entries: []Entry{stdFull(pIQA)}}
	p, err := PlanFolder(bare, Edit{Rev: bare.Rev()})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Kept) != 2 || !p.Changed || p.Kept[0].Principal.SID != SIDSystem || p.Kept[1].Principal.SID != SIDAdministrators {
		t.Fatalf("plan = %+v", p)
	}
	// Taken from above while the folder keeps taking them: nothing to add.
	inheriting := ACL{Entries: []Entry{stdFull(pIQA), withFlag(stdFull(pSystem), FlagInherited), withFlag(stdFull(pAdmins), FlagInherited)}}
	p, err = PlanFolder(inheriting, Edit{Rev: inheriting.Rev(), Inherit: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Kept) != 0 || p.Changed {
		t.Fatalf("plan = %+v", p)
	}
	// A folder that starts taking them again does not count on the folder above, which the plan has not read.
	p, err = PlanFolder(bare, Edit{Rev: bare.Rev(), Inherit: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Kept) != 2 || p.Protected {
		t.Fatalf("plan = %+v", p)
	}
}

func withFlag(e Entry, f uint8) Entry { e.Flags |= f; return e }

func TestSwitchingInheritanceOffCopiesTheInheritedEntries(t *testing.T) {
	cur := ACL{Entries: []Entry{
		stdLevel(pPerson, MaskModify),
		withFlag(stdFull(pSystem), FlagInherited), withFlag(stdFull(pAdmins), FlagInherited), withFlag(stdLevel(pEvery, MaskRead), FlagInherited),
		withFlag(stdLevel(pPerson, MaskModify), FlagInherited), // the same as an own entry: copied once
	}}
	p, err := PlanFolder(cur, Edit{Rev: cur.Rev(), Inherit: false})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Protected || !p.Changed || len(p.Explicit) != 4 || len(p.Kept) != 0 {
		t.Fatalf("plan = %+v", p)
	}
	for _, e := range p.Explicit {
		if e.Inherited() {
			t.Fatalf("an inherited entry would be written: %+v", e)
		}
	}
	if _, err := DACL(p.Protected, p.Explicit); err != nil {
		t.Fatal(err)
	}
}

func TestWhatTheEditorRefuses(t *testing.T) {
	cur := ACL{Protected: true, Entries: []Entry{stdFull(pSystem), stdFull(pAdmins), stdLevel(pIQA, MaskRead), {Principal: pSPC, Deny: true, Mask: 0x10000, Flags: FlagsStandard}}}
	rev := cur.Rev()
	for name, e := range map[string]Edit{
		"no such entry":       {Rev: rev, Changes: []EntryChange{{Index: 4, Remove: true}}},
		"unknown level":       {Rev: rev, Changes: []EntryChange{{Index: 2, Level: "write"}}},
		"deny with a level":   {Rev: rev, Changes: []EntryChange{{Index: 3, Level: LevelRead}}},
		"listed twice":        {Rev: rev, Add: pIQA, AddLevel: LevelFull},
		"new without a level": {Rev: rev, Add: pPerson},
	} {
		if _, err := PlanFolder(cur, e); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	p, err := PlanFolder(cur, Edit{Rev: rev, Changes: []EntryChange{{Index: 3, Remove: true}}})
	if err != nil || len(p.Explicit) != 3 {
		t.Fatalf("taking a deny entry away: %+v %v", p, err)
	}
	odd := ACL{Entries: []Entry{stdFull(pSystem), {Other: 5, Principal: Principal{Name: "(entry of type 5)"}}}}
	if _, err := PlanFolder(odd, Edit{Rev: odd.Rev()}); !errors.Is(err, ErrNotEditable) {
		t.Fatalf("err = %v, want ErrNotEditable", err)
	}
	if _, err := PlanFolder(ACL{NoList: true}, Edit{Rev: ACL{NoList: true}.Rev()}); !errors.Is(err, ErrNotEditable) {
		t.Fatalf("no list: err = %v, want ErrNotEditable", err)
	}
}

func TestSharePermissions(t *testing.T) {
	au := Principal{SID: SIDAuthenticatedUsers, Name: `NT AUTHORITY\Authenticated Users`}
	cur := ACL{Entries: []Entry{{Principal: au, Mask: MaskFull}}}
	p, err := PlanShare(cur, Edit{Rev: cur.Rev(), Changes: []EntryChange{{Index: 0, Level: LevelModify}}, Add: pIQA, AddLevel: LevelRead})
	if err != nil {
		t.Fatal(err)
	}
	text, err := DACL(false, p.Explicit)
	if err != nil {
		t.Fatal(err)
	}
	if text != "D:(A;;0x1301bf;;;S-1-5-11)(A;;0x1200a9;;;S-1-5-21-9-9-9-1008)" || !p.Changed {
		t.Fatalf("share list = %s %+v", text, p)
	}
	if _, err := PlanShare(cur, Edit{Rev: cur.Rev(), Changes: []EntryChange{{Index: 0, Remove: true}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an empty share list: err = %v", err)
	}
	none := ACL{NoList: true}
	p, err = PlanShare(none, Edit{Rev: none.Rev(), Add: au, AddLevel: LevelFull})
	if err != nil || !p.Changed || len(p.Explicit) != 1 {
		t.Fatalf("a share without a list: %+v %v", p, err)
	}
}

func TestTheListIsWrittenInTheOrderOfWindows(t *testing.T) {
	text, err := DACL(true, []Entry{stdFull(pSystem), {Principal: pSPC, Deny: true, Mask: 0x10000, Flags: FlagObjectInherit}})
	if err != nil {
		t.Fatal(err)
	}
	if text != "D:P(D;OI;0x10000;;;S-1-5-21-9-9-9-1009)(A;OICI;0x1f01ff;;;S-1-5-18)" {
		t.Fatalf("DACL = %s", text)
	}
	if _, err := DACL(false, []Entry{withFlag(stdFull(pSystem), FlagInherited)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an inherited entry: err = %v", err)
	}
	if _, err := DACL(false, []Entry{{Principal: Principal{SID: "IQA"}, Mask: MaskRead}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("not a SID: err = %v", err)
	}
}

func TestLevelsAndDescriptions(t *testing.T) {
	for _, c := range []struct {
		e     Entry
		level Level
	}{
		{stdLevel(pEvery, MaskRead), LevelRead},
		{stdLevel(pEvery, 0x120089), LevelRead},
		{stdLevel(pEvery, MaskModify), LevelModify},
		{withFlag(stdFull(pEvery), FlagInherited), LevelFull},
		{Entry{Principal: pEvery, Mask: MaskFull}, LevelCustom}, // this folder only
		{Entry{Principal: pEvery, Mask: MaskRead, Flags: FlagsStandard, Deny: true}, LevelCustom},
		{stdLevel(pEvery, 0x1201bf), LevelCustom},
	} {
		if got := c.e.FolderLevel(); got != c.level {
			t.Errorf("%s: level %s, want %s", c.e.sddl(), got, c.level)
		}
	}
	if (Entry{Mask: MaskFull}).ShareLevel() != LevelFull || (Entry{Mask: MaskFull, Flags: FlagsStandard}).ShareLevel() != LevelCustom {
		t.Error("share levels")
	}
	if got := Describe(Entry{Principal: pSPC, Mask: 0x1201ff, Flags: FlagsStandard}, true); got != `PROD_ENG\SPC: read+execute+write+delete_children (0x1201ff, this_sub_files)` {
		t.Errorf("describe = %q", got)
	}
	if got := Describe(Entry{Principal: pOwner, Mask: 0x10000000, Flags: FlagsStandard | FlagInheritOnly}, true); got != `CREATOR OWNER: full (0x10000000, sub_files)` {
		t.Errorf("describe = %q", got)
	}
	if got := Describe(Entry{Principal: pIQA, Mask: MaskModify, Deny: true}, false); got != `deny PROD_ENG\IQA: custom (0x1301bf)` && !strings.HasPrefix(got, `deny PROD_ENG\IQA: `) {
		t.Errorf("describe = %q", got)
	}
}

func TestNames(t *testing.T) {
	for _, ok := range []string{"Data", "01_Polymer$", "Members folder", "共享"} {
		if err := CheckShareName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "C$", "ADMIN$", "ipc$", "a/b", "a:b", " lead", strings.Repeat("x", 81)} {
		if err := CheckShareName(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: err = %v, want ErrInvalid", bad, err)
		}
	}
	for _, bad := range []string{"", "a@b", "end.", "x\\y"} {
		if err := CheckGroupName(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("group %q: err = %v", bad, err)
		}
	}
	if err := CheckGroupName("SectionLeaderAbove"); err != nil {
		t.Error(err)
	}
}

func TestTheManagerWritesOneChangeAtATime(t *testing.T) {
	m := NewManager(NewFake(), nil)
	release := make(chan struct{})
	w, err := m.Begin(`D:\Data`, "MES16A60", func() error { <-release; return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Running() != 1 {
		t.Fatal("no write runs")
	}
	if cur, ok := m.Current(); !ok || cur.Path != `D:\Data` || !cur.Running() {
		t.Fatalf("current = %+v %v", cur, ok)
	}
	if _, err := m.Begin(`D:\Other`, "x", func() error { return nil }, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("second write: err = %v", err)
	}
	m.Drain()
	finished := make(chan Write, 1)
	close(release)
	<-w.Done()
	if m.Running() != 0 {
		t.Fatal("still running")
	}
	if _, err := m.Begin(`D:\Data`, "x", func() error { return nil }, nil); !errors.Is(err, ErrDraining) {
		t.Fatalf("while draining: err = %v", err)
	}
	m.Resume()
	boom := errors.New("boom")
	w2, err := m.Begin(`D:\Data`, "y", func() error { return boom }, func(w Write) { finished <- w })
	if err != nil {
		t.Fatal(err)
	}
	<-w2.Done()
	select {
	case got := <-finished:
		if !errors.Is(got.Err, boom) || got.Running() {
			t.Fatalf("finished = %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("finished was not called")
	}
	if last, ok := m.Last(`d:\data`); !ok || last.Actor != "y" || !errors.Is(last.Err, boom) {
		t.Fatalf("last = %+v %v", last, ok)
	}
}
