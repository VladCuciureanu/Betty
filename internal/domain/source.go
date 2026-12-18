package domain

// SourceKind says what reported a property value.
type SourceKind string

const (
	// SourceSystem is the operating system: its Bluetooth stack, HID
	// battery reports or system_profiler.
	SourceSystem SourceKind = "system"
	// SourceGATT is a standard GATT profile Betty read from the device.
	SourceGATT SourceKind = "gatt"
	// SourceDriver is a driver; Source.Driver names it.
	SourceDriver SourceKind = "driver"
)

// Source is what reported a property value. The zero Source is unknown.
type Source struct {
	Kind SourceKind
	// Driver is the driver's ID when Kind is SourceDriver.
	Driver string
}

// DriverSource is the source of a value driver id reported.
func DriverSource(id string) Source { return Source{Kind: SourceDriver, Driver: id} }

// IsZero reports whether the source is unknown.
func (s Source) IsZero() bool { return s == Source{} }

func (s Source) String() string {
	switch {
	case s.IsZero():
		return "an unknown source"
	case s.Kind == SourceDriver:
		return "driver " + s.Driver
	}
	return string(s.Kind)
}

// Trust ranks how far a value can be relied on, whatever its source. A
// value read from the device itself outranks one correlated from another
// endpoint, which may belong to a different device nearby; then an exact
// value outranks an estimate.
func (p Property) Trust() int {
	trust := 0
	if !p.Correlated {
		trust += 2
	}
	if !p.Estimated {
		trust++
	}
	return trust
}

// Supersedes reports whether p should replace current as a device's value
// of the same property: a newer report replaces one it is at least as
// trustworthy as, never one it is less trustworthy than.
func (p Property) Supersedes(current Property) bool { return p.Trust() >= current.Trust() }
