package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/library/service"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/provider/mock"
	"github.com/dncore/lightscraper/internal/tasks"
)

func newTestApp(t *testing.T, emitter Emitter, interval time.Duration) (*App, *database.Store) {
	t.Helper()

	store, err := database.Open(t.TempDir() + "/lightscraper.db")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := New(Options{
		Store:             store,
		Logger:            logger,
		Emitter:           emitter,
		HeartbeatInterval: interval,
		DataDir:           t.TempDir(),
	})
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	return application, store
}

func TestGetAppInfo(t *testing.T) {
	application, _ := newTestApp(t, func(context.Context, string, ...any) {}, 0)

	info := application.GetAppInfo()
	if info.Name != "LightScraper" {
		t.Fatalf("expected app name LightScraper, got %q", info.Name)
	}
	if info.Version == "" {
		t.Fatal("expected a non-empty version")
	}
}

func TestPingChecksDatabase(t *testing.T) {
	application, _ := newTestApp(t, func(context.Context, string, ...any) {}, 0)

	result, err := application.Ping()
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	if result.Status != "ok" {
		t.Fatalf("expected ok status, got %q", result.Status)
	}
	if result.SchemaVersion != 2 {
		t.Fatalf("expected schema version 2, got %d", result.SchemaVersion)
	}
	if result.GoVersion == "" {
		t.Fatal("expected Go version")
	}
}

func TestHeartbeatAndShutdown(t *testing.T) {
	events := make(chan Heartbeat, 1)
	application, _ := newTestApp(t, func(_ context.Context, event string, data ...any) {
		if event != EventHeartbeat {
			t.Errorf("unexpected event %q", event)
			return
		}
		payload, ok := data[0].(Heartbeat)
		if !ok {
			t.Errorf("unexpected heartbeat payload %T", data[0])
			return
		}
		select {
		case events <- payload:
		default:
		}
	}, 10*time.Millisecond)

	application.Startup(context.Background())
	t.Cleanup(func() {
		application.Shutdown(context.Background())
	})

	select {
	case heartbeat := <-events:
		if heartbeat.Sequence < 1 {
			t.Fatalf("expected positive sequence, got %d", heartbeat.Sequence)
		}
		if heartbeat.Version == "" {
			t.Fatal("expected heartbeat version")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for background heartbeat")
	}

	application.Shutdown(context.Background())
}

func TestNewRejectsMissingDependencies(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("expected missing dependencies to be rejected")
	}
}

func TestLibraryWorkflowThroughAppBindings(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nes", "_info.txt"), []byte("ROM files extensions accepted: \".nes\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nes", "DemoQuest (USA).nes"), []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}

	catalog := []mock.Game{{
		Candidate: metadata.Candidate{GameID: "1", SystemID: "nes", Title: "DemoQuest", Regions: []string{"usa"}},
		Metadata:  metadata.Metadata{Name: "DemoQuest", Description: "A demo adventure.", Genre: "Adventure"},
	}}
	mockProvider := mock.New("mock", "Mock", catalog)
	dbStore, err := database.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	var taskEvents int32
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := New(Options{
		Store: dbStore, Logger: logger, DataDir: t.TempDir(),
		Providers: provider.NewRegistry(mockProvider),
		Emitter: func(_ context.Context, event string, data ...any) {
			if event == EventTask {
				if _, ok := data[0].(tasks.Task); !ok {
					t.Errorf("unexpected task event payload %T", data[0])
				}
				atomic.AddInt32(&taskEvents, 1)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	application.Startup(context.Background())
	t.Cleanup(func() { application.Shutdown(context.Background()) })

	if _, err := application.SetROMRoot(root); err != nil {
		t.Fatal(err)
	}
	state, err := application.GetLibraryState()
	if err != nil || state.ROMRoot != root || len(state.Providers) != 1 || !state.Providers[0].Configured {
		t.Fatalf("state=%+v err=%v", state, err)
	}

	scanTask, err := application.StartScan("")
	if err != nil {
		t.Fatal(err)
	}
	waitAppTask(t, application, scanTask.ID, tasks.StateSucceeded)
	systems, err := application.ListSystems()
	if err != nil || len(systems) != 1 || systems[0].ROMCount != 1 {
		t.Fatalf("systems=%+v err=%v", systems, err)
	}
	list, err := application.ListROMs(store.ROMFilter{SystemID: "nes"})
	if err != nil || list.Total != 1 || len(list.ROMs) != 1 {
		t.Fatalf("roms=%+v err=%v", list, err)
	}
	romID := list.ROMs[0].ID

	scrapeTask, err := application.StartScrape(service.ScrapeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitAppTask(t, application, scrapeTask.ID, tasks.StateSucceeded)
	detail, err := application.GetROMDetail(romID)
	if err != nil || detail.ROM.MatchStatus != "auto" || detail.ROM.Metadata == nil || detail.InGamelist {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}

	applyTask, err := application.StartApply(service.ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitAppTask(t, application, applyTask.ID, tasks.StateSucceeded)
	detail, err = application.GetROMDetail(romID)
	if err != nil || !detail.InGamelist || detail.Existing["name"] != "DemoQuest" {
		t.Fatalf("detail after apply=%+v err=%v", detail, err)
	}
	report, err := application.GetHealth()
	if err != nil || report.Systems != 1 || report.ROMs != 1 {
		t.Fatalf("health=%+v err=%v", report, err)
	}
	logs, err := application.GetApplyLog(10)
	if err != nil || len(logs) == 0 {
		t.Fatalf("apply log=%+v err=%v", logs, err)
	}
	recent, err := application.ListTasks(10)
	if err != nil || len(recent) < 3 {
		t.Fatalf("tasks=%+v err=%v", recent, err)
	}
	if atomic.LoadInt32(&taskEvents) == 0 {
		t.Fatal("expected library:task events")
	}
	if _, err := application.ListROMs(store.ROMFilter{SystemID: "nes"}); err != nil {
		t.Fatal(err)
	}
}

func waitAppTask(t *testing.T, application *App, id int64, want tasks.State) tasks.Task {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		task, err := application.tasks.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == want {
			return task
		}
		if task.State == tasks.StateFailed || task.State == tasks.StateCancelled {
			t.Fatalf("task %d ended in %s: %+v", id, task.State, task)
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := application.tasks.Get(context.Background(), id)
	t.Fatalf("task %d state=%s want %s", id, task.State, want)
	return tasks.Task{}
}

func TestChooseROMRootWithoutWindow(t *testing.T) {
	application, _ := newTestApp(t, func(context.Context, string, ...any) {}, 0)
	if _, err := application.ChooseROMRoot(); err == nil {
		t.Fatal("ChooseROMRoot without an active window should fail")
	}
}

func TestNewWithInvalidProviderEnvFails(t *testing.T) {
	t.Setenv("LIGHTSCRAPER_SCREENSCRAPER_BASE_URL", "ftp://invalid")
	store, err := database.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	_, err = New(Options{
		Store: store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Emitter: func(context.Context, string, ...any) {}, DataDir: t.TempDir(),
	})
	if err == nil {
		t.Fatal("invalid ScreenScraper base URL should fail provider setup")
	}
}

func TestAppStartupRecoversInterruptedPersistentTask(t *testing.T) {
	dataDir := t.TempDir()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nes", "_info.txt"), []byte("ROM files extensions accepted: \".nes\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nes", "Recover Me (USA).nes"), []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dataDir, "lightscraper.db")
	dbStore, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a previous process that crashed while a scan task was running.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := dbStore.DB().Exec(
		`INSERT INTO tasks (type, state, payload_json, created_at, updated_at) VALUES ('scan', 'running', ?, ?, ?)`,
		`{"root":"`+root+`"}`, now, now); err != nil {
		t.Fatal(err)
	}
	if err := dbStore.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := New(Options{
		Store: reopened, Logger: logger, DataDir: dataDir,
		Providers: provider.NewRegistry(mock.New("mock", "Mock", nil)),
		Emitter:   func(context.Context, string, ...any) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	application.Startup(context.Background())
	t.Cleanup(func() { application.Shutdown(context.Background()) })

	deadline := time.Now().Add(3 * time.Second)
	for {
		tasksList, err := application.ListTasks(10)
		if err != nil {
			t.Fatal(err)
		}
		if len(tasksList) == 1 && tasksList[0].State == tasks.StateSucceeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("recovered task did not succeed: %+v", tasksList)
		}
		time.Sleep(10 * time.Millisecond)
	}
	systems, err := application.ListSystems()
	if err != nil || len(systems) != 1 || systems[0].ROMCount != 1 {
		t.Fatalf("recovered scan results missing: %+v err=%v", systems, err)
	}
}
