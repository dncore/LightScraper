package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
)

func newManager(t *testing.T, workers int) (*Manager, *database.Store) {
	t.Helper()
	store, err := database.Open(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	m := New(store.DB(), Options{Workers: workers})
	return m, store
}

func waitForState(t *testing.T, m *Manager, id int64, want State) Task {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, err := m.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == want {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := m.Get(context.Background(), id)
	t.Fatalf("task %d state=%s want %s", id, task.State, want)
	return Task{}
}

func TestEnqueueRunSuccessWithItemsAndProgress(t *testing.T) {
	m, _ := newManager(t, 1)
	type payload struct {
		Count int `json:"count"`
	}
	var sawPayload payload
	var emitted []Task
	var emitMu sync.Mutex
	m.emitter = func(task Task) {
		emitMu.Lock()
		emitted = append(emitted, task)
		emitMu.Unlock()
	}
	err := m.Register("demo", HandlerFunc(func(ctx context.Context, task Task, report Reporter) error {
		if err := json.Unmarshal(task.Payload, &sawPayload); err != nil {
			return err
		}
		if err := report.Progress(1, 3, "working"); err != nil {
			return err
		}
		items := []Item{
			{ROMID: 1, SystemID: "nes", RelativePath: "A.nes"},
			{ROMID: 2, SystemID: "nes", RelativePath: "B.nes"},
		}
		if err := report.AddItems(items); err != nil {
			return err
		}
		pending, err := report.PendingItems()
		if err != nil || len(pending) != 2 {
			return errors.New("pending items mismatch")
		}
		if err := report.UpdateItem(1, ItemRunning, ""); err != nil {
			return err
		}
		if err := report.UpdateItem(1, ItemSucceeded, ""); err != nil {
			return err
		}
		if err := report.UpdateItem(2, ItemFailed, "failed to download"); err != nil {
			return err
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()

	task, err := m.Enqueue(ctx, "demo", payload{Count: 2})
	if err != nil {
		t.Fatal(err)
	}
	if (task.State != StateQueued && task.State != StateRunning) || task.Type != "demo" {
		t.Fatalf("enqueued task=%+v", task)
	}
	final := waitForState(t, m, task.ID, StateSucceeded)
	if sawPayload.Count != 2 {
		t.Fatalf("payload not delivered: %+v", sawPayload)
	}
	if final.ProgressTotal != 2 || final.ProgressDone != 2 || final.StartedAt == "" || final.FinishedAt == "" {
		t.Fatalf("final task=%+v", final)
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	if len(emitted) < 3 {
		t.Fatalf("expected progress events, got %d", len(emitted))
	}
}

func TestHandlerFailurePersistsError(t *testing.T) {
	m, _ := newManager(t, 1)
	_ = m.Register("fail", HandlerFunc(func(ctx context.Context, task Task, report Reporter) error {
		_ = report.AddItems([]Item{{ROMID: 1}})
		_ = report.UpdateItem(1, ItemRunning, "")
		return errors.New("boom")
	}))
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	task, _ := m.Enqueue(context.Background(), "fail", nil)
	final := waitForState(t, m, task.ID, StateFailed)
	if final.Error != "boom" {
		t.Fatalf("error=%q", final.Error)
	}
	var state string
	if err := m.db.QueryRow("SELECT state FROM task_items WHERE task_id = ? AND rom_id = 1", task.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != ItemQueued {
		t.Fatalf("running item should be re-queued after failure, got %q", state)
	}
}

func TestCancelQueuedAndRunning(t *testing.T) {
	m, _ := newManager(t, 1)
	started := make(chan struct{})
	_ = m.Register("block", HandlerFunc(func(ctx context.Context, task Task, report Reporter) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}))
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	ctx := context.Background()
	first, _ := m.Enqueue(ctx, "block", nil)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("task did not start")
	}
	waitForState(t, m, first.ID, StateRunning)
	second, _ := m.Enqueue(ctx, "block", nil)

	cancelled, err := m.Cancel(ctx, second.ID)
	if err != nil || cancelled.State != StateCancelled {
		t.Fatalf("cancel queued: task=%+v err=%v", cancelled, err)
	}
	if _, err := m.Cancel(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	final := waitForState(t, m, first.ID, StateCancelled)
	if final.FinishedAt == "" {
		t.Fatalf("cancelled task has no finished time: %+v", final)
	}
	// Cancelling an already completed task is a no-op.
	again, err := m.Cancel(ctx, first.ID)
	if err != nil || again.State != StateCancelled {
		t.Fatalf("second cancel: %+v err=%v", again, err)
	}
}

func TestGracefulStopInterruptsAndRestartResumes(t *testing.T) {
	m, _ := newManager(t, 1)
	started := make(chan struct{})
	var attempt int32
	_ = m.Register("resume", HandlerFunc(func(ctx context.Context, task Task, report Reporter) error {
		n := atomic.AddInt32(&attempt, 1)
		_ = report.AddItems([]Item{{ROMID: 1}, {ROMID: 2}})
		if n == 1 {
			close(started)
			_ = report.UpdateItem(1, ItemRunning, "")
			<-ctx.Done()
			return ctx.Err()
		}
		pending, err := report.PendingItems()
		if err != nil {
			return err
		}
		if len(pending) != 2 {
			return errors.New("expected both items pending after recovery")
		}
		for _, item := range pending {
			if err := report.UpdateItem(item.ROMID, ItemSucceeded, ""); err != nil {
				return err
			}
		}
		return nil
	}))
	ctx := context.Background()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	task, _ := m.Enqueue(ctx, "resume", nil)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("task did not start")
	}
	m.Stop()
	interrupted, err := m.Get(ctx, task.ID)
	if err != nil || interrupted.State != StateInterrupted {
		t.Fatalf("state after stop=%s err=%v", interrupted.State, err)
	}
	// Restart resumes the interrupted task.
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	final := waitForState(t, m, task.ID, StateSucceeded)
	if final.ProgressDone != 2 || final.ProgressTotal != 2 {
		t.Fatalf("final=%+v", final)
	}
	if atomic.LoadInt32(&attempt) != 2 {
		t.Fatalf("handler attempts=%d want 2", attempt)
	}
}

func TestStartRecoversCrashedRunningTask(t *testing.T) {
	m, store := newManager(t, 1)
	_ = m.Register("noop", HandlerFunc(func(ctx context.Context, task Task, report Reporter) error { return nil }))
	task, err := m.Enqueue(context.Background(), "noop", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a process crash while the task was running.
	if _, err := store.DB().Exec("UPDATE tasks SET state = 'running', started_at = '2026-01-01T00:00:00Z' WHERE id = ?", task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().Exec("INSERT INTO task_items (task_id, rom_id, state, updated_at) VALUES (?, 1, 'running', '2026-01-01T00:00:00Z')", task.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitForState(t, m, task.ID, StateSucceeded)
}

func TestEnqueueUnknownTypeAndDuplicateRegister(t *testing.T) {
	m, _ := newManager(t, 1)
	if _, err := m.Enqueue(context.Background(), "missing", nil); !errors.Is(err, ErrUnknownTaskType) {
		t.Fatalf("err=%v", err)
	}
	if err := m.Register("", nil); err == nil {
		t.Fatal("empty registration should fail")
	}
	if err := m.Register("x", HandlerFunc(func(context.Context, Task, Reporter) error { return nil })); err != nil {
		t.Fatal(err)
	}
	if err := m.Register("x", HandlerFunc(func(context.Context, Task, Reporter) error { return nil })); err == nil {
		t.Fatal("duplicate registration should fail")
	}
}

func TestConcurrentWorkers(t *testing.T) {
	m, _ := newManager(t, 2)
	var active, maxActive int32
	var mu sync.Mutex
	gate := make(chan struct{})
	_ = m.Register("parallel", HandlerFunc(func(ctx context.Context, task Task, report Reporter) error {
		current := atomic.AddInt32(&active, 1)
		mu.Lock()
		if current > maxActive {
			maxActive = current
		}
		mu.Unlock()
		<-gate
		atomic.AddInt32(&active, -1)
		return nil
	}))
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	a, _ := m.Enqueue(context.Background(), "parallel", nil)
	b, _ := m.Enqueue(context.Background(), "parallel", nil)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		value := maxActive
		mu.Unlock()
		if value >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(gate)
	waitForState(t, m, a.ID, StateSucceeded)
	waitForState(t, m, b.ID, StateSucceeded)
	mu.Lock()
	defer mu.Unlock()
	if maxActive < 2 {
		t.Fatalf("expected concurrent execution, maxActive=%d", maxActive)
	}
}

func TestListLatestAndGetErrors(t *testing.T) {
	m, _ := newManager(t, 1)
	_ = m.Register("t", HandlerFunc(func(context.Context, Task, Reporter) error { return nil }))
	if _, err := m.Get(context.Background(), 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get err=%v", err)
	}
	if _, ok, err := m.LatestByType(context.Background(), "t"); err != nil || ok {
		t.Fatalf("latest empty ok=%v err=%v", ok, err)
	}
	first, _ := m.Enqueue(context.Background(), "t", map[string]string{"k": "v"})
	second, _ := m.Enqueue(context.Background(), "t", nil)
	list, err := m.List(context.Background(), 10)
	if err != nil || len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	latest, ok, err := m.LatestByType(context.Background(), "t")
	if err != nil || !ok || latest.ID != second.ID {
		t.Fatalf("latest=%+v ok=%v err=%v", latest, ok, err)
	}
	if string(first.Payload) != `{"k":"v"}` {
		t.Fatalf("payload=%s", first.Payload)
	}
	// Cancel before Start reports not running.
	if _, err := m.Cancel(context.Background(), first.ID); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("cancel err=%v", err)
	}
}
