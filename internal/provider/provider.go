// Package provider defines the metadata provider boundary used by LightScraper.
// Providers are read-only: they never write to the library, and credentials
// are supplied by the caller at runtime (never persisted or logged).
package provider

import (
	"context"
	"errors"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

var (
	ErrNotConfigured   = errors.New("provider: not configured")
	ErrInvalidRequest  = errors.New("provider: invalid request")
	ErrAuth            = errors.New("provider: authentication failed")
	ErrBlocked         = errors.New("provider: client blocked or outdated")
	ErrNotFound        = errors.New("provider: game not found")
	ErrRateLimited     = errors.New("provider: rate limited")
	ErrQuotaExceeded   = errors.New("provider: daily quota exceeded")
	ErrUpstream        = errors.New("provider: upstream error")
	ErrInvalidResponse = errors.New("provider: invalid response")
)

// Info is a non-secret description of a provider for the UI.
type Info struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Configured          bool   `json:"configured"`
	RequiresCredentials bool   `json:"requiresCredentials"`
	Message             string `json:"message"`
}

// Provider is the read-only metadata provider contract.
type Provider interface {
	Info() Info
	Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error)
	Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error)
}

// Registry holds the configured providers available to the application.
type Registry struct {
	providers []Provider
}

// NewRegistry creates a registry. A nil provider is ignored.
func NewRegistry(providers ...Provider) *Registry {
	registry := &Registry{}
	for _, p := range providers {
		if p != nil {
			registry.providers = append(registry.providers, p)
		}
	}
	return registry
}

// List returns non-secret provider statuses in registration order.
func (r *Registry) List() []Info {
	result := make([]Info, 0, len(r.providers))
	for _, p := range r.providers {
		result = append(result, p.Info())
	}
	return result
}

// Get looks up a provider by ID.
func (r *Registry) Get(id string) (Provider, bool) {
	for _, p := range r.providers {
		if p.Info().ID == id {
			return p, true
		}
	}
	return nil, false
}

// Default returns the first configured provider.
func (r *Registry) Default() (Provider, bool) {
	for _, p := range r.providers {
		if p.Info().Configured {
			return p, true
		}
	}
	return nil, false
}
