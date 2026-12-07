package cmd

import (
	"testing"

	"github.com/stretchr/testify/mock"

	"github.com/ministryofjustice/opg-search-service/internal/elasticsearch"
	"github.com/ministryofjustice/opg-search-service/internal/testdb"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
)

func TestIndexPerson(t *testing.T) {
	testIndexPerson(t, "person")
}

func TestIndexPoasPerson(t *testing.T) {
	testIndexPerson(t, "poas-person")
}

func TestIndexSupervisionPerson(t *testing.T) {
	testIndexPerson(t, "supervision-person")
}

func testIndexPerson(t *testing.T, alias string) {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping indexing test")
		return
	}

	assert := assert.New(t)

	mockClient := &elasticsearch.MockESClient{}

	mockClient.
		On("DoBulk", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(elasticsearch.BulkResult{
			Successful: 0,
			Failed:     0,
			Error:      "",
		}, nil)

	l, hook := test.NewNullLogger()
	command := NewIndex(l, mockClient, nil, []IndexConfig{
		{
			Name:   alias + "_1",
			Alias:  alias,
			Config: indexConfig,
		},
	})

	t.Setenv("SEARCH_SERVICE_DB_PASS", "searchservice")
	t.Setenv("SEARCH_SERVICE_DB_USER", "searchservice")
	t.Setenv("SEARCH_SERVICE_DB_HOST", "postgres")
	t.Setenv("SEARCH_SERVICE_DB_PORT", "5432")
	t.Setenv("SEARCH_SERVICE_DB_DATABASE", "searchservice")

	connString, _ := command.dbConnectionString()

	conn := testdb.NewDatabase(t, connString)
	t.Setenv("SEARCH_SERVICE_DB_DATABASE", conn.Config().Database)

	err := command.Run([]string{"--" + alias})
	assert.Nil(err)
	var messages []string
	for _, entry := range hook.AllEntries() {
		messages = append(messages, entry.Message)
	}
	assert.Contains(messages, "indexing "+alias+" by id from=0 to=100 batchSize=10000")
	assert.Equal("indexing done successful=0 failed=0", hook.LastEntry().Message)
}

func TestIndexFirm(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping indexing test")
		return
	}

	assert := assert.New(t)

	l, hook := test.NewNullLogger()
	command := NewIndex(l, &elasticsearch.MockESClient{}, nil, []IndexConfig{
		{
			Name:   "firm_1",
			Alias:  "firm",
			Config: indexConfig,
		},
	})

	t.Setenv("SEARCH_SERVICE_DB_PASS", "searchservice")
	t.Setenv("SEARCH_SERVICE_DB_USER", "searchservice")
	t.Setenv("SEARCH_SERVICE_DB_HOST", "postgres")
	t.Setenv("SEARCH_SERVICE_DB_PORT", "5432")
	t.Setenv("SEARCH_SERVICE_DB_DATABASE", "searchservice")

	connString, _ := command.dbConnectionString()

	conn := testdb.NewDatabase(t, connString)
	t.Setenv("SEARCH_SERVICE_DB_DATABASE", conn.Config().Database)

	err := command.Run([]string{"--firm"})
	assert.Nil(err)
	assert.Equal("indexing done successful=0 failed=0", hook.LastEntry().Message)
}

func TestNewIndexConfig(t *testing.T) {
	l, _ := test.NewNullLogger()
	ic := NewIndexConfig(func() ([]byte, error) { return []byte{}, nil }, "somealias", l)
	assert.Regexp(t, `[a-z]+_[a-z0-9]+`, ic.Name)
}
