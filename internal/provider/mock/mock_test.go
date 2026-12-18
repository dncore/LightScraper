package mock

import (
	"context"
	"errors"
	"testing"

	"github.com/dncore/lightscraper/internal/library/metadata"
	"github.com/dncore/lightscraper/internal/provider"
)

func catalog() []Game {
	return []Game{
		{
			Candidate: metadata.Candidate{GameID: "1", SystemID: "nes", Title: "DemoQuest", AltTitles: []string{"Demo Quest"}, Regions: []string{"usa"}},
			Metadata:  metadata.Metadata{Name: "DemoQuest", Description: "A demo adventure.", Media: map[metadata.MediaType]string{metadata.MediaImage: "https://cdn.example.invalid/mq.png"}},
		},
		{
			Candidate: metadata.Candidate{GameID: "2", SystemID: "snes", Title: "DemoQuest II"},
			Metadata:  metadata.Metadata{Name: "DemoQuest II"},
		},
		{
			Candidate: metadata.Candidate{GameID: "3", SystemID: "nes", Title: "Star Pilot"},
			Metadata:  metadata.Metadata{Name: "Star Pilot"},
		},
	}
}

func TestMockSearchAndFetch(t *testing.T) {
	p := New("mock", "Mock", catalog())
	if info := p.Info(); info.ID != "mock" || !info.Configured || info.RequiresCredentials {
		t.Fatalf("unexpected info: %+v", info)
	}
	ctx := context.Background()
	results, err := p.Search(ctx, metadata.Query{SystemID: "nes", FileName: "DemoQuest (USA).nes"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].GameID != "1" {
		t.Fatalf("results=%+v", results)
	}
	// Alias matching.
	results, err = p.Search(ctx, metadata.Query{SystemID: "nes", FileName: "Demo Quest (Europe).nes"})
	if err != nil || len(results) != 1 {
		t.Fatalf("alias search results=%v err=%v", results, err)
	}
	// System filter.
	results, err = p.Search(ctx, metadata.Query{SystemID: "snes", FileName: "DemoQuest.zip"})
	if err != nil || len(results) != 1 || results[0].GameID != "2" {
		t.Fatalf("system search results=%v err=%v", results, err)
	}
	// No match.
	results, err = p.Search(ctx, metadata.Query{SystemID: "nes", FileName: "Nothing Like This.nes"})
	if err != nil || len(results) != 0 {
		t.Fatalf("expected no results, got %v err=%v", results, err)
	}
	if _, err := p.Search(ctx, metadata.Query{FileName: "   "}); err != nil {
		t.Fatalf("empty search should return no results without error: %v", err)
	}
}

func TestMockFetchReturnsCloneAndErrors(t *testing.T) {
	p := New("mock", "Mock", catalog())
	meta, err := p.Fetch(context.Background(), metadata.Candidate{GameID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Name != "DemoQuest" || meta.ProviderID != "mock" || meta.ProviderGameID != "1" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	meta.Media[metadata.MediaImage] = "changed"
	again, _ := p.Fetch(context.Background(), metadata.Candidate{GameID: "1"})
	if again.Media[metadata.MediaImage] == "changed" {
		t.Fatal("Fetch must return a deep copy")
	}
	if _, err := p.Fetch(context.Background(), metadata.Candidate{GameID: "missing"}); !errors.Is(err, provider.ErrNotFound) {
		t.Fatalf("err=%v want ErrNotFound", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Search(cancelled, metadata.Query{FileName: "DemoQuest"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("search cancel err=%v", err)
	}
	if _, err := p.Fetch(cancelled, metadata.Candidate{GameID: "1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("fetch cancel err=%v", err)
	}
}

func TestMockStats(t *testing.T) {
	p, stats := NewWithStats("mock", "Mock", catalog())
	ctx := context.Background()
	_, _ = p.Search(ctx, metadata.Query{FileName: "DemoQuest"})
	_, _ = p.Fetch(ctx, metadata.Candidate{GameID: "1"})
	if stats.Search != 1 || stats.Fetch != 1 {
		t.Fatalf("stats=%+v", stats)
	}
}
