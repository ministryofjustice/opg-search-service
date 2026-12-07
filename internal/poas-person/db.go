package poas_person

import (
	"github.com/jackc/pgx/v5"
	"github.com/ministryofjustice/opg-search-service/internal/index"
	"github.com/ministryofjustice/opg-search-service/internal/persondb"
)

type DB = persondb.DB

const filter = `p.type IN ('lpa_attorney', 'lpa_replacement_attorney', 'lpa_trust_corporation', 'lpa_correspondent', 'lpa_donor', 'lpa_notified_person', 'lpa_certificate_provider', 'actor_feepayer', 'actor_non_case_contact')`

func NewDB(conn *pgx.Conn) *DB {
	return persondb.New(conn, filter, fromRecord)
}

func fromRecord(r persondb.Record) index.Indexable {
	p := Person{
		ID:               &r.ID,
		UID:              r.UID,
		Normalizeduid:    r.NormalizedUID,
		CaseRecNumber:    r.CaseRecNumber,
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
			OnlineLpaId:   c.OnlineLpaID,
			Batchid:       c.BatchID,
			Casetype:      c.Type,
			Casesubtype:   c.Subtype,
		})
	}
	return p
}

func resolvePersonType(t string) string {
	switch t {
	case "lpa_attorney":
		return "Attorney"
	case "lpa_replacement_attorney":
		return "Replacement Attorney"
	case "lpa_trust_corporation":
		return "Trust Corporation"
	case "lpa_correspondent":
		return "Correspondent"
	case "lpa_donor":
		return "Donor"
	case "lpa_notified_person":
		return "Notified Person"
	case "lpa_certificate_provider":
		return "Certificate Provider"
	case "actor_feepayer":
		return "Fee Payer"
	case "actor_non_case_contact":
		return "Non Case Contact"
	}
	return t
}
