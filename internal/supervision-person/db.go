package supervision_person

import (
	"github.com/jackc/pgx/v5"
	"github.com/ministryofjustice/opg-search-service/internal/index"
	"github.com/ministryofjustice/opg-search-service/internal/persondb"
)

type DB = persondb.DB

const filter = `p.type IN ('actor_client', 'actor_contact', 'actor_deputy')`

func NewDB(conn *pgx.Conn) *DB {
	return persondb.New(conn, filter, fromRecord)
}

func fromRecord(r persondb.Record) index.Indexable {
	p := Person{
		ID:               &r.ID,
		UID:              r.UID,
		Normalizeduid:    r.NormalizedUID,
		CaseRecNumber:    r.CaseRecNumber,
		DeputyNumber:     r.DeputyNumber,
		DeputyType:       r.DeputyType,
		Email:            r.Email,
		Dob:              r.Dob,
		Firstname:        r.Firstname,
		Middlenames:      r.Middlenames,
		Surname:          r.Surname,
		Previousnames:    r.Previousnames,
		Othernames:       r.Othernames,
		CompanyName:      r.CompanyName,
		OrganisationName: r.OrganisationName,
		Persontype:       resolvePersonType(r.Type),
	}
	for _, a := range r.Addresses {
		p.Addresses = append(p.Addresses, PersonAddress{Addresslines: a.Lines, Postcode: a.Postcode})
	}
	for _, number := range r.PhoneNumbers {
		p.Phonenumbers = append(p.Phonenumbers, PersonPhonenumber{Phonenumber: number})
	}
	for _, c := range r.Cases {
		p.Cases = append(p.Cases, PersonCase{
			UID:           c.UID,
			Normalizeduid: c.NormalizedUID,
			Caserecnumber: c.CaseRecNumber,
			Casetype:      c.Type,
			Casesubtype:   c.Subtype,
		})
	}
	return p
}

func resolvePersonType(t string) string {
	switch t {
	case "actor_client":
		return "Client"
	case "actor_contact":
		return "Contact"
	case "actor_deputy":
		return "Deputy"
	}
	return t
}
