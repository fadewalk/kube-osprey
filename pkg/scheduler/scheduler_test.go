package scheduler

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// setupSchedulerDB swaps model.DB for a file-backed sqlite database. A file
// (not :memory:) plus a single pooled connection keeps concurrent writers on
// one shared database so the optimistic-locking semantics stay deterministic.
func setupSchedulerDB(t *testing.T) {
	t.Helper()
	originalDB := model.DB
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/scheduler.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	if err := db.AutoMigrate(&model.ScheduledTask{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	model.DB = db
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.DB = originalDB
	})
}

// newTestManager returns a Manager with deterministic identity and lock
// duration so lock windows can be asserted exactly.
func newTestManager(instanceID string, lockDuration time.Duration) *Manager { //nolint:unparam // explicit duration keeps the lock window visible at call sites
	m := NewManager()
	m.instanceID = instanceID
	m.lockDuration = lockDuration
	return m
}

func seedTask(t *testing.T, task model.ScheduledTask) model.ScheduledTask {
	t.Helper()
	if err := model.DB.Create(&task).Error; err != nil {
		t.Fatalf("seeding task: %v", err)
	}
	return task
}

func reloadTask(t *testing.T, id uint) model.ScheduledTask {
	t.Helper()
	var task model.ScheduledTask
	if err := model.DB.First(&task, id).Error; err != nil {
		t.Fatalf("reloading task %d: %v", id, err)
	}
	return task
}

func TestParseScheduleTime(t *testing.T) {
	valid := []struct {
		in           string
		hour, minute int
	}{
		{"00:00", 0, 0},
		{"03:00", 3, 0},
		{"23:59", 23, 59},
		{"3:00", 3, 0}, // stdHour tolerates a single digit
	}
	for _, tc := range valid {
		hour, minute, err := parseScheduleTime(tc.in)
		if err != nil || hour != tc.hour || minute != tc.minute {
			t.Errorf("parseScheduleTime(%q) = (%d, %d, %v), want (%d, %d, nil)", tc.in, hour, minute, err, tc.hour, tc.minute)
		}
	}

	for _, in := range []string{"", "abc", "24:00", "12:60", "12:5", "03:00:00", "0360"} {
		if _, _, err := parseScheduleTime(in); err == nil {
			t.Errorf("parseScheduleTime(%q) unexpectedly succeeded", in)
		} else if !strings.Contains(err.Error(), "scheduleTime must use HH:MM") {
			t.Errorf("parseScheduleTime(%q) error = %v, want HH:MM guidance", in, err)
		}
	}
}

func TestNextRunAtInterval(t *testing.T) {
	from := time.Date(2026, 12, 18, 10, 15, 0, 0, time.UTC)

	next, err := NextRunAt(from, model.ScheduledTaskScheduleTypeInterval, 60, "")
	if err != nil {
		t.Fatalf("NextRunAt: %v", err)
	}
	if want := from.Add(time.Hour); !next.Equal(want) {
		t.Fatalf("next = %s, want %s", next, want)
	}

	next, err = NextRunAt(from, model.ScheduledTaskScheduleTypeInterval, 1, "")
	if err != nil {
		t.Fatalf("NextRunAt: %v", err)
	}
	if want := from.Add(time.Minute); !next.Equal(want) {
		t.Fatalf("next = %s, want %s", next, want)
	}

	for _, minutes := range []int{0, -1, -30} {
		if _, err := NextRunAt(from, model.ScheduledTaskScheduleTypeInterval, minutes, ""); err == nil {
			t.Errorf("intervalMinutes=%d must be rejected", minutes)
		}
	}
}

func TestNextRunAtDaily(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	mk := func(hour, minute int) time.Time {
		return time.Date(2026, 12, 18, hour, minute, 0, 0, zone)
	}

	cases := []struct {
		name string
		from time.Time
		want time.Time
	}{
		{"before today's slot", mk(2, 0), time.Date(2026, 12, 18, 3, 0, 0, 0, zone)},
		{"exactly at today's slot rolls to tomorrow", mk(3, 0), time.Date(2026, 12, 19, 3, 0, 0, 0, zone)},
		{"after today's slot rolls to tomorrow", mk(10, 30), time.Date(2026, 12, 19, 3, 0, 0, 0, zone)},
		{"one minute before midnight boundary", time.Date(2026, 12, 18, 23, 59, 0, 0, zone), time.Date(2026, 12, 19, 3, 0, 0, 0, zone)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next, err := NextRunAt(tc.from, model.ScheduledTaskScheduleTypeDaily, 0, "03:00")
			if err != nil {
				t.Fatalf("NextRunAt: %v", err)
			}
			if !next.Equal(tc.want) {
				t.Fatalf("next = %s, want %s", next, tc.want)
			}
			if _, gotOffset := next.Zone(); gotOffset != 8*60*60 {
				t.Fatalf("next run lost the source location: offset %d", gotOffset)
			}
		})
	}

	if _, err := NextRunAt(mk(0, 0), model.ScheduledTaskScheduleTypeDaily, 0, "3am"); err == nil {
		t.Fatal("invalid scheduleTime must be rejected")
	}
}

func TestNextRunAtUnsupportedType(t *testing.T) {
	for _, scheduleType := range []string{"", "cron", "weekly"} {
		_, err := NextRunAt(time.Now(), scheduleType, 60, "03:00")
		if err == nil {
			t.Fatalf("scheduleType %q must be rejected", scheduleType)
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("unsupported scheduleType: %s", scheduleType)) {
			t.Fatalf("error = %v, want unsupported scheduleType message", err)
		}
	}
}

func TestManagerAcquireOptimisticLockCAS(t *testing.T) {
	setupSchedulerDB(t)
	now := time.Now()
	task := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "test", Key: "k1", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30,
	})

	first := newTestManager("inst-1", time.Hour)
	if !first.acquire(task, now) {
		t.Fatal("first claim on an unlocked task must succeed")
	}
	locked := reloadTask(t, task.ID)
	if locked.LockedBy != "inst-1" {
		t.Fatalf("locked_by = %q, want inst-1", locked.LockedBy)
	}
	if locked.LockedAt == nil || !locked.LockedAt.Equal(now) {
		t.Fatalf("locked_at = %v, want %s", locked.LockedAt, now)
	}
	if locked.LockUntil == nil || !locked.LockUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("lock_until = %v, want %s", locked.LockUntil, now.Add(time.Hour))
	}

	// A competing instance must lose the CAS while the lock is held.
	second := newTestManager("inst-2", time.Hour)
	if second.acquire(task, now.Add(time.Minute)) {
		t.Fatal("second claim while the lock is held must fail")
	}
	if got := reloadTask(t, task.ID); got.LockedBy != "inst-1" {
		t.Fatalf("failed claim overwrote the lock: locked_by = %q", got.LockedBy)
	}

	// Once the lease expires another instance takes over.
	expired := now.Add(-2 * time.Hour)
	if err := model.DB.Model(&model.ScheduledTask{}).Where("id = ?", task.ID).
		Update("lock_until", expired).Error; err != nil {
		t.Fatalf("expiring lock: %v", err)
	}
	if !second.acquire(task, expired.Add(time.Minute)) {
		t.Fatal("claim after lease expiry must succeed")
	}
	if got := reloadTask(t, task.ID); got.LockedBy != "inst-2" {
		t.Fatalf("locked_by = %q, want inst-2 after takeover", got.LockedBy)
	}

	// Unknown task IDs report no success instead of erroring out.
	if first.acquire(model.ScheduledTask{Model: model.Model{ID: 424242}}, now) {
		t.Fatal("claiming a nonexistent task must report failure")
	}
}

func TestManagerAcquireConcurrentClaimsHaveSingleWinner(t *testing.T) {
	setupSchedulerDB(t)
	const contenders = 8
	const taskCount = 3

	now := time.Now()
	tasks := make([]model.ScheduledTask, taskCount)
	for i := range tasks {
		tasks[i] = seedTask(t, model.ScheduledTask{
			ClusterName: "c1", Type: "test", Key: fmt.Sprintf("k%d", i), Enabled: true,
			ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30,
		})
	}

	wins := make([]int32, taskCount)
	owners := make(map[string]bool, contenders)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < contenders; i++ {
		owner := fmt.Sprintf("inst-%d", i)
		owners[owner] = true
		wg.Add(1)
		go func(owner string) {
			defer wg.Done()
			m := newTestManager(owner, time.Hour)
			<-start
			for j := range tasks {
				if m.acquire(tasks[j], now) {
					atomic.AddInt32(&wins[j], 1)
				}
			}
		}(owner)
	}
	close(start)
	wg.Wait()

	for j, task := range tasks {
		if got := atomic.LoadInt32(&wins[j]); got != 1 {
			t.Errorf("task %s: %d contenders won the lock, want exactly 1", task.Key, got)
		}
		reloaded := reloadTask(t, task.ID)
		if !owners[reloaded.LockedBy] {
			t.Errorf("task %s: unexpected lock owner %q", task.Key, reloaded.LockedBy)
		}
		if reloaded.LockUntil == nil || !reloaded.LockUntil.Equal(now.Add(time.Hour)) {
			t.Errorf("task %s: lock_until = %v, want %s", task.Key, reloaded.LockUntil, now.Add(time.Hour))
		}
	}
}

// recordingExecutor captures which tasks an executor observed.
type recordingExecutor struct {
	mu      sync.Mutex
	taskIDs []uint
	err     error
}

func (e *recordingExecutor) Run(ctx context.Context, task model.ScheduledTask) error {
	e.mu.Lock()
	e.taskIDs = append(e.taskIDs, task.ID)
	e.mu.Unlock()
	return e.err
}

func (e *recordingExecutor) invoked() []uint {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]uint(nil), e.taskIDs...)
}

func TestRunDueSelectsAndTransitionsTaskStates(t *testing.T) {
	setupSchedulerDB(t)
	now := time.Now()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	lockedUntil := now.Add(30 * time.Minute)

	successTask := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "ok", Enabled: true, Payload: `{"v":1}`,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
	})
	failingTask := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "failing", Key: "failing", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
	})
	missingExecutorTask := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ghost", Key: "ghost", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
	})
	badScheduleTask := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "bad-schedule", Enabled: true,
		ScheduleType: "weekly", NextRunAt: &past,
	})
	seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "disabled", Enabled: false,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
	})
	seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "future", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &future,
	})
	seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "locked", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
		LockedBy: "other-instance", LockUntil: &lockedUntil,
	})

	okExecutor := &recordingExecutor{}
	failingExecutor := &recordingExecutor{err: fmt.Errorf("executor boom")}
	m := newTestManager("inst-1", time.Hour)
	m.Register("ok", okExecutor)
	m.Register("failing", failingExecutor)
	m.runDue(context.Background())

	invoked := okExecutor.invoked()
	if len(invoked) != 2 {
		t.Fatalf("ok executor invoked %d times, want exactly 2 (success + bad-schedule tasks)", len(invoked))
	}
	gotIDs := map[uint]bool{invoked[0]: true, invoked[1]: true}
	if !gotIDs[successTask.ID] || !gotIDs[badScheduleTask.ID] {
		t.Fatalf("ok executor invoked with %v, want tasks %d and %d", invoked, successTask.ID, badScheduleTask.ID)
	}
	if got := failingExecutor.invoked(); len(got) != 1 || got[0] != failingTask.ID {
		t.Fatalf("failing executor invoked with %v, want only task %d", got, failingTask.ID)
	}

	// Success: bookkeeping updated, lock released, next run scheduled.
	done := reloadTask(t, successTask.ID)
	if done.LastRunAt == nil || done.LastSuccessAt == nil {
		t.Fatalf("successful task missing run/success timestamps: %+v", done)
	}
	if done.LastError != "" {
		t.Fatalf("successful task last_error = %q, want empty", done.LastError)
	}
	if done.LockedAt != nil || done.LockedBy != "" || done.LockUntil != nil {
		t.Fatalf("lock must be released after the run: %+v", done)
	}
	if done.NextRunAt == nil {
		t.Fatal("next_run_at must be recomputed after the run")
	}
	if diff := done.NextRunAt.Sub(*done.LastRunAt); diff != 30*time.Minute {
		t.Fatalf("next_run_at - last_run_at = %s, want 30m", diff)
	}

	// Executor failure: error recorded, no success timestamp, still rescheduled.
	failed := reloadTask(t, failingTask.ID)
	if !strings.Contains(failed.LastError, "executor boom") {
		t.Fatalf("last_error = %q, want executor error text", failed.LastError)
	}
	if failed.LastSuccessAt != nil {
		t.Fatalf("failed task must not get last_success_at: %+v", failed)
	}
	if failed.NextRunAt == nil {
		t.Fatal("failed task must still be rescheduled")
	}

	// Missing executor: recorded as an error on the task.
	missing := reloadTask(t, missingExecutorTask.ID)
	if !strings.Contains(missing.LastError, "scheduled task executor not found: ghost") {
		t.Fatalf("last_error = %q, want missing-executor error", missing.LastError)
	}

	// Schedule computation failure: error recorded, next_run_at untouched.
	bad := reloadTask(t, badScheduleTask.ID)
	if !strings.Contains(bad.LastError, "unsupported scheduleType: weekly") {
		t.Fatalf("last_error = %q, want schedule error", bad.LastError)
	}
	if bad.LastSuccessAt != nil {
		t.Fatalf("task with schedule error must not get last_success_at: %+v", bad)
	}
	if bad.NextRunAt == nil || !bad.NextRunAt.Equal(past) {
		t.Fatalf("next_run_at = %v, want it left unchanged at %s", bad.NextRunAt, past)
	}

	// Disabled, not-yet-due, and foreign-locked tasks stay untouched.
	for _, key := range []string{"disabled", "future", "locked"} {
		var task model.ScheduledTask
		if err := model.DB.Where("cluster_name = ? AND type = ? AND key = ?", "c1", "ok", key).First(&task).Error; err != nil {
			t.Fatalf("reloading %s task: %v", key, err)
		}
		if task.LastRunAt != nil {
			t.Errorf("%s task must not run: last_run_at = %v", key, task.LastRunAt)
		}
	}
	var lockedTask model.ScheduledTask
	if err := model.DB.Where("key = ?", "locked").First(&lockedTask).Error; err != nil {
		t.Fatalf("reloading locked task: %v", err)
	}
	if lockedTask.LockedBy != "other-instance" {
		t.Fatalf("foreign lock must be left alone, got locked_by = %q", lockedTask.LockedBy)
	}
}

func TestRunDueRetakesExpiredForeignLock(t *testing.T) {
	setupSchedulerDB(t)
	now := time.Now()
	past := now.Add(-time.Hour)
	stale := now.Add(-time.Minute)

	task := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "expired-lock", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
		LockedBy: "other-instance", LockUntil: &stale,
	})

	executor := &recordingExecutor{}
	m := newTestManager("inst-1", time.Hour)
	m.Register("ok", executor)
	m.runDue(context.Background())

	if got := executor.invoked(); len(got) != 1 || got[0] != task.ID {
		t.Fatalf("task with expired foreign lock must be claimed and run, invoked %v", got)
	}
	done := reloadTask(t, task.ID)
	if done.LockedBy != "" || done.LastSuccessAt == nil {
		t.Fatalf("task not finished after taking over the expired lock: %+v", done)
	}
}

func TestRunDueHonoursCancelledContext(t *testing.T) {
	setupSchedulerDB(t)
	past := time.Now().Add(-time.Hour)
	seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "ok", Key: "cancelled", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
	})

	executor := &recordingExecutor{}
	m := newTestManager("inst-1", time.Hour)
	m.Register("ok", executor)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.runDue(ctx)

	if got := executor.invoked(); len(got) != 0 {
		t.Fatalf("cancelled context must stop dispatch, invoked %v", got)
	}
	var task model.ScheduledTask
	if err := model.DB.Where("key = ?", "cancelled").First(&task).Error; err != nil {
		t.Fatalf("reloading task: %v", err)
	}
	if task.LastRunAt != nil {
		t.Fatalf("cancelled run must not touch last_run_at, got %v", task.LastRunAt)
	}
}

func TestManagerRegisterOverwritesExecutor(t *testing.T) {
	setupSchedulerDB(t)
	past := time.Now().Add(-time.Hour)
	task := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: "swap", Key: "swap", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 30, NextRunAt: &past,
	})

	first := &recordingExecutor{}
	second := &recordingExecutor{}
	m := newTestManager("inst-1", time.Hour)
	m.Register("swap", first)
	m.Register("swap", second)
	m.runDue(context.Background())

	if got := first.invoked(); len(got) != 0 {
		t.Fatalf("overwritten executor must not run, invoked %v", got)
	}
	if got := second.invoked(); len(got) != 1 || got[0] != task.ID {
		t.Fatalf("latest executor must run the task, invoked %v", got)
	}
}
