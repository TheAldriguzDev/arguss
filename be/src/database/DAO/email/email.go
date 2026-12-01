package emailDAO

import (
	"strconv"
	"strings"

	"argus_be/src/database/models"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CandidateSimilarityThreshold is the pg_trgm similarity from which a
// normalized handle or alphabetic stem is retrieved as a fuzzy candidate.
// Retrieval only: candidates are scored afterwards by the detection engine.
const CandidateSimilarityThreshold = 0.5

// featureColumns are the columns rewritten when features are upserted.
var featureColumns = []string{
	"is_disposable", "canonical_email", "domain", "handle", "normalized_handle",
	"alphabetic_stem", "alphabetic_tokens", "numeric_tokens", "token_key", "updated_at",
}

// FromFeatures converts extracted features into the model of an account.
// Empty optional features are stored as NULL, so they never match in SQL.
func FromFeatures(accountID uuid.UUID, f email.Features) *models.AccountEmailFeature {
	return &models.AccountEmailFeature{
		AccountID:        accountID,
		IsDisposable:     f.IsDisposable,
		CanonicalEmail:   f.CanonicalEmail,
		Domain:           f.Domain,
		Handle:           f.Handle,
		NormalizedHandle: nullable(f.NormalizedHandle),
		AlphabeticStem:   nullable(f.AlphabeticStem),
		AlphabeticTokens: models.TextArray(append([]string{}, f.AlphabeticTokens...)),
		NumericTokens:    models.TextArray(append([]string{}, f.NumericTokens...)),
		TokenKey:         nullable(f.TokenKey),
	}
}

// ToFeatures converts a stored model back into features for comparison.
func ToFeatures(m models.AccountEmailFeature) email.Features {
	return email.Features{
		IsDisposable:     m.IsDisposable,
		CanonicalEmail:   m.CanonicalEmail,
		Domain:           m.Domain,
		Handle:           m.Handle,
		NormalizedHandle: value(m.NormalizedHandle),
		AlphabeticStem:   value(m.AlphabeticStem),
		AlphabeticTokens: append([]string{}, m.AlphabeticTokens...),
		NumericTokens:    append([]string{}, m.NumericTokens...),
		TokenKey:         value(m.TokenKey),
	}
}

// CreateEmailFeatures stores the email features of a new account.
func CreateEmailFeatures(tx *gorm.DB, features *models.AccountEmailFeature) error {
	return tx.Create(features).Error
}

// GetEmailFeaturesByAccountID returns the email features of an account.
// A missing record returns gorm.ErrRecordNotFound.
func GetEmailFeaturesByAccountID(tx *gorm.DB, accountID uuid.UUID) (*models.AccountEmailFeature, error) {
	var features models.AccountEmailFeature

	if err := tx.Where("account_id = ?", accountID).First(&features).Error; err != nil {
		return nil, err
	}

	return &features, nil
}

// canonicalColumns are the only columns read by the graph lookups.
var canonicalColumns = []string{"account_id", "canonical_email"}

// GetCanonicalEmailsByAccountIDs returns the account ID and canonical email
// (other fields are left empty) of the given accounts that have stored
// features, ordered by account ID. Batch query for the account graph
// exploration: one query for a whole level of accounts. An empty account list
// returns an empty slice without querying the database.
func GetCanonicalEmailsByAccountIDs(tx *gorm.DB, accountIDs []uuid.UUID) ([]models.AccountEmailFeature, error) {
	features := []models.AccountEmailFeature{}

	if len(accountIDs) == 0 {
		return features, nil
	}

	err := tx.Select(canonicalColumns).Where("account_id IN ?", accountIDs).Order("account_id").Find(&features).Error
	if err != nil {
		return nil, err
	}

	return features, nil
}

// GetAccountsByCanonicalEmails returns the account ID and canonical email
// (other fields are left empty) of every account whose canonical email is one
// of the given ones, ordered by account ID. Exact equality only (served by
// account_email_canonical_idx): weaker email similarity is never a graph
// edge. Empty emails never match; when none is left no query is executed and
// an empty slice is returned.
func GetAccountsByCanonicalEmails(tx *gorm.DB, canonicalEmails []string) ([]models.AccountEmailFeature, error) {
	features := []models.AccountEmailFeature{}

	emails := []string{}
	for _, e := range canonicalEmails {
		if e != "" {
			emails = append(emails, e)
		}
	}
	if len(emails) == 0 {
		return features, nil
	}

	err := tx.Select(canonicalColumns).Where("canonical_email IN ?", emails).Order("account_id").Find(&features).Error
	if err != nil {
		return nil, err
	}

	return features, nil
}

// UpsertEmailFeatures inserts the features, or rewrites them (and
// updated_at) when the account already has some. Used by the backfill.
// An empty list does not query the database.
func UpsertEmailFeatures(tx *gorm.DB, features []models.AccountEmailFeature) error {
	if len(features) == 0 {
		return nil
	}

	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "account_id"}},
		DoUpdates: clause.AssignmentColumns(featureColumns),
	}).Create(&features).Error
}

// GetEmailCandidates returns the other accounts whose email may match the
// current one: every account with the same canonical email (never limited),
// then at most limit weaker candidates sharing the normalized handle, the
// alphabetic stem or the token key, or with a trigram-similar handle or stem
// (pg_trgm % operator, threshold CandidateSimilarityThreshold).
// Weaker candidates are ordered by relevance: exact matches first, then
// highest trigram similarity, then account ID. truncated reports that more
// weaker candidates existed. Missing (NULL) features never match.
//
// It must run inside a transaction: the trigram threshold is set with
// set_config(..., is_local = true), so it ends with the transaction and never
// leaks to other pooled connections.
func GetEmailCandidates(tx *gorm.DB, current *models.AccountEmailFeature, limit int) ([]models.AccountEmailFeature, bool, error) {
	candidates := []models.AccountEmailFeature{}

	query, args := candidateQuery(current, limit)
	if strings.Contains(query, "OPERATOR(extensions.%)") {
		threshold := strconv.FormatFloat(CandidateSimilarityThreshold, 'f', -1, 64)
		if err := tx.Exec("SELECT set_config('pg_trgm.similarity_threshold', ?, true)", threshold).Error; err != nil {
			return nil, false, err
		}
	}

	if err := tx.Raw(query, args...).Scan(&candidates).Error; err != nil {
		return nil, false, err
	}

	kept, truncated := trimCandidates(candidates, current.CanonicalEmail, limit)
	return kept, truncated, nil
}

// candidateQuery builds the parameterized candidate query: the canonical
// email matches, plus (when the account has handle, stem or token features)
// limit+1 weaker candidates, the extra row revealing truncation.
func candidateQuery(current *models.AccountEmailFeature, limit int) (string, []any) {
	query := "(SELECT * FROM public.account_email_features WHERE canonical_email = ? AND account_id <> ?)"
	args := []any{current.CanonicalEmail, current.AccountID}

	var matches, exact, similar []string
	var matchArgs, exactArgs, similarArgs []any
	features := []struct {
		column  string
		value   *string
		trigram bool
	}{
		{"normalized_handle", current.NormalizedHandle, true},
		{"alphabetic_stem", current.AlphabeticStem, true},
		{"token_key", current.TokenKey, false},
	}
	for _, f := range features {
		if f.value == nil || *f.value == "" {
			continue
		}
		matches = append(matches, f.column+" = ?")
		exact = append(exact, "COALESCE("+f.column+" = ?, false)")
		matchArgs, exactArgs = append(matchArgs, *f.value), append(exactArgs, *f.value)
		if f.trigram {
			matches = append(matches, f.column+" OPERATOR(extensions.%) ?")
			similar = append(similar, "COALESCE(extensions.similarity("+f.column+", ?), 0)")
			matchArgs, similarArgs = append(matchArgs, *f.value), append(similarArgs, *f.value)
		}
	}
	if len(matches) == 0 {
		return query, args
	}
	if len(similar) == 0 {
		similar = []string{"0"}
	}

	query += " UNION ALL (SELECT * FROM public.account_email_features" +
		" WHERE account_id <> ? AND canonical_email <> ? AND (" + strings.Join(matches, " OR ") + ")" +
		" ORDER BY (" + strings.Join(exact, " OR ") + ") DESC, GREATEST(" + strings.Join(similar, ", ") + ") DESC, account_id" +
		" LIMIT ?)"
	args = append(args, current.AccountID, current.CanonicalEmail)
	args = append(append(append(args, matchArgs...), exactArgs...), similarArgs...)
	return query, append(args, limit+1)
}

// trimCandidates keeps every canonical match and at most limit weaker
// candidates, reporting whether weaker candidates were dropped. The query
// returns canonical matches first, then weaker ones by relevance.
func trimCandidates(candidates []models.AccountEmailFeature, canonical string, limit int) ([]models.AccountEmailFeature, bool) {
	kept := []models.AccountEmailFeature{}
	weaker := 0
	for _, c := range candidates {
		if c.CanonicalEmail != canonical {
			weaker++
			if weaker > limit {
				return kept, true
			}
		}
		kept = append(kept, c)
	}
	return kept, false
}

// nullable maps an empty feature to NULL.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// value maps NULL to an empty feature.
func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
