package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/ministryofjustice/opg-search-service/internal/cmd"

	"github.com/golang-jwt/jwt/v5"
	"github.com/ministryofjustice/opg-search-service/internal/elasticsearch"
	"github.com/ministryofjustice/opg-search-service/internal/firm"
	"github.com/ministryofjustice/opg-search-service/internal/person"
	poasperson "github.com/ministryofjustice/opg-search-service/internal/poas-person"
	"github.com/ministryofjustice/opg-search-service/internal/search"
	supervisionperson "github.com/ministryofjustice/opg-search-service/internal/supervision-person"
	awsv2 "github.com/opensearch-project/opensearch-go/v5/signer/awsv2"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
)

// add an _index field to marshalled JSON object objs
func toJSONWithIndex(objs []byte, index string) ([]byte, error) {
	var tmp map[string]interface{}

	err := json.Unmarshal(objs, &tmp)
	if err != nil {
		return nil, fmt.Errorf("unable to unmarshal JSON for hit: %w", err)
	}

	tmp["_index"] = index

	result, err := json.Marshal(tmp)
	if err != nil {
		return nil, fmt.Errorf("unable to add _index to JSON: %w", err)
	}

	return result, nil
}

func personToJSON(person person.Person) ([]byte, error) {
	objs, _ := json.Marshal(person)
	return toJSONWithIndex(objs, "person")
}

func firmToJSON(firm firm.Firm) ([]byte, error) {
	objs, _ := json.Marshal(firm)
	return toJSONWithIndex(objs, "firm")
}

type EndToEndTestSuite struct {
	suite.Suite
	testPeople []person.Person
	testFirms  []firm.Firm
	esClient   *elasticsearch.Client
	authHeader string
}

func makeToken() string {
	exp := time.Now().AddDate(0, 1, 0).Unix()

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"session-data": "Test.McTestFace@mail.com",
		"iat":          time.Date(2015, 10, 10, 12, 0, 0, 0, time.UTC).Unix(),
		"exp":          exp,
	})
	tokenString, err := token.SignedString([]byte("MyTestSecret"))
	if err != nil {
		log.Fatal("Could not make test token")
	}
	return tokenString
}

func (suite *EndToEndTestSuite) SetupSuite() {
	_ = os.Setenv("ENVIRONMENT", "local")
	_ = os.Setenv("JWT_SECRET", "MyTestSecret")
	_ = os.Setenv("USER_HASH_SALT", "ufUvZWyqrCikO1HPcPfrz7qQ6ENV84p0")
	_ = os.Setenv("ENVIRONMENT", "local")
	_ = os.Setenv("AWS_ACCESS_KEY_ID", "test")
	_ = os.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	_ = os.Setenv("AWS_SECRETS_MANAGER_ENDPOINT", "http://localstack:4566")

	logger, _ := test.NewNullLogger()
	httpClient := &http.Client{Timeout: 2 * time.Second}
	ctx := context.Background()
	cfg, err := awsConfig(ctx)
	suite.Require().NoError(err)
	suite.esClient, err = elasticsearch.NewClient(httpClient, logger, cfg)
	suite.Require().NoError(err)

	suite.authHeader = "Bearer " + makeToken()

	suite.testPeople = []person.Person{
		{
			ID:         i64(0),
			Firstname:  "John0",
			Surname:    "Doe0",
			Persontype: "Type0",
			Dob:        "01/02/1990",
			Addresses: []person.PersonAddress{{
				Postcode: "NG1 2CD",
			}},
		},
		{
			ID:           i64(1),
			Firstname:    "John1",
			Surname:      "Doe1",
			Persontype:   "Type1",
			DeputyNumber: i64(12345),
			Dob:          "20/03/1987",
			Addresses: []person.PersonAddress{{
				Postcode: "NG1 1AB",
			}},
			Cases: []person.PersonCase{{
				OnlineLpaId: "ABCDEFGH",
			}},
		},
	}

	suite.testFirms = []firm.Firm{
		{
			ID:           i64(0),
			FirmName:     "Firm1",
			FirmNumber:   "1",
			Persontype:   "Firm",
			Email:        "test@test.com",
			AddressLine1: "Address Line 1",
			AddressLine2: "Address Line 2",
			AddressLine3: "Address Line 3",
			Town:         "Town",
			County:       "County",
			Postcode:     "PO2 CDE",
			Phonenumber:  "0123 456 789",
		},
		{
			ID:           i64(1),
			FirmName:     "Firm2",
			FirmNumber:   "2",
			Persontype:   "Firm",
			Email:        "test@test.com",
			AddressLine1: "Address Line 1",
			AddressLine2: "Address Line 2",
			AddressLine3: "Address Line 3",
			Town:         "Town",
			County:       "County",
			Postcode:     "PO2 CDE",
			Phonenumber:  "0123 456 789",
		},
	}

	suite.Require().EventuallyWithT(func(collect *assert.CollectT) {
		_, err := suite.esClient.IndexExists(ctx, "search-service-readiness")
		assert.NoError(collect, err)
	}, 30*time.Second, 100*time.Millisecond)

	// delete all indices
	req, err := http.NewRequest(http.MethodDelete, os.Getenv("AWS_ELASTICSEARCH_ENDPOINT")+"/_all", nil) //nolint:gosec // this test intentionally trusts the env var
	suite.Require().NoError(err)
	signer, err := awsv2.NewSignerWithService(*cfg, "es")
	suite.Require().NoError(err)
	suite.Require().NoError(signer.SignRequest(req))
	resp, err := httpClient.Do(req) //nolint:gosec // req has been constructed with trusted data
	suite.Require().NoError(err)
	suite.Require().NoError(resp.Body.Close())
	suite.Require().Equal(http.StatusOK, resp.StatusCode)

	configs := []cmd.IndexConfig{
		cmd.NewIndexConfig(person.IndexConfig, person.AliasName, logger),
		cmd.NewIndexConfig(firm.IndexConfig, firm.AliasName, logger),
		cmd.NewIndexConfig(poasperson.IndexConfig, poasperson.AliasName, logger),
		cmd.NewIndexConfig(supervisionperson.IndexConfig, supervisionperson.AliasName, logger),
	}
	for _, config := range configs {
		exists, err := suite.esClient.IndexExists(ctx, config.Name)
		suite.Require().NoError(err)
		suite.Require().False(exists, "%s should not exist before startup", config.Name)
	}

	go main()

	suite.Require().EventuallyWithT(func(collect *assert.CollectT) {
		resp, err := httpClient.Get("http://localhost:8000" + os.Getenv("PATH_PREFIX") + "/health-check") //nolint:gosec // this test intentionally trusts the env var
		if !assert.NoError(collect, err) {
			return
		}
		defer resp.Body.Close() //nolint:errcheck // no need to check error when closing body
		assert.Equal(collect, http.StatusOK, resp.StatusCode)
		for _, config := range configs {
			exists, err := suite.esClient.IndexExists(ctx, config.Name)
			assert.NoError(collect, err)
			assert.True(collect, exists, "%s should exist after startup", config.Name)
		}
	}, 10*time.Second, 100*time.Millisecond)
}

func (suite *EndToEndTestSuite) TestHealthCheck() {
	resp, err := http.Get("http://localhost:8000" + os.Getenv("PATH_PREFIX") + "/health-check") //nolint:gosec // this test intentionally trusts the env var
	suite.Require().NoError(err)
	defer resp.Body.Close() //nolint:errcheck // no need to check error when closing body
	suite.Equal(http.StatusOK, resp.StatusCode)
}

func (suite *EndToEndTestSuite) indexDocuments(path string, request interface{}, count int) {
	suite.T().Helper()
	resp, err := doRequest(suite.authHeader, path, request)
	suite.Require().NoError(err)
	defer resp.Body.Close() //nolint:errcheck // no need to check error when closing body
	body, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	suite.Require().Equal(http.StatusAccepted, resp.StatusCode, "%s", body)
	suite.JSONEq(fmt.Sprintf(`{"successful":%d,"failed":0}`, count), string(body))
}

func (suite *EndToEndTestSuite) expectSearch(path, term string, expected search.Response) {
	suite.T().Helper()
	expectedJSON, err := json.Marshal(expected)
	suite.Require().NoError(err)
	suite.EventuallyWithT(func(collect *assert.CollectT) {
		resp, err := doRequest(suite.authHeader, path, map[string]string{"term": term})
		if !assert.NoError(collect, err) {
			return
		}
		defer resp.Body.Close() //nolint:errcheck // no need to check error when closing body
		body, err := io.ReadAll(resp.Body)
		if assert.NoError(collect, err) && assert.Equal(collect, http.StatusOK, resp.StatusCode, "%s", body) {
			assert.JSONEq(collect, string(expectedJSON), string(body))
		}
	}, 5*time.Second, 100*time.Millisecond)
}

func (suite *EndToEndTestSuite) personSearchResponse(document interface{}, alias, personType string) search.Response {
	suite.T().Helper()
	data, err := json.Marshal(document)
	suite.Require().NoError(err)
	hit, err := toJSONWithIndex(data, alias)
	suite.Require().NoError(err)
	return search.Response{
		Results:      []json.RawMessage{hit},
		Aggregations: map[string]map[string]int{"personType": {personType: 1}},
		Total:        search.ResponseTotal{Count: 1, Exact: true},
	}
}

func (suite *EndToEndTestSuite) TestIndexAndSearchPOASPerson() {
	people := []poasperson.Person{
		{
			ID: i64(123), UID: "7000-0000-0123", Normalizeduid: 700000000123,
			Firstname: "Alice", Surname: "POASSearchTest", Persontype: "Donor",
			Dob: "01/02/1990", Email: "alice@example.com", CaseRecNumber: "POAS123",
			Addresses:    []poasperson.PersonAddress{{Addresslines: []string{"123 Donor Road"}, Postcode: "NG1 2CD"}},
			Phonenumbers: []poasperson.PersonPhonenumber{{Phonenumber: "07123456789"}},
			Cases: []poasperson.PersonCase{{
				UID: "7000-0000-0456", Normalizeduid: 700000000456,
				Caserecnumber: "POAS456", OnlineLpaId: "ABCDEFGH", Batchid: "POASBatch",
				Casetype: "lpa", Casesubtype: "hw",
			}},
		},
		{ID: i64(124), Surname: "AnotherDonor", Persontype: "Attorney", Dob: "20/03/1987"},
	}
	suite.indexDocuments("/poas-persons", poasperson.IndexRequest{Persons: people}, 2)
	// Matching IDs and surnames in another index must not overwrite or leak into POAS results.
	deputy := supervisionperson.Person{ID: i64(123), Surname: people[0].Surname, Persontype: "Deputy"}
	suite.indexDocuments("/supervision-persons", supervisionperson.IndexRequest{Persons: []supervisionperson.Person{deputy}}, 1)
	suite.expectSearch("/supervision-persons/search", deputy.Surname,
		suite.personSearchResponse(deputy, supervisionperson.AliasName, deputy.Persontype))

	for _, tc := range []struct {
		name string
		term string
		want int
	}{
		{"surname", people[0].Surname, 0},
		{"dob", people[1].Dob, 1},
		{"postcode", "NG1 2CD", 0},
		{"email", people[0].Email, 0},
		{"UID", people[0].UID, 0},
		{"normalized UID", "700000000123", 0},
		{"person case reference", people[0].CaseRecNumber, 0},
		{"address", "Donor Road", 0},
		{"phone", "07123456789", 0},
		{"case UID", "7000-0000-0456", 0},
		{"case reference", "POAS456", 0},
		{"a-ref", "ABCDEFGH", 0},
		{"batch ID", "POASBatch", 0},
	} {
		suite.Run(tc.name, func() {
			p := people[tc.want]
			suite.expectSearch("/poas-persons/search", tc.term, suite.personSearchResponse(p, poasperson.AliasName, p.Persontype))
		})
	}
}

func (suite *EndToEndTestSuite) TestIndexAndSearchSupervisionPerson() {
	people := []supervisionperson.Person{
		{
			ID: i64(125), UID: "7000-0000-0125", Normalizeduid: 700000000125,
			Firstname: "Bob", Surname: "SupervisionSearchTest", Persontype: "Deputy",
			DeputyNumber: i64(54321), DeputyType: "professional", Dob: "02/03/1991",
			Email: "bob@example.com", CaseRecNumber: "SUP125",
			Addresses:    []supervisionperson.PersonAddress{{Addresslines: []string{"125 Deputy Road"}, Postcode: "SW1A 1AA"}},
			Phonenumbers: []supervisionperson.PersonPhonenumber{{Phonenumber: "07987654321"}},
			Cases: []supervisionperson.PersonCase{{
				UID: "7000-0000-0789", Normalizeduid: 700000000789,
				Caserecnumber: "SUP789", Casetype: "order", Casesubtype: "pfa",
			}},
		},
		{ID: i64(126), Surname: "AnotherClient", Persontype: "Client", Dob: "21/04/1988"},
	}
	suite.indexDocuments("/supervision-persons", supervisionperson.IndexRequest{Persons: people}, 2)
	donor := poasperson.Person{ID: i64(125), Surname: people[0].Surname, Persontype: "Donor"}
	suite.indexDocuments("/poas-persons", poasperson.IndexRequest{Persons: []poasperson.Person{donor}}, 1)
	suite.expectSearch("/poas-persons/search", donor.Surname,
		suite.personSearchResponse(donor, poasperson.AliasName, donor.Persontype))

	for _, tc := range []struct {
		name string
		term string
		want int
	}{
		{"surname", people[0].Surname, 0},
		{"dob", people[1].Dob, 1},
		{"postcode", "SW1A 1AA", 0},
		{"email", people[0].Email, 0},
		{"UID", people[0].UID, 0},
		{"normalized UID", "700000000125", 0},
		{"person case reference", people[0].CaseRecNumber, 0},
		{"address", "Deputy Road", 0},
		{"phone", "07987654321", 0},
		{"case UID", "7000-0000-0789", 0},
		{"case reference", "SUP789", 0},
		{"deputy number", strconv.FormatInt(*people[0].DeputyNumber, 10), 0},
		{"deputy type", people[0].DeputyType, 0},
	} {
		suite.Run(tc.name, func() {
			p := people[tc.want]
			suite.expectSearch("/supervision-persons/search", tc.term, suite.personSearchResponse(p, supervisionperson.AliasName, p.Persontype))
		})
	}
}

func (suite *EndToEndTestSuite) TestIndexAndSearchPerson() {
	suite.indexDocuments("/persons", person.IndexRequest{Persons: suite.testPeople}, 2)

	testCases := []struct {
		scenario         string
		term             string
		expectedResponse func() search.Response
	}{
		{
			scenario: "search by surname",
			term:     suite.testPeople[1].Surname,
			expectedResponse: func() search.Response {
				hit, _ := personToJSON(suite.testPeople[1])

				return search.Response{
					Results: []json.RawMessage{hit},
					Aggregations: map[string]map[string]int{
						"personType": {
							"Type1": 1,
						},
					},
					Total: search.ResponseTotal{
						Count: 1,
						Exact: true,
					},
				}
			},
		},
		{
			scenario: "search by dob",
			term:     "01/02/1990",
			expectedResponse: func() search.Response {
				hit, _ := personToJSON(suite.testPeople[0])

				return search.Response{
					Results: []json.RawMessage{hit},
					Aggregations: map[string]map[string]int{
						"personType": {
							"Type0": 1,
						},
					},
					Total: search.ResponseTotal{
						Count: 1,
						Exact: true,
					},
				}
			},
		},
		{
			scenario: "search by postcode",
			term:     "NG1 2CD",
			expectedResponse: func() search.Response {
				hit, _ := personToJSON(suite.testPeople[0])

				return search.Response{
					Results: []json.RawMessage{hit},
					Aggregations: map[string]map[string]int{
						"personType": {
							"Type0": 1,
						},
					},
					Total: search.ResponseTotal{
						Count: 1,
						Exact: true,
					},
				}
			},
		},
		{
			scenario: "search by a-ref",
			term:     suite.testPeople[1].Cases[0].OnlineLpaId,
			expectedResponse: func() search.Response {
				hit, _ := personToJSON(suite.testPeople[1])

				return search.Response{
					Results: []json.RawMessage{hit},
					Aggregations: map[string]map[string]int{
						"personType": {
							"Type1": 1,
						},
					},
					Total: search.ResponseTotal{
						Count: 1,
						Exact: true,
					},
				}
			},
		},
		{
			scenario: "search by deputy number",
			term:     strconv.FormatInt(*suite.testPeople[1].DeputyNumber, 10),
			expectedResponse: func() search.Response {
				hit, _ := personToJSON(suite.testPeople[1])

				return search.Response{
					Results: []json.RawMessage{hit},
					Aggregations: map[string]map[string]int{
						"personType": {
							"Type1": 1,
						},
					},
					Total: search.ResponseTotal{
						Count: 1,
						Exact: true,
					},
				}
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.scenario, func() {
			suite.expectSearch("/persons/search", tc.term, tc.expectedResponse())
		})
	}
}

func (suite *EndToEndTestSuite) TestIndexAndSearchFirm() {
	suite.indexDocuments("/firms", firm.IndexRequest{Firms: suite.testFirms}, 2)

	testCases := []struct {
		scenario         string
		term             string
		expectedResponse func() search.Response
	}{
		{
			scenario: "search by firmname",
			term:     suite.testFirms[1].FirmName,
			expectedResponse: func() search.Response {
				hit, _ := firmToJSON(suite.testFirms[1])

				return search.Response{
					Results: []json.RawMessage{hit},
					Aggregations: map[string]map[string]int{
						"personType": {
							"Firm": 1,
						},
					},
					Total: search.ResponseTotal{
						Count: 1,
						Exact: true,
					},
				}
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.scenario, func() {
			suite.expectSearch("/firms/search", tc.term, tc.expectedResponse())
		})
	}
}

func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping end to end tests")
		return
	}

	suite.Run(t, new(EndToEndTestSuite))
}

func i64(i int) *int64 {
	x := int64(i)
	return &x
}

func doRequest(authHeader, path string, data interface{}) (*http.Response, error) {
	var buf bytes.Buffer
	err := json.NewEncoder(&buf).Encode(data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, "http://localhost:8000"+os.Getenv("PATH_PREFIX")+path, &buf) //nolint:gosec // this test intentionally trusts the env var
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)

	return http.DefaultClient.Do(req) //nolint:gosec // req has been constructed with trusted data
}
