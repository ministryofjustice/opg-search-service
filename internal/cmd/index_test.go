package cmd

import (
	"strings"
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
	testIndexSelection(t, []string{"--" + alias}, []string{alias}, "by id from=0 to=100 batchSize=10000")
}

func TestIndexSelection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		aliases []string
		mode    string
	}{
		{"default", nil, []string{"firm", "person"}, "by id from=0 to=100 batchSize=10000"},
		{"all", []string{"--all"}, []string{"firm", "person"}, "all records batchSize=10000"},
		{"firm", []string{"--firm"}, []string{"firm"}, "by id from=0 to=100 batchSize=10000"},
		{"all with person", []string{"--all", "--person"}, []string{"firm", "person"}, "all records batchSize=10000"},
		{"all with firm", []string{"--all", "--firm"}, []string{"firm", "person"}, "all records batchSize=10000"},
		{"all with poas", []string{"--all", "--poas-person"}, []string{"firm", "person", "poas-person"}, "all records batchSize=10000"},
		{"all with supervision", []string{"--all", "--supervision-person"}, []string{"firm", "person", "supervision-person"}, "all records batchSize=10000"},
		{"split persons only", []string{"--poas-person", "--supervision-person"}, []string{"poas-person", "supervision-person"}, "by id from=0 to=100 batchSize=10000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testIndexSelection(t, tc.args, tc.aliases, tc.mode)
		})
	}
}

func testIndexSelection(t *testing.T, args, aliases []string, mode string) {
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
	var configs []IndexConfig
	for _, alias := range []string{"firm", "person", "poas-person", "supervision-person"} {
		configs = append(configs, IndexConfig{Name: alias + "_1", Alias: alias, Config: indexConfig})
	}
	command := NewIndex(l, mockClient, nil, configs)

	t.Setenv("SEARCH_SERVICE_DB_PASS", "searchservice")
	t.Setenv("SEARCH_SERVICE_DB_USER", "searchservice")
	t.Setenv("SEARCH_SERVICE_DB_HOST", "postgres")
	t.Setenv("SEARCH_SERVICE_DB_PORT", "5432")
	t.Setenv("SEARCH_SERVICE_DB_DATABASE", "searchservice")

	connString, _ := command.dbConnectionString()

	conn := testdb.NewDatabase(t, connString)
	t.Setenv("SEARCH_SERVICE_DB_DATABASE", conn.Config().Database)

	err := command.Run(args)
	assert.Nil(err)
	var messages []string
	for _, entry := range hook.AllEntries() {
		if strings.HasPrefix(entry.Message, "indexing ") && !strings.HasPrefix(entry.Message, "indexing done ") {
			messages = append(messages, entry.Message)
		}
	}
	var expected []string
	for _, alias := range aliases {
		expected = append(expected, "indexing "+alias+" "+mode)
	}
	assert.ElementsMatch(expected, messages)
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
