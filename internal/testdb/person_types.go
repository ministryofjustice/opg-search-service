package testdb

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ministryofjustice/opg-search-service/internal/index"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// CheckPersonTypes exercises each domain's filter through every database query.
func CheckPersonTypes(t *testing.T, connectionString string, newDB func(*pgx.Conn) index.DB, included map[string]string, excluded []string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping postgres test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, connectionString)
	require.NoError(t, err)
	defer conn.Close(ctx) //nolint:errcheck // no need to check DB close error in tests
	require.NoError(t, CreatePersonTables(ctx, conn))

	check := func(t *testing.T, personType, label string) {
		t.Helper()
		_, err := conn.Exec(ctx, `TRUNCATE persons`)
		require.NoError(t, err)
		_, err = conn.Exec(ctx, `INSERT INTO persons (id, uid, type, updateddate)
			VALUES (2, '700000000002', $1, '2021-01-02')`, personType)
		require.NoError(t, err)
		db := newDB(conn)
		min, max, err := db.QueryIDRange(ctx)
		require.NoError(t, err)
		expectedID := 0
		expectedCount := 0
		if label != "" {
			expectedID, expectedCount = 2, 1
		}
		assert.Equal(t, expectedID, min)
		assert.Equal(t, expectedID, max)
		for _, query := range []struct {
			name string
			run  func(chan<- index.Indexable) error
		}{
			{"by ID", func(results chan<- index.Indexable) error { return db.QueryByID(ctx, results, 1, 3) }},
			{"from date", func(results chan<- index.Indexable) error {
				return db.QueryFromDate(ctx, results, time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC))
			}},
		} {
			t.Run(query.name, func(t *testing.T) {
				results := make(chan index.Indexable, 1)
				require.NoError(t, query.run(results))
				close(results)
				require.Len(t, results, expectedCount)
				for result := range results {
					assert.Equal(t, "2", result.Id())
					data, err := json.Marshal(result)
					require.NoError(t, err)
					var document struct {
						PersonType string `json:"personType"`
					}
					require.NoError(t, json.Unmarshal(data, &document))
					assert.Equal(t, label, document.PersonType)
				}
			})
		}
	}
	for personType, label := range included {
		t.Run(personType, func(t *testing.T) { check(t, personType, label) })
	}
	for _, personType := range excluded {
		t.Run(personType, func(t *testing.T) { check(t, personType, "") })
	}
}
