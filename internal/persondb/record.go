package persondb

// Record is a person assembled from Sirius, not an indexed document.
type Record struct {
	ID               int64
	UID              string
	NormalizedUID    int64
	CaseRecNumber    string
	DeputyNumber     *int64
	DeputyType       string
	Email            string
	Dob              string
	Firstname        string
	Middlenames      string
	Surname          string
	Previousnames    string
	Othernames       string
	CompanyName      string
	Type             string
	OrganisationName string
	Addresses        []Address
	PhoneNumbers     []string
	Cases            []Case
}

type Address struct {
	Lines    []string
	Postcode string
}

type Case struct {
	UID           string
	NormalizedUID int64
	CaseRecNumber string
	OnlineLpaID   string
	BatchID       string
	Type          string
	Subtype       string
}
