// Package redact removes credentials and other sensitive values from URLs,
// error messages and log fields. LightScraper never logs provider secrets, and
// every external error path should pass through these helpers before being
// surfaced or logged.
package redact

import (
	"net/url"
	"sort"
	"strings"
)

const (
	replacement    = "[REDACTED]"
	urlReplacement = "REDACTED"
)

// sensitiveQueryKeys contains query parameter names (lower-cased, matched by
// substring) whose values must never appear in logs or errors.
var sensitiveQueryKeys = []string{
	"password", "passwd", "pwd", "secret", "token", "apikey", "api_key",
	"devid", "devpassword", "ssid", "sspassword", "auth", "key",
}

// URL returns a copy of raw with userinfo and sensitive query parameters
// redacted. Unparseable input returns a fixed placeholder rather than echoing
// potentially sensitive text.
func URL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return replacement
	}
	if parsed.User != nil {
		parsed.User = url.User(urlReplacement)
	}
	query := parsed.Query()
	changed := false
	for key := range query {
		if isSensitiveKey(key) {
			query.Set(key, urlReplacement)
			changed = true
		}
	}
	if changed {
		parsed.RawQuery = query.Encode()
	}
	return parsed.String()
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, needle := range sensitiveQueryKeys {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// Text replaces every occurrence of each non-empty secret in text with the
// redaction marker. Longer secrets are replaced first so overlapping values
// cannot leave a fragment behind.
func Text(text string, secrets ...string) string {
	filtered := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if secret != "" {
			filtered = append(filtered, secret)
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		return len(filtered[i]) > len(filtered[j])
	})
	for _, secret := range filtered {
		text = strings.ReplaceAll(text, secret, replacement)
	}
	return text
}

// Error returns a redacted error string for logging. The error is never
// re-wrapped; callers that need a typed error should create their own sentinel
// message without embedding raw URLs or responses.
func Error(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	return Text(err.Error(), secrets...)
}
