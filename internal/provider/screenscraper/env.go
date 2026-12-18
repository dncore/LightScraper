package screenscraper

import "strings"

// Environment variable names accepted by LightScraper for ScreenScraper
// credentials. Values are read at runtime only and are never persisted.
const (
	EnvDevID       = "LIGHTSCRAPER_SCREENSCRAPER_DEV_ID"
	EnvDevPassword = "LIGHTSCRAPER_SCREENSCRAPER_DEV_PASSWORD"
	EnvSoftName    = "LIGHTSCRAPER_SCREENSCRAPER_SOFTNAME"
	EnvUser        = "LIGHTSCRAPER_SCREENSCRAPER_USER"
	EnvPassword    = "LIGHTSCRAPER_SCREENSCRAPER_PASSWORD"
	EnvBaseURL     = "LIGHTSCRAPER_SCREENSCRAPER_BASE_URL"
)

// ConfigFromEnv builds a Config from environment variables using getenv
// (typically os.Getenv). Whitespace around values is trimmed except for
// passwords, which are preserved verbatim.
func ConfigFromEnv(getenv func(string) string) Config {
	if getenv == nil {
		return Config{}
	}
	return Config{
		BaseURL:     strings.TrimSpace(getenv(EnvBaseURL)),
		DevID:       strings.TrimSpace(getenv(EnvDevID)),
		DevPassword: getenv(EnvDevPassword),
		SoftName:    strings.TrimSpace(getenv(EnvSoftName)),
		User:        strings.TrimSpace(getenv(EnvUser)),
		Password:    getenv(EnvPassword),
	}
}
