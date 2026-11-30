package approval

import (
	"sort"
	"unicode/utf8"
)

// validDecision checks a decision from the API: allow with no message, or
// deny with an optional message of valid UTF-8 and at most MaxMessage code
// points.
func validDecision(outcome Outcome, message string) error {
	switch outcome {
	case OutcomeAllow:
		if message != "" {
			return ErrInvalid
		}
	case OutcomeDeny:
		if !utf8.ValidString(message) || utf8.RuneCountInString(message) > MaxMessage {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// sortRequests orders requests by arrival, then id.
func sortRequests(rs []Request) {
	sort.Slice(rs, func(i, j int) bool {
		if !rs[i].Arrived.Equal(rs[j].Arrived) {
			return rs[i].Arrived.Before(rs[j].Arrived)
		}
		return rs[i].ID < rs[j].ID
	})
}
