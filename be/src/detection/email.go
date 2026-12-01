package detection

import (
	"sort"

	"argus_be/src/signals/email"

	"github.com/google/uuid"
)

// Email matching signals, reported after the browser ones, in this order.
const (
	SignalCanonicalEmail   Signal = email.SignalCanonicalEmail
	SignalEmailHandle      Signal = email.SignalHandle
	SignalEmailStem        Signal = email.SignalStem
	SignalEmailToken       Signal = email.SignalToken
	SignalEmailNumeric     Signal = email.SignalNumeric
	SignalHandleSimilarity Signal = email.SignalHandleSimilarity
	SignalStemSimilarity   Signal = email.SignalStemSimilarity
)

// MaxEmailCandidates bounds the weaker email candidates (handle, stem, token
// key or trigram matches) retrieved per redemption, most relevant first.
// Canonical email matches are never limited. Retrieval only: candidates are
// linked only if their email score reaches EmailCorrelationThreshold.
const MaxEmailCandidates = 50

// CorrelationEmail marks an account linked only by email evidence: it shares
// no browser identifier and is not in the account graph, so its depth is 0
// and its path is empty.
const CorrelationEmail CorrelationType = "email"

// EmailCandidate is an account retrieved as a possible email match, with
// the features of its email.
type EmailCandidate struct {
	AccountID uuid.UUID
	Features  email.Features
}

// EmailEvidence explains the email correlation between the current account
// and a linked one. Score is the strongest applicable email evidence, never
// a sum of the signals (they all derive from the same address).
type EmailEvidence struct {
	Signals          []Signal `json:"signals"`
	HandleSimilarity *float64 `json:"handleSimilarity,omitempty"`
	StemSimilarity   *float64 `json:"stemSimilarity,omitempty"`
	Score            int      `json:"score"`
	Explanation      string   `json:"explanation"`
}

// FindEmailLinkedAccounts compares the current account's email with each
// candidate and returns those whose email score reaches
// EmailCorrelationThreshold. Being a candidate is not a link: weaker
// evidence is dropped. The current account and repeated candidates are
// skipped. The result is sorted by account ID and never nil.
func FindEmailLinkedAccounts(currentID uuid.UUID, current email.Features, candidates []EmailCandidate) []LinkedAccount {
	linked := []LinkedAccount{}
	seen := map[uuid.UUID]bool{currentID: true}

	for _, candidate := range candidates {
		if seen[candidate.AccountID] {
			continue
		}
		seen[candidate.AccountID] = true

		evidence := newEmailEvidence(email.Compare(current, candidate.Features))
		if evidence.Score < EmailCorrelationThreshold {
			continue
		}
		linked = append(linked, LinkedAccount{
			AccountID:       candidate.AccountID,
			CorrelationType: CorrelationEmail,
			MatchingSignals: evidence.Signals,
			Path:            []uuid.UUID{},
			EmailEvidence:   &evidence,
		})
	}

	sort.Slice(linked, func(i, j int) bool {
		return linked[i].AccountID.String() < linked[j].AccountID.String()
	})
	return linked
}

// MergeLinkedAccounts combines the browser (direct and indirect) and email
// linked accounts so each account appears once. A browser account matched
// by email keeps its correlation type, depth, path and path evidence; the
// email signals are appended to its matching signals and the email evidence
// attached. Email-only accounts follow the browser ones, in their order.
func MergeLinkedAccounts(browser, byEmail []LinkedAccount) []LinkedAccount {
	emailAccounts := map[uuid.UUID]LinkedAccount{}
	for _, account := range byEmail {
		emailAccounts[account.AccountID] = account
	}

	merged := make([]LinkedAccount, 0, len(browser)+len(byEmail))
	for _, account := range browser {
		if match, ok := emailAccounts[account.AccountID]; ok {
			account.MatchingSignals = append(append([]Signal{}, account.MatchingSignals...), match.EmailEvidence.Signals...)
			account.EmailEvidence = match.EmailEvidence
			delete(emailAccounts, account.AccountID)
		}
		merged = append(merged, account)
	}
	for _, account := range byEmail {
		if _, ok := emailAccounts[account.AccountID]; ok {
			merged = append(merged, account)
			delete(emailAccounts, account.AccountID)
		}
	}
	return merged
}

// newEmailEvidence scores a comparison and explains its strongest evidence.
func newEmailEvidence(c email.Comparison) EmailEvidence {
	signals := make([]Signal, 0, len(c.Signals))
	for _, s := range c.Signals {
		signals = append(signals, Signal(s))
	}
	score, explanation := emailScore(c)
	return EmailEvidence{
		Signals:          signals,
		HandleSimilarity: c.HandleSimilarity,
		StemSimilarity:   c.StemSimilarity,
		Score:            score,
		Explanation:      explanation,
	}
}
