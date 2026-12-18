package domain

import (
	"time"
)

type Transport string

const (
	TransportOS      Transport = "os"
	TransportBLE     Transport = "ble"
	TransportClassic Transport = "classic"
)

type Endpoint struct {
	ID        string
	Transport Transport
	Address   string
}

type Device struct {
	ID        string
	Name      string
	Paired    bool
	Connected bool
	RSSI      *int16
	// VendorID and ProductID come from the device's Device ID record. The
	// vendor ID may be a Bluetooth SIG company ID or a USB vendor ID.
	VendorID         *uint16
	ProductID        *uint16
	Services         []string
	Information      map[string]string
	ManufacturerData []ManufacturerData
	ServiceData      []ServiceData
	Identification   *Identification
	PossibleMatches  []string
	Properties       map[string]Property
	Capabilities     map[string]DeviceCapability
	Endpoints        []Endpoint
	LastSeenAt       *time.Time
}

// Advertised reports whether d carries advertisement data, which only a
// scan or an advertising device provides.
func (d Device) Advertised() bool {
	return len(d.ManufacturerData) > 0 || len(d.ServiceData) > 0
}

type ManufacturerData struct {
	CompanyID uint16
	Data      string
}
type ServiceData struct {
	UUID string
	Data string
}
type Identification struct {
	Vendor     string
	Family     string
	Model      string
	Confidence string
}
type Property struct {
	Value      Value
	Unit       string
	Display    string
	Estimated  bool
	Resolution int
	Verified   bool
	Correlated bool
	// Source is what reported the value.
	Source Source
}

// CapabilityStatus says whether a capability can be used now.
type CapabilityStatus string

const (
	StatusAvailable   CapabilityStatus = "available"
	StatusPlanned     CapabilityStatus = "planned"
	StatusUnsupported CapabilityStatus = "unsupported"
)

// ValueKind is the type of a capability's value.
type ValueKind string

const (
	KindBattery ValueKind = "battery"
	KindEnum    ValueKind = "enum"
	KindBoolean ValueKind = "boolean"
	KindInteger ValueKind = "integer"
	KindNumber  ValueKind = "number"
	KindString  ValueKind = "string"
)

type DeviceCapability struct {
	Status   CapabilityStatus
	Kind     ValueKind
	Readable bool
	Writable bool
	Values   []string
	Minimum  *float64
	Maximum  *float64
	Step     *float64
	Reason   string
	// RequiresConnection: the capability works only while the device is
	// connected.
	RequiresConnection bool
}

type Support string

const (
	Supported          Support = "supported"
	Unsupported        Support = "unsupported"
	PermissionRequired Support = "permission-required"
)

type Capabilities struct {
	Scan       Support
	Pair       Support
	Unpair     Support
	Connect    Support
	Disconnect Support
	GATT       Support
}
