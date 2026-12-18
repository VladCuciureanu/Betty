package domain

// Driver describes an installed optional device driver.
type Driver struct {
	Protocol    int
	ID          string
	Name        string
	Version     string
	Permissions []string
	// Match, when set, lists the hints that decide which devices Betty
	// offers the driver.
	Match *DriverMatch
}

// DriverMatch lists cheap hints about the devices a driver recognizes.
type DriverMatch struct {
	CompanyIDs   []uint16
	ServiceUUIDs []string
	NameContains []string
}

// DriverCheck is the result of one conformance check of a driver.
type DriverCheck struct {
	Name   string
	Passed bool
	Detail string
}
