package catalog_test

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"

	"timevault/internal/catalog"
)

// aged dates the recovery points of the history: the first one days[0] days ago, the second one days[1], and so on.
func (h *history) aged(days ...float64) {
	h.t.Helper()
	for i, d := range days {
		tag, err := h.cat.Pool().Exec(context.Background(),
			`UPDATE recovery_points SET captured_at = now() - make_interval(secs => $3) WHERE source_id = $1 AND seq = $2`, h.src.ID, i+1, d*24*3600)
		if err != nil || tag.RowsAffected() != 1 {
			h.t.Fatalf("date point #%d: %v, %v", i+1, tag, err)
		}
	}
}

func (h *history) expire(opts catalog.ExpireOptions) catalog.ExpireResult {
	h.t.Helper()
	ctx := context.Background()
	lock, err := h.cat.LockSource(ctx, h.src.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	defer lock.Unlock()
	preview, err := h.cat.PreviewExpired(ctx, h.src.ID, opts.Days)
	if err != nil {
		h.t.Fatal(err)
	}
	res, err := h.cat.ExpireDeleted(ctx, lock, opts)
	if err != nil {
		h.t.Fatalf("ExpireDeleted(%+v): %v", opts, err)
	}
	if preview != (catalog.ExpirePreview{Files: res.Files, Versions: res.Versions, Folders: res.Folders}) {
		h.t.Errorf("the preview said %+v and the expiry did %+v", preview, res)
	}
	return res
}

// paths lists every path the catalog knows of the source, with or without versions, folders with a slash at the end.
func (h *history) paths() []string {
	h.t.Helper()
	rows, err := h.cat.Pool().Query(context.Background(), `
		WITH RECURSIVE t(id, path) AS (
			SELECT id, ''::text COLLATE "C" FROM nodes WHERE source_id = $1 AND parent_id IS NULL
			UNION ALL SELECT n.id, t.path || '/' || n.name FROM nodes n JOIN t ON n.parent_id = t.id)
		SELECT path FROM t WHERE path <> ''`, h.src.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			h.t.Fatal(err)
		}
		out = append(out, strings.TrimPrefix(p, "/"))
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestExpireDeletedRemovesOnlyWhatHasBeenGoneForLongEnough(t *testing.T) {
	cat, _ := newStore(t)
	h := newHistory(t, cat, "files")
	h.point(map[string]string{"live.txt": "l1", "old.txt": "o1", "recent.txt": "r1", "back.txt": "b1", "never.txt": skipped, "dir/": "", "dir/a.txt": "a1", "dir/b.txt": "b1"})
	h.point(map[string]string{"live.txt": "l2", "old.txt": "o2"})
	h.point(map[string]string{"old.txt": gone, "back.txt": gone, "never.txt": gone, "dir/": gone})
	h.failedAttempt()
	h.point(map[string]string{"recent.txt": gone})
	h.point(map[string]string{"live.txt": "l3", "back.txt": "b2"})
	// Points 1, 2, 3, the failed 4, 5 and 6. The files deleted at point 3 have been gone for 40 days.
	h.aged(100, 90, 40, 35, 20, 10)

	other := newHistory(t, cat, "other")
	other.point(map[string]string{"x.txt": "x1"})
	other.point(map[string]string{"x.txt": gone})
	other.aged(400, 390)

	// 41 days keep everything: the deletion is 40 days old.
	if res := h.expire(catalog.ExpireOptions{Days: 41}); res != (catalog.ExpireResult{}) {
		t.Fatalf("41 days = %+v, nothing has been gone for that long", res)
	}
	res := h.expire(catalog.ExpireOptions{Days: 39})
	// old.txt (2 versions), never.txt (its record), dir/a.txt and dir/b.txt; back.txt came back.
	if want := (catalog.ExpireResult{Files: 4, Versions: 5, Folders: 1, PointsMarked: 2}); res != want {
		t.Fatalf("39 days = %+v, want %+v", res, want)
	}
	sameStrings(t, "paths", h.paths(), "back.txt", "live.txt", "recent.txt")
	sameStrings(t, "live.txt", h.versions("live.txt"), "6-", "2-5", "1-1")
	sameStrings(t, "back.txt", h.versions("back.txt"), "6-", "1-2")
	sameStrings(t, "recent.txt", h.versions("recent.txt"), "1-3")
	if got := h.partialPoints(); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("partial points = %v, want the two that showed the deleted files", got)
	}
	h.assertManifests()
	sameStrings(t, "the other source", other.versions("x.txt"), "1-1")

	if again := h.expire(catalog.ExpireOptions{Days: 39}); again != (catalog.ExpireResult{}) {
		t.Errorf("a second run = %+v", again)
	}
	// A path that was forgotten can be created again.
	h.point(map[string]string{"old.txt": "new life", "dir/": "", "dir/a.txt": "new a"})
	sameStrings(t, "old.txt again", h.versions("old.txt"), "7-")
	sameStrings(t, "dir/a.txt again", h.versions("dir/a.txt"), "7-")
	h.assertManifests()
}

// Nothing of a deleted folder stays behind, however its contents are spread over the batches.
func TestExpireDeletedForgetsAFolderWithItsContents(t *testing.T) {
	for _, batch := range []int{1, 2, 3, 500} {
		cat, _ := newStore(t)
		h := newHistory(t, cat, "folders")
		h.point(map[string]string{"a/": "", "a/1": "1", "a/2": "2", "b/": "", "b/1": "3", "c/": "", "keep/": "", "keep/1": "4"})
		h.point(map[string]string{"a/": gone, "b/": gone, "c/": gone})
		h.aged(400, 300)
		if res := h.expire(catalog.ExpireOptions{Days: 180, BatchPaths: batch}); res != (catalog.ExpireResult{Files: 3, Versions: 3, Folders: 3, PointsMarked: 1}) {
			t.Errorf("batches of %d: %+v", batch, res)
		}
		sameStrings(t, fmt.Sprintf("paths with batches of %d", batch), h.paths(), "keep", "keep/1")
		h.assertManifests()
	}
}

// The newest recovery point can be old itself, when nothing has changed for a long time or the folder is switched off.
func TestExpireDeletedWorksWhenEveryPointIsOld(t *testing.T) {
	cat, _ := newStore(t)
	h := newHistory(t, cat, "idle")
	h.point(map[string]string{"live.txt": "l1", "old.txt": "o1"})
	h.point(map[string]string{"old.txt": gone})
	h.aged(400, 300)
	if res := h.expire(catalog.ExpireOptions{Days: 180}); res != (catalog.ExpireResult{Files: 1, Versions: 1, PointsMarked: 1}) {
		t.Fatalf("expire = %+v", res)
	}
	sameStrings(t, "live.txt", h.versions("live.txt"), "1-")
	h.assertManifests()
}

// A backup that did not finish leaves versions and closures behind that the next one takes back. What it did must not
// decide anything: a file it found gone is not gone, and one it found back may be.
func TestExpireDeletedIgnoresABackupThatDidNotFinish(t *testing.T) {
	cat, _ := newStore(t)
	h := newHistory(t, cat, "crashed")
	h.point(map[string]string{"live.txt": "l1", "back.txt": "b1", "old.txt": "o1"})
	h.point(map[string]string{"back.txt": gone, "old.txt": gone})
	h.aged(400, 300)
	h.crashedBuild(map[string]string{"live.txt": gone, "back.txt": "b2"})
	if res := h.expire(catalog.ExpireOptions{Days: 180}); res.Files != 1 {
		t.Fatalf("expire = %+v, want old.txt only", res)
	}
	sameStrings(t, "paths", h.paths(), "back.txt", "live.txt")
	h.point(map[string]string{"back.txt": "b3"}) // the next backup takes the unfinished one back
	sameStrings(t, "live.txt", h.versions("live.txt"), "1-")
	sameStrings(t, "back.txt", h.versions("back.txt"), "4-", "1-1")
	h.assertManifests()
}

// One point that a wrong clock dated long ago does not make the points before it old, and one dated in the future
// only keeps more.
func TestExpireDeletedIsNotMisledByAPointWithAWrongTime(t *testing.T) {
	cat, _ := newStore(t)
	h := newHistory(t, cat, "clock")
	h.point(map[string]string{"live.txt": "l1", "a.txt": "a1", "b.txt": "b1"})
	h.point(map[string]string{"a.txt": gone})
	h.point(map[string]string{"live.txt": "l3"})
	h.point(map[string]string{"b.txt": gone})
	h.aged(20, 15, 3000, 5)
	if res := h.expire(catalog.ExpireOptions{Days: 180}); res != (catalog.ExpireResult{}) {
		t.Fatalf("a point dated 3000 days ago between recent ones = %+v, nothing may go", res)
	}
	h.aged(400, -50, 300, 290)
	if res := h.expire(catalog.ExpireOptions{Days: 180}); res != (catalog.ExpireResult{}) {
		t.Fatalf("a point dated in the future = %+v, want what came after it kept", res)
	}
	h.aged(400, 350, 300, 290)
	if res := h.expire(catalog.ExpireOptions{Days: 180}); res.Files != 2 {
		t.Fatalf("with the right times = %+v, want both files", res)
	}
}

func TestExpireDeletedRefusesWhatItCannotDo(t *testing.T) {
	ctx := context.Background()
	cat, _ := newStore(t)
	h := newHistory(t, cat, "refuse")
	if _, err := cat.ExpireDeleted(ctx, nil, catalog.ExpireOptions{Days: 1}); err == nil {
		t.Error("expiry without the lock of the source was accepted")
	}
	lock, err := cat.LockSource(ctx, h.src.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Unlock()
	for _, days := range []int{0, -1} {
		if _, err := cat.ExpireDeleted(ctx, lock, catalog.ExpireOptions{Days: days}); err == nil {
			t.Errorf("%d days were accepted", days)
		}
		if _, err := cat.PreviewExpired(ctx, h.src.ID, days); err == nil {
			t.Errorf("a preview for %d days was accepted", days)
		}
	}
	// A source without any recovery point has nothing to expire.
	if res, err := cat.ExpireDeleted(ctx, lock, catalog.ExpireOptions{Days: 1}); err != nil || res != (catalog.ExpireResult{}) {
		t.Errorf("a source without history = %+v, %v", res, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := cat.ExpireDeleted(canceled, lock, catalog.ExpireOptions{Days: 1}); err == nil {
		t.Error("a canceled run reported success")
	}
}

// referenceExpiry is the rule written the plain way: a path goes, with all its versions, when every version of it
// ended before some recovery point that is old enough.
func referenceExpiry(rows []pruneRow, oldEnough []int) map[int64]bool {
	edge := slices.Max(append(oldEnough, 0))
	lastSeen := map[int64]int{}
	for _, r := range rows {
		end := 1 << 30
		if r.last != nil {
			end = *r.last
		}
		lastSeen[r.node] = max(lastSeen[r.node], end)
	}
	out := map[int64]bool{}
	for _, r := range rows {
		if lastSeen[r.node] < edge {
			out[r.id] = true
		}
	}
	return out
}

func TestExpireDeletedAgreesWithAReferenceImplementation(t *testing.T) {
	const points = 16
	for _, old := range []int{4, 9, points} { // how many of the points are older than the days to keep
		for _, batch := range []int{0, 1, 3} {
			t.Run(fmt.Sprintf("%d old points, batch %d", old, batch), func(t *testing.T) {
				cat, pool := newStore(t)
				h := newHistory(t, cat, "random")
				rng := rand.New(rand.NewSource(int64(20261220 + old)))
				dirs := []string{"s/", "t/", "u/"}
				var names []string
				for i := range 40 {
					names = append(names, fmt.Sprintf("f%02d", i))
					for _, dir := range dirs {
						names = append(names, fmt.Sprintf("%sg%02d", dir, i))
					}
				}
				there := map[string]bool{}
				var ages []float64
				for p := 1; p <= points; p++ {
					edits := map[string]string{}
					for _, dir := range dirs {
						if there[dir] && rng.Intn(8) == 0 {
							edits[dir], there[dir] = gone, false
						} else if !there[dir] && rng.Intn(4) == 0 {
							edits[dir], there[dir] = "", true
						}
					}
					for _, name := range names {
						if dir, _, nested := strings.Cut(name, "/"); nested && !there[dir+"/"] {
							continue
						}
						switch r := rng.Intn(20); {
						case r == 0:
							edits[name] = fmt.Sprintf("%s at point %d", name, p)
						case r < 5:
							edits[name] = gone
						case r == 5:
							edits[name] = skipped
						}
					}
					h.point(edits)
					if p <= old {
						ages = append(ages, float64(400-p))
					} else {
						ages = append(ages, float64(100-p))
					}
				}
				h.aged(ages...)
				var oldEnough []int
				for p := 1; p <= old; p++ {
					oldEnough = append(oldEnough, p)
				}

				before := loadRows(t, pool, h.src.ID)
				goes := referenceExpiry(before, oldEnough)
				t.Logf("%d of %d versions expire", len(goes), len(before))
				if len(goes) == 0 || len(goes) == len(before) {
					t.Fatalf("the generated history is no test: %d of %d versions expire", len(goes), len(before))
				}
				var wantPartial []int
				for _, p := range h.points() {
					for _, v := range before {
						if goes[v.id] && v.first <= p.Seq && p.Seq <= *v.last {
							wantPartial = append(wantPartial, p.Seq)
							break
						}
					}
				}
				slices.Sort(wantPartial)

				res := h.expire(catalog.ExpireOptions{Days: 180, BatchPaths: batch})
				var want, left []int64
				fileVersions := 0
				for _, v := range before {
					if !goes[v.id] {
						want = append(want, v.id)
					} else if !v.isDir {
						fileVersions++
					}
				}
				for _, v := range loadRows(t, pool, h.src.ID) {
					left = append(left, v.id)
				}
				if !reflect.DeepEqual(left, want) || int(res.Versions) != fileVersions {
					t.Fatalf("%d versions left and %d deleted, the reference leaves %d and deletes %d", len(left), res.Versions, len(want), fileVersions)
				}
				if got := h.partialPoints(); !slices.Equal(got, wantPartial) || res.PointsMarked != len(wantPartial) {
					t.Fatalf("partial points = %v (%d marked), want %v", got, res.PointsMarked, wantPartial)
				}
				h.assertManifests()
				// Every path that is left has versions: nothing of an expired one stays behind.
				var empty int
				if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM nodes n WHERE source_id = $1 AND parent_id IS NOT NULL
					AND NOT EXISTS (SELECT 1 FROM node_versions v WHERE v.node_id = n.id)`, h.src.ID).Scan(&empty); err != nil || empty != 0 {
					t.Fatalf("%d paths without versions are left, %v", empty, err)
				}
			})
		}
	}
}

// The servers of a group update themselves one after another, so a server reads the folders of one whose schema does
// not have the newest settings yet.
func TestSourcesOfAnOlderSchemaCanBeRead(t *testing.T) {
	ctx := context.Background()
	cat, pool := newStore(t)
	days := 90
	src, err := cat.CreateSource(ctx, catalog.NewSource{Name: "n", RootPath: `C:\n`, CreatedBy: "t", KeepDeletedDays: &days})
	if err != nil || src.KeepDeletedDays == nil || *src.KeepDeletedDays != 90 {
		t.Fatalf("CreateSource = %+v, %v", src, err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE sources DROP COLUMN keep_deleted_days`); err != nil {
		t.Fatal(err)
	}
	all, err := cat.ListSources(ctx)
	if err != nil || len(all) != 1 || all[0].Name != "n" || all[0].KeepDeletedDays != nil {
		t.Fatalf("ListSources = %+v, %v", all, err)
	}
	if one, err := cat.GetSource(ctx, src.ID); err != nil || one.KeepDeletedDays != nil {
		t.Fatalf("GetSource = %+v, %v", one, err)
	}
}
