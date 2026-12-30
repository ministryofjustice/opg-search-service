package persondb

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ministryofjustice/opg-search-service/internal/index"
)

type DB struct {
	conn    *pgx.Conn
	filter  string
	convert func(Record) index.Indexable
}

// New accepts a trusted SQL predicate owned by the calling package, never user input.
func New(conn *pgx.Conn, filter string, convert func(Record) index.Indexable) *DB {
	return &DB{conn: conn, filter: filter, convert: convert}
}

func (db *DB) QueryIDRange(ctx context.Context) (min, max int, err error) {
	query := `SELECT COALESCE(MIN(p.id), 0), COALESCE(MAX(p.id), 0) FROM persons p`
	if db.filter != "" {
		query += ` WHERE ` + db.filter
	}
	err = db.conn.QueryRow(ctx, query).Scan(&min, &max)
	return min, max, err
}

func (db *DB) QueryByID(ctx context.Context, results chan<- index.Indexable, from, to int) error {
	return db.query(ctx, results, `p.id >= $1 AND p.id <= $2`, from, to)
}

func (db *DB) QueryFromDate(ctx context.Context, results chan<- index.Indexable, from time.Time) error {
	return db.query(ctx, results, `p.updateddate >= $1`, from)
}

func (db *DB) query(ctx context.Context, results chan<- index.Indexable, where string, args ...interface{}) error {
	rows, err := db.conn.Query(ctx, db.makeQuery(where), args...)
	if err != nil {
		return err
	}
	return scan(ctx, rows, results, db.convert)
}

func (db *DB) makeQuery(where string) string {
	if db.filter != "" {
		where = "(" + db.filter + ") AND (" + where + ")"
	}
	return `SELECT p.id, p.uid, COALESCE(p.caserecnumber, ''), p.deputynumber, COALESCE(p.deputytype, ''),
		COALESCE(p.email, ''), COALESCE(TO_CHAR(p.dob, 'DD/MM/YYYY'), ''),
		COALESCE(p.firstname, ''), COALESCE(p.middlenames, ''), COALESCE(p.surname, ''),
		COALESCE(p.previousnames, ''), COALESCE(p.othernames, ''), COALESCE(p.companyname, ''),
		p.type, COALESCE(p.organisationname, ''),
		phonenumbers.id, COALESCE(phonenumbers.phone_number, ''),
		addresses.id, addresses.address_lines, COALESCE(addresses.postcode, ''),
		cases.id, cases.uid, COALESCE(cases.caserecnumber, ''), COALESCE(cases.onlinelpaid, ''),
		COALESCE(cases.batchid, ''), COALESCE(cases.casetype, ''), COALESCE(cases.casesubtype, '')
FROM persons p
LEFT JOIN phonenumbers ON p.id = phonenumbers.person_id
LEFT JOIN addresses ON p.id = addresses.person_id
LEFT JOIN person_caseitem ON p.id = person_caseitem.person_id
LEFT JOIN cases ON person_caseitem.caseitem_id = cases.id
WHERE ` + where + `
ORDER BY p.id`
}

type rowResult struct {
	person       Record
	phoneID      *int64
	phoneNumber  string
	addressID    *int64
	addressLines interface{}
	postcode     string
	caseID       *int64
	caseUID      *string
	personCase   Case
}

func (r *rowResult) scan(rows pgx.Rows) error {
	p, c := &r.person, &r.personCase
	return rows.Scan(&p.ID, &p.UID, &p.CaseRecNumber, &p.DeputyNumber, &p.DeputyType,
		&p.Email, &p.Dob, &p.Firstname, &p.Middlenames, &p.Surname,
		&p.Previousnames, &p.Othernames, &p.CompanyName, &p.Type, &p.OrganisationName,
		&r.phoneID, &r.phoneNumber, &r.addressID, &r.addressLines, &r.postcode,
		&r.caseID, &r.caseUID, &c.CaseRecNumber, &c.OnlineLpaID, &c.BatchID, &c.Type, &c.Subtype)
}

func scan(ctx context.Context, rows pgx.Rows, results chan<- index.Indexable, convert func(Record) index.Indexable) error {
	defer rows.Close()

	var current *Record
	var addresses, phones, cases map[int64]struct{}

	emit := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case results <- convert(*current):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row rowResult
		if err := row.scan(rows); err != nil {
			return err
		}

		if current == nil || current.ID != row.person.ID {
			if current != nil {
				if err := emit(); err != nil {
					return err
				}
			}
			current = &row.person
			var err error
			current.UID, current.NormalizedUID, err = normalizeUID(current.UID)
			if err != nil {
				return fmt.Errorf("person %d: %w", current.ID, err)
			}
			addresses, phones, cases = map[int64]struct{}{}, map[int64]struct{}{}, map[int64]struct{}{}
		}

		if row.addressID != nil && !seen(addresses, *row.addressID) {
			lines, err := getAddressLines(row.addressLines)
			if err != nil {
				return fmt.Errorf("person %d address %d: %w", current.ID, *row.addressID, err)
			}
			current.Addresses = append(current.Addresses, Address{Lines: lines, Postcode: row.postcode})
		}
		if row.phoneID != nil && !seen(phones, *row.phoneID) {
			current.PhoneNumbers = append(current.PhoneNumbers, row.phoneNumber)
		}
		if row.caseID != nil && !seen(cases, *row.caseID) {
			if row.caseUID == nil {
				return fmt.Errorf("person %d case %d: missing UID", current.ID, *row.caseID)
			}
			var err error
			row.personCase.UID, row.personCase.NormalizedUID, err = normalizeUID(*row.caseUID)
			if err != nil {
				return fmt.Errorf("person %d case %d: %w", current.ID, *row.caseID, err)
			}
			current.Cases = append(current.Cases, row.personCase)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if current != nil {
		return emit()
	}
	return ctx.Err()
}

func seen(ids map[int64]struct{}, id int64) bool {
	_, exists := ids[id]
	ids[id] = struct{}{}
	return exists
}

func normalizeUID(uid string) (string, int64, error) {
	if strings.HasPrefix(uid, "M-") {
		return uid, 0, nil
	}

	normalized, err := strconv.ParseInt(uid, 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("invalid UID %q: %w", uid, err)
	}
	if len(uid) == 12 {
		uid = fmt.Sprintf("%s-%s-%s", uid[:4], uid[4:8], uid[8:])
	}
	return uid, normalized, nil
}

func getAddressLines(lines interface{}) ([]string, error) {
	var values []interface{}
	switch v := lines.(type) {
	case nil:
		return nil, nil
	case []interface{}:
		values = v
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for key := range v {
			if _, err := strconv.Atoi(key); err == nil {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			values = append(values, v[key])
		}
	default:
		return nil, fmt.Errorf("unexpected address lines type %T", lines)
	}

	result := []string{}
	for _, value := range values {
		if value == nil {
			continue
		}
		line, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected address line type %T", value)
		}
		if line != "" {
			result = append(result, line)
		}
	}
	return result, nil
}
