package provider

import (
	"context"
	"errors"
	"testing"

	"github.com/dncore/lightscraper/internal/library/metadata"
)

type stubProvider struct {
	info providerInfo
}

type providerInfo struct {
	id, name string
	config   bool
}

func (s stubProvider) Info() Info {
	return Info{ID: s.info.id, Name: s.info.name, Configured: s.info.config}
}
func (s stubProvider) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	return nil, nil
}
func (s stubProvider) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	return metadata.Metadata{}, nil
}

func TestRegistryListGetDefault(t *testing.T) {
	unconfigured := stubProvider{info: providerInfo{id: "a", name: "A", config: false}}
	configured := stubProvider{info: providerInfo{id: "b", name: "B", config: true}}
	registry := NewRegistry(nil, unconfigured, configured)
	list := registry.List()
	if len(list) != 2 || list[0].ID != "a" || list[1].ID != "b" {
		t.Fatalf("unexpected list: %+v", list)
	}
	if _, ok := registry.Get("missing"); ok {
		t.Fatal("missing provider must not resolve")
	}
	if p, ok := registry.Get("b"); !ok || p.Info().Name != "B" {
		t.Fatal("provider b not found")
	}
	def, ok := registry.Default()
	if !ok || def.Info().ID != "b" {
		t.Fatalf("default=%v ok=%v", def, ok)
	}
	empty := NewRegistry(unconfigured)
	if _, ok := empty.Default(); ok {
		t.Fatal("no configured provider expected")
	}
}

func TestProviderErrorsAreDistinct(t *testing.T) {
	errs := []error{ErrNotConfigured, ErrInvalidRequest, ErrAuth, ErrBlocked, ErrNotFound, ErrRateLimited, ErrQuotaExceeded, ErrUpstream, ErrInvalidResponse}
	for i, first := range errs {
		for j, second := range errs {
			if i != j && errors.Is(first, second) {
				t.Fatalf("errors %v and %v must be distinct", first, second)
			}
		}
	}
}
