package persondb

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/ministryofjustice/opg-search-service/internal/index"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testRecord struct{ Record }

func (r testRecord) Id() string { return r.UID }

func asIndexable(r Record) index.Indexable { return testRecord{r} }

type testRows struct {
	pgx.Rows
	values    [][]interface{}
	pos       int
	scanErr   error
	scanErrAt int
	err       error
	closed    bool
	onNext    func()
}

func (r *testRows) Next() bool {
	if r.onNext != nil {
		r.onNext()
	}
	r.pos++
	return r.pos <= len(r.values)
}

func (r *testRows) Scan(dest ...interface{}) error {
	if r.scanErr != nil && (r.scanErrAt == 0 || r.pos == r.scanErrAt) {
		return r.scanErr
	}
	for i, value := range r.values[r.pos-1] {
		reflect.ValueOf(dest[i]).Elem().Set(reflect.ValueOf(value))
	}
	return nil
}

func (r *testRows) Close()     { r.closed = true }
func (r *testRows) Err() error { return r.err }

func values(id int64, uid string, phoneID, addressID, caseID *int64) []interface{} {
	return []interface{}{
		id, uid, "123", (*int64)(nil), "professional",
		"email@example.com", "01/02/1990", "John", "J", "Doe", "Previous", "Other", "Company", "actor_client", "Organisation",
		phoneID, "077777777", addressID, map[string]interface{}{"0": "123 Test Street"}, "NG1 1AB",
		caseID, ptr("700000000002"), "456", "A123", "B123", "order", "pfa",
	}
}

func ptr[T any](value T) *T { return &value }

func TestScanGroupsAndDeduplicates(t *testing.T) {
	first := values(1, "700000000001", ptr(int64(10)), ptr(int64(20)), ptr(int64(30)))
	second := values(1, "700000000001", ptr(int64(11)), ptr(int64(20)), ptr(int64(31)))
	second[21] = ptr("700000000003")
	rows := &testRows{values: [][]interface{}{first, first, second, values(2, "7002", nil, nil, nil)}}
	results := make(chan index.Indexable, 2)

	require.NoError(t, scan(context.Background(), rows, results, asIndexable))
	require.True(t, rows.closed)
	require.Len(t, results, 2)
	got := (<-results).(testRecord).Record
	assert.Equal(t, Record{
		ID: 1, UID: "7000-0000-0001", NormalizedUID: 700000000001,
		CaseRecNumber: "123", DeputyType: "professional", Email: "email@example.com",
		Dob: "01/02/1990", Firstname: "John", Middlenames: "J", Surname: "Doe",
		Previousnames: "Previous", Othernames: "Other", CompanyName: "Company",
		Type: "actor_client", OrganisationName: "Organisation",
		Addresses:    []Address{{Lines: []string{"123 Test Street"}, Postcode: "NG1 1AB"}},
		PhoneNumbers: []string{"077777777", "077777777"},
		Cases: []Case{
			{UID: "7000-0000-0002", NormalizedUID: 700000000002, CaseRecNumber: "456", OnlineLpaID: "A123", BatchID: "B123", Type: "order", Subtype: "pfa"},
			{UID: "7000-0000-0003", NormalizedUID: 700000000003, CaseRecNumber: "456", OnlineLpaID: "A123", BatchID: "B123", Type: "order", Subtype: "pfa"},
		},
	}, got)
	last := (<-results).(testRecord).Record
	assert.Equal(t, int64(2), last.ID)
	assert.Equal(t, "7002", last.UID)
	assert.Equal(t, int64(7002), last.NormalizedUID)
	assert.Nil(t, last.Addresses)
	assert.Nil(t, last.PhoneNumbers)
	assert.Nil(t, last.Cases)
}

func TestScanDoesNotEmitIncompletePersonOnError(t *testing.T) {
	failure := errors.New("database failure")
	for _, tt := range []struct {
		name string
		rows *testRows
	}{
		{"scan", &testRows{
			values:  [][]interface{}{values(1, "7001", nil, nil, nil), values(1, "7001", nil, nil, nil)},
			scanErr: failure, scanErrAt: 2,
		}},
		{"iteration", &testRows{values: [][]interface{}{values(1, "7001", nil, nil, nil)}, err: failure}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			results := make(chan index.Indexable, 1)
			assert.ErrorIs(t, scan(context.Background(), tt.rows, results, asIndexable), failure)
			assert.Empty(t, results)
			assert.True(t, tt.rows.closed)
		})
	}
}

func TestScanInvalidRecords(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func([]interface{})
		error  string
	}{
		{"person UID", func(v []interface{}) { v[1] = "invalid" }, "person 1: invalid UID"},
		{"case UID", func(v []interface{}) { v[21] = ptr("invalid") }, "person 1 case 30: invalid UID"},
		{"missing case UID", func(v []interface{}) { v[21] = (*string)(nil) }, "person 1 case 30: missing UID"},
		{"address", func(v []interface{}) { v[18] = []interface{}{123} }, "person 1 address 20: unexpected address line type"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := values(1, "7001", nil, ptr(int64(20)), ptr(int64(30)))
			tt.change(v)
			rows := &testRows{values: [][]interface{}{v}}
			results := make(chan index.Indexable, 1)
			require.ErrorContains(t, scan(context.Background(), rows, results, asIndexable), tt.error)
			assert.Empty(t, results)
			assert.True(t, rows.closed)
		})
	}
}

func TestScanCancellation(t *testing.T) {
	t.Run("while reading", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rows := &testRows{values: [][]interface{}{values(1, "7001", nil, nil, nil)}, onNext: cancel}
		results := make(chan index.Indexable, 1)
		assert.ErrorIs(t, scan(ctx, rows, results, asIndexable), context.Canceled)
		assert.Empty(t, results)
		assert.True(t, rows.closed)
	})
	t.Run("while sending", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rows := &testRows{values: [][]interface{}{values(1, "7001", nil, nil, nil)}}
		convert := func(r Record) index.Indexable {
			cancel()
			return asIndexable(r)
		}
		assert.ErrorIs(t, scan(ctx, rows, make(chan index.Indexable), convert), context.Canceled)
		assert.True(t, rows.closed)
	})
}

func TestScanEmpty(t *testing.T) {
	rows := &testRows{}
	results := make(chan index.Indexable, 1)
	require.NoError(t, scan(context.Background(), rows, results, asIndexable))
	assert.Empty(t, results)
	assert.True(t, rows.closed)
}

func TestQueryScope(t *testing.T) {
	for _, filter := range []string{"", `p.type IN ('actor_client', 'actor_contact', 'actor_deputy')`, `p.type IN ('lpa_donor', 'lpa_attorney', 'lpa_certificate_provider')`} {
		db := New(nil, filter, asIndexable)
		query := db.makeQuery(`p.id >= $1 AND p.id <= $2`)
		if filter == "" {
			assert.Contains(t, query, "WHERE p.id >= $1 AND p.id <= $2")
		} else {
			assert.Contains(t, query, "WHERE ("+filter+") AND (p.id >= $1 AND p.id <= $2)")
		}
		assert.Contains(t, query, "ORDER BY p.id")
	}
}

func TestGetAddressLines(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input interface{}
		want  []string
	}{
		{"null", nil, nil},
		{"array", []interface{}{"123 Test Street", "", "Footown", nil}, []string{"123 Test Street", "Footown"}},
		{"object", map[string]interface{}{"2": "", "3": "Footown", "1": "123 Test Street", "4": nil, "random": "nonsense"}, []string{"123 Test Street", "Footown"}},
		{"empty array", []interface{}{}, []string{}},
		{"empty object", map[string]interface{}{}, []string{}},
		{"lexicographic keys", map[string]interface{}{"2": "second", "10": "tenth"}, []string{"tenth", "second"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getAddressLines(tt.input)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	for _, invalid := range []interface{}{123, []interface{}{123}, map[string]interface{}{"0": false}} {
		_, err := getAddressLines(invalid)
		assert.Error(t, err)
	}
}

func TestNormalizeUID(t *testing.T) {
	for _, tt := range []struct {
		input      string
		formatted  string
		normalized int64
	}{
		{"700000000001", "7000-0000-0001", 700000000001},
		{"7001", "7001", 7001},
		{"000000000001", "0000-0000-0001", 1},
		{"M-1234-1234-5678", "M-1234-1234-5678", 0},
	} {
		formatted, normalized, err := normalizeUID(tt.input)
		require.NoError(t, err)
		assert.Equal(t, tt.formatted, formatted)
		assert.Equal(t, tt.normalized, normalized)
	}
	for _, invalid := range []string{"", "not-a-uid", "7000-0000-0001", "99999999999999999999"} {
		_, _, err := normalizeUID(invalid)
		assert.ErrorContains(t, err, "invalid UID")
	}
}
