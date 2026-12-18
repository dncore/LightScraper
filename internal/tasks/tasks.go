// Package tasks implements a small persistent task queue backed by SQLite.
// Tasks survive application restarts: running tasks are recovered to queued,
// and item-level progress is persisted so partially completed work resumes.
package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// State is the persisted lifecycle state of a task.
type State string

const (
	StateQueued      State = "queued"
	StateRunning     State = "running"
	StateSucceeded   State = "succeeded"
	StateFailed      State = "failed"
	StateCancelled   State = "cancelled"
	StateInterrupted State = "interrupted"
)

// Item states.
const (
	ItemQueued    = "queued"
	ItemRunning   = "running"
	ItemSucceeded = "succeeded"
	ItemFailed    = "failed"
	ItemSkipped   = "skipped"
)

var (
	// ErrUnknownTaskType is returned when no handler is registered.
	ErrUnknownTaskType = errors.New("tasks: unknown task type")
	// ErrNotFound is returned for a missing task ID.
	ErrNotFound = errors.New("tasks: not found")
	// ErrNotRunning is returned by Cancel when the manager is not started.
	ErrNotRunning = errors.New("tasks: manager is not running")
)

// Task is the API view of one persistent task.
type Task struct {
	ID            int64           `json:"id"`
	Type          string          `json:"type"`
	State         State           `json:"state"`
	ProgressDone  int             `json:"progressDone"`
	ProgressTotal int             `json:"progressTotal"`
	Message       string          `json:"message,omitempty"`
	Error         string          `json:"error,omitempty"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	CreatedAt     string          `json:"createdAt"`
	StartedAt     string          `json:"startedAt,omitempty"`
	FinishedAt    string          `json:"finishedAt,omitempty"`
	UpdatedAt     string          `json:"updatedAt"`
}

// Item is one resumable unit of work within a task, keyed by ROM ID.
type Item struct {
	ROMID        int64  `json:"romId"`
	SystemID     string `json:"systemId"`
	RelativePath string `json:"relativePath"`
	State        string `json:"state"`
	Attempts     int    `json:"attempts"`
	Error        string `json:"error,omitempty"`
}

// Reporter lets a handler persist progress and resumable items.
type Reporter interface {
	Progress(done, total int, message string) error
	AddItems(items []Item) error
	PendingItems() ([]Item, error)
	UpdateItem(romID int64, state, errMsg string) error
}

// Handler runs one task.
type Handler interface {
	Run(ctx context.Context, task Task, report Reporter) error
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(ctx context.Context, task Task, report Reporter) error

// Run implements Handler.
func (f HandlerFunc) Run(ctx context.Context, task Task, report Reporter) error {
	return f(ctx, task, report)
}

// Options configures a Manager.
type Options struct {
	Workers int
	Emitter func(Task)
	Logger  *slog.Logger
	Clock   func() time.Time
}

// Manager owns the persistent queue and its workers.
type Manager struct {
	db       *sql.DB
	handlers map[string]Handler
	workers  int
	emitter  func(Task)
	logger   *slog.Logger
	clock    func() time.Time

	mu      sync.Mutex
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	running map[int64]context.CancelFunc
	notify  chan struct{}
}

// New creates a Manager. Workers defaults to 1.
func New(db *sql.DB, opts Options) *Manager {
	workers := opts.Workers
	if workers <= 0 {
		workers = 1
	}
	if workers > 8 {
		workers = 8
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{
		db:       db,
		handlers: make(map[string]Handler),
		workers:  workers,
		emitter:  opts.Emitter,
		logger:   logger,
		clock:    clock,
		running:  make(map[int64]context.CancelFunc),
		notify:   make(chan struct{}, 1),
	}
}

// Register adds a handler for taskType.
func (m *Manager) Register(taskType string, handler Handler) error {
	if strings.TrimSpace(taskType) == "" || handler == nil {
		return errors.New("tasks: task type and handler are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.handlers[taskType]; exists {
		return fmt.Errorf("tasks: handler already registered for %q", taskType)
	}
	m.handlers[taskType] = handler
	return nil
}

func (m *Manager) now() string {
	return m.clock().UTC().Format(time.RFC3339Nano)
}

// Enqueue persists a new queued task and wakes workers.
func (m *Manager) Enqueue(ctx context.Context, taskType string, payload any) (Task, error) {
	if strings.TrimSpace(taskType) == "" {
		return Task{}, errors.New("tasks: task type is required")
	}
	m.mu.Lock()
	_, registered := m.handlers[taskType]
	m.mu.Unlock()
	if !registered {
		return Task{}, fmt.Errorf("%w: %s", ErrUnknownTaskType, taskType)
	}
	payloadJSON := []byte("{}")
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return Task{}, fmt.Errorf("tasks: encode payload: %w", err)
		}
		payloadJSON = encoded
	}
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}
	now := m.now()
	result, err := m.db.ExecContext(ctx,
		`INSERT INTO tasks (type, state, payload_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		taskType, string(StateQueued), string(payloadJSON), now, now)
	if err != nil {
		return Task{}, fmt.Errorf("tasks: enqueue: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Task{}, err
	}
	task, err := m.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	m.wake()
	m.emit(task)
	return task, nil
}

func (m *Manager) wake() {
	select {
	case m.notify <- struct{}{}:
	default:
	}
}

func (m *Manager) emit(task Task) {
	if m.emitter != nil {
		m.emitter(task)
	}
}

// Start recovers interrupted tasks and launches workers. It is safe to call
// more than once; calling Start after Stop restarts the manager.
func (m *Manager) Start(parent context.Context) error {
	if parent == nil {
		parent = context.Background()
	}
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return nil
	}
	if err := m.recover(parent); err != nil {
		m.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	m.ctx = ctx
	m.cancel = cancel
	m.started = true
	workers := m.workers
	m.mu.Unlock()

	for i := 0; i < workers; i++ {
		m.wg.Add(1)
		go m.worker(ctx)
	}
	m.wake()
	return nil
}

func (m *Manager) recover(ctx context.Context) error {
	now := m.now()
	if _, err := m.db.ExecContext(ctx,
		`UPDATE tasks SET state = ?, message = 'Resuming after interruption', updated_at = ?
		 WHERE state IN (?, ?)`, string(StateQueued), now, string(StateRunning), string(StateInterrupted)); err != nil {
		return fmt.Errorf("tasks: recover tasks: %w", err)
	}
	if _, err := m.db.ExecContext(ctx, `UPDATE task_items SET state = ?, updated_at = ? WHERE state = ?`,
		ItemQueued, now, ItemRunning); err != nil {
		return fmt.Errorf("tasks: recover items: %w", err)
	}
	return nil
}

// Stop cancels running tasks, waits for workers to finish and leaves
// unfinished tasks as interrupted so the next Start resumes them.
func (m *Manager) Stop() {
	m.mu.Lock()
	started := m.started
	cancel := m.cancel
	m.started = false
	m.mu.Unlock()
	if !started {
		return
	}
	cancel()
	m.wg.Wait()
	m.mu.Lock()
	m.cancel = nil
	m.ctx = nil
	m.running = make(map[int64]context.CancelFunc)
	m.mu.Unlock()
}

func (m *Manager) worker(ctx context.Context) {
	defer m.wg.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		task, err := m.claimNext(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.logger.Error("task claim failed", "error", err)
			if !sleepCtx(ctx, 200*time.Millisecond) {
				return
			}
			continue
		}
		if task == nil {
			select {
			case <-ctx.Done():
				return
			case <-m.notify:
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		m.runTask(ctx, *task)
	}
}

func sleepCtx(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (m *Manager) claimNext(ctx context.Context) (*Task, error) {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM tasks WHERE state = ? ORDER BY id LIMIT 1", string(StateQueued)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := m.now()
	result, err := tx.ExecContext(ctx,
		`UPDATE tasks SET state = ?, started_at = ?, updated_at = ?, message = '' WHERE id = ? AND state = ?`,
		string(StateRunning), now, now, id, string(StateQueued))
	if err != nil {
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return nil, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	task, err := m.Get(context.Background(), id)
	if err != nil {
		return nil, err
	}
	m.emit(task)
	return &task, nil
}

func (m *Manager) runTask(parent context.Context, task Task) {
	m.mu.Lock()
	handler, ok := m.handlers[task.Type]
	ctx, cancel := context.WithCancel(parent)
	m.running[task.ID] = cancel
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.running, task.ID)
		m.mu.Unlock()
	}()

	session := &taskSession{manager: m, taskID: task.ID}
	var runErr error
	if !ok {
		runErr = fmt.Errorf("%w: %s", ErrUnknownTaskType, task.Type)
	} else {
		runErr = handler.Run(ctx, task, session)
	}

	now := m.now()
	switch {
	case runErr == nil:
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE tasks SET state = ?, progress_done = CASE WHEN progress_total > 0 THEN progress_total ELSE progress_done END,
			 finished_at = ?, updated_at = ? WHERE id = ?`,
			string(StateSucceeded), now, now, task.ID)
	case parent.Err() != nil && !errors.Is(parent.Err(), context.DeadlineExceeded):
		// Manager shutdown: keep work resumable.
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE tasks SET state = ?, message = 'Interrupted; will resume on restart', updated_at = ? WHERE id = ?`,
			string(StateInterrupted), now, task.ID)
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE task_items SET state = ?, updated_at = ? WHERE task_id = ? AND state = ?`,
			ItemQueued, now, task.ID, ItemRunning)
	case errors.Is(runErr, context.Canceled) && parent.Err() == nil:
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE tasks SET state = ?, error = ?, finished_at = ?, updated_at = ? WHERE id = ?`,
			string(StateCancelled), "cancelled", now, now, task.ID)
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE task_items SET state = ?, updated_at = ? WHERE task_id = ? AND state = ?`,
			ItemQueued, now, task.ID, ItemRunning)
	default:
		message := runErr.Error()
		if len(message) > 2000 {
			message = message[:2000]
		}
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE tasks SET state = ?, error = ?, finished_at = ?, updated_at = ? WHERE id = ?`,
			string(StateFailed), message, now, now, task.ID)
		_, _ = m.db.ExecContext(context.Background(),
			`UPDATE task_items SET state = ?, updated_at = ? WHERE task_id = ? AND state = ?`,
			ItemQueued, now, task.ID, ItemRunning)
	}
	if updated, err := m.Get(context.Background(), task.ID); err == nil {
		m.emit(updated)
	}
}

// Cancel requests cancellation of a queued or running task.
func (m *Manager) Cancel(ctx context.Context, id int64) (Task, error) {
	m.mu.Lock()
	started := m.started
	cancel := m.running[id]
	m.mu.Unlock()
	if !started {
		return Task{}, ErrNotRunning
	}
	task, err := m.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	switch task.State {
	case StateQueued:
		now := m.now()
		result, err := m.db.ExecContext(ctx,
			`UPDATE tasks SET state = ?, finished_at = ?, updated_at = ?, error = 'cancelled' WHERE id = ? AND state = ?`,
			string(StateCancelled), now, now, id, string(StateQueued))
		if err != nil {
			return Task{}, err
		}
		if affected, _ := result.RowsAffected(); affected == 0 {
			return m.Get(ctx, id)
		}
	case StateRunning:
		if cancel != nil {
			cancel()
		}
	default:
		return task, nil
	}
	updated, err := m.Get(ctx, id)
	if err == nil {
		m.emit(updated)
	}
	m.wake()
	return updated, err
}

const taskColumns = "id, type, state, progress_done, progress_total, message, error, payload_json, created_at, started_at, finished_at, updated_at"

func scanTask(scanner interface{ Scan(...any) error }) (Task, error) {
	var task Task
	var state, payload string
	err := scanner.Scan(&task.ID, &task.Type, &state, &task.ProgressDone, &task.ProgressTotal,
		&task.Message, &task.Error, &payload, &task.CreatedAt, &task.StartedAt, &task.FinishedAt, &task.UpdatedAt)
	if err != nil {
		return Task{}, err
	}
	task.State = State(state)
	if payload != "" {
		task.Payload = json.RawMessage(payload)
	}
	return task, nil
}

// Get returns one task.
func (m *Manager) Get(ctx context.Context, id int64) (Task, error) {
	task, err := scanTask(m.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, fmt.Errorf("tasks: get task: %w", err)
	}
	return task, nil
}

// List returns the most recent tasks first.
func (m *Manager) List(ctx context.Context, limit int) ([]Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := m.db.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, fmt.Errorf("tasks: list: %w", err)
	}
	defer rows.Close()
	result := []Task{}
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, task)
	}
	return result, rows.Err()
}

// LatestByType returns the newest task of a type.
func (m *Manager) LatestByType(ctx context.Context, taskType string) (Task, bool, error) {
	task, err := scanTask(m.db.QueryRowContext(ctx,
		"SELECT "+taskColumns+" FROM tasks WHERE type = ? ORDER BY id DESC LIMIT 1", taskType))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, false, nil
	}
	if err != nil {
		return Task{}, false, err
	}
	return task, true, nil
}

// taskSession implements Reporter for one running task.
type taskSession struct {
	manager *Manager
	taskID  int64
}

func (s *taskSession) Progress(done, total int, message string) error {
	now := s.manager.now()
	if done < 0 {
		done = 0
	}
	if total < 0 {
		total = 0
	}
	if _, err := s.manager.db.ExecContext(context.Background(),
		"UPDATE tasks SET progress_done = ?, progress_total = ?, message = ?, updated_at = ? WHERE id = ?",
		done, total, message, now, s.taskID); err != nil {
		return err
	}
	if task, err := s.manager.Get(context.Background(), s.taskID); err == nil {
		s.manager.emit(task)
	}
	return nil
}

func (s *taskSession) AddItems(items []Item) error {
	tx, err := s.manager.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.manager.now()
	for _, item := range items {
		if item.ROMID == 0 {
			continue
		}
		state := item.State
		if state == "" {
			state = ItemQueued
		}
		if _, err := tx.ExecContext(context.Background(),
			`INSERT OR IGNORE INTO task_items (task_id, rom_id, system_id, relative_path, state, attempts, error, updated_at)
			 VALUES (?, ?, ?, ?, ?, 0, '', ?)`,
			s.taskID, item.ROMID, item.SystemID, item.RelativePath, state, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.recountProgress()
}

func (s *taskSession) PendingItems() ([]Item, error) {
	rows, err := s.manager.db.QueryContext(context.Background(),
		`SELECT rom_id, system_id, relative_path, state, attempts, error
		 FROM task_items WHERE task_id = ? AND state IN (?, ?) ORDER BY rom_id`,
		s.taskID, ItemQueued, ItemRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		var item Item
		if err := rows.Scan(&item.ROMID, &item.SystemID, &item.RelativePath, &item.State, &item.Attempts, &item.Error); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *taskSession) UpdateItem(romID int64, state, errMsg string) error {
	if len(errMsg) > 2000 {
		errMsg = errMsg[:2000]
	}
	now := s.manager.now()
	if _, err := s.manager.db.ExecContext(context.Background(),
		`UPDATE task_items SET state = ?, error = ?, attempts = attempts + 1, updated_at = ?
		 WHERE task_id = ? AND rom_id = ?`, state, errMsg, now, s.taskID, romID); err != nil {
		return err
	}
	return s.recountProgress()
}

func (s *taskSession) recountProgress() error {
	var total, done int
	if err := s.manager.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM task_items WHERE task_id = ?", s.taskID).Scan(&total); err != nil {
		return err
	}
	if err := s.manager.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM task_items WHERE task_id = ? AND state IN (?, ?, ?)",
		s.taskID, ItemSucceeded, ItemFailed, ItemSkipped).Scan(&done); err != nil {
		return err
	}
	now := s.manager.now()
	if _, err := s.manager.db.ExecContext(context.Background(),
		"UPDATE tasks SET progress_done = ?, progress_total = ?, updated_at = ? WHERE id = ?",
		done, total, now, s.taskID); err != nil {
		return err
	}
	if task, err := s.manager.Get(context.Background(), s.taskID); err == nil {
		s.manager.emit(task)
	}
	return nil
}
