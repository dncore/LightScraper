package metadata

import "testing"

func TestMatchExactTitleAndAmbiguity(t *testing.T) {
	query := Query{SystemID: "nes", FileName: "Super Mario Bros. (USA) (Rev 1).nes"}
	exact := Candidate{ProviderID: "mock", GameID: "1", SystemID: "nes", Title: "Super Mario Bros.", Regions: []string{"usa"}}

	result := Match(query, []Candidate{exact})
	if result.Status != MatchAuto || result.Reason != ReasonExactTitle {
		t.Fatalf("status=%s reason=%s score=%v", result.Status, result.Reason, result.Score)
	}
	if result.Score != 1.0 {
		t.Fatalf("score=%v want 1", result.Score)
	}
	if result.Best == nil || result.Best.Candidate.GameID != "1" {
		t.Fatalf("best=%+v", result.Best)
	}

	// A second candidate with the same title makes the decision ambiguous
	// even though the score is perfect.
	sameTitle := Candidate{ProviderID: "mock", GameID: "2", SystemID: "nes", Title: "Super Mario Bros", Regions: []string{"usa"}}
	result = Match(query, []Candidate{exact, sameTitle})
	if result.Status != MatchAmbiguous || result.Reason != ReasonAmbiguousScores {
		t.Fatalf("status=%s reason=%s score=%v", result.Status, result.Reason, result.Score)
	}
	if len(result.Alternatives) != 1 {
		t.Fatalf("alternatives=%d want 1", len(result.Alternatives))
	}
}

func TestMatchAliasAndAltTitle(t *testing.T) {
	query := Query{SystemID: "nes", FileName: "Mega Man (USA).nes"}
	candidate := Candidate{
		ProviderID: "mock", GameID: "10", SystemID: "nes", Title: "Rockman",
		AltTitles: []string{"Mega Man"}, Regions: []string{"usa"},
	}
	result := Match(query, []Candidate{candidate})
	if result.Status != MatchAuto {
		t.Fatalf("status=%s score=%v", result.Status, result.Score)
	}
	if result.Best.Candidate.MatchedTitle != "Mega Man" || !result.Best.Candidate.MatchedByAlias {
		t.Fatalf("matched title=%q alias=%v", result.Best.Candidate.MatchedTitle, result.Best.Candidate.MatchedByAlias)
	}
}

func TestMatchCloseTitleNeedsReview(t *testing.T) {
	query := Query{SystemID: "nes", FileName: "Super Mario Bros 2 (USA).nes"}
	candidates := []Candidate{
		{ProviderID: "mock", GameID: "a", SystemID: "nes", Title: "Super Mario Bros 3", Regions: []string{"usa"}},
	}
	result := Match(query, candidates)
	if result.Status != MatchAmbiguous || result.Reason != ReasonCloseTitle {
		t.Fatalf("status=%s reason=%s score=%v", result.Status, result.Reason, result.Score)
	}
	if result.Score <= 0.6 || result.Score >= 0.9 {
		t.Fatalf("expected review-band score, got %v", result.Score)
	}
}

func TestMatchSystemMismatchLowersScore(t *testing.T) {
	query := Query{SystemID: "nes", FileName: "Metroid (USA).nes"}
	candidate := Candidate{ProviderID: "mock", GameID: "m", SystemID: "snes", Title: "Metroid", Regions: []string{"usa"}}
	result := Match(query, []Candidate{candidate})
	if result.Status != MatchAmbiguous {
		t.Fatalf("status=%s score=%v want ambiguous", result.Status, result.Score)
	}
	if result.Score >= AutoThreshold {
		t.Fatalf("system mismatch score too high: %v", result.Score)
	}
}

func TestMatchRegionTieBreak(t *testing.T) {
	query := Query{SystemID: "nes", FileName: "Metroid (Japan).nes"}
	japan := Candidate{ProviderID: "mock", GameID: "jp", SystemID: "nes", Title: "Metroid", Regions: []string{"japan"}}
	usa := Candidate{ProviderID: "mock", GameID: "us", SystemID: "nes", Title: "Metroid", Regions: []string{"usa"}}
	result := Match(query, []Candidate{usa, japan})
	if result.Status != MatchAuto || result.Best.Candidate.GameID != "jp" {
		t.Fatalf("status=%s best=%v", result.Status, result.Best.Candidate.GameID)
	}
	if result.Score != 1.0 {
		t.Fatalf("japan score=%v want 1.0", result.Score)
	}
	// The usa candidate got a -0.05 penalty, so the gap is 0.05 and qualifies
	// as an automatic win.
	if got := result.Alternatives[0].Score; got != 0.95 {
		t.Fatalf("usa score=%v want 0.95", got)
	}
}

func TestMatchNoCandidatesAndBelowThreshold(t *testing.T) {
	if result := Match(Query{FileName: "Anything.zip"}, nil); result.Status != MatchNone || result.Reason != ReasonNoCandidates {
		t.Fatalf("empty: %+v", result)
	}
	result := Match(Query{SystemID: "nes", FileName: "Completely Different Game.nes"}, []Candidate{
		{ProviderID: "mock", GameID: "x", SystemID: "nes", Title: "Zelda"},
	})
	if result.Status != MatchNone || result.Reason != ReasonBelowThreshold {
		t.Fatalf("unrelated: %+v", result)
	}
}

func TestMatchDeterministicOrderAndNoInputMutation(t *testing.T) {
	query := Query{SystemID: "nes", FileName: "Alpha.nes"}
	input := []Candidate{
		{ProviderID: "b", GameID: "2", SystemID: "nes", Title: "Alpha", MatchScore: 99},
		{ProviderID: "a", GameID: "1", SystemID: "nes", Title: "Alpha"},
	}
	first := Match(query, input)
	second := Match(query, input)
	if first.Score != second.Score || first.Best.Candidate.GameID != "1" || second.Best.Candidate.GameID != "1" {
		t.Fatalf("not deterministic: %+v vs %+v", first, second)
	}
	if input[0].MatchScore != 99 {
		t.Fatalf("input candidate was mutated")
	}
	if len(first.Alternatives) != 1 || first.Alternatives[0].Candidate.GameID != "2" {
		t.Fatalf("unexpected alternatives: %+v", first.Alternatives)
	}
}
