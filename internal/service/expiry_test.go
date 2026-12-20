package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"timevault/internal/audit"
	"timevault/internal/backup"
	"timevault/internal/catalog"
	"timevault/internal/jobs"
)

// setLimits changes both limits of the harness' source and leaves everything else as it is.
func (h *harness) setLimits(svc *Service, versions, days *int, confirm bool) error {
	h.t.Helper()
	src, err := svc.Source(context.Background(), h.env.Src.ID)
	if err != nil {
		h.t.Fatal(err)
	}
	_, err = svc.UpdateSource(context.Background(), admin, src.ID, backup.SourceRequest{
		Name: src.Name, Excludes: src.Excludes, ScheduleMinutes: src.ScheduleMinutes, MaxVersions: versions, KeepDeletedDays: days, ConfirmPrune: confirm,
	}, src.Enabled)
	return err
}

// storeDays sets the days that deleted files are kept without the service noticing, as the migration does.
func (h *harness) storeDays(days int) {
	h.t.Helper()
	if _, err := h.env.Pool.Exec(context.Background(), `UPDATE sources SET keep_deleted_days = $2 WHERE id = $1`, h.env.Src.ID, days); err != nil {
		h.t.Fatal(err)
	}
}

// aged dates every recovery point so many days back.
func (h *harness) aged(days int) {
	h.t.Helper()
	if _, err := h.env.Pool.Exec(context.Background(),
		`UPDATE recovery_points SET captured_at = captured_at - make_interval(days => $2) WHERE source_id = $1`, h.env.Src.ID, days); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) pruneJobs(state string) int {
	return h.count(`SELECT count(*) FROM jobs WHERE kind = 'prune' AND state = $1`, state)
}

// The scheduler finds the deleted files that were kept long enough when it starts, and the cleanup deletes their
// whole history and frees their content, but not what a file that moved still needs.
func TestTheSchedulerExpiresDeletedFiles(t *testing.T) {
	h := newHarness(t)
	svc := h.service(fastScheduler)
	ctx := context.Background()
	h.env.Write("live.txt", "live")
	h.env.Write("old.txt", "old one")
	h.env.Write("moved/from.txt", "moved content")
	h.env.Backup()
	h.env.Write("old.txt", "old two")
	h.env.Backup()
	h.env.Remove("old.txt")
	h.env.Remove("moved")
	h.env.Write("to.txt", "moved content")
	h.env.Backup()
	h.aged(170)
	h.env.Write("recent.txt", "recent")
	h.env.Backup()
	h.env.Remove("recent.txt")
	h.env.Backup()
	h.storeDays(180)
	h.startJobs()

	// The deletion is 170 days old: nothing is due, and no job says so.
	stop := startScheduler(t, svc)
	time.Sleep(300 * time.Millisecond)
	stop()
	if n := h.count(`SELECT count(*) FROM jobs WHERE kind = 'prune'`); n != 0 || h.versionsOf("old.txt") != 2 {
		t.Fatalf("%d cleanups and %d versions before the days are over", n, h.versionsOf("old.txt"))
	}

	h.aged(11) // 181 days
	startScheduler(t, svc)
	eventually(t, "the cleanup", func() bool { return h.pruneJobs("succeeded") == 1 })
	if h.versionsOf("old.txt") != 0 || h.versionsOf("from.txt") != 0 || h.versionsOf("live.txt") != 1 || h.versionsOf("to.txt") != 1 || h.versionsOf("recent.txt") != 1 {
		t.Errorf("versions: old %d, from %d, live %d, to %d, recent %d", h.versionsOf("old.txt"), h.versionsOf("from.txt"), h.versionsOf("live.txt"), h.versionsOf("to.txt"), h.versionsOf("recent.txt"))
	}
	// Left: live, the moved content and recent.
	if objects, files := h.count(`SELECT count(*) FROM objects`), h.repositoryFiles(); objects != 3 || files != 3 {
		t.Errorf("%d objects and %d object files, want 3", objects, files)
	}
	if got := h.partialPoints(); fmt.Sprint(got) != "[true true false false false]" {
		t.Errorf("partial points = %v, want the two that showed the deleted files", got)
	}
	events, err := svc.AuditEvents(ctx, audit.Filter{Action: audit.ActionRetentionPrune})
	if err != nil || len(events) != 1 {
		t.Fatalf("retention.prune events = %+v, %v", events, err)
	}
	e := events[0]
	want := map[string]float64{"keep_deleted_days": 180, "expired_files": 2, "expired_versions": 3, "expired_folders": 1, "files": 2, "versions": 3, "points_partial": 2, "objects_freed": 2}
	for key, n := range want {
		if e.Detail[key] != n {
			t.Errorf("detail %s = %v, want %v", key, e.Detail[key], n)
		}
	}
	if e.Actor != schedulerActor || e.Result != audit.ResultOK || e.Detail["limit"] != nil {
		t.Errorf("event = %+v", e)
	}

	// It does not look again before a day has passed, also when something is due meanwhile.
	h.storeDays(1)
	time.Sleep(300 * time.Millisecond)
	if n := h.count(`SELECT count(*) FROM jobs WHERE kind = 'prune'`); n != 1 {
		t.Errorf("%d cleanups, want the one", n)
	}
	// What is left can still be verified and restored from.
	for _, p := range mustPoints(t, svc, h.env.Src.ID) {
		if _, err := h.env.Eng.Verify(ctx, p.ID, true, nil); err != nil {
			t.Errorf("point #%d: %v", p.Seq, err)
		}
	}
}

func mustPoints(t *testing.T, svc *Service, id int64) []catalog.Point {
	t.Helper()
	pts, err := svc.Points(context.Background(), id, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	return pts
}

// A folder that is switched off is cleaned up like the others, and one that keeps deleted files for good never is.
func TestTheSchedulerExpiresByTheSettingsOfTheFolder(t *testing.T) {
	h := newHarness(t)
	svc := h.service(fastScheduler)
	ctx := context.Background()
	h.env.Write("live.txt", "live")
	h.env.Write("old.txt", "old")
	h.env.Backup()
	h.env.Remove("old.txt")
	h.env.Backup()
	h.aged(5000)
	h.startJobs()
	if !svc.queueExpired(ctx) || h.count(`SELECT count(*) FROM jobs`) != 0 {
		t.Fatal("a folder that keeps deleted files for good must be left alone")
	}
	h.storeDays(1)
	if _, err := h.env.Pool.Exec(ctx, `UPDATE sources SET enabled = false WHERE id = $1`, h.env.Src.ID); err != nil {
		t.Fatal(err)
	}
	if !svc.queueExpired(ctx) {
		t.Fatal("the folders could not be looked at")
	}
	eventually(t, "the cleanup", func() bool { return h.pruneJobs("succeeded") == 1 && h.versionsOf("old.txt") == 0 })

	gone, cancel := context.WithCancel(ctx)
	cancel()
	if svc.queueExpired(gone) {
		t.Error("a look that failed was reported as done")
	}
}

func TestLoweringTheDaysNeedsConfirmationAndStartsACleanup(t *testing.T) {
	h := newHarness(t)
	svc := h.service(nil)
	ctx := context.Background()
	h.env.Write("live.txt", "live 1")
	h.env.Write("old.txt", "old 1")
	h.env.Backup()
	h.env.Write("live.txt", "live 2")
	h.env.Write("old.txt", "old 2")
	h.env.Backup()
	h.env.Remove("old.txt")
	h.env.Backup()
	h.aged(100)

	one, ninety, hundredEighty := 1, 90, 180
	// Keeping them longer than any of them has been gone deletes nothing and needs no confirmation.
	if err := h.setLimits(svc, nil, &hundredEighty, false); err != nil {
		t.Fatalf("180 days = %v", err)
	}
	if h.pruneJobs("queued") != 1 {
		t.Errorf("%d cleanups queued by setting the days, want 1", h.pruneJobs("queued"))
	}
	var unconfirmed *PruneNotConfirmedError
	err := h.setLimits(svc, nil, &ninety, false)
	if !errors.As(err, &unconfirmed) || *unconfirmed != (PruneNotConfirmedError{GoneFiles: 1, GoneVersions: 2}) {
		t.Fatalf("90 days without confirmation = %v", err)
	}
	if err.Error() != "this limit deletes every backup of 1 file(s) that were deleted from the folder (2 version(s)) for good; confirm that this is meant" {
		t.Errorf("message = %q", err)
	}
	// Both limits at once say both.
	err = h.setLimits(svc, &one, &ninety, false)
	if !errors.As(err, &unconfirmed) || *unconfirmed != (PruneNotConfirmedError{Files: 2, Versions: 2, GoneFiles: 1, GoneVersions: 2}) {
		t.Fatalf("both limits without confirmation = %v", err)
	}
	if src, _ := svc.Source(ctx, h.env.Src.ID); src.MaxVersions != nil || *src.KeepDeletedDays != 180 || h.versionsOf("old.txt") != 2 {
		t.Fatalf("a refused change was applied: %+v", src)
	}

	h.startJobs()
	eventually(t, "the first cleanup to end", func() bool { return h.pruneJobs("queued")+h.pruneJobs("running") == 0 })
	if err := h.setLimits(svc, &one, &ninety, true); err != nil {
		t.Fatalf("confirmed = %v", err)
	}
	eventually(t, "the cleanup", func() bool { return h.versionsOf("old.txt") == 0 && h.versionsOf("live.txt") == 1 })
	eventually(t, "the job to end", func() bool { return h.pruneJobs("queued")+h.pruneJobs("running") == 0 })
	if n := h.repositoryFiles(); n != 1 {
		t.Errorf("%d object files, want the newest content of live.txt only", n)
	}
	events, _ := svc.AuditEvents(ctx, audit.Filter{Action: audit.ActionRetentionPrune})
	if d := events[0].Detail; d["files"] != float64(2) || d["versions"] != float64(3) || d["expired_versions"] != float64(2) || d["limit"] != float64(1) || d["objects_freed"] != float64(3) {
		t.Errorf("detail of the cleanup with both limits = %v", d)
	}
	changes, _ := svc.AuditEvents(ctx, audit.Filter{Action: audit.ActionSourceUpdate})
	oldDays, newDays := change(t, changes[0], "keep_deleted_days")
	if oldDays != float64(180) || newDays != float64(90) {
		t.Errorf("the audited change of the days = %v to %v", oldDays, newDays)
	}

	// The days cannot change while a cleanup runs, raising them and removing them needs no confirmation, and a folder
	// without any limit has no cleanup.
	svc.pruning.Store(h.env.Src.ID, true)
	if err := h.setLimits(svc, &one, &hundredEighty, false); !errors.Is(err, ErrPruneRunning) {
		t.Errorf("changing the days while a cleanup runs = %v", err)
	}
	svc.pruning.Delete(h.env.Src.ID)
	if err := h.setLimits(svc, nil, &hundredEighty, false); err != nil {
		t.Error(err)
	}
	if err := h.setLimits(svc, nil, nil, false); err != nil {
		t.Error(err)
	}
	if _, _, err := svc.StartPrune(ctx, admin, h.env.Src.ID); err == nil {
		t.Error("a cleanup of a folder without a limit must be refused")
	}
}

// The cleanup inside a backup is about the files that backup changed; deleted files are left to the daily one.
func TestABackupDoesNotExpireDeletedFiles(t *testing.T) {
	h := newHarness(t)
	svc := h.service(nil)
	two := 2
	h.startJobs()
	if err := h.setLimits(svc, &two, nil, false); err != nil {
		t.Fatal(err)
	}
	h.env.Write("live.txt", "1")
	h.env.Write("old.txt", "old")
	h.backupNow(svc, 1)
	h.env.Remove("old.txt")
	h.backupNow(svc, 2)
	h.aged(400)
	h.storeDays(180)
	h.env.Write("live.txt", "2")
	h.backupNow(svc, 3)
	if h.versionsOf("old.txt") != 1 {
		t.Fatal("the backup expired a deleted file")
	}
	job, created, err := svc.StartPrune(context.Background(), admin, h.env.Src.ID)
	if err != nil || !created || job.Kind != jobs.KindPrune {
		t.Fatalf("StartPrune = %+v %v %v", job, created, err)
	}
	eventually(t, "the cleanup", func() bool { return h.versionsOf("old.txt") == 0 })
}

func TestTheDaysDeletedFilesAreKeptAreChecked(t *testing.T) {
	h := newHarness(t)
	svc := h.service(nil)
	for _, bad := range []int{-1, backup.MaxKeepDeletedDays + 1} {
		if err := h.setLimits(svc, nil, &bad, true); !errors.Is(err, backup.ErrInvalidSource) {
			t.Errorf("%d days = %v", bad, err)
		}
	}
	zero, most := 0, backup.MaxKeepDeletedDays
	if err := h.setLimits(svc, nil, &most, false); err != nil {
		t.Errorf("%d days = %v", most, err)
	}
	if err := h.setLimits(svc, nil, &zero, false); err != nil {
		t.Error(err)
	}
	if src, _ := svc.Source(context.Background(), h.env.Src.ID); src.KeepDeletedDays != nil {
		t.Errorf("0 days must keep deleted files for good: %v", *src.KeepDeletedDays)
	}
}
