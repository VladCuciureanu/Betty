package domain

// Match describes one candidate of an ambiguous device query.
type Match struct {
	ID        string
	Name      string
	Paired    bool
	Connected bool
}

// AmbiguityDetails is the Details of a CodeAmbiguous error.
type AmbiguityDetails struct {
	Query   string
	Matches []Match
}
