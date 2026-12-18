package screenscraper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/provider"
)

func testConfig(baseURL string) Config {
	return Config{
		BaseURL:     baseURL,
		DevID:       "dev-id-sentinel",
		DevPassword: "dev-password-sentinel",
		SoftName:    "LightScraperTest",
		User:        "member-user-sentinel",
		Password:    "member-password-sentinel",
		MinInterval: -1,
		MaxRetries:  -1,
		RetryBase:   time.Millisecond,
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNewRejectsInvalidBaseURL(t *testing.T) {
	for _, base := range []string{"not a url", "ftp://example.invalid/api", "https://example.invalid/api?x=1", "https://example.invalid/api#frag"} {
		if _, err := New(Config{BaseURL: base}); err == nil {
			t.Errorf("expected error for base URL %q", base)
		}
	}
}

func TestUnconfiguredClientMakesNoRequest(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, err := New(Config{BaseURL: server.URL + "/api2", MinInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	if client.Configured() {
		t.Fatal("client without credentials must not be configured")
	}
	info := client.Info()
	if info.Configured || info.ID != "screenscraper" || info.RequiresCredentials != true {
		t.Fatalf("unexpected info: %+v", info)
	}
	if _, err := client.Search(context.Background(), metadata.Query{SystemID: "nes", FileName: "DemoQuest.nes"}); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("search err=%v", err)
	}
	if _, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "1"}); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("fetch err=%v", err)
	}
	if err := client.Test(context.Background()); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("test err=%v", err)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("unconfigured client made %d requests", calls)
	}
}

func TestSearchSendsEncodedParametersAndParsesCandidates(t *testing.T) {
	searchBody := fixture(t, "search.json")
	var captured map[string]string
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		captured = map[string]string{}
		for key := range r.URL.Query() {
			captured[key] = r.URL.Query().Get(key)
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("missing Accept header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(searchBody)
	}))
	defer server.Close()

	client, err := New(testConfig(server.URL + "/api2"))
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := client.Search(context.Background(), metadata.Query{SystemID: "nes", FileName: "DemoQuest (USA) (Rev 1).nes"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/api2/jeuRecherche.php" {
		t.Fatalf("path=%q", path)
	}
	wantParams := map[string]string{
		"recherche": "DemoQuest", "systemeid": "3", "devid": "dev-id-sentinel",
		"devpassword": "dev-password-sentinel", "softname": "LightScraperTest",
		"output": "json", "ssid": "member-user-sentinel", "sspassword": "member-password-sentinel",
	}
	for key, want := range wantParams {
		if captured[key] != want {
			t.Errorf("param %s=%q want %q", key, captured[key], want)
		}
	}
	if len(candidates) != 2 {
		t.Fatalf("candidates=%d", len(candidates))
	}
	first := candidates[0]
	if first.GameID != "101" || first.Title != "DemoQuest" || first.SystemID != "nes" {
		t.Fatalf("candidate=%+v", first)
	}
	if len(first.AltTitles) != 2 || first.Rating != "0.80" || first.Genre != "Adventure" {
		t.Fatalf("candidate details=%+v", first)
	}
	if first.Media[metadata.MediaBoxart] != "https://media.example.invalid/demoquest-box.png" {
		t.Fatalf("candidate media=%v", first.Media)
	}
}

func TestSearchEscapesSpacesAndUnknownSystemOmitsSystemeid(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write([]byte(`{"response":{"jeux":[]}}`))
	}))
	defer server.Close()
	client, _ := New(testConfig(server.URL + "/api2"))
	_, err := client.Search(context.Background(), metadata.Query{SystemID: "unknown-platform", FileName: "My Demo Game (Europe).zip"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "recherche=My+Demo+Game") && !strings.Contains(query, "recherche=My%20Demo%20Game") {
		t.Fatalf("query not encoded: %s", query)
	}
	if strings.Contains(query, "systemeid=") {
		t.Fatalf("unknown system must omit systemeid: %s", query)
	}
}

func TestSearchEmptyTitleIsInvalid(t *testing.T) {
	client, _ := New(Config{DevID: "a", DevPassword: "b", MinInterval: -1, BaseURL: "https://example.invalid/api"})
	if _, err := client.Search(context.Background(), metadata.Query{FileName: "   "}); !errors.Is(err, provider.ErrInvalidRequest) {
		t.Fatalf("err=%v", err)
	}
}

func TestFetchParsesMetadata(t *testing.T) {
	gameBody := fixture(t, "game.json")
	var gameID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api2/jeuInfos.php" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		gameID = r.URL.Query().Get("gameid")
		w.Write(gameBody)
	}))
	defer server.Close()
	client, _ := New(testConfig(server.URL + "/api2"))
	meta, err := client.Fetch(context.Background(), metadata.Candidate{ProviderID: "screenscraper", GameID: "101", Title: "DemoQuest"})
	if err != nil {
		t.Fatal(err)
	}
	if gameID != "101" || meta.Name != "DemoQuest" || meta.ProviderGameID != "101" || meta.ProviderID != "screenscraper" {
		t.Fatalf("gameID=%q meta=%+v", gameID, meta)
	}
	if meta.Media[metadata.MediaImage] != "https://media.example.invalid/ss-us.png" {
		t.Fatalf("media=%v", meta.Media)
	}
	if _, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "  "}); !errors.Is(err, provider.ErrInvalidRequest) {
		t.Fatalf("empty game id err=%v", err)
	}
}

func TestHTTPStatusAndPayloadErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   error
	}{
		{400, "", provider.ErrInvalidRequest},
		{401, "", provider.ErrAuth},
		{403, "", provider.ErrAuth},
		{404, "", provider.ErrNotFound},
		{426, "", provider.ErrBlocked},
		{430, "", provider.ErrQuotaExceeded},
		{431, "", provider.ErrQuotaExceeded},
		{418, "", provider.ErrUpstream},
		{500, "", provider.ErrUpstream},
		{503, "", provider.ErrUpstream},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("status_%d", tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, _ := New(testConfig(server.URL + "/api2"))
			_, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want %v", err, tc.want)
			}
			for _, secret := range []string{"dev-password-sentinel", "member-password-sentinel", "dev-id-sentinel", "member-user-sentinel"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked secret %q: %v", secret, err)
				}
			}
		})
	}
}

func TestMalformedAndErrorPayloads(t *testing.T) {
	responses := []string{`not json`, `{"response":{"erreur":"bad request with secret"}}`, `{"response":{"jeu":null}}`}
	wants := []error{provider.ErrInvalidResponse, provider.ErrUpstream, provider.ErrNotFound}
	for i, body := range responses {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		client, _ := New(testConfig(server.URL + "/api2"))
		_, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"})
		if !errors.Is(err, wants[i]) {
			t.Errorf("case %d err=%v want %v", i, err, wants[i])
		}
		server.Close()
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"response":{"jeux":[null, {"id":"7"}]}}`))
	}))
	defer server.Close()
	client, _ := New(testConfig(server.URL + "/api2"))
	candidates, err := client.Search(context.Background(), metadata.Query{FileName: "DemoQuest"})
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("entries without a title must be skipped, got %v", candidates)
	}
}

func TestResponseSizeLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 200)))
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.MaxResponseBytes = 64
	client, _ := New(cfg)
	_, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"})
	if !errors.Is(err, provider.ErrInvalidResponse) {
		t.Fatalf("err=%v", err)
	}
}

func TestRetriesOnServerErrorsThenSucceeds(t *testing.T) {
	var calls int32
	var sleeps []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(fixture(t, "game.json"))
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.MaxRetries = 2
	cfg.RetryBase = 10 * time.Millisecond
	cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		return ctx.Err()
	}
	client, _ := New(cfg)
	if _, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"}); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls=%d want 3", calls)
	}
	if len(sleeps) != 2 || sleeps[0] != 10*time.Millisecond || sleeps[1] != 20*time.Millisecond {
		t.Fatalf("sleeps=%v", sleeps)
	}
}

func TestRetryAfterHeaderHonoredAndExhaustion(t *testing.T) {
	var calls int32
	var sleeps []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write(fixture(t, "game.json"))
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.MaxRetries = 1
	cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		return ctx.Err()
	}
	client, _ := New(cfg)
	if _, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"}); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 1 || sleeps[0] != 2*time.Second {
		t.Fatalf("sleeps=%v", sleeps)
	}

	always := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer always.Close()
	cfg = testConfig(always.URL + "/api2")
	cfg.MaxRetries = 2
	sleeps = nil
	cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		return ctx.Err()
	}
	client, _ = New(cfg)
	if _, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"}); !errors.Is(err, provider.ErrRateLimited) {
		t.Fatalf("err=%v", err)
	}
	if len(sleeps) != 2 {
		t.Fatalf("sleeps=%v", sleeps)
	}
}

func TestRetryAfterHTTPDate(t *testing.T) {
	fixed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var sleeps []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", fixed.Add(5*time.Second).Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.MaxRetries = 1
	cfg.Now = func() time.Time { return fixed }
	cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		return ctx.Err()
	}
	client, _ := New(cfg)
	_, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"})
	if !errors.Is(err, provider.ErrRateLimited) {
		t.Fatalf("err=%v", err)
	}
	if len(sleeps) != 1 || sleeps[0] != 5*time.Second {
		t.Fatalf("sleeps=%v want [5s]", sleeps)
	}
}

func TestAuthErrorIsNotRetried(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.MaxRetries = 3
	client, _ := New(cfg)
	_, err := client.Fetch(context.Background(), metadata.Candidate{GameID: "101"})
	if !errors.Is(err, provider.ErrAuth) {
		t.Fatalf("err=%v", err)
	}
	if calls != 1 {
		t.Fatalf("auth errors must not be retried; calls=%d", calls)
	}
}

func TestMinimumIntervalBetweenRequests(t *testing.T) {
	current := time.Unix(100, 0)
	var sleeps []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"response":{"jeux":[]}}`))
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.MinInterval = time.Second
	cfg.Now = func() time.Time { return current }
	cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		current = current.Add(delay)
		return ctx.Err()
	}
	client, _ := New(cfg)
	query := metadata.Query{FileName: "DemoQuest"}
	if _, err := client.Search(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	current = current.Add(200 * time.Millisecond)
	if _, err := client.Search(context.Background(), query); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 1 || sleeps[0] != 800*time.Millisecond {
		t.Fatalf("sleeps=%v want [800ms]", sleeps)
	}
}

func TestContextCancellation(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = w.Write([]byte(`{"response":{"jeux":[]}}`))
	}))
	defer server.Close()
	client, _ := New(testConfig(server.URL + "/api2"))

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Search(cancelled, metadata.Query{FileName: "DemoQuest"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
	if calls != 0 {
		t.Fatalf("cancelled context still made requests: %d", calls)
	}

	// Cancel while waiting for the rate limiter.
	cfg := testConfig(server.URL + "/api2")
	cfg.MinInterval = time.Hour
	slow, _ := New(cfg)
	if _, err := slow.Search(context.Background(), metadata.Query{FileName: "DemoQuest"}); err != nil {
		t.Fatal(err)
	}
	timeoutCtx, timeoutCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer timeoutCancel()
	if _, err := slow.Search(timeoutCtx, metadata.Query{FileName: "DemoQuest"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
}

func TestTestAccountFlow(t *testing.T) {
	var path, user, password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		user = r.URL.Query().Get("ssid")
		password = r.URL.Query().Get("sspassword")
		_, _ = w.Write([]byte(`{"response":{"ssuser":{"id":"1"}}}`))
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	client, _ := New(cfg)
	if err := client.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	if path != "/api2/ssuserInfos.php" || user != "member-user-sentinel" || password != "member-password-sentinel" {
		t.Fatalf("path=%q user=%q password=%q", path, user, password)
	}

	cfg.User, cfg.Password = "", ""
	noMember, _ := New(cfg)
	if err := noMember.Test(context.Background()); !errors.Is(err, provider.ErrNotConfigured) {
		t.Fatalf("err=%v", err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer bad.Close()
	cfg = testConfig(bad.URL + "/api2")
	badClient, _ := New(cfg)
	if err := badClient.Test(context.Background()); !errors.Is(err, provider.ErrAuth) {
		t.Fatalf("err=%v", err)
	}
}

func TestStringNeverExposesSecrets(t *testing.T) {
	cfg := testConfig("https://api.example.invalid/api2")
	client, _ := New(cfg)
	secretValues := []string{"dev-password-sentinel", "member-password-sentinel", "dev-id-sentinel", "member-user-sentinel"}
	outputs := []string{
		fmt.Sprintf("%v", client), fmt.Sprintf("%+v", client), fmt.Sprintf("%#v", client),
		fmt.Sprint(cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
	}
	infoJSON, _ := json.Marshal(client.Info())
	outputs = append(outputs, string(infoJSON))
	for _, output := range outputs {
		for _, secret := range secretValues {
			if strings.Contains(output, secret) {
				t.Fatalf("formatted output leaked %q: %s", secret, output)
			}
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	values := map[string]string{
		EnvDevID:       "  dev  ",
		EnvDevPassword: " pass with spaces ",
		EnvSoftName:    " LightScraper ",
		EnvUser:        " user ",
		EnvPassword:    " member pass ",
		EnvBaseURL:     " https://api.example.invalid/api2 ",
	}
	cfg := ConfigFromEnv(func(key string) string { return values[key] })
	if cfg.DevID != "dev" || cfg.DevPassword != " pass with spaces " || cfg.SoftName != "LightScraper" {
		t.Fatalf("dev fields: %+v", cfg)
	}
	if cfg.User != "user" || cfg.Password != " member pass " || cfg.BaseURL != "https://api.example.invalid/api2" {
		t.Fatalf("user/base fields: %+v", cfg)
	}
	empty := ConfigFromEnv(nil)
	if empty.DevID != "" || empty.DevPassword != "" {
		t.Fatalf("nil getenv must produce empty config: %+v", empty)
	}
}

func TestHTTPTimeoutIsClassifiedAndRedacted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(1500 * time.Millisecond):
			_, _ = w.Write(fixture(t, "game.json"))
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	cfg := testConfig(server.URL + "/api2")
	cfg.HTTPClient = &http.Client{Timeout: 60 * time.Millisecond}
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = client.Fetch(context.Background(), metadata.Candidate{GameID: "101"})
	if !errors.Is(err, provider.ErrUpstream) {
		t.Fatalf("timeout err=%v want ErrUpstream", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("HTTP timeout was not honored: %v", elapsed)
	}
	for _, secret := range []string{"dev-password-sentinel", "member-password-sentinel", "dev-id-sentinel", "member-user-sentinel"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("timeout error leaked secret %q: %v", secret, err)
		}
	}

	// A caller-supplied context deadline is surfaced as context.DeadlineExceeded.
	slowCfg := testConfig(server.URL + "/api2")
	slowClient, _ := New(slowCfg)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := slowClient.Fetch(ctx, metadata.Candidate{GameID: "101"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("context deadline err=%v", err)
	}
}
