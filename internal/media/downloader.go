package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

const (
	defaultMaxMediaBytes  = 16 << 20
	defaultMediaTimeout   = 30 * time.Second
	defaultMediaRetries   = 2
	defaultMediaRetryBase = 500 * time.Millisecond
	maxMediaRetryAfter    = 60 * time.Second
	maxMediaRedirects     = 5
)

// DownloaderConfig configures a Downloader. AllowLoopback is intended only
// for tests and local development servers; production defaults deny loopback
// and private network destinations to prevent SSRF through provider URLs.
type DownloaderConfig struct {
	MaxBytes      int64
	Timeout       time.Duration
	MaxRetries    int // zero => default 2; negative => no retries
	RetryBase     time.Duration
	AllowLoopback bool
	Sleep         func(context.Context, time.Duration) error
	Now           func() time.Time
}

// Downloader fetches remote media with SSRF protection, size limits, content
// validation, retries and context cancellation.
type Downloader struct {
	client        *http.Client
	maxBytes      int64
	maxRetries    int
	retryBase     time.Duration
	allowLoopback bool
	sleep         func(context.Context, time.Duration) error
	now           func() time.Time
}

// NewDownloader creates a downloader. An invalid config returns an error.
func NewDownloader(cfg DownloaderConfig) (*Downloader, error) {
	maxBytes := cfg.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxMediaBytes
	}
	if maxBytes > 256<<20 {
		return nil, errors.New("media: max bytes cannot exceed 256 MiB")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultMediaTimeout
	}
	maxRetries := cfg.MaxRetries
	if maxRetries == 0 {
		maxRetries = defaultMediaRetries
	}
	if maxRetries < 0 {
		maxRetries = 0
	}
	retryBase := cfg.RetryBase
	if retryBase <= 0 {
		retryBase = defaultMediaRetryBase
	}
	sleep := cfg.Sleep
	if sleep == nil {
		sleep = sleepContext
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	d := &Downloader{
		maxBytes:      maxBytes,
		maxRetries:    maxRetries,
		retryBase:     retryBase,
		allowLoopback: cfg.AllowLoopback,
		sleep:         sleep,
		now:           now,
	}

	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil, // never bypass destination checks through a proxy
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return d.safeDialContext(ctx, dialer, address)
		},
	}
	d.client = &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxMediaRedirects {
				return ErrUnsafeURL
			}
			return validateURLShape(req.URL)
		},
	}
	return d, nil
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// safeDialContext resolves the host and rejects loopback, private, link-local
// and multicast addresses before connecting, preventing DNS-rebinding SSRF.
func (d *Downloader) safeDialContext(ctx context.Context, dialer *net.Dialer, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrUnsafeURL
	}
	host = strings.Trim(host, "[]")
	var ips []net.IP
	if parsed := net.ParseIP(host); parsed != nil {
		ips = []net.IP{parsed}
	} else {
		resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("%w: host resolution failed", ErrUnsafeURL)
		}
		for _, entry := range resolved {
			ips = append(ips, entry.IP)
		}
	}
	var lastErr error
	for _, ip := range ips {
		if !d.ipAllowed(ip) {
			lastErr = ErrUnsafeURL
			continue
		}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = ErrUnsafeURL
	}
	return nil, lastErr
}

func (d *Downloader) ipAllowed(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return d.allowLoopback
	}
	if ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		!ip.IsGlobalUnicast() {
		return false
	}
	return true
}

func validateURLShape(u *url.URL) error {
	if u == nil {
		return ErrInvalidURL
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ErrUnsafeURL
	}
	if u.User != nil {
		return ErrUnsafeURL
	}
	if u.Hostname() == "" {
		return ErrInvalidURL
	}
	lower := strings.ToLower(u.Hostname())
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		// The dialer still verifies the resolved address; reject here to give
		// a clear error before DNS.
		return ErrUnsafeURL
	}
	return nil
}

// Download fetches and validates one media URL. It never logs or returns the
// raw URL with query parameters; errors only carry the redacted URL.
func (d *Downloader) Download(ctx context.Context, rawURL string, mediaType metadata.MediaType) (Download, error) {
	if !Known(mediaType) {
		return Download{}, ErrUnsupported
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return Download{}, ErrInvalidURL
	}
	if d.allowLoopback && parsed.Scheme == "http" && (parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "localhost") {
		// Tests with httptest use a plain loopback HTTP URL. validateURLShape
		// rejects localhost below; allow 127.0.0.1 when explicitly enabled.
	} else if err := validateURLShape(parsed); err != nil {
		return Download{}, err
	}
	if parsed.User != nil {
		return Download{}, ErrUnsafeURL
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var lastErr error
	for attempt := 0; attempt <= d.maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return Download{}, err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
		if err != nil {
			return Download{}, ErrInvalidURL
		}
		request.Header.Set("Accept", "image/*,video/*,application/pdf,*/*;q=0.5")
		request.Header.Set("User-Agent", "LightScraper")

		response, err := d.client.Do(request)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Download{}, ctxErr
			}
			if errors.Is(err, ErrUnsafeURL) {
				return Download{}, ErrUnsafeURL
			}
			lastErr = fmt.Errorf("%w: network request failed", ErrUpstream)
			if attempt < d.maxRetries {
				if sleepErr := d.sleep(ctx, d.backoff(attempt)); sleepErr != nil {
					return Download{}, sleepErr
				}
				continue
			}
			return Download{}, lastErr
		}

		body, readErr := readLimited(response.Body, d.maxBytes)
		_ = response.Body.Close()
		if readErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return Download{}, ctxErr
			}
			if errors.Is(readErr, errTooLarge) {
				return Download{}, ErrTooLarge
			}
			lastErr = fmt.Errorf("%w: response read failed", ErrUpstream)
			if attempt < d.maxRetries {
				if sleepErr := d.sleep(ctx, d.backoff(attempt)); sleepErr != nil {
					return Download{}, sleepErr
				}
				continue
			}
			return Download{}, lastErr
		}

		status := response.StatusCode
		if status == http.StatusOK {
			return validateDownload(body, response.Header.Get("Content-Type"), parsed.Path, mediaType)
		}
		switch {
		case status == http.StatusTooManyRequests:
			lastErr = ErrRateLimited
			if attempt < d.maxRetries {
				if sleepErr := d.sleep(ctx, d.retryAfter(response.Header, attempt)); sleepErr != nil {
					return Download{}, sleepErr
				}
				continue
			}
			return Download{}, lastErr
		case status >= 500 && status <= 599:
			lastErr = fmt.Errorf("%w: HTTP %d", ErrUpstream, status)
			if attempt < d.maxRetries {
				if sleepErr := d.sleep(ctx, d.backoff(attempt)); sleepErr != nil {
					return Download{}, sleepErr
				}
				continue
			}
			return Download{}, lastErr
		case status == http.StatusNotFound:
			return Download{}, ErrNotFound
		default:
			return Download{}, fmt.Errorf("%w: HTTP %d", ErrHTTPStatus, status)
		}
	}
	if lastErr != nil {
		return Download{}, lastErr
	}
	return Download{}, ErrUpstream
}

func validateDownload(body []byte, contentType, urlPath string, mediaType metadata.MediaType) (Download, error) {
	if len(body) == 0 {
		return Download{}, fmt.Errorf("%w: empty body", ErrInvalidContent)
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	trimmedHead := bytes.ToLower(bytes.TrimSpace(body[:min(len(body), 256)]))
	if mime == "text/html" || bytes.HasPrefix(trimmedHead, []byte("<!doctype html")) || bytes.HasPrefix(trimmedHead, []byte("<html")) {
		return Download{}, fmt.Errorf("%w: received HTML", ErrInvalidContent)
	}

	result := Download{Data: body, ContentType: mime, SHA256: hashBytes(body), Size: int64(len(body))}
	if IsImage(mediaType) {
		config, format, err := image.DecodeConfig(bytes.NewReader(body))
		if err != nil || config.Width <= 0 || config.Height <= 0 {
			return Download{}, fmt.Errorf("%w: image could not be decoded", ErrInvalidContent)
		}
		result.Width, result.Height = config.Width, config.Height
		result.Extension = imageExtension(format)
		if result.Extension == "" {
			return Download{}, fmt.Errorf("%w: unsupported image format", ErrInvalidContent)
		}
		if result.ContentType == "" {
			result.ContentType = "image/" + format
		}
		return result, nil
	}

	if mediaType == metadata.MediaVideo {
		extension := videoExtension(body, mime, urlPath)
		if extension == "" {
			return Download{}, fmt.Errorf("%w: not a recognized video container", ErrInvalidContent)
		}
		result.Extension = extension
		if result.ContentType == "" {
			result.ContentType = "video/" + extension
		}
		return result, nil
	}

	// Manuals, magazines and other document media: accept PDF or images only.
	if bytes.HasPrefix(body, []byte("%PDF-")) {
		result.Extension = "pdf"
		result.ContentType = "application/pdf"
		return result, nil
	}
	if config, format, err := image.DecodeConfig(bytes.NewReader(body)); err == nil && config.Width > 0 && config.Height > 0 {
		result.Width, result.Height = config.Width, config.Height
		result.Extension = imageExtension(format)
		if result.Extension != "" {
			if result.ContentType == "" {
				result.ContentType = "image/" + format
			}
			return result, nil
		}
	}
	return Download{}, fmt.Errorf("%w: unsupported document content", ErrInvalidContent)
}

func imageExtension(format string) string {
	switch strings.ToLower(format) {
	case "jpeg":
		return "jpg"
	case "png":
		return "png"
	case "gif":
		return "gif"
	default:
		return ""
	}
}

func videoExtension(body []byte, mime, urlPath string) string {
	if len(body) >= 12 && string(body[4:8]) == "ftyp" {
		if strings.HasPrefix(mime, "video/quicktime") {
			return "mov"
		}
		return "mp4"
	}
	if len(body) >= 4 && bytes.Equal(body[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		if strings.HasPrefix(mime, "video/webm") {
			return "webm"
		}
		return "mkv"
	}
	if len(body) >= 12 && bytes.Equal(body[:4], []byte("RIFF")) && bytes.Equal(body[8:12], []byte("AVI ")) {
		return "avi"
	}
	if len(body) >= 4 && bytes.Equal(body[:4], []byte("OggS")) {
		return "ogv"
	}
	if strings.HasPrefix(mime, "video/") {
		lowerPath := strings.ToLower(urlPath)
		for _, candidate := range []string{"mp4", "webm", "mkv", "mov", "avi", "ogv"} {
			if strings.HasSuffix(lowerPath, "."+candidate) {
				return candidate
			}
		}
	}
	return ""
}

var errTooLarge = errors.New("media: response too large")

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

func (d *Downloader) backoff(attempt int) time.Duration {
	delay := d.retryBase
	for i := 0; i < attempt; i++ {
		delay *= 2
		if delay >= 10*time.Second {
			return 10 * time.Second
		}
	}
	if delay > 10*time.Second {
		return 10 * time.Second
	}
	return delay
}

func (d *Downloader) retryAfter(header http.Header, attempt int) time.Duration {
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value != "" {
		if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
			delay := time.Duration(seconds) * time.Second
			if delay > maxMediaRetryAfter {
				delay = maxMediaRetryAfter
			}
			return delay
		}
		if when, err := http.ParseTime(value); err == nil {
			delay := when.Sub(d.now())
			if delay < 0 {
				delay = 0
			}
			if delay > maxMediaRetryAfter {
				delay = maxMediaRetryAfter
			}
			return delay
		}
	}
	return d.backoff(attempt)
}
