//go:build integration

package mongo_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/NickeAlves/monthra-server/internal/domain"
	repo "github.com/NickeAlves/monthra-server/internal/repository/mongo"
)

func TestTransactionsTagUses(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	store := repo.NewTransactions(db)
	a, b := newLedger(bson.NewObjectID().Hex()), newLedger(bson.NewObjectID().Hex())
	taggedMove, err := domain.NewTransaction(a.owner, domain.TransactionInput{
		Kind: "transfer", AccountID: a.bank.ID, ToAccountID: a.wallet.ID, Amount: 100, Date: "2026-10-03",
		Tags: []string{"Home", "moving"},
	}, domain.TransactionRefs{Account: a.bank, ToAccount: a.wallet}, now)
	require.NoError(t, err)
	insertAll(t, store,
		a.spend(t, a.bank, a.food, 1000, "2026-10-01", "", "trip", "beach"),
		a.spend(t, a.wallet, a.food, 2000, "2026-10-15", "", "trip"),
		a.spend(t, a.wallet, a.food, 2000, "2025-01-15", "", "trip"),
		a.spend(t, a.wallet, a.otherCat, 300, "2026-11-30", "untagged"),
		a.spend(t, a.bank, a.food, 400, "2026-11-02", "", "home"),
		taggedMove,
		b.spend(t, b.bank, b.food, 9999, "2026-10-10", "another user's", "trip", "secret"),
	)

	uses, err := store.TagUses(ctx, a.owner, domain.MaxTagSuggestions)
	require.NoError(t, err)
	assert.Equal(t, []domain.TagUse{
		{Tag: "trip", Count: 3},
		{Tag: "home", Count: 2},
		{Tag: "beach", Count: 1},
		{Tag: "moving", Count: 1},
	}, uses, "most used first, then by tag; transfers count too; another user's never")

	uses, err = store.TagUses(ctx, a.owner, 2)
	require.NoError(t, err)
	assert.Equal(t, []domain.TagUse{{Tag: "trip", Count: 3}, {Tag: "home", Count: 2}}, uses, "the limit keeps the most used")

	uses, err = store.TagUses(ctx, newLedger(bson.NewObjectID().Hex()).owner, domain.MaxTagSuggestions)
	require.NoError(t, err)
	assert.Empty(t, uses, "no transactions, no tags")
	assert.NotNil(t, uses)
	uses, err = store.TagUses(ctx, "not-an-id", domain.MaxTagSuggestions)
	require.NoError(t, err)
	assert.Empty(t, uses)
	assert.NotNil(t, uses)
}
