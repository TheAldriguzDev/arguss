package detection

import (
	"sort"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Limits of the account graph exploration.
const (
	// Account-to-account hops from the current account: 1 = direct links
	// only, 2 = also accounts linked through one intermediate account.
	MaxCorrelationDepth = 2
	// Linked accounts (direct and indirect) after which the exploration stops
	// adding indirect accounts. Direct accounts are always all reported.
	MaxLinkedAccounts = 100
	// Identifiers (device cookie or local storage IDs) looked up beyond those
	// of the current observation, over the whole exploration.
	MaxIdentifierLookups = 100
	// Database queries added by the exploration. Each level beyond the direct
	// one costs exactly two batch queries (observations of the frontier
	// accounts, then observations matching their identifiers).
	MaxGraphQueries = 2 * (MaxCorrelationDepth - 1)
)

// Reasons why an exploration stopped before reaching MaxCorrelationDepth.
const (
	TruncatedByLinkedAccounts    = "max_linked_accounts"
	TruncatedByIdentifierLookups = "max_identifier_lookups"
	TruncatedByQueries           = "max_graph_queries"
)

// GraphLookup retrieves the historical observations needed to expand the
// account graph. The application layer implements it with the database, so
// the engine stays independent of it.
type GraphLookup struct {
	// ObservationsByAccounts returns every observation of the given accounts.
	ObservationsByAccounts func(accountIDs []uuid.UUID) ([]models.Observation, error)
	// ObservationsByIdentifiers returns every observation whose device cookie
	// ID or local storage ID is one of the given ones.
	ObservationsByIdentifiers func(deviceCookieIDs, localStorageIDs []uuid.UUID) ([]models.Observation, error)
}

// Exploration describes the cost and completeness of a graph exploration.
// When Truncated is set, the linked accounts are not exhaustive.
type Exploration struct {
	Queries           int    `json:"queries"`
	IdentifierLookups int    `json:"identifierLookups"`
	Truncated         bool   `json:"truncated"`
	TruncatedBy       string `json:"truncatedBy,omitempty"`
}

// limits bounds an exploration; tests use smaller ones.
type limits struct {
	depth, accounts, identifiers, queries int
}

var defaultLimits = limits{MaxCorrelationDepth, MaxLinkedAccounts, MaxIdentifierLookups, MaxGraphQueries}

// identifier is a browser identifier with its kind, so equal cookie and local
// storage UUIDs are never confused.
type identifier struct {
	signal Signal
	id     uuid.UUID
}

// explorer holds the state of one bounded breadth-first exploration.
type explorer struct {
	lookup   GraphLookup
	limits   limits
	stats    Exploration
	accounts map[uuid.UUID]LinkedAccount // visited accounts (zero value for the current one)
	seen     map[identifier]bool         // identifiers already looked up
	linked   []LinkedAccount
}

// ExploreLinkedAccounts returns the direct and indirect linked accounts of the
// current observation. history holds the observations matching its
// identifiers (as for FindLinkedAccounts): they give the direct accounts,
// unchanged. Each following level, up to MaxCorrelationDepth, links the
// accounts sharing an identifier with an account of the previous level.
// Every account appears once, at its shortest depth, with one deterministic
// path. The result is sorted by depth, then account ID, and never nil.
func ExploreLinkedAccounts(current models.Observation, history []models.Observation, lookup GraphLookup) ([]LinkedAccount, Exploration, error) {
	return explore(current, history, lookup, defaultLimits)
}

// explore runs ExploreLinkedAccounts with the given limits.
func explore(current models.Observation, history []models.Observation, lookup GraphLookup, lim limits) ([]LinkedAccount, Exploration, error) {
	e := newExplorer(current, lookup, lim)
	frontier := e.add(FindLinkedAccounts(current, history))

	for depth := 2; depth <= lim.depth && len(frontier) > 0 && e.canExpand(); depth++ {
		next, err := e.expand(frontier, depth)
		if err != nil {
			return nil, e.stats, err
		}
		frontier = next
	}

	return e.linked, e.stats, nil
}

// newExplorer marks the current account and identifiers as visited.
func newExplorer(current models.Observation, lookup GraphLookup, lim limits) *explorer {
	e := &explorer{
		lookup:   lookup,
		limits:   lim,
		accounts: map[uuid.UUID]LinkedAccount{current.AccountID: {}},
		seen:     map[identifier]bool{},
		linked:   []LinkedAccount{},
	}
	for _, id := range identifiersOf(current) {
		e.seen[id] = true
	}
	return e
}

// add records new linked accounts and returns them as the next frontier.
func (e *explorer) add(accounts []LinkedAccount) []LinkedAccount {
	for _, account := range accounts {
		e.linked = append(e.linked, account)
		e.accounts[account.AccountID] = account
	}
	return accounts
}

// canExpand reports whether another level fits the account and query
// limits, recording the truncation otherwise.
func (e *explorer) canExpand() bool {
	if len(e.linked) >= e.limits.accounts {
		e.truncate(TruncatedByLinkedAccounts)
		return false
	}
	if e.stats.Queries+2 > e.limits.queries {
		e.truncate(TruncatedByQueries)
		return false
	}
	return true
}

// truncate records that the result is not exhaustive (first reason wins).
func (e *explorer) truncate(reason string) {
	if !e.stats.Truncated {
		e.stats.Truncated, e.stats.TruncatedBy = true, reason
	}
}

// expand links the unvisited accounts sharing a new identifier with the
// frontier accounts, at the given depth, and returns them.
func (e *explorer) expand(frontier []LinkedAccount, depth int) ([]LinkedAccount, error) {
	e.stats.Queries++
	observations, err := e.lookup.ObservationsByAccounts(LinkedAccountIDs(frontier))
	if err != nil {
		return nil, err
	}

	owners := e.newIdentifiers(observations)
	if len(owners) == 0 {
		return []LinkedAccount{}, nil
	}

	e.stats.Queries++
	e.stats.IdentifierLookups += len(owners)
	matches, err := e.lookup.ObservationsByIdentifiers(splitIdentifiers(owners))
	if err != nil {
		return nil, err
	}

	return e.add(e.link(matches, owners, depth)), nil
}

// newIdentifiers returns the identifiers of the frontier observations not
// looked up yet, each with the frontier accounts that used it. They are
// taken in a fixed order up to the identifier limit and marked as seen.
func (e *explorer) newIdentifiers(observations []models.Observation) map[identifier][]uuid.UUID {
	owners := map[identifier]map[uuid.UUID]bool{}
	for _, o := range observations {
		for _, id := range identifiersOf(o) {
			if e.seen[id] {
				continue
			}
			if owners[id] == nil {
				owners[id] = map[uuid.UUID]bool{}
			}
			owners[id][o.AccountID] = true
		}
	}

	keys := sortedIdentifiers(owners)
	if budget := e.limits.identifiers - e.stats.IdentifierLookups; len(keys) > budget {
		keys = keys[:max(budget, 0)]
		e.truncate(TruncatedByIdentifierLookups)
	}

	selected := map[identifier][]uuid.UUID{}
	for _, id := range keys {
		e.seen[id] = true
		selected[id] = sortedIDs(owners[id])
	}
	return selected
}

// link builds one indirect linked account per unvisited account sharing a
// looked-up identifier, sorted by account ID, up to the account limit.
// Among the frontier accounts sharing identifiers with it, the one with the
// smallest ID is its parent, so the path is shortest and deterministic.
func (e *explorer) link(matches []models.Observation, owners map[identifier][]uuid.UUID, depth int) []LinkedAccount {
	edges := map[uuid.UUID]map[uuid.UUID]map[Signal]bool{} // account -> parent -> signals
	for _, o := range matches {
		if _, visited := e.accounts[o.AccountID]; visited {
			continue
		}
		for _, id := range identifiersOf(o) {
			for _, parent := range owners[id] {
				addEdge(edges, o.AccountID, parent, id.signal)
			}
		}
	}

	linked := []LinkedAccount{}
	for _, accountID := range sortedIDs(edges) {
		if len(e.linked)+len(linked) >= e.limits.accounts {
			e.truncate(TruncatedByLinkedAccounts)
			break
		}
		parentID := sortedIDs(edges[accountID])[0]
		signals := edges[accountID][parentID]
		step := PathStep{parentID, accountID, orderedSignals(signals[SignalDeviceCookieID], signals[SignalLocalStorageID])}
		linked = append(linked, indirectAccount(e.accounts[parentID], step, depth))
	}
	return linked
}

// indirectAccount extends the parent's path with one step to a new account.
// It shares no identifier with the current account, so it has no matching
// signals of its own.
func indirectAccount(parent LinkedAccount, step PathStep, depth int) LinkedAccount {
	return LinkedAccount{
		AccountID:       step.ToAccountID,
		CorrelationType: CorrelationIndirect,
		Depth:           depth,
		MatchingSignals: []Signal{},
		Path:            append(append([]uuid.UUID{}, parent.Path...), step.ToAccountID),
		PathEvidence:    append(pathEvidence(parent), step),
	}
}

// pathEvidence returns a copy of the evidence of each step of the account's
// path. A direct account's single step is supported by its matching signals.
func pathEvidence(account LinkedAccount) []PathStep {
	if account.CorrelationType == CorrelationIndirect {
		return append([]PathStep{}, account.PathEvidence...)
	}
	return []PathStep{{account.Path[0], account.AccountID, account.MatchingSignals}}
}

// identifiersOf returns the present, non-nil identifiers of an observation.
// Missing identifiers are never evidence of a link.
func identifiersOf(o models.Observation) []identifier {
	ids := []identifier{}
	if o.DeviceCookieID != nil && *o.DeviceCookieID != uuid.Nil {
		ids = append(ids, identifier{SignalDeviceCookieID, *o.DeviceCookieID})
	}
	if o.LocalStorageID != nil && *o.LocalStorageID != uuid.Nil {
		ids = append(ids, identifier{SignalLocalStorageID, *o.LocalStorageID})
	}
	return ids
}

// splitIdentifiers separates the looked-up identifiers by kind, sorted.
func splitIdentifiers(owners map[identifier][]uuid.UUID) (devices, locals []uuid.UUID) {
	devices, locals = []uuid.UUID{}, []uuid.UUID{}
	for _, id := range sortedIdentifiers(owners) {
		if id.signal == SignalDeviceCookieID {
			devices = append(devices, id.id)
		} else {
			locals = append(locals, id.id)
		}
	}
	return devices, locals
}

// addEdge records that account and parent share an identifier of a kind.
func addEdge(edges map[uuid.UUID]map[uuid.UUID]map[Signal]bool, account, parent uuid.UUID, signal Signal) {
	if edges[account] == nil {
		edges[account] = map[uuid.UUID]map[Signal]bool{}
	}
	if edges[account][parent] == nil {
		edges[account][parent] = map[Signal]bool{}
	}
	edges[account][parent][signal] = true
}

// sortedIdentifiers returns the keys sorted by kind (cookie first), then ID.
func sortedIdentifiers[V any](set map[identifier]V) []identifier {
	keys := make([]identifier, 0, len(set))
	for id := range set {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].signal != keys[j].signal {
			return keys[i].signal < keys[j].signal
		}
		return keys[i].id.String() < keys[j].id.String()
	})
	return keys
}

// sortedIDs returns the keys sorted by their string form.
func sortedIDs[V any](set map[uuid.UUID]V) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}
