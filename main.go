package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/gorilla/mux"
	"github.com/ministryofjustice/opg-search-service/internal/cache"
	"github.com/ministryofjustice/opg-search-service/internal/cmd"
	"github.com/ministryofjustice/opg-search-service/internal/digitallpa"
	"github.com/ministryofjustice/opg-search-service/internal/elasticsearch"
	"github.com/ministryofjustice/opg-search-service/internal/firm"
	"github.com/ministryofjustice/opg-search-service/internal/index"
	"github.com/ministryofjustice/opg-search-service/internal/middleware"
	"github.com/ministryofjustice/opg-search-service/internal/person"
	poasperson "github.com/ministryofjustice/opg-search-service/internal/poas-person"
	"github.com/ministryofjustice/opg-search-service/internal/remove"
	"github.com/ministryofjustice/opg-search-service/internal/search"
	supervisionperson "github.com/ministryofjustice/opg-search-service/internal/supervision-person"
	"github.com/sirupsen/logrus"
)

func createIndexAndAlias(esClient *elasticsearch.Client, indexConfig cmd.IndexConfig, l *logrus.Logger) []string {
	ctx := context.Background()
	if err := esClient.CreateIndex(ctx, indexConfig.Name, indexConfig.Config, false); err != nil {
		l.Fatal(err)
	}

	aliasedIndex, err := esClient.ResolveAlias(ctx, indexConfig.Alias)
	if err == elasticsearch.ErrAliasMissing {
		if err := esClient.CreateAlias(ctx, indexConfig.Alias, indexConfig.Name); err != nil {
			l.Fatal(err)
		}
		aliasedIndex = indexConfig.Name
	} else if err != nil {
		l.Fatal(err)
	}

	currentIndices := []string{indexConfig.Alias}
	if aliasedIndex != indexConfig.Name {
		currentIndices = append(currentIndices, indexConfig.Name)
	}

	l.Println("indexing to", currentIndices)

	return currentIndices
}

func main() {
	ctx := context.Background()
	l := logrus.New()
	l.SetFormatter(&logrus.JSONFormatter{})

	// create indices for entities
	personIndexConfig := cmd.NewIndexConfig(person.IndexConfig, person.AliasName, l)
	poasPersonIndexConfig := cmd.NewIndexConfig(poasperson.IndexConfig, poasperson.AliasName, l)
	supervisionPersonIndexConfig := cmd.NewIndexConfig(supervisionperson.IndexConfig, supervisionperson.AliasName, l)
	firmIndexConfig := cmd.NewIndexConfig(firm.IndexConfig, firm.AliasName, l)
	digitallpaIndexConfig := cmd.NewIndexConfig(digitallpa.IndexConfig, digitallpa.AliasName, l)

	currentIndices := []cmd.IndexConfig{
		personIndexConfig,
		poasPersonIndexConfig,
		supervisionPersonIndexConfig,
		firmIndexConfig,
		digitallpaIndexConfig,
	}

	cfg, err := awsConfig(ctx)
	if err != nil {
		l.Fatal(err)
	}

	secretsCache := cache.New(cfg)

	esClient, err := elasticsearch.NewClient(&http.Client{}, l, cfg)
	if err != nil {
		l.Fatal(err)
	}

	cmd.Run(l,
		cmd.NewHealthCheck(l),
		cmd.NewCreateIndices(esClient, currentIndices),
		cmd.NewIndex(l, esClient, secretsCache, currentIndices),
		cmd.NewUpdateAlias(l, esClient, currentIndices),
		cmd.NewCleanupIndices(l, esClient, currentIndices),
	)

	personIndices := createIndexAndAlias(esClient, personIndexConfig, l)
	poasPersonIndices := createIndexAndAlias(esClient, poasPersonIndexConfig, l)
	supervisionPersonIndices := createIndexAndAlias(esClient, supervisionPersonIndexConfig, l)
	firmIndices := createIndexAndAlias(esClient, firmIndexConfig, l)
	digitalLpaIndices := createIndexAndAlias(esClient, digitallpaIndexConfig, l)

	// Create new serveMux
	sm := mux.NewRouter().PathPrefix(os.Getenv("PATH_PREFIX")).Subrouter()

	// swagger:operation GET /health-check health-check
	// Check if the service is up and running
	// ---
	// responses:
	//   '200':
	//     description: Search service is up and running
	//   '404':
	//     description: Not found
	sm.HandleFunc("/health-check", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Create a sub-router for protected handlers
	postRouter := sm.Methods(http.MethodPost).Subrouter()
	postRouter.Use(middleware.JwtVerify(secretsCache, l))
	postRouter.Use(middleware.ContentType())

	// Register protected handlers

	// swagger:operation POST /persons post-persons
	// Index one or many Persons
	// ---
	// consumes:
	// - application/json
	// produces:
	// - application/json
	// parameters:
	// - in: "body"
	//   name: "body"
	//   description: ""
	//   required: true
	//   schema:
	//     type: object
	//     properties:
	//       persons:
	//         type: array
	//         items:
	//           type: object
	//           properties:
	//             id:
	//               type: integer
	//               format: int64
	//             uId:
	//               type: string
	//             normalizedUid:
	//               type: integer
	//               format: int64
	//             sageId:
	//               type: string
	//             caseRecNumber:
	//               type: string
	//             deputyNumber:
	//               type: integer
	//               format: int64
	//             workPhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             homePhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             mobilePhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             email:
	//               type: string
	//             dob:
	//               type: string
	//             firstname:
	//               type: string
	//             middlenames:
	//               type: string
	//             surname:
	//               type: string
	//             companyName:
	//               type: string
	//             addressLine1:
	//               type: string
	//             addressLine2:
	//               type: string
	//             addressLine3:
	//               type: string
	//             town:
	//               type: string
	//             county:
	//               type: string
	//             postcode:
	//               type: string
	//             country:
	//               type: string
	//             isAirmailRequired:
	//               type: boolean
	//             addresses:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   addressLines:
	//                     type: array
	//                     items:
	//                       type: string
	//                   postcode:
	//                     type: string
	//                   className:
	//                     type: string
	//             phoneNumber:
	//               type: string
	//             phoneNumbers:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   id:
	//                     type: integer
	//                     format: int32
	//                   phoneNumber:
	//                     type: string
	//                   type:
	//                     type: string
	//                   default:
	//                     type: boolean
	//                   className:
	//                     type: string
	//             personType:
	//               type: string
	//             cases:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   uId:
	//                     type: string
	//                   normalizedUid:
	//                     type: integer
	//                     format: int64
	//                   caseRecNumber:
	//                     type: string
	//                   onlineLpaId:
	//                     type: string
	//                   batchId:
	//                     type: string
	//                   className:
	//                     type: string
	//                   caseType:
	//                     type: string
	//                   caseSubtype:
	//                     type: string
	//             orders:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   order:
	//                     type: object
	//                     properties:
	//                       uId:
	//                         type: string
	//                       normalizedUid:
	//                         type: integer
	//                         format: int64
	//                       caseRecNumber:
	//                         type: string
	//                       batchId:
	//                         type: string
	//                       className:
	//                         type: string
	//                   className:
	//                     type: string
	//             className:
	//               type: string
	// responses:
	//   '202':
	//     description: The request has been handled and individual index responses are included in the response body
	//     schema:
	//       type: object
	//       properties:
	//         successful:
	//           type: integer
	//           format: int64
	//         failed:
	//           type: integer
	//           format: int64
	//         errors:
	//           type: array
	//           items:
	//             type: string
	//         results:
	//           type: array
	//           items:
	//             type: object
	//             properties:
	//               id:
	//                 type: integer
	//                 format: int64
	//               statusCode:
	//                 type: integer
	//               message:
	//                 type: string
	//   '400':
	//     description: Request failed validation
	//     schema:
	//       type: object
	//       properties:
	//         message:
	//           type: string
	//         errors:
	//           type: array
	//           items:
	//             type: object
	//             properties:
	//               name:
	//                 type: string
	//               description:
	//                 type: string
	//   '404':
	//     description: Not found
	//   '500':
	//     description: Unexpected error occurred
	postRouter.Handle("/persons", index.NewHandler(l, esClient, personIndices, person.ParseIndexRequest))
	postRouter.Handle("/persons/search", search.NewHandler(l, esClient, search.PrepareQueryForPerson))

	// swagger:operation POST /poas-persons post-poas-persons
	// Index one or many POAS Persons
	// ---
	// consumes:
	// - application/json
	// produces:
	// - application/json
	// parameters:
	// - in: "body"
	//   name: "body"
	//   description: ""
	//   required: true
	//   schema:
	//     type: object
	//     properties:
	//       persons:
	//         type: array
	//         items:
	//           type: object
	//           properties:
	//             id:
	//               type: integer
	//               format: int64
	//             uId:
	//               type: string
	//             normalizedUid:
	//               type: integer
	//               format: int64
	//             sageId:
	//               type: string
	//             caseRecNumber:
	//               type: string
	//             workPhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             homePhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             mobilePhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             email:
	//               type: string
	//             dob:
	//               type: string
	//             firstname:
	//               type: string
	//             middlenames:
	//               type: string
	//             surname:
	//               type: string
	//             companyName:
	//               type: string
	//             addressLine1:
	//               type: string
	//             addressLine2:
	//               type: string
	//             addressLine3:
	//               type: string
	//             town:
	//               type: string
	//             county:
	//               type: string
	//             postcode:
	//               type: string
	//             country:
	//               type: string
	//             isAirmailRequired:
	//               type: boolean
	//             addresses:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   addressLines:
	//                     type: array
	//                     items:
	//                       type: string
	//                   postcode:
	//                     type: string
	//                   className:
	//                     type: string
	//             phoneNumber:
	//               type: string
	//             phoneNumbers:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   id:
	//                     type: integer
	//                     format: int32
	//                   phoneNumber:
	//                     type: string
	//                   type:
	//                     type: string
	//                   default:
	//                     type: boolean
	//                   className:
	//                     type: string
	//             personType:
	//               type: string
	//             cases:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   uId:
	//                     type: string
	//                   normalizedUid:
	//                     type: integer
	//                     format: int64
	//                   caseRecNumber:
	//                     type: string
	//                   onlineLpaId:
	//                     type: string
	//                   batchId:
	//                     type: string
	//                   className:
	//                     type: string
	//                   caseType:
	//                     type: string
	//                   caseSubtype:
	//                     type: string
	//             className:
	//               type: string
	// responses:
	//   '202':
	//     description: The request has been handled and individual index responses are included in the response body
	//     schema:
	//       type: object
	//       properties:
	//         successful:
	//           type: integer
	//           format: int64
	//         failed:
	//           type: integer
	//           format: int64
	//         errors:
	//           type: array
	//           items:
	//             type: string
	//         results:
	//           type: array
	//           items:
	//             type: object
	//             properties:
	//               id:
	//                 type: integer
	//                 format: int64
	//               statusCode:
	//                 type: integer
	//               message:
	//                 type: string
	//   '400':
	//     description: Request failed validation
	//     schema:
	//       type: object
	//       properties:
	//         message:
	//           type: string
	//         errors:
	//           type: array
	//           items:
	//             type: object
	//             properties:
	//               name:
	//                 type: string
	//               description:
	//                 type: string
	//   '404':
	//     description: Not found
	//   '500':
	//     description: Unexpected error occurred
	postRouter.Handle("/poas-persons", index.NewHandler(l, esClient, poasPersonIndices, poasperson.ParseIndexRequest))
	postRouter.Handle("/poas-persons/search", search.NewHandler(l, esClient, search.PrepareQueryForPOASPerson))

	// swagger:operation POST /supervision-persons post-supervision-persons
	// Index one or many Supervision Persons
	// ---
	// consumes:
	// - application/json
	// produces:
	// - application/json
	// parameters:
	// - in: "body"
	//   name: "body"
	//   description: ""
	//   required: true
	//   schema:
	//     type: object
	//     properties:
	//       persons:
	//         type: array
	//         items:
	//           type: object
	//           properties:
	//             id:
	//               type: integer
	//               format: int64
	//             uId:
	//               type: string
	//             normalizedUid:
	//               type: integer
	//               format: int64
	//             caseRecNumber:
	//               type: string
	//             deputyNumber:
	//               type: integer
	//               format: int64
	//             workPhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             homePhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             mobilePhoneNumber:
	//               type: object
	//               properties:
	//                 id:
	//                   type: integer
	//                   format: int32
	//                 phoneNumber:
	//                   type: string
	//                 type:
	//                   type: string
	//                 default:
	//                   type: boolean
	//                 className:
	//                   type: string
	//             email:
	//               type: string
	//             dob:
	//               type: string
	//             firstname:
	//               type: string
	//             middlenames:
	//               type: string
	//             surname:
	//               type: string
	//             companyName:
	//               type: string
	//             addressLine1:
	//               type: string
	//             addressLine2:
	//               type: string
	//             addressLine3:
	//               type: string
	//             town:
	//               type: string
	//             county:
	//               type: string
	//             postcode:
	//               type: string
	//             country:
	//               type: string
	//             isAirmailRequired:
	//               type: boolean
	//             addresses:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   addressLines:
	//                     type: array
	//                     items:
	//                       type: string
	//                   postcode:
	//                     type: string
	//                   className:
	//                     type: string
	//             phoneNumber:
	//               type: string
	//             phoneNumbers:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   id:
	//                     type: integer
	//                     format: int32
	//                   phoneNumber:
	//                     type: string
	//                   type:
	//                     type: string
	//                   default:
	//                     type: boolean
	//                   className:
	//                     type: string
	//             personType:
	//               type: string
	//             deputyType:
	//               type: string
	//             cases:
	//               type: array
	//               items:
	//                 type: object
	//                 properties:
	//                   uId:
	//                     type: string
	//                   normalizedUid:
	//                     type: integer
	//                     format: int64
	//                   caseRecNumber:
	//                     type: string
	//                   className:
	//                     type: string
	//                   caseType:
	//                     type: string
	//                   caseSubtype:
	//                     type: string
	//             className:
	//               type: string
	// responses:
	//   '202':
	//     description: The request has been handled and individual index responses are included in the response body
	//     schema:
	//       type: object
	//       properties:
	//         successful:
	//           type: integer
	//           format: int64
	//         failed:
	//           type: integer
	//           format: int64
	//         errors:
	//           type: array
	//           items:
	//             type: string
	//         results:
	//           type: array
	//           items:
	//             type: object
	//             properties:
	//               id:
	//                 type: integer
	//                 format: int64
	//               statusCode:
	//                 type: integer
	//               message:
	//                 type: string
	//   '400':
	//     description: Request failed validation
	//     schema:
	//       type: object
	//       properties:
	//         message:
	//           type: string
	//         errors:
	//           type: array
	//           items:
	//             type: object
	//             properties:
	//               name:
	//                 type: string
	//               description:
	//                 type: string
	//   '404':
	//     description: Not found
	//   '500':
	//     description: Unexpected error occurred
	postRouter.Handle("/supervision-persons", index.NewHandler(l, esClient, supervisionPersonIndices, supervisionperson.ParseIndexRequest))
	postRouter.Handle("/supervision-persons/search", search.NewHandler(l, esClient, search.PrepareQueryForSupervisionPerson))

	postRouter.Handle("/deputies/search", search.NewHandler(l, esClient, search.PrepareQueryForDeputy))

	postRouter.Handle("/digitalLpa", index.NewHandler(l, esClient, digitalLpaIndices, digitallpa.ParseIndexRequest))
	postRouter.Handle("/digitalLpa/search", search.NewHandler(l, esClient, search.PrepareQueryForDigitalLpa))

	postRouter.Handle("/firms", index.NewHandler(l, esClient, firmIndices, firm.ParseIndexRequest))
	postRouter.Handle("/firms/search", search.NewHandler(l, esClient, search.PrepareQueryForFirm))

	postRouter.Handle("/searchAll", search.NewHandler(l, esClient, search.PrepareQueryForAll))

	deleteRouter := sm.Methods(http.MethodDelete).Subrouter()
	deleteRouter.Use(middleware.JwtVerify(secretsCache, l))
	deleteRouter.Use(middleware.ContentType())

	// swagger:operation DELETE /persons/:uid delete-person
	// Delete a person
	// ---
	// consumes:
	// - application/json
	// produces:
	// - application/json
	// parameters:
	// - in: path
	//   name: uid
	//   description: ""
	//   required: true
	//   schema:
	//     type: integer
	//     format: string
	//     pattern: "^\\d{4}-\\d{4}-\\d{4}$"
	// responses:
	//   '200':
	//     description: The person has been deleted
	//   '400':
	//     description: The person could not be found
	//     schema:
	//       type: object
	//       properties:
	//         message:
	//           type: string
	//   '500':
	//     description: Unexpected error occurred
	deleteRouter.Handle("/persons/{uid:\\d{4}-\\d{4}-\\d{4}}", remove.NewHandler(l, esClient, []string{person.AliasName}))

	w := l.Writer()
	defer w.Close() //nolint:errcheck // no need to check error when closing logger

	s := &http.Server{
		Addr:              ":8000",           // configure the bind address
		Handler:           sm,                // set the default handler
		ErrorLog:          log.New(w, "", 0), // Set the logger for the server
		IdleTimeout:       120 * time.Second, // max time for connections using TCP Keep-Alive
		ReadHeaderTimeout: 2 * time.Second,   // max time allowed to read request headers
		ReadTimeout:       1 * time.Second,   // max time to read request from the client
		WriteTimeout:      1 * time.Minute,   // max time to write response to the client
	}

	// start the server
	go func() {
		err := s.ListenAndServe()
		if err != nil {
			l.Fatal(err)
		}
	}()

	// Gracefully shutdown when signal received
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)

	sig := <-c
	l.Println("Received terminate, graceful shutdown", sig)

	tc, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer func() {
		cancel()
	}()

	err = s.Shutdown(tc)
	if err != nil {
		l.Fatal(err)
	}
}

func awsConfig(ctx context.Context) (*aws.Config, error) {
	awsRegion := "eu-west-1"
	if region, ok := os.LookupEnv("AWS_REGION"); ok {
		awsRegion = region
	}

	cfg, err := config.LoadDefaultConfig(
		ctx,
		config.WithRegion(awsRegion),
	)
	if err != nil {
		return nil, err
	}

	if iamRole, ok := os.LookupEnv("AWS_IAM_ROLE"); ok {
		client := sts.NewFromConfig(cfg)
		cfg.Credentials = stscreds.NewAssumeRoleProvider(client, iamRole)
	}

	if endpoint, ok := os.LookupEnv("AWS_SECRETS_MANAGER_ENDPOINT"); ok {
		cfg.BaseEndpoint = &endpoint
	}

	return &cfg, nil
}
