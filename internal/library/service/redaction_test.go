package service

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dncore/lightscraper/internal/database"
	"github.com/dncore/lightscraper/internal/library/store"
	"github.com/dncore/lightscraper/internal/media"
	"github.com/dncore/lightscraper/internal/provider"
	"github.com/dncore/lightscraper/internal/provider/screenscraper"
	"github.com/dncore/lightscraper/internal/tasks"
)

// TestCredentialRedactionEndToEnd drives a failing ScreenScraper call through
// the full service/task path with dummy sentinel secrets and verifies they
// never appear in task errors, logs, database rows, or API views.
func TestCredentialRedactionEndToEnd(t *testing.T) {
	const (
		devID       = "sentinel-devid-7f3a"
		devPassword = "sentinel-devpass-9c2e"
		memberUser  = "sentinel-user-4b81"
		memberPass  = "sentinel-memberpass-6d40"
		bodySecret  = "sentinel-response-body-e5a9"
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The server intentionally uses the credentials (query params) to verify
		// the client actually sends them, but the app must never echo them.
		if r.URL.Query().Get("devid") != devID || r.URL.Query().Get("devpassword") != devPassword {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"response":{"erreur":"auth failed for ` + memberUser + ` ` + bodySecret + `"}}`))
	}))
	defer server.Close()

	client, err := screenscraper.New(screenscraper.Config{
		BaseURL: server.URL + "/api2", DevID: devID, DevPassword: devPassword,
		User: memberUser, Password: memberPass, MinInterval: -1, MaxRetries: -1,
	})
	if err != nil {
		t.Fatal(err)
	}

	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))

	dbStore, err := database.Open(filepath.Join(t.TempDir(), "redaction.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dbStore.Close()
	cache, err := media.NewCache(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	downloader, err := media.NewDownloader(media.DownloaderConfig{MaxRetries: -1})
	if err != nil {
		t.Fatal(err)
	}
	manager := tasks.New(dbStore.DB(), tasks.Options{Workers: 1, Logger: logger})
	repo := store.New(dbStore.DB())
	svc, err := New(Options{
		Repo: repo, Tasks: manager, Providers: provider.NewRegistry(client),
		Downloader: downloader, Cache: cache, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer manager.Stop()

	root := t.TempDir()
	writeROMLibrary(t, root)
	scanTask, err := svc.StartScan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if final := waitTask(t, manager, scanTask.ID); final.State != tasks.StateSucceeded {
		t.Fatalf("scan=%+v", final)
	}
	noMedia := false
	scrapeTask, err := svc.StartScrape(context.Background(), ScrapeOptions{DownloadMedia: &noMedia})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTask(t, manager, scrapeTask.ID)
	if final.State != tasks.StateFailed {
		t.Fatalf("expected auth failure task, got %+v", final)
	}
	if !strings.Contains(strings.ToLower(final.Error), "authentication") && !strings.Contains(final.Error, "401") {
		t.Fatalf("auth error category missing: %q", final.Error)
	}

	secrets := []string{devID, devPassword, memberUser, memberPass, bodySecret}
	outputs := map[string]string{
		"task error":   final.Error,
		"task message": final.Message,
		"log buffer":   logBuffer.String(),
	}
	state, err := svc.State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if encoded, err := json.Marshal(state); err == nil {
		outputs["state json"] = string(encoded)
	}
	roms, _, _ := repo.ListROMs(context.Background(), store.ROMFilter{Limit: 100})
	for _, rom := range roms {
		detail, _ := svc.GetROMDetail(context.Background(), rom.ID)
		if encoded, err := json.Marshal(detail); err == nil {
			outputs["rom detail json"] = outputs["rom detail json"] + string(encoded)
		}
		if rom.LastError != "" {
			outputs["rom error"] += rom.LastError
		}
	}
	tasksList, _ := repo.ListApplyLog(context.Background(), 100)
	if encoded, err := json.Marshal(tasksList); err == nil {
		outputs["apply log"] = string(encoded)
	}

	for label, output := range outputs {
		for _, secret := range secrets {
			if strings.Contains(output, secret) {
				t.Fatalf("%s leaked secret %q", label, secret)
			}
		}
	}
	// Database text columns must also be free of secrets.
	rows, err := dbStore.DB().Query(`SELECT COALESCE(error,'') || COALESCE(message,'') || COALESCE(payload_json,'') FROM tasks
		UNION ALL SELECT COALESCE(last_error,'') || COALESCE(candidates_json,'') || COALESCE(metadata_json,'') FROM roms`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		for _, secret := range secrets {
			if strings.Contains(text, secret) {
				t.Fatalf("database row leaked secret %q", secret)
			}
		}
	}
}
