package accountDAO

import (
	"testing"

	"argus_be/src/database/testdb"

	"github.com/google/uuid"
)

func TestGetAccountsByIDs(t *testing.T) {
	tx := testdb.Begin(t)
	a, b := testdb.Account(t, tx), testdb.Account(t, tx)
	testdb.Account(t, tx) // not requested

	accounts, err := GetAccountsByIDs(tx, []uuid.UUID{a.ID, b.ID, uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	emails := map[uuid.UUID]string{}
	for _, account := range accounts {
		emails[account.ID] = account.Email
	}
	if len(accounts) != 2 || emails[a.ID] != a.Email || emails[b.ID] != b.Email {
		t.Fatalf("got %+v", accounts)
	}
}

// An empty list must not query all accounts (a nil tx would panic).
func TestGetAccountsByIDsEmptyInput(t *testing.T) {
	accounts, err := GetAccountsByIDs(nil, nil)
	if err != nil || accounts == nil || len(accounts) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", accounts, err)
	}
}
