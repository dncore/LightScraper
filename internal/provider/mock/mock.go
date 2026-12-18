// Package mock provides an in-memory metadata provider for tests and offline
// development. Its catalog is supplied explicitly by the caller; it never
// fabricates metadata for unknown games.
package mock

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/provider"
)

// Game is one mock catalog entry: the search candidate plus its full metadata.
type Game struct {
	Candidate metadata.Candidate
	Metadata  metadata.Metadata
}

// Provider is a deterministic in-memory provider.
type Provider struct {
	id    string
	name  string
	games map[string]Game
}

// New creates a mock provider. Candidate.ProviderID is forced to id.
func New(id, name string, games []Game) *Provider {
	if id == "" {
		id = "mock"
	}
	if name == "" {
		name = "Mock Provider"
	}
	catalog := make(map[string]Game, len(games))
	for _, game := range games {
		if game.Candidate.GameID == "" {
			continue
		}
		game.Candidate.ProviderID = id
		if game.Metadata.ProviderGameID == "" {
			game.Metadata.ProviderGameID = game.Candidate.GameID
		}
		game.Metadata.ProviderID = id
		catalog[game.Candidate.GameID] = game
	}
	return &Provider{id: id, name: name, games: catalog}
}

// Info implements provider.Provider.
func (p *Provider) Info() provider.Info {
	return provider.Info{
		ID:                  p.id,
		Name:                p.name,
		Configured:          true,
		RequiresCredentials: false,
		Message:             "In-memory catalog (offline).",
	}
}

// Search implements provider.Provider by matching normalized title substrings
// or shared significant tokens.
func (p *Provider) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parsed := metadata.ParseROMName(query.FileName)
	want := metadata.NormalizeTitle(parsed.Title)
	if want == "" {
		return nil, nil
	}
	wantTokens := strings.Fields(want)

	var results []metadata.Candidate
	for _, game := range p.games {
		candidate := game.Candidate
		if candidate.SystemID == "" {
			candidate.SystemID = query.SystemID
		}
		if query.SystemID != "" && candidate.SystemID != "" && !strings.EqualFold(candidate.SystemID, query.SystemID) {
			continue
		}
		if mockTitleMatches(want, wantTokens, candidate) {
			results = append(results, candidate)
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].GameID < results[j].GameID })
	return results, nil
}

func mockTitleMatches(want string, wantTokens []string, candidate metadata.Candidate) bool {
	titles := append([]string{candidate.Title}, candidate.AltTitles...)
	for _, title := range titles {
		normalized := metadata.NormalizeTitle(title)
		if normalized == "" {
			continue
		}
		if normalized == want || strings.Contains(normalized, want) || strings.Contains(want, normalized) {
			return true
		}
		candidateTokens := strings.Fields(normalized)
		for _, token := range wantTokens {
			if len(token) >= 3 && contains(candidateTokens, token) {
				return true
			}
		}
	}
	return false
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// Fetch implements provider.Provider.
func (p *Provider) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	if err := ctx.Err(); err != nil {
		return metadata.Metadata{}, err
	}
	game, ok := p.games[candidate.GameID]
	if !ok {
		return metadata.Metadata{}, provider.ErrNotFound
	}
	return game.Metadata.Clone(), nil
}

// CallStats counts Search and Fetch calls; useful for integration tests.
type CallStats struct {
	mu     sync.Mutex
	Search int
	Fetch  int
}

// ProviderWithStats wraps a mock provider and records call counts.
type ProviderWithStats struct {
	*Provider
	stats *CallStats
}

// NewWithStats returns a mock provider that increments stats on each call.
func NewWithStats(id, name string, games []Game) (*ProviderWithStats, *CallStats) {
	stats := &CallStats{}
	return &ProviderWithStats{Provider: New(id, name, games), stats: stats}, stats
}

// Search records the call and delegates.
func (p *ProviderWithStats) Search(ctx context.Context, query metadata.Query) ([]metadata.Candidate, error) {
	p.stats.mu.Lock()
	p.stats.Search++
	p.stats.mu.Unlock()
	return p.Provider.Search(ctx, query)
}

// Fetch records the call and delegates.
func (p *ProviderWithStats) Fetch(ctx context.Context, candidate metadata.Candidate) (metadata.Metadata, error) {
	p.stats.mu.Lock()
	p.stats.Fetch++
	p.stats.mu.Unlock()
	return p.Provider.Fetch(ctx, candidate)
}
