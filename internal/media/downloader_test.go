package media

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

func testDownloader(t *testing.T, allowLoopback bool, tweak func(*DownloaderConfig)) *Downloader {
	t.Helper()
	cfg := DownloaderConfig{AllowLoopback: allowLoopback, MaxRetries: -1, RetryBase: time.Millisecond}
	if tweak != nil {
		tweak(&cfg)
	}
	d, err := NewDownloader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDownloadImageSuccess(t *testing.T) {
	pngBytes := makePNG(t, 64, 32, colorRed, colorBlue)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer server.Close()
	d := testDownloader(t, true, nil)
	result, err := d.Download(context.Background(), server.URL+"/cover.png", metadata.MediaImage)
	if err != nil {
		t.Fatal(err)
	}
	if result.Extension != "png" || result.Width != 64 || result.Height != 32 || result.Size != int64(len(pngBytes)) {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.SHA256 != hashBytes(pngBytes) || !bytesEqual(result.Data, pngBytes) {
		t.Fatal("data or hash mismatch")
	}
}

func TestDownloadSafetyPolicies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	// Loopback is rejected by default.
	d := testDownloader(t, false, nil)
	if _, err := d.Download(context.Background(), server.URL+"/x.png", metadata.MediaImage); !errors.Is(err, ErrUnsafeURL) {
		t.Fatalf("loopback must be rejected: %v", err)
	}

	d = testDownloader(t, true, nil)
	for _, raw := range []string{"file:///etc/passwd", "ftp://example.invalid/x.png", "javascript:alert(1)", "https://user:pass@example.invalid/x.png", "not a url"} {
		_, err := d.Download(context.Background(), raw, metadata.MediaImage)
		if !errors.Is(err, ErrUnsafeURL) && !errors.Is(err, ErrInvalidURL) {
			t.Errorf("URL %q produced %v", raw, err)
		}
	}
}

func TestIPSafetyChecks(t *testing.T) {
	blocked := testDownloader(t, false, nil)
	allowed := testDownloader(t, true, nil)
	cases := []struct {
		ip           string
		allowIP      bool // expected with AllowLoopback=true
		allowIPBlock bool // expected with AllowLoopback=false
	}{
		{"127.0.0.1", true, false}, {"::1", true, false},
		{"10.0.0.5", false, false}, {"192.168.1.10", false, false}, {"169.254.1.1", false, false},
		{"fc00::1", false, false}, {"224.0.0.1", false, false}, {"0.0.0.0", false, false},
		{"8.8.8.8", true, true}, {"1.1.1.1", true, true}, {"2606:4700:4700::1111", true, true},
	}
	for _, tc := range cases {
		ip := net.ParseIP(tc.ip)
		if ip == nil {
			t.Fatalf("bad test ip %s", tc.ip)
		}
		if got := allowed.ipAllowed(ip); got != tc.allowIP {
			t.Errorf("ipAllowed(%s, allowLoopback=true)=%v want %v", tc.ip, got, tc.allowIP)
		}
		if got := blocked.ipAllowed(ip); got != tc.allowIPBlock {
			t.Errorf("ipAllowed(%s, allowLoopback=false)=%v want %v", tc.ip, got, tc.allowIPBlock)
		}
	}
}

func TestDownloadRejectsHTMLAndInvalidContent(t *testing.T) {
	bodies := []struct {
		body        string
		contentType string
		mediaType   metadata.MediaType
		want        error
	}{
		{"<html><body>login</body></html>", "text/html", metadata.MediaImage, ErrInvalidContent},
		{"<!DOCTYPE html><html></html>", "application/octet-stream", metadata.MediaImage, ErrInvalidContent},
		{"not an image", "image/png", metadata.MediaImage, ErrInvalidContent},
		{"not a video", "video/mp4", metadata.MediaVideo, ErrInvalidContent},
		{"random bytes", "application/octet-stream", metadata.MediaManual, ErrInvalidContent},
		{"", "image/png", metadata.MediaImage, ErrInvalidContent},
	}
	for i, tc := range bodies {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tc.contentType != "" {
				w.Header().Set("Content-Type", tc.contentType)
			}
			_, _ = w.Write([]byte(tc.body))
		}))
		d := testDownloader(t, true, nil)
		_, err := d.Download(context.Background(), server.URL+"/file", tc.mediaType)
		if !errors.Is(err, tc.want) {
			t.Errorf("case %d err=%v want %v", i, err, tc.want)
		}
		server.Close()
	}
}

func TestDownloadAcceptsVideoAndPDF(t *testing.T) {
	cases := []struct {
		body      []byte
		mime      string
		mediaType metadata.MediaType
		ext       string
	}{
		{makeMP4(), "video/mp4", metadata.MediaVideo, "mp4"},
		{[]byte{0x1A, 0x45, 0xDF, 0xA3, 1, 2, 3, 4}, "video/webm", metadata.MediaVideo, "webm"},
		{[]byte("%PDF-1.7\n..."), "application/pdf", metadata.MediaManual, "pdf"},
		{makePNGColor(t), "image/png", metadata.MediaManual, "png"},
	}
	for _, tc := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", tc.mime)
			_, _ = w.Write(tc.body)
		}))
		d := testDownloader(t, true, nil)
		result, err := d.Download(context.Background(), server.URL+"/file", tc.mediaType)
		if err != nil {
			t.Fatalf("media %s: %v", tc.mediaType, err)
		}
		if result.Extension != tc.ext {
			t.Errorf("extension=%q want %q", result.Extension, tc.ext)
		}
		server.Close()
	}
}

func TestDownloadSizeLimitAndStatusMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			_, _ = w.Write(makePNGColor(t))
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/403":
			w.WriteHeader(http.StatusForbidden)
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()
	d := testDownloader(t, true, func(cfg *DownloaderConfig) { cfg.MaxBytes = 16 })
	if _, err := d.Download(context.Background(), server.URL+"/big", metadata.MediaImage); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("size limit err=%v", err)
	}
	d = testDownloader(t, true, nil)
	if _, err := d.Download(context.Background(), server.URL+"/404", metadata.MediaImage); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 err=%v", err)
	}
	if _, err := d.Download(context.Background(), server.URL+"/403", metadata.MediaImage); !errors.Is(err, ErrHTTPStatus) {
		t.Fatalf("403 err=%v", err)
	}
	if _, err := d.Download(context.Background(), server.URL+"/500", metadata.MediaImage); !errors.Is(err, ErrUpstream) {
		t.Fatalf("500 err=%v", err)
	}
}

func TestDownloadRetriesAndRetryAfter(t *testing.T) {
	pngBytes := makePNGColor(t)
	var calls int32
	var sleeps []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(pngBytes)
	}))
	defer server.Close()
	d := testDownloader(t, true, func(cfg *DownloaderConfig) {
		cfg.MaxRetries = 2
		cfg.RetryBase = 10 * time.Millisecond
		cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
			sleeps = append(sleeps, delay)
			return ctx.Err()
		}
	})
	if _, err := d.Download(context.Background(), server.URL+"/img", metadata.MediaImage); err != nil {
		t.Fatal(err)
	}
	if calls != 3 || len(sleeps) != 2 || sleeps[0] != 2*time.Second || sleeps[1] != 20*time.Millisecond {
		t.Fatalf("calls=%d sleeps=%v", calls, sleeps)
	}
}

func TestDownloadRateLimitExhausted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	var sleeps []time.Duration
	d := testDownloader(t, true, func(cfg *DownloaderConfig) {
		cfg.MaxRetries = 1
		cfg.Sleep = func(ctx context.Context, delay time.Duration) error {
			sleeps = append(sleeps, delay)
			return ctx.Err()
		}
	})
	if _, err := d.Download(context.Background(), server.URL+"/img", metadata.MediaImage); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err=%v", err)
	}
	if len(sleeps) != 1 {
		t.Fatalf("sleeps=%v", sleeps)
	}
}

func TestDownloadContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	d := testDownloader(t, true, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	if _, err := d.Download(ctx, server.URL+"/img", metadata.MediaImage); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestDownloadRedirectsAndTooManyRedirects(t *testing.T) {
	pngBytes := makePNGColor(t)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, server.URL+"/img", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, server.URL+"/loop", http.StatusFound)
		case "/img":
			_, _ = w.Write(pngBytes)
		}
	}))
	defer server.Close()
	d := testDownloader(t, true, nil)
	if result, err := d.Download(context.Background(), server.URL+"/redirect", metadata.MediaImage); err != nil || result.Extension != "png" {
		t.Fatalf("redirect result=%+v err=%v", result, err)
	}
	if _, err := d.Download(context.Background(), server.URL+"/loop", metadata.MediaImage); !errors.Is(err, ErrUnsafeURL) {
		t.Fatalf("redirect loop err=%v", err)
	}
}

func TestDownloadErrorsDoNotLeakURLSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	d := testDownloader(t, true, nil)
	_, err := d.Download(context.Background(), server.URL+"/img?token=media-secret-sentinel", metadata.MediaImage)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "media-secret-sentinel") {
		t.Fatalf("error leaked secret: %v", err)
	}
}

func TestNewDownloaderRejectsExcessiveLimits(t *testing.T) {
	if _, err := NewDownloader(DownloaderConfig{MaxBytes: 1 << 30}); err == nil {
		t.Fatal("expected max bytes validation error")
	}
}

func TestValidateURLShape(t *testing.T) {
	base, _ := url.Parse("https://example.invalid/file.png")
	if err := validateURLShape(base); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"http://localhost/x", "file:///x", "https://u:p@example.invalid/x", "https:///x"} {
		parsed, _ := url.Parse(raw)
		if err := validateURLShape(parsed); err == nil {
			t.Errorf("expected rejection for %q", raw)
		}
	}
}

func TestDownloadRedirectTargetsAreRevalidated(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-file":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/to-localhost":
			http.Redirect(w, r, "http://localhost:1/secret", http.StatusFound)
		case "/to-userinfo":
			http.Redirect(w, r, "http://user:pass@127.0.0.1:1/secret", http.StatusFound)
		default:
			_, _ = w.Write(makePNGColor(t))
		}
	}))
	defer server.Close()
	d := testDownloader(t, true, nil)
	for _, path := range []string{"/to-file", "/to-localhost", "/to-userinfo"} {
		_, err := d.Download(context.Background(), server.URL+path, metadata.MediaImage)
		if !errors.Is(err, ErrUnsafeURL) {
			t.Errorf("redirect %s err=%v want ErrUnsafeURL", path, err)
		}
		for _, secret := range []string{"pass", "secret"} {
			if err != nil && strings.Contains(err.Error(), secret) {
				t.Errorf("redirect error leaked %q: %v", secret, err)
			}
		}
	}
}

func TestDownloadInterruptedMidStreamDoesNotReturnData(t *testing.T) {
	pngData := makePNGColor(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData[:len(pngData)/2])
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	d := testDownloader(t, true, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	result, err := d.Download(ctx, server.URL+"/partial.png", metadata.MediaImage)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted download err=%v want context.Canceled", err)
	}
	if len(result.Data) != 0 {
		t.Fatalf("interrupted download returned partial data: %d bytes", len(result.Data))
	}
}
