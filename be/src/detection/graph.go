package detection

import (
	"slices"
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
	// adding indirect accounts. Depth-1 accounts (browser or canonical email)
	// are always all reported.
	MaxLinkedAccounts = 100
	// Identifiers (device cookie IDs, local storage IDs and canonical emails)
	// looked up beyond those of the current request, over the whole
	// exploration.
	MaxIdentifierLookups = 100
	// Database queries added by the exploration. Each level beyond the first
	// costs at most two batch queries per signal family: browser (observations
	// of the frontier accounts, then observations matching their identifiers)
	// and canonical email (canonical emails of the frontier accounts, then
	// accounts with those canonical emails).
	MaxGraphQueries = queriesPerFamily * 2 * (MaxCorrelationDepth - 1)
	// Observations returned by each batch query of the browser expansion
	// (the newest first). Beyond it the exploration is reported as truncated.
	MaxGraphObservations = 1000
)

// Row limits of the direct candidate retrieval (GetMatchingObservations),
// per tier, newest observations first. Persistent identifiers have the
// largest budget and are retrieved first, so weaker fingerprint and address
// matches (shared by identical machines and households) can never crowd them
// out. Reaching a limit is reported, never treated as exhaustive.
const (
	MaxIdentifierObservations  = 500
	MaxFingerprintObservations = 100
	MaxAddressObservations     = 100
)

// Batch queries per signal family and level.
const queriesPerFamily = 2

// Reasons why an exploration stopped before reaching MaxCorrelationDepth.
const (
	TruncatedByLinkedAccounts    = "max_linked_accounts"
	TruncatedByIdentifierLookups = "max_identifier_lookups"
	TruncatedByQueries           = "max_graph_queries"
	TruncatedByObservations      = "max_graph_observations"
)

// GraphLookup retrieves the historical data needed to expand the account
// graph. The application layer implements it with the database, so the engine
// stays independent of it. The canonical email functions are optional: when
// either is nil, only browser identifiers are graph edges.
type GraphLookup struct {
	// ObservationsByAccounts returns the observations of the given accounts,
	// up to MaxGraphObservations, and whether that limit was reached.
	ObservationsByAccounts func(accountIDs []uuid.UUID) ([]models.Observation, bool, error)
	// ObservationsByIdentifiers returns the observations whose device cookie
	// ID or local storage ID is one of the given ones, up to
	// MaxGraphObservations, and whether that limit was reached.
	ObservationsByIdentifiers func(deviceCookieIDs, localStorageIDs []uuid.UUID) ([]models.Observation, bool, error)
	// EmailsByAccounts returns the email features of the given accounts; only
	// AccountID and CanonicalEmail are used.
	EmailsByAccounts func(accountIDs []uuid.UUID) ([]models.AccountEmailFeature, error)
	// AccountsByEmails returns the email features of every account whose
	// canonical email is one of the given ones; only AccountID and
	// CanonicalEmail are used.
	AccountsByEmails func(canonicalEmails []string) ([]models.AccountEmailFeature, error)
}

// emailEdges reports whether exact canonical emails are graph edges.
func (l GraphLookup) emailEdges() bool {
	return l.EmailsByAccounts != nil && l.AccountsByEmails != nil
}

// EmailSeed is the email side of the exploration's first level: the current
// account's canonical email ("" when unknown) and the output of
// FindEmailLinkedAccounts. Only its exact canonical email matches become graph
// nodes; weaker email evidence stays pairwise and is never expanded.
type EmailSeed struct {
	CanonicalEmail string
	Linked         []LinkedAccount
}

// Exploration describes the cost and completeness of a graph exploration.
// IdentifierLookups counts every typed identifier looked up, canonical emails
// included (also counted alone in CanonicalEmailLookups). When Truncated is
// set, the linked accounts are not exhaustive.
type Exploration struct {
	Queries               int    `json:"queries"`
	IdentifierLookups     int    `json:"identifierLookups"`
	CanonicalEmailLookups int    `json:"canonicalEmailLookups"`
	Truncated             bool   `json:"truncated"`
	TruncatedBy           string `json:"truncatedBy,omitempty"`
}

// limits bounds an exploration; tests use smaller ones.
type limits struct {
	depth, accounts, identifiers, queries int
}

var defaultLimits = limits{MaxCorrelationDepth, MaxLinkedAccounts, MaxIdentifierLookups, MaxGraphQueries}

// identifier is a typed graph identifier: a browser identifier (id) or a
// canonical email (email), with its kind, so equal values of different kinds
// are never confused.
type identifier struct {
	signal Signal
	id     uuid.UUID
	email  string
}

// candidates collects, per unvisited account, the frontier accounts (parents)
// it shares identifiers with, and the signals of each edge.
type candidates map[uuid.UUID]map[uuid.UUID]map[Signal]bool

// explorer holds the state of one bounded breadth-first exploration.
type explorer struct {
	lookup   GraphLookup
	limits   limits
	stats    Exploration
	accounts map[uuid.UUID]LinkedAccount // visited accounts (zero value for the current one)
	steps    map[uuid.UUID][]PathStep    // evidence of each step of a visited account's path
	seen     map[identifier]bool         // identifiers already looked up
	linked   []LinkedAccount
}

// ExploreLinkedAccounts returns the direct and indirect linked accounts of the
// current observation. The first level holds the accounts sharing an
// identifier of the current request (history holds the observations matching
// them, as for FindLinkedAccounts: these direct accounts are unchanged) and
// the accounts with the current account's exact canonical email (from
// email.Linked, as CorrelationEmail accounts at depth 1 whose signals are
// added by MergeLinkedAccounts). Each following level, up to
// MaxCorrelationDepth, links the accounts sharing a browser identifier or the
// canonical email of an account of the previous level. Only accounts linked
// by a graph edge are expanded: accounts linked by weaker email evidence or
// only by other signals (fingerprint, address) are reported but never
// expanded, since those signals are shared by unrelated people (identical
// machines, households). Every account appears once, at its shortest depth, through
// its strongest path (smallest intermediate ID on ties). The result is sorted
// by depth, then account ID, and never nil.
func ExploreLinkedAccounts(current models.Observation, history []models.Observation, email EmailSeed, lookup GraphLookup) ([]LinkedAccount, Exploration, error) {
	return explore(current, history, email, lookup, defaultLimits)
}

// explore runs ExploreLinkedAccounts with the given limits.
func explore(current models.Observation, history []models.Observation, email EmailSeed, lookup GraphLookup, lim limits) ([]LinkedAccount, Exploration, error) {
	e := newExplorer(current, email, lookup, lim)
	frontier := e.edgeLinked(e.add(e.firstLevel(current, history, email)))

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
func newExplorer(current models.Observation, email EmailSeed, lookup GraphLookup, lim limits) *explorer {
	e := &explorer{
		lookup:   lookup,
		limits:   lim,
		accounts: map[uuid.UUID]LinkedAccount{current.AccountID: {}},
		steps:    map[uuid.UUID][]PathStep{},
		seen:     map[identifier]bool{},
		linked:   []LinkedAccount{},
	}
	for _, id := range identifiersOf(current) {
		e.seen[id] = true
	}
	if email.CanonicalEmail != "" {
		e.seen[emailIdentifier(email.CanonicalEmail)] = true
	}
	return e
}

// firstLevel returns the direct browser accounts of FindLinkedAccounts and the
// exact canonical email matches, one entry per account, sorted by account ID.
// An account matching both stays a direct browser account; its first step
// carries both families. Canonical matches are used only when email edges are
// enabled.
func (e *explorer) firstLevel(current models.Observation, history []models.Observation, email EmailSeed) []LinkedAccount {
	direct := FindLinkedAccounts(current, history)
	canonical := map[uuid.UUID]bool{}
	if e.lookup.emailEdges() {
		for _, account := range email.Linked {
			if hasCanonicalEmail(account) && account.AccountID != current.AccountID {
				canonical[account.AccountID] = true
			}
		}
	}

	level := make([]LinkedAccount, 0, len(direct)+len(canonical))
	for _, account := range direct {
		signals := append([]Signal{}, account.MatchingSignals...)
		if canonical[account.AccountID] {
			signals = append(signals, SignalCanonicalEmail)
			delete(canonical, account.AccountID)
		}
		e.steps[account.AccountID] = []PathStep{newStep(current.AccountID, account.AccountID, signals)}
		level = append(level, account)
	}
	for _, accountID := range sortedIDs(canonical) {
		e.steps[accountID] = []PathStep{newStep(current.AccountID, accountID, []Signal{SignalCanonicalEmail})}
		level = append(level, LinkedAccount{
			AccountID:       accountID,
			CorrelationType: CorrelationEmail,
			Depth:           1,
			MatchingSignals: []Signal{},
			Path:            []uuid.UUID{current.AccountID, accountID},
		})
	}

	sort.SliceStable(level, func(i, j int) bool {
		return level[i].AccountID.String() < level[j].AccountID.String()
	})
	return level
}

// edgeLinked keeps the accounts whose first step is a graph edge: a browser
// identifier or an exact canonical email.
func (e *explorer) edgeLinked(accounts []LinkedAccount) []LinkedAccount {
	kept := []LinkedAccount{}
	for _, account := range accounts {
		if slices.ContainsFunc(e.steps[account.AccountID][0].MatchingSignals, isEdgeSignal) {
			kept = append(kept, account)
		}
	}
	return kept
}

// isEdgeSignal reports whether a signal is a graph edge.
func isEdgeSignal(s Signal) bool {
	return s == SignalDeviceCookieID || s == SignalLocalStorageID || s == SignalCanonicalEmail
}

// hasCanonicalEmail reports whether the account's email evidence includes an
// exact canonical email match.
func hasCanonicalEmail(account LinkedAccount) bool {
	return account.EmailEvidence != nil && slices.Contains(account.EmailEvidence.Signals, SignalCanonicalEmail)
}

// add records new linked accounts and returns them as the next frontier.
func (e *explorer) add(accounts []LinkedAccount) []LinkedAccount {
	for _, account := range accounts {
		e.linked = append(e.linked, account)
		e.accounts[account.AccountID] = account
	}
	return accounts
}

// levelQueries is the maximum number of queries of one level.
func (e *explorer) levelQueries() int {
	if e.lookup.emailEdges() {
		return 2 * queriesPerFamily
	}
	return queriesPerFamily
}

// canExpand reports whether another level fits the account and query
// limits, recording the truncation otherwise.
func (e *explorer) canExpand() bool {
	if len(e.linked) >= e.limits.accounts {
		e.truncate(TruncatedByLinkedAccounts)
		return false
	}
	if e.stats.Queries+e.levelQueries() > e.limits.queries {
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

// expand links the unvisited accounts sharing a new browser identifier or
// canonical email with the frontier accounts, at the given depth, and returns
// them. Browser identifiers are looked up first, so they come first in the
// identifier budget.
func (e *explorer) expand(frontier []LinkedAccount, depth int) ([]LinkedAccount, error) {
	found := candidates{}
	if err := e.expandBrowser(frontier, found); err != nil {
		return nil, err
	}
	if e.lookup.emailEdges() {
		if err := e.expandEmail(frontier, found); err != nil {
			return nil, err
		}
	}
	return e.add(e.link(found, depth)), nil
}

// expandBrowser adds the unvisited accounts sharing a new browser identifier
// with the frontier accounts.
func (e *explorer) expandBrowser(frontier []LinkedAccount, found candidates) error {
	e.stats.Queries++
	observations, truncated, err := e.lookup.ObservationsByAccounts(LinkedAccountIDs(frontier))
	if err != nil {
		return err
	}
	if truncated {
		e.truncate(TruncatedByObservations)
	}

	owners := map[identifier]map[uuid.UUID]bool{}
	for _, o := range observations {
		for _, id := range identifiersOf(o) {
			addOwner(owners, id, o.AccountID)
		}
	}
	selected := e.selectIdentifiers(owners)
	if len(selected) == 0 {
		return nil
	}

	e.stats.Queries++
	devices, locals := splitIdentifiers(selected)
	matches, truncated, err := e.lookup.ObservationsByIdentifiers(devices, locals)
	if err != nil {
		return err
	}
	if truncated {
		e.truncate(TruncatedByObservations)
	}
	for _, o := range matches {
		if _, visited := e.accounts[o.AccountID]; visited {
			continue
		}
		for _, id := range identifiersOf(o) {
			for _, parent := range selected[id] {
				found.add(o.AccountID, parent, id.signal)
			}
		}
	}
	return nil
}

// expandEmail adds the unvisited accounts sharing the exact canonical email
// of a frontier account. Weaker email similarity is never looked up.
func (e *explorer) expandEmail(frontier []LinkedAccount, found candidates) error {
	e.stats.Queries++
	features, err := e.lookup.EmailsByAccounts(LinkedAccountIDs(frontier))
	if err != nil {
		return err
	}

	owners := map[identifier]map[uuid.UUID]bool{}
	for _, f := range features {
		if f.CanonicalEmail != "" {
			addOwner(owners, emailIdentifier(f.CanonicalEmail), f.AccountID)
		}
	}
	selected := e.selectIdentifiers(owners)
	if len(selected) == 0 {
		return nil
	}

	emails := make([]string, 0, len(selected))
	for _, id := range sortedIdentifiers(selected) {
		emails = append(emails, id.email)
	}
	e.stats.Queries++
	e.stats.CanonicalEmailLookups += len(emails)
	matches, err := e.lookup.AccountsByEmails(emails)
	if err != nil {
		return err
	}
	for _, f := range matches {
		if _, visited := e.accounts[f.AccountID]; visited {
			continue
		}
		for _, parent := range selected[emailIdentifier(f.CanonicalEmail)] {
			found.add(f.AccountID, parent, SignalCanonicalEmail)
		}
	}
	return nil
}

// selectIdentifiers keeps the identifiers not looked up yet, each with the
// frontier accounts that used it, in a fixed order up to the identifier limit,
// and marks them as seen.
func (e *explorer) selectIdentifiers(owners map[identifier]map[uuid.UUID]bool) map[identifier][]uuid.UUID {
	keys := []identifier{}
	for _, id := range sortedIdentifiers(owners) {
		if !e.seen[id] {
			keys = append(keys, id)
		}
	}
	if budget := e.limits.identifiers - e.stats.IdentifierLookups; len(keys) > budget {
		keys = keys[:max(budget, 0)]
		e.truncate(TruncatedByIdentifierLookups)
	}

	selected := map[identifier][]uuid.UUID{}
	for _, id := range keys {
		e.seen[id] = true
		selected[id] = sortedIDs(owners[id])
	}
	e.stats.IdentifierLookups += len(selected)
	return selected
}

// link builds one indirect linked account per candidate, sorted by account
// ID, up to the account limit. Among the frontier accounts it shares
// identifiers with, the parent is the one giving the strongest path score;
// ties go to the smallest ID, so the path is deterministic.
func (e *explorer) link(found candidates, depth int) []LinkedAccount {
	linked := []LinkedAccount{}
	for _, accountID := range sortedIDs(found) {
		if len(e.linked)+len(linked) >= e.limits.accounts {
			e.truncate(TruncatedByLinkedAccounts)
			break
		}
		var best []PathStep
		var bestParent uuid.UUID
		bestScore := -1.0
		for _, parentID := range sortedIDs(found[accountID]) {
			step := newStep(parentID, accountID, stepSignals(found[accountID][parentID]))
			evidence := append(append([]PathStep{}, e.steps[parentID]...), step)
			if score := pathScore(evidence); score > bestScore {
				best, bestParent, bestScore = evidence, parentID, score
			}
		}
		account := indirectAccount(e.accounts[bestParent], best, depth)
		e.steps[accountID] = best
		linked = append(linked, account)
	}
	return linked
}

// indirectAccount extends the parent's path with one step to a new account.
// It shares no identifier with the current account, so it has no matching
// signals of its own.
func indirectAccount(parent LinkedAccount, evidence []PathStep, depth int) LinkedAccount {
	accountID := evidence[len(evidence)-1].ToAccountID
	return LinkedAccount{
		AccountID:       accountID,
		CorrelationType: CorrelationIndirect,
		Depth:           depth,
		MatchingSignals: []Signal{},
		Path:            append(append([]uuid.UUID{}, parent.Path...), accountID),
		PathEvidence:    evidence,
		PathScore:       roundScore(pathScore(evidence)),
	}
}

// newStep builds a path step with its edge score.
func newStep(from, to uuid.UUID, signals []Signal) PathStep {
	return PathStep{FromAccountID: from, ToAccountID: to, MatchingSignals: signals, Score: edgeScore(signals)}
}

// stepSignals lists the signals of an edge in their fixed order: browser
// identifiers, then the canonical email.
func stepSignals(set map[Signal]bool) []Signal {
	signals := orderedSignals(set[SignalDeviceCookieID], set[SignalLocalStorageID])
	if set[SignalCanonicalEmail] {
		signals = append(signals, SignalCanonicalEmail)
	}
	return signals
}

// emailIdentifier is the typed identifier of a canonical email.
func emailIdentifier(canonical string) identifier {
	return identifier{signal: SignalCanonicalEmail, email: canonical}
}

// addOwner records that an account used an identifier.
func addOwner(owners map[identifier]map[uuid.UUID]bool, id identifier, accountID uuid.UUID) {
	if owners[id] == nil {
		owners[id] = map[uuid.UUID]bool{}
	}
	owners[id][accountID] = true
}

// add records that account and parent share an identifier of a kind.
func (c candidates) add(account, parent uuid.UUID, signal Signal) {
	if c[account] == nil {
		c[account] = map[uuid.UUID]map[Signal]bool{}
	}
	if c[account][parent] == nil {
		c[account][parent] = map[Signal]bool{}
	}
	c[account][parent][signal] = true
}

// identifiersOf returns the present, non-nil identifiers of an observation.
// Missing identifiers are never evidence of a link.
func identifiersOf(o models.Observation) []identifier {
	ids := []identifier{}
	if o.DeviceCookieID != nil && *o.DeviceCookieID != uuid.Nil {
		ids = append(ids, identifier{signal: SignalDeviceCookieID, id: *o.DeviceCookieID})
	}
	if o.LocalStorageID != nil && *o.LocalStorageID != uuid.Nil {
		ids = append(ids, identifier{signal: SignalLocalStorageID, id: *o.LocalStorageID})
	}
	return ids
}

// splitIdentifiers separates the looked-up browser identifiers by kind, sorted.
func splitIdentifiers(owners map[identifier][]uuid.UUID) (devices, locals []uuid.UUID) {
	devices, locals = []uuid.UUID{}, []uuid.UUID{}
	for _, id := range sortedIdentifiers(owners) {
		switch id.signal {
		case SignalDeviceCookieID:
			devices = append(devices, id.id)
		case SignalLocalStorageID:
			locals = append(locals, id.id)
		}
	}
	return devices, locals
}

// sortedIdentifiers returns the keys sorted by kind (canonical email, cookie,
// local storage), then value.
func sortedIdentifiers[V any](set map[identifier]V) []identifier {
	keys := make([]identifier, 0, len(set))
	for id := range set {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].signal != keys[j].signal {
			return keys[i].signal < keys[j].signal
		}
		if keys[i].id != keys[j].id {
			return keys[i].id.String() < keys[j].id.String()
		}
		return keys[i].email < keys[j].email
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
