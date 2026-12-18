package metadata

import (
	"math"
	"sort"
	"strings"
)

const (
	// AutoThreshold is the minimum score for an automatic match decision.
	AutoThreshold = 0.90
	// ReviewThreshold is the minimum score for keeping a candidate for review.
	ReviewThreshold = 0.60
	// AmbiguityGap is the minimum score lead the best candidate must have over
	// the runner-up for an automatic decision.
	AmbiguityGap    = 0.05
	maxAlternatives = 5
)

// Match scores candidates against a query deterministically. The input slice
// is never modified.
func Match(query Query, candidates []Candidate) MatchResult {
	parsed := ParseROMName(query.FileName)
	queryTitle := parsed.Normalized
	if parsed.Title != "" {
		queryTitle = NormalizeTitle(parsed.Title)
	}
	if len(candidates) == 0 {
		return MatchResult{Status: MatchNone, Reason: ReasonNoCandidates}
	}

	scored := make([]ScoredCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		score, matchedTitle, alias := scoreCandidate(query, parsed, queryTitle, candidate)
		copied := candidate
		copied.MatchScore = score
		copied.MatchedTitle = matchedTitle
		copied.MatchedByAlias = alias
		scored = append(scored, ScoredCandidate{Candidate: copied, Score: score})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		if scored[i].Candidate.GameID != scored[j].Candidate.GameID {
			return scored[i].Candidate.GameID < scored[j].Candidate.GameID
		}
		return scored[i].Candidate.ProviderID < scored[j].Candidate.ProviderID
	})

	best := scored[0]
	result := MatchResult{Best: &best, Score: best.Score}
	runnerUp := -1.0
	if len(scored) > 1 {
		runnerUp = scored[1].Score
	}
	limit := len(scored)
	if limit > maxAlternatives+1 {
		limit = maxAlternatives + 1
	}
	if limit > 1 {
		for _, alternative := range scored[1:limit] {
			if alternative.Score >= ReviewThreshold {
				result.Alternatives = append(result.Alternatives, alternative)
			}
		}
	}

	switch {
	case best.Score < ReviewThreshold:
		result.Status = MatchNone
		result.Reason = ReasonBelowThreshold
	case best.Score >= AutoThreshold && (runnerUp < 0 || best.Score-runnerUp >= AmbiguityGap-1e-9):
		result.Status = MatchAuto
		if best.Candidate.MatchedTitle != "" && NormalizeTitle(best.Candidate.MatchedTitle) == queryTitle {
			result.Reason = ReasonExactTitle
		} else {
			result.Reason = ReasonCloseTitle
		}
	case best.Score >= AutoThreshold:
		result.Status = MatchAmbiguous
		result.Reason = ReasonAmbiguousScores
	default:
		result.Status = MatchAmbiguous
		result.Reason = ReasonCloseTitle
	}
	return result
}

func scoreCandidate(query Query, parsed ParsedName, queryTitle string, candidate Candidate) (float64, string, bool) {
	score, matchedTitle := titleScore(queryTitle, candidate.Title)
	matchedAlias := false
	for _, alias := range candidate.AltTitles {
		aliasScore, _ := titleScore(queryTitle, alias)
		if aliasScore > score {
			score = aliasScore
			matchedTitle = alias
			matchedAlias = true
		}
	}

	// Region agreement is a small, explainable tie-breaker.
	if len(parsed.Regions) > 0 && len(candidate.Regions) > 0 {
		if regionsOverlap(parsed.Regions, candidate.Regions) {
			score += 0.05
		} else {
			score -= 0.05
		}
	}

	// A candidate from a different platform must not win by title alone.
	if query.SystemID != "" && candidate.SystemID != "" && !strings.EqualFold(query.SystemID, candidate.SystemID) {
		score -= 0.35
	}
	if score < 0 {
		score = 0
	}
	if score > 1 {
		score = 1
	}
	score = math.Round(score*10000) / 10000
	return score, matchedTitle, matchedAlias
}

func titleScore(queryNormalized, candidateTitle string) (float64, string) {
	candidateNormalized := NormalizeTitle(candidateTitle)
	if candidateNormalized == "" {
		return 0, candidateTitle
	}
	if queryNormalized == candidateNormalized {
		return 1, candidateTitle
	}
	queryTokens := strings.Fields(queryNormalized)
	candTokens := strings.Fields(candidateNormalized)
	if len(queryTokens) == 0 || len(candTokens) == 0 {
		return 0, candidateTitle
	}

	lev := levenshteinSimilarity([]rune(queryNormalized), []rune(candidateNormalized))
	jaccard := tokenJaccard(queryTokens, candTokens)
	score := 0.6*lev + 0.4*jaccard

	if subsetTokens(queryTokens, candTokens) || subsetTokens(candTokens, queryTokens) {
		small, large := len(queryTokens), len(candTokens)
		if small > large {
			small, large = large, small
		}
		containment := 0.78 + 0.12*(float64(small)/float64(large))
		if containment > score {
			score = containment
		}
	}
	if score > 1 {
		score = 1
	}
	return score, candidateTitle
}

func levenshteinSimilarity(left, right []rune) float64 {
	if len(left) == 0 && len(right) == 0 {
		return 1
	}
	maximum := len(left)
	if len(right) > maximum {
		maximum = len(right)
	}
	distance := levenshteinDistance(left, right)
	return 1 - float64(distance)/float64(maximum)
}

func levenshteinDistance(left, right []rune) int {
	if len(left) == 0 {
		return len(right)
	}
	if len(right) == 0 {
		return len(left)
	}
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(left); i++ {
		current[0] = i
		for j := 1; j <= len(right); j++ {
			cost := 1
			if left[i-1] == right[j-1] {
				cost = 0
			}
			deletion := previous[j] + 1
			insertion := current[j-1] + 1
			substitution := previous[j-1] + cost
			best := deletion
			if insertion < best {
				best = insertion
			}
			if substitution < best {
				best = substitution
			}
			current[j] = best
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}

func tokenJaccard(left, right []string) float64 {
	leftSet := make(map[string]bool, len(left))
	for _, token := range left {
		leftSet[token] = true
	}
	rightSet := make(map[string]bool, len(right))
	for _, token := range right {
		rightSet[token] = true
	}
	intersection := 0
	for token := range leftSet {
		if rightSet[token] {
			intersection++
		}
	}
	union := len(leftSet) + len(rightSet) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

func subsetTokens(small, large []string) bool {
	if len(small) == 0 || len(small) > len(large) {
		return false
	}
	largeSet := make(map[string]bool, len(large))
	for _, token := range large {
		largeSet[token] = true
	}
	for _, token := range small {
		if !largeSet[token] {
			return false
		}
	}
	return true
}

func regionsOverlap(left, right []string) bool {
	leftSet := make(map[string]bool, len(left))
	for _, region := range left {
		leftSet[strings.ToLower(region)] = true
	}
	for _, region := range right {
		if leftSet[strings.ToLower(region)] {
			return true
		}
	}
	return false
}
