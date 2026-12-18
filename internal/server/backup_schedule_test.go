package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBmgrScheduledBackups(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	jobRow := func() (rec string, runAt time.Time, ok bool) {
		t.Helper()
		err := srv.store.Pool.QueryRow(ctx, `SELECT recurrence, run_at FROM jobs WHERE name = $1`, bmgrScheduleJob).Scan(&rec, &runAt)
		return rec, runAt, err == nil
	}
	if _, _, ok := jobRow(); ok {
		t.Fatal("a scheduled backup exists before one was set up")
	}
	if !srv.plugins.hooks.HasAction(bmgrScheduleJob) {
		t.Fatal("the scheduled-backup action is not registered")
	}

	// The Schedule tab renders and saves.
	code, body, _ := get(t, c, ts.URL+"/wp-admin/admin?page=backup-manager&tab=schedule")
	if code != http.StatusOK || !strings.Contains(body, `name="schedule"`) || !strings.Contains(body, `class="form-table"`) {
		t.Fatalf("Schedule tab: %d", code)
	}
	nonce := formNonce(t, body)
	save := func(form url.Values) string {
		t.Helper()
		form.Set("_wpnonce", nonce)
		form.Set("do", "schedule")
		code, _, loc := post(t, c, ts.URL+"/wp-admin/admin?page=backup-manager", form)
		if code != http.StatusFound {
			t.Fatalf("save schedule: %d", code)
		}
		return loc
	}
	if loc := save(url.Values{"schedule": {"daily"}, "keep": {"0"}, "cat": {"content"}}); !strings.Contains(loc, "bmgr-error") {
		t.Errorf("keep 0 accepted: %s", loc)
	}
	if loc := save(url.Values{"schedule": {"daily"}, "keep": {"2"}}); !strings.Contains(loc, "bmgr-error") {
		t.Errorf("a schedule without parts accepted: %s", loc)
	}
	if loc := save(url.Values{"schedule": {"daily"}, "keep": {"2"}, "cat": {"content", "settings", "bogus"}}); !strings.Contains(loc, "bmgr-msg=scheduled") {
		t.Fatalf("save: %s", loc)
	}
	if o := srv.bmgrSchedule(); o.Freq != "daily" || o.Keep != 2 || strings.Join(o.Cats, ",") != "content,settings" {
		t.Fatalf("saved schedule: %+v", o)
	}
	rec, first, ok := jobRow()
	if !ok || rec != "daily" {
		t.Fatalf("job row: %q %v", rec, ok)
	}
	// Saving again with the same frequency keeps the next run; switching to weekly reschedules.
	save(url.Values{"schedule": {"daily"}, "keep": {"2"}, "cat": {"content", "settings"}})
	if _, again, _ := jobRow(); !again.Equal(first) {
		t.Errorf("an unchanged schedule moved its next run: %v → %v", first, again)
	}
	save(url.Values{"schedule": {"weekly"}, "keep": {"2"}, "cat": {"content", "settings"}})
	if rec, _, _ := jobRow(); rec != "weekly" {
		t.Errorf("recurrence after switching to weekly: %q", rec)
	}
	var n int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE name = $1`, bmgrScheduleJob).Scan(&n)
	if n != 1 {
		t.Errorf("%d job rows, want 1", n)
	}

	// A manual backup is never pruned.
	var manual string
	bmgrRun(t, srv, "backup", func(j *bmgrJob) (err error) {
		manual, err = srv.bmgrRunBackup(ctx, j, bmgrSelection{Categories: []string{"settings"}, UserMode: "all"})
		return err
	})

	// Three runs through the scheduler (the job is due, dispatched through the hook registry):
	// only the newest two scheduled archives remain.
	var made []string
	for i := 0; i < 3; i++ {
		_ = srv.settings.Set(ctx, map[string]any{bmgrOptLast: map[string]any{"time": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)}})
		if _, err := srv.store.Pool.Exec(ctx, `UPDATE jobs SET run_at = now() - interval '1 second', status = 'queued' WHERE name = $1`, bmgrScheduleJob); err != nil {
			t.Fatal(err)
		}
		srv.runDueJobs(ctx, "test", srv.jobHandlers())
		srv.longJobs.Wait()
		last, _ := srv.settings.Get(bmgrOptLast).(map[string]any)
		if e := strAny(last["error"]); e != "" {
			t.Fatalf("scheduled run %d: %s", i, e)
		}
		f := strAny(last["file"])
		if !strings.HasPrefix(f, "scheduled-") {
			t.Fatalf("scheduled run %d made %q", i, f)
		}
		made = append(made, f)
		m, err := bmgrReadManifest(filepath.Join(srv.bmgrDir(), f))
		if err != nil || m.Kind != bmgrScheduleKind || strings.Join(m.Categories, ",") != "content,settings" {
			t.Fatalf("manifest of %s: %+v %v", f, m, err)
		}
		time.Sleep(1100 * time.Millisecond) // distinct archive times
	}
	if _, err := os.Stat(filepath.Join(srv.bmgrDir(), made[0])); !os.IsNotExist(err) {
		t.Errorf("the oldest scheduled backup %s was kept", made[0])
	}
	for _, f := range append(made[1:], manual) {
		if _, err := os.Stat(filepath.Join(srv.bmgrDir(), f)); err != nil {
			t.Errorf("%s is gone: %v", f, err)
		}
	}
	if rec, runAt, ok := jobRow(); !ok || rec != "weekly" || runAt.Before(time.Now().Add(6*24*time.Hour)) {
		t.Errorf("the job was not rescheduled a week ahead: %q %v %v", rec, runAt, ok)
	}
	// A second call within the hour (the action is reachable through the hooks) does nothing.
	if err := srv.bmgrScheduledRun(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(srv.bmgrList()); got != 3 {
		t.Errorf("%d archives after an early repeat, want 3", got)
	}
	_, body, _ = get(t, c, ts.URL+"/wp-admin/admin?page=backup-manager&tab=backups")
	if !strings.Contains(body, "Scheduled backup") {
		t.Error("the Backups tab does not mark scheduled backups")
	}

	// Turning the schedule off, or the plugin, removes the job.
	save(url.Values{"schedule": {"off"}, "keep": {"2"}})
	if _, _, ok := jobRow(); ok {
		t.Error("the job survived turning the schedule off")
	}
	save(url.Values{"schedule": {"daily"}, "keep": {"2"}, "cat": {"content"}})
	if err := srv.bmgrPluginAction(ctx, "deactivate"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := jobRow(); ok {
		t.Error("the job survived deactivating the plugin")
	}
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if rec, _, ok := jobRow(); !ok || rec != "daily" {
		t.Error("reactivating the plugin did not restore the schedule")
	}
}

func TestBmgrFirstRunAt(t *testing.T) {
	loc := time.FixedZone("x", 3*3600)
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC) // 15:00 in loc
	if got := bmgrFirstRunAt(bmgrScheduleSettings{Freq: "daily", Hour: -1}, now, loc); !got.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("no hour chosen: %v", got)
	}
	if got := bmgrFirstRunAt(bmgrScheduleSettings{Freq: "hourly", Hour: 3}, now, loc); !got.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("hourly ignores the hour: %v", got)
	}
	// 03:00 site time has passed today, so tomorrow.
	want := time.Date(2026, 1, 11, 3, 0, 0, 0, loc)
	if got := bmgrFirstRunAt(bmgrScheduleSettings{Freq: "daily", Hour: 3}, now, loc); !got.Equal(want) {
		t.Errorf("hour 3: %v, want %v", got, want)
	}
	want = time.Date(2026, 1, 10, 18, 0, 0, 0, loc)
	if got := bmgrFirstRunAt(bmgrScheduleSettings{Freq: "weekly", Hour: 18}, now, loc); !got.Equal(want) {
		t.Errorf("hour 18: %v, want %v", got, want)
	}
}

func TestBmgrVerifyArchive(t *testing.T) {
	build := func(content string) *zip.Reader {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		w, _ := zw.Create("database/a.jsonl")
		_, _ = w.Write([]byte(content))
		_ = zw.Close()
		zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		return zr
	}
	sum := sha256.Sum256([]byte("one\n"))
	m := &bmgrManifest{Checksums: map[string]string{"database/a.jsonl": hex.EncodeToString(sum[:])}}
	if err := bmgrVerifyArchive(context.Background(), build("one\n"), m); err != nil {
		t.Errorf("intact archive: %v", err)
	}
	if err := bmgrVerifyArchive(context.Background(), build("two\n"), m); err == nil {
		t.Error("a changed entry passed verification")
	}
	m.Checksums["database/gone.jsonl"] = "00"
	if err := bmgrVerifyArchive(context.Background(), build("one\n"), m); err == nil {
		t.Error("a missing entry passed verification")
	}
	if err := bmgrVerifyArchive(context.Background(), build("x"), &bmgrManifest{}); err != nil {
		t.Errorf("an archive without checksums: %v", err)
	}
}

// An hourly schedule must run every hour. The scheduler keeps the slots of a recurring job on a fixed
// grid (finishJob), so the next run is due one interval after the previous run was due, while the run
// itself recorded its finish time: the repeat guard of bmgrScheduledRun then saw "a backup less than an
// hour ago" and skipped every other run.
func TestBmgrHourlyScheduleRunsEveryHour(t *testing.T) {
	_, _, srv := testServerBuilderOff(t)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{bmgrOptSchedule: "hourly", bmgrOptCats: "settings"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.bmgrSyncSchedule(ctx, true); err != nil {
		t.Fatal(err)
	}
	runAt := func() time.Time {
		var at time.Time
		if err := srv.store.Pool.QueryRow(ctx, `SELECT run_at FROM jobs WHERE name = $1`, bmgrScheduleJob).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	// The first run, through the scheduler: its slot was due a second ago.
	var slot time.Time
	if err := srv.store.Pool.QueryRow(ctx, `UPDATE jobs SET run_at = now() - interval '1 second', status = 'queued' WHERE name = $1 RETURNING run_at`, bmgrScheduleJob).Scan(&slot); err != nil {
		t.Fatal(err)
	}
	srv.runDueJobs(ctx, "test", srv.jobHandlers())
	srv.longJobs.Wait()
	last, _ := srv.settings.Get(bmgrOptLast).(map[string]any)
	if e := strAny(last["error"]); e != "" || strAny(last["file"]) == "" {
		t.Fatalf("first run: %v", last)
	}
	// The scheduler keeps its slots on the grid: the next one is due an hour after this one.
	if d := runAt().Sub(slot); d != time.Hour {
		t.Fatalf("next slot is %v after this one, want 1h", d)
	}
	// A backup that takes two minutes records its finish two minutes after its slot, so at the next
	// slot the recorded run is 58 minutes old.
	gap := time.Hour - 2*time.Minute
	before := len(srv.bmgrList())
	attempt := func(ago time.Duration) int {
		_ = srv.settings.Set(ctx, map[string]any{bmgrOptLast: map[string]any{"time": time.Now().Add(-ago).UTC().Format(time.RFC3339)}})
		time.Sleep(1100 * time.Millisecond) // distinct archive names
		if err := srv.bmgrScheduledRun(ctx); err != nil {
			t.Fatal(err)
		}
		return len(srv.bmgrList())
	}
	// Control: the last run is two hours old, so the run goes ahead.
	if got := attempt(2 * time.Hour); got != before+1 {
		t.Fatalf("CONTROL FAILED: %d archives, want %d", got, before+1)
	}
	t.Log("CONTROL OK")
	// The next hourly slot: the recorded run is `gap` old, just under an hour.
	got := attempt(gap)
	if got != before+2 {
		t.Logf("EXPECTED: %d archives (the hourly run went ahead)", before+2)
		t.Logf("ACTUAL: %d archives (the run was skipped %v after the previous one)", got, gap.Round(time.Second))
		t.Fatal("PROBLEM CONFIRMED")
	}
	// A repeat call a minute after a run is still ignored.
	if again := attempt(time.Minute); again != got {
		t.Fatalf("a repeat call a minute after a run made a backup: %d archives, want %d", again, got)
	}
	t.Log("PROBLEM NOT REPRODUCED")
}

// TestBmgrScheduledRunOutlivesJobTimeout: a backup that takes longer than the limit of ordinary jobs
// (a large media library, a slow upload) still finishes, and one its own limit stops is recorded.
func TestBmgrScheduledRunOutlivesJobTimeout(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	t.Setenv("PURSAE_BACKUPS_DIR", t.TempDir())
	if err := srv.bmgrPluginAction(ctx, "activate"); err != nil {
		t.Fatal(err)
	}
	if err := srv.settings.Set(ctx, map[string]any{bmgrOptSchedule: "daily", bmgrOptCats: []any{"settings"}}); err != nil {
		t.Fatal(err)
	}
	if o := srv.bmgrSchedule(); o.Freq != "daily" {
		t.Fatalf("schedule: %+v", o)
	}
	run := func() map[string]any {
		t.Helper()
		_ = srv.settings.Set(ctx, map[string]any{bmgrOptLast: map[string]any{"time": time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339), "file": "old"}})
		if _, err := srv.store.Pool.Exec(ctx, `DELETE FROM jobs WHERE name = $1`, bmgrScheduleJob); err != nil {
			t.Fatal(err)
		}
		if _, err := srv.store.Pool.Exec(ctx, `INSERT INTO jobs(name, recurrence, run_at) VALUES ($1, 'daily', now() - interval '1 second')`, bmgrScheduleJob); err != nil {
			t.Fatal(err)
		}
		srv.runDueJobs(ctx, "test", srv.jobHandlers())
		srv.longJobs.Wait()
		last, _ := srv.settings.Get(bmgrOptLast).(map[string]any)
		return last
	}
	oldTimeout, oldLimit := jobTimeout, jobTimeouts[bmgrScheduleJob]
	t.Cleanup(func() { jobTimeout, jobTimeouts[bmgrScheduleJob] = oldTimeout, oldLimit })

	jobTimeout = time.Nanosecond
	if last := run(); strAny(last["error"]) != "" || !strings.HasPrefix(strAny(last["file"]), "scheduled-") {
		t.Fatalf("the ordinary job limit stopped the backup: %+v", last)
	}

	jobTimeouts[bmgrScheduleJob] = time.Nanosecond
	_ = run()
	deadline := time.Now().Add(10 * time.Second) // a timed-out handler may still be ending
	for {
		last, _ := srv.settings.Get(bmgrOptLast).(map[string]any)
		if strAny(last["error"]) != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("a backup stopped by its limit was not recorded: %+v", last)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var attempts int
	_ = srv.store.Pool.QueryRow(ctx, `SELECT attempts FROM jobs WHERE name = $1`, bmgrScheduleJob).Scan(&attempts)
	if attempts != 1 {
		t.Errorf("the stopped run was not counted as failed: attempts %d", attempts)
	}

	// Interrupted by a shutdown: not an outcome, the next start runs it again.
	_ = srv.settings.Set(ctx, map[string]any{bmgrOptLast: map[string]any{"time": "2026-01-01T00:00:00Z", "file": "old"}})
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := srv.bmgrRecordRun(cctx, "", context.Canceled); err == nil {
		t.Error("an interrupted run reported success")
	}
	if last, _ := srv.settings.Get(bmgrOptLast).(map[string]any); strAny(last["file"]) != "old" {
		t.Errorf("an interrupted run was recorded: %+v", last)
	}
}

// A backup that waits for another long job, or ran late, keeps its hour on the following days.
func TestBmgrKeepsHour(t *testing.T) {
	ist, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Skip(err)
	}
	ber, _ := time.LoadLocation("Europe/Berlin")
	at := func(loc *time.Location, s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for name, c := range map[string]struct {
		loc             *time.Location
		next, now, want string
	}{
		"on time":          {ist, "2026-12-18 03:00", "2026-12-17 03:20", "2026-12-18 03:00"},
		"six hours late":   {ist, "2026-12-18 09:00", "2026-12-17 09:40", "2026-12-18 03:00"},
		"late in the day":  {ist, "2026-12-18 20:00", "2026-12-17 20:40", "2026-12-19 03:00"},
		"already too near": {ist, "2026-12-18 09:00", "2026-12-18 02:30", "2026-12-19 03:00"},
		"weekly":           {ist, "2026-12-24 05:00", "2026-12-17 05:40", "2026-12-24 03:00"},
		"clock forward":    {ber, "2026-03-29 04:00", "2026-03-28 03:20", "2026-03-29 03:00"},
		"clock back":       {ber, "2026-10-25 02:00", "2026-10-24 03:20", "2026-10-25 03:00"},
	} {
		if got := bmgrNearestHour(at(c.loc, c.next), at(c.loc, c.now), 3, c.loc); !got.Equal(at(c.loc, c.want)) {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}

	_, _, srv := testServerBuilderOff(t)
	ctx := context.Background()
	var id int64
	if err := srv.store.Pool.QueryRow(ctx, `INSERT INTO jobs(name, recurrence, run_at) VALUES ($1, 'daily', now() - interval '3 hours') RETURNING id`, bmgrScheduleJob).Scan(&id); err != nil {
		t.Fatal(err)
	}
	srv.longBusy.Store(true)
	srv.runDueJobs(ctx, "test", srv.jobHandlers())
	srv.longBusy.Store(false)
	var kept bool
	if err := srv.store.Pool.QueryRow(ctx, `SELECT status = 'queued' AND run_at < now() - interval '2 hours' FROM jobs WHERE id = $1`, id).Scan(&kept); err != nil || !kept {
		t.Errorf("a waiting backup lost its slot: %v", err)
	}
}
