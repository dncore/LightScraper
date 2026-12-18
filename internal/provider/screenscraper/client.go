// Package screenscraper implements the ScreenScraper WebAPI v2 provider.
// Credentials are accepted at runtime and are never persisted, logged, or
// included in returned errors. All HTTP requests honor context cancellation,
// a configurable minimum interval, retry limits, and Retry-After headers.
package screenscraper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/provider"
)

const (
	DefaultBaseURL          = "https://api.screenscraper.fr/api2"
	DefaultSoftName         = "LightScraper"
	defaultHTTPTimeout      = 20 * time.Second
	defaultMinInterval      = 1 * time.Second
	defaultMaxRetries       = 3
	defaultMaxResponseBytes = 4 << 20
	defaultRetryBase        = 500 * time.Millisecond
	maxRetryAfter           = 60 * time.Second
	maxBackoff              = 10 * time.Second
)

// Config configures a ScreenScraper client. Credentials come from the
// caller's environment and must never be hard-coded or persisted.
type Config struct {
	BaseURL          string
	DevID            string
	DevPassword      string
	SoftName         string
	User             string
	Password         string
	HTTPClient       *http.Client
	MinInterval      time.Duration // zero => default 1s; negative disables waiting
	MaxRetries       int           // zero => default 3; negative => no retries
	MaxResponseBytes int64
	RetryBase        time.Duration
	Sleep            func(context.Context, time.Duration) error
	Now              func() time.Time
	UserAgent        string
}

// Client is a ScreenScraper provider implementation.
type Client struct {
	baseURL          *url.URL
	devID            string
	devPassword      string
	softName         string
	user             string
	password         string
	httpClient       *http.Client
	minInterval      time.Duration
	maxRetries       int
	maxResponseBytes int64
	retryBase        time.Duration
	sleep            func(context.Context, time.Duration) error
	now              func() time.Time
	userAgent        string

	mu          sync.Mutex
	lastRequest time.Time
}

// New validates cfg and returns a client. Credentials may be empty; the
// client then reports Configured=false and every network call fails with
// provider.ErrNotConfigured.
func New(cfg Config) (*Client, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("screenscraper: invalid base URL")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("screenscraper: base URL must not contain query or fragment")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")

	softName := strings.TrimSpace(cfg.SoftName)
	if softName == "" {
		softName = DefaultSoftName
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	minInterval := cfg.MinInterval
	if minInterval == 0 {
		minInterval = defaultMinInterval
	}
	maxRetries := cfg.MaxRetries
	if maxRetries == 0 {
		maxRetries = defaultMaxRetries
	}
	if maxRetries < 0 {
		maxRetries = 0
	}
	maxBytes := cfg.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxResponseBytes
	}
	retryBase := cfg.RetryBase
	if retryBase <= 0 {
		retryBase = defaultRetryBase
	}
	sleep := cfg.Sleep
	if sleep == nil {
		sleep = sleepWithContext
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	userAgent := cfg.UserAgent
	if userAgent == "" {
		userAgent = "LightScraper"
	}

	return &Client{
		baseURL:          parsed,
		devID:            strings.TrimSpace(cfg.DevID),
		devPassword:      cfg.DevPassword,
		softName:         softName,
		user:             strings.TrimSpace(cfg.User),
		password:         cfg.Password,
		httpClient:       httpClient,
		minInterval:      minInterval,
		maxRetries:       maxRetries,
		maxResponseBytes: maxBytes,
		retryBase:        retryBase,
		sleep:            sleep,
		now:              now,
		userAgent:        userAgent,
	}, nil
}

func sleepWithContext(ctx context.Context, delay time.Duration) error {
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

// Configured reports whether developer credentials were supplied.
func (c *Client) Configured() bool {
	return c.devID != "" && c.devPassword != ""
}

// Info implements provider.Provider without exposing credential values.
func (c *Client) Info() provider.Info {
	info := provider.Info{
		ID:                  "screenscraper",
		Name:                "ScreenScraper",
		Configured:          c.Configured(),
		RequiresCredentials: true,
	}
	if info.Configured {
		info.Message = "Credentials loaded from environment."
	} else {
		info.Message = "Set LIGHTSCRAPER_SCREENSCRAPER_DEV_ID and LIGHTSCRAPER_SCREENSCRAPER_DEV_PASSWORD (member credentials are optional) to enable ScreenScraper."
	}
	return info
}

// Search implements provider.Provider via jeuRecherche.php.
func (c *Client) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	parsed := metadata.ParseROMName(query.FileName)
	title := strings.TrimSpace(parsed.Title)
	if title == "" {
		title = strings.TrimSpace(query.FileName)
	}
	if title == "" {
		return nil, fmt.Errorf("%w: empty game title", provider.ErrInvalidRequest)
	}
	params := url.Values{}
	params.Set("recherche", title)
	if systemID := SystemID(query.SystemID); systemID != "" {
		params.Set("systemeid", systemID)
	}

	body, err := c.do(ctx, "jeuRecherche.php", params)
	if err != nil {
		return nil, err
	}
	var response struct {
		Response struct {
			Jeux   []json.RawMessage `json:"jeux"`
			Erreur string            `json:"erreur"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("%w: search response is not valid JSON", provider.ErrInvalidResponse)
	}
	if strings.TrimSpace(response.Response.Erreur) != "" {
		return nil, fmt.Errorf("%w: search returned an error payload", provider.ErrUpstream)
	}

	candidates := make([]metadata.Candidate, 0, len(response.Response.Jeux))
	for _, raw := range response.Response.Jeux {
		game, err := parseRawGame(raw)
		if err != nil {
			continue
		}
		candidate := gameToCandidate(game, query.SystemID)
		if candidate.GameID == "" || candidate.Title == "" {
			continue
		}
		candidate.ProviderID = "screenscraper"
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

// Fetch implements provider.Provider via jeuInfos.php.
func (c *Client) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	gameID := strings.TrimSpace(candidate.GameID)
	if gameID == "" {
		return metadata.Metadata{}, fmt.Errorf("%w: missing game id", provider.ErrInvalidRequest)
	}
	params := url.Values{}
	params.Set("gameid", gameID)

	body, err := c.do(ctx, "jeuInfos.php", params)
	if err != nil {
		return metadata.Metadata{}, err
	}
	var response struct {
		Response struct {
			Jeu    json.RawMessage `json:"jeu"`
			Erreur string          `json:"erreur"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return metadata.Metadata{}, fmt.Errorf("%w: game response is not valid JSON", provider.ErrInvalidResponse)
	}
	if strings.TrimSpace(response.Response.Erreur) != "" {
		return metadata.Metadata{}, fmt.Errorf("%w: game lookup returned an error payload", provider.ErrUpstream)
	}
	trimmed := strings.TrimSpace(string(response.Response.Jeu))
	if trimmed == "" || trimmed == "null" {
		return metadata.Metadata{}, provider.ErrNotFound
	}
	game, err := parseRawGame(response.Response.Jeu)
	if err != nil {
		return metadata.Metadata{}, fmt.Errorf("%w: game payload is malformed", provider.ErrInvalidResponse)
	}
	result := gameToMetadata(game)
	if result.Name == "" {
		result.Name = candidate.Title
	}
	result.ProviderID = "screenscraper"
	if result.ProviderGameID == "" {
		result.ProviderGameID = gameID
	}
	return result, nil
}

// Test verifies member credentials against ssuserInfos.php. It returns
// provider.ErrNotConfigured when developer or member credentials are absent.
func (c *Client) Test(ctx context.Context) error {
	if !c.Configured() {
		return provider.ErrNotConfigured
	}
	if c.user == "" || c.password == "" {
		return fmt.Errorf("%w: member credentials are required for the account test", provider.ErrNotConfigured)
	}
	body, err := c.do(ctx, "ssuserInfos.php", nil)
	if err != nil {
		return err
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		return fmt.Errorf("%w: account response is not valid JSON", provider.ErrInvalidResponse)
	}
	return nil
}

func (c *Client) do(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	if !c.Configured() {
		return nil, provider.ErrNotConfigured
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if params == nil {
		params = url.Values{}
	}
	params.Set("devid", c.devID)
	params.Set("devpassword", c.devPassword)
	params.Set("softname", c.softName)
	params.Set("output", "json")
	if c.user != "" && c.password != "" {
		params.Set("ssid", c.user)
		params.Set("sspassword", c.password)
	}

	target := *c.baseURL
	target.Path = target.Path + "/" + strings.TrimLeft(endpoint, "/")
	target.RawQuery = params.Encode()

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if err := c.wait(ctx); err != nil {
			return nil, err
		}

		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, fmt.Errorf("%w: could not build request", provider.ErrInvalidRequest)
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", c.userAgent)

		response, err := c.httpClient.Do(request)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			lastErr = fmt.Errorf("%w: network request failed", provider.ErrUpstream)
			if attempt < c.maxRetries {
				if sleepErr := c.sleep(ctx, c.backoff(attempt)); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		}

		body, readErr := readLimited(response.Body, c.maxResponseBytes)
		_ = response.Body.Close()
		if readErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if errors.Is(readErr, errResponseTooLarge) {
				return nil, fmt.Errorf("%w: response exceeds size limit", provider.ErrInvalidResponse)
			}
			lastErr = fmt.Errorf("%w: response read failed", provider.ErrUpstream)
			if attempt < c.maxRetries {
				if sleepErr := c.sleep(ctx, c.backoff(attempt)); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		}

		status := response.StatusCode
		if status == http.StatusOK {
			return body, nil
		}

		switch {
		case status == http.StatusTooManyRequests:
			lastErr = provider.ErrRateLimited
			if attempt < c.maxRetries {
				if sleepErr := c.sleep(ctx, c.retryAfter(response.Header, attempt)); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		case status >= 500 && status <= 599:
			lastErr = fmt.Errorf("%w: server returned HTTP %d", provider.ErrUpstream, status)
			if attempt < c.maxRetries {
				if sleepErr := c.sleep(ctx, c.backoff(attempt)); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		case status == http.StatusBadRequest:
			return nil, fmt.Errorf("%w: HTTP 400", provider.ErrInvalidRequest)
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return nil, fmt.Errorf("%w: HTTP %d", provider.ErrAuth, status)
		case status == http.StatusNotFound:
			return nil, provider.ErrNotFound
		case status == 426:
			return nil, fmt.Errorf("%w: HTTP 426", provider.ErrBlocked)
		case status == 430 || status == 431:
			return nil, fmt.Errorf("%w: HTTP %d", provider.ErrQuotaExceeded, status)
		default:
			return nil, fmt.Errorf("%w: HTTP %d", provider.ErrUpstream, status)
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, provider.ErrUpstream
}

var errResponseTooLarge = errors.New("response too large")

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errResponseTooLarge
	}
	return data, nil
}

func (c *Client) wait(ctx context.Context) error {
	if c.minInterval <= 0 {
		return ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.lastRequest.IsZero() {
		if wait := c.minInterval - c.now().Sub(c.lastRequest); wait > 0 {
			if err := c.sleep(ctx, wait); err != nil {
				return err
			}
		}
	}
	c.lastRequest = c.now()
	return nil
}

func (c *Client) backoff(attempt int) time.Duration {
	delay := c.retryBase
	for i := 0; i < attempt; i++ {
		delay *= 2
		if delay >= maxBackoff {
			return maxBackoff
		}
	}
	if delay > maxBackoff {
		return maxBackoff
	}
	return delay
}

func (c *Client) retryAfter(header http.Header, attempt int) time.Duration {
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value != "" {
		if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
			delay := time.Duration(seconds) * time.Second
			if delay > maxRetryAfter {
				delay = maxRetryAfter
			}
			return delay
		}
		if when, err := http.ParseTime(value); err == nil {
			delay := when.Sub(c.now())
			if delay < 0 {
				delay = 0
			}
			if delay > maxRetryAfter {
				delay = maxRetryAfter
			}
			return delay
		}
	}
	return c.backoff(attempt)
}

// String implements fmt.Stringer without exposing credentials.
func (c *Client) String() string {
	if c == nil {
		return "screenscraper.Client(nil)"
	}
	return fmt.Sprintf("screenscraper.Client{configured:%t, base:%s}", c.Configured(), c.baseURL.String())
}

// GoString implements fmt.GoStringer without exposing credentials.
func (c *Client) GoString() string {
	return c.String()
}

// String implements fmt.Stringer without exposing credentials.
func (cfg Config) String() string {
	return fmt.Sprintf("screenscraper.Config{base:%s, configured:%t}", cfg.BaseURL, cfg.DevID != "" && cfg.DevPassword != "")
}

// GoString implements fmt.GoStringer without exposing credentials.
func (cfg Config) GoString() string {
	return cfg.String()
}
