// Package driver defines Betty's versioned external-driver wire protocol.
package driver

import (
	"encoding/json"
	"fmt"
	"strings"
)

const Version = 1

type Manifest struct {
	Protocol    int      `json:"protocol"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Permissions []string `json:"permissions,omitempty"`
	// Match, when set, limits the requests Betty sends this driver to those
	// with a device it may recognize. Without it the driver gets every
	// request.
	Match *Match `json:"match,omitempty"`
}

// Match lists cheap hints about the devices a driver recognizes. A device
// matches when any one hint does. Hints only decide whether Betty starts the
// driver; the driver still receives every device in the request.
type Match struct {
	// CompanyIDs are Bluetooth SIG company identifiers in manufacturer data.
	CompanyIDs []uint16 `json:"company_ids,omitempty"`
	// ServiceUUIDs are advertised or SDP service UUIDs, or service-data
	// UUIDs, as 16-bit ("180f") or 128-bit UUIDs.
	ServiceUUIDs []string `json:"service_uuids,omitempty"`
	// NameContains are case-insensitive substrings of the device name.
	NameContains []string `json:"name_contains,omitempty"`
}
type Request struct {
	Protocol int             `json:"protocol"`
	Type     string          `json:"type,omitempty"`
	ID       string          `json:"id,omitempty"`
	Method   string          `json:"method"`
	Purpose  string          `json:"purpose,omitempty"`
	DeviceID string          `json:"device_id,omitempty"`
	Property string          `json:"property,omitempty"`
	Value    json.RawMessage `json:"value,omitempty"`
	Devices  []Device        `json:"devices"`
	// Host says what Betty can do for the driver on this machine. Older
	// hosts omit it.
	Host *HostInfo `json:"host,omitempty"`
}

// HostInfo describes the host a request comes from.
type HostInfo struct {
	// Unavailable lists the channels the host knows it cannot open, so a
	// driver need not try them. A channel that is not listed may still
	// fail to open.
	Unavailable []UnavailableChannel `json:"unavailable,omitempty"`
}

// UnavailableChannel is a kind of channel the host cannot open.
type UnavailableChannel struct {
	// Channel is the host call family, named as its permission:
	// PermissionL2CAP, PermissionRFCOMM, PermissionGATT or PermissionHID.
	Channel string `json:"channel"`
	// PSM narrows an L2CAP entry to one PSM. Zero covers every PSM.
	PSM uint16 `json:"psm,omitempty"`
	// Reason says why, for people.
	Reason string `json:"reason"`
}

// Covers reports whether u rules out opening channel, and for L2CAP the
// given PSM.
func (u UnavailableChannel) Covers(channel string, psm uint16) bool {
	return u.Channel == channel && (u.PSM == 0 || u.PSM == psm)
}

type Response struct {
	Protocol    int                   `json:"protocol"`
	Type        string                `json:"type,omitempty"`
	ID          string                `json:"id,omitempty"`
	Enrichments map[string]Enrichment `json:"enrichments,omitempty"`
	Error       string                `json:"error,omitempty"`
	ErrorCode   string                `json:"error_code,omitempty"`
	Details     any                   `json:"details,omitempty"`
}
type Message struct {
	Protocol  int             `json:"protocol"`
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	ErrorCode string          `json:"error_code,omitempty"`
	Details   any             `json:"details,omitempty"`
}

type RemoteError struct {
	Code    string
	Message string
	Details any
}

func (e *RemoteError) Error() string { return e.Message }

const (
	TypeRequest      = "request"
	TypeResponse     = "response"
	TypeHostRequest  = "host_request"
	TypeHostResponse = "host_response"
	// TypeEvent carries one change during a watch request. It has the
	// request's ID and the enrichments of a response.
	TypeEvent = "event"
)
const (
	HostL2CAPOpen   = "l2cap.open"
	HostL2CAPRead   = "l2cap.read"
	HostL2CAPWrite  = "l2cap.write"
	HostL2CAPClose  = "l2cap.close"
	HostRFCOMMOpen  = "rfcomm.open"
	HostRFCOMMRead  = "rfcomm.read"
	HostRFCOMMWrite = "rfcomm.write"
	HostRFCOMMClose = "rfcomm.close"
	HostStorageGet  = "storage.get"
	HostStorageSet  = "storage.set"

	HostGATTServices    = "gatt.services"
	HostGATTRead        = "gatt.read"
	HostGATTWrite       = "gatt.write"
	HostGATTSubscribe   = "gatt.subscribe"
	HostGATTNext        = "gatt.next"
	HostGATTUnsubscribe = "gatt.unsubscribe"

	HostHIDOpen       = "hid.open"
	HostHIDRead       = "hid.read"
	HostHIDGetFeature = "hid.get_feature"
	HostHIDClose      = "hid.close"
)

type Device struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
	RSSI      *int16 `json:"rssi,omitempty"`
	// VendorID and ProductID come from the device's Device ID record, when
	// the OS reports it. The vendor ID may be a Bluetooth SIG company ID or a
	// USB vendor ID, so it is not compared with CompanyIDs.
	VendorID         *uint16            `json:"vendor_id,omitempty"`
	ProductID        *uint16            `json:"product_id,omitempty"`
	Services         []string           `json:"services,omitempty"`
	ManufacturerData []ManufacturerData `json:"manufacturer_data,omitempty"`
	ServiceData      []ServiceData      `json:"service_data,omitempty"`
	Endpoints        []Endpoint         `json:"endpoints"`
	PossibleMatches  []string           `json:"possible_matches,omitempty"`
}
type Endpoint struct {
	ID        string `json:"id"`
	Transport string `json:"transport"`
	Address   string `json:"address,omitempty"`
}
type ManufacturerData struct {
	CompanyID uint16 `json:"company_id"`
	Data      string `json:"data"`
}
type ServiceData struct {
	UUID string `json:"uuid"`
	Data string `json:"data"`
}
type Identification struct {
	Vendor     string `json:"vendor"`
	Family     string `json:"family"`
	Model      string `json:"model,omitempty"`
	Confidence string `json:"confidence"`
}
type Property struct {
	Value      json.RawMessage `json:"value"`
	Unit       string          `json:"unit,omitempty"`
	Display    string          `json:"display,omitempty"`
	Estimated  bool            `json:"estimated,omitempty"`
	Resolution int             `json:"resolution,omitempty"`
	// Verified marks a set result as read back from the device after the
	// write, rather than the value that was requested.
	Verified bool `json:"verified,omitempty"`
	// Correlated marks a value read from another endpoint in the device's
	// possible matches, not from the device itself: a likely match, not a
	// proven one.
	Correlated bool `json:"correlated,omitempty"`
}

// BatteryValue is the value of the standard battery property. A device with
// one battery sets Level, and optionally Charging and Status, which mean the
// same as in a BatteryComponent. A device with independently reported parts
// sets Left, Right and Case instead. Unavailable parts are left nil; never
// report them as 0%.
type BatteryValue struct {
	Level    *int              `json:"level,omitempty"`
	Charging bool              `json:"charging,omitempty"`
	Status   string            `json:"status,omitempty"`
	Left     *BatteryComponent `json:"left,omitempty"`
	Right    *BatteryComponent `json:"right,omitempty"`
	Case     *BatteryComponent `json:"case,omitempty"`
}

// SingleBattery returns the value of a device with one battery.
func SingleBattery(component BatteryComponent) BatteryValue {
	level := component.Level
	return BatteryValue{Level: &level, Charging: component.Charging, Status: component.Status}
}

// Property returns v as an exact battery property, in percent.
func (v BatteryValue) Property() Property {
	raw, _ := json.Marshal(v)
	return Property{Value: raw, Unit: "%", Display: v.Display()}
}

// Estimate returns v as a battery property estimated to within resolution
// percent.
func (v BatteryValue) Estimate(resolution int) Property {
	p := v.Property()
	p.Estimated, p.Resolution = true, resolution
	return p
}

// Display renders the value for people, for example "80% charging" or
// "left 89% · right 88% · case 42%".
func (v BatteryValue) Display() string {
	part := func(name string, level int, charging bool) string {
		value := fmt.Sprintf("%d%%", level)
		if name != "" {
			value = name + " " + value
		}
		if charging {
			value += " charging"
		}
		return value
	}
	var parts []string
	if v.Level != nil {
		parts = append(parts, part("", *v.Level, v.Charging))
	}
	for _, component := range []struct {
		name  string
		value *BatteryComponent
	}{{"left", v.Left}, {"right", v.Right}, {"case", v.Case}} {
		if component.value != nil {
			parts = append(parts, part(component.name, component.value.Level, component.value.Charging))
		}
	}
	return strings.Join(parts, " · ")
}

type BatteryComponent struct {
	Level    int    `json:"level"`
	Charging bool   `json:"charging,omitempty"`
	Status   string `json:"status,omitempty"`
}

// Capability describes a named device feature independently of the transport
// used to implement it. A planned capability is deliberately not available:
// clients must not offer reads or writes until a driver reports "available".
type Capability struct {
	Status   string   `json:"status"`
	Kind     string   `json:"type,omitempty"`
	Readable bool     `json:"readable,omitempty"`
	Writable bool     `json:"writable,omitempty"`
	Values   []string `json:"values,omitempty"`
	Minimum  *float64 `json:"minimum,omitempty"`
	Maximum  *float64 `json:"maximum,omitempty"`
	Step     *float64 `json:"step,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	// RequiresConnection marks a capability that works only while the device
	// is connected. Betty refuses it for a disconnected device with
	// device_disconnected before asking the driver, and never connects the
	// device itself to serve it.
	RequiresConnection bool `json:"requires_connection,omitempty"`
}
type Enrichment struct {
	Identification  *Identification       `json:"identification,omitempty"`
	PossibleMatches []string              `json:"possible_matches,omitempty"`
	Properties      map[string]Property   `json:"properties,omitempty"`
	Capabilities    map[string]Capability `json:"capabilities,omitempty"`
	// Warnings are short sentences Betty shows the user on stderr, such as a
	// side effect the driver had to cause. They never appear in JSON data.
	Warnings []string `json:"warnings,omitempty"`
}

type L2CAPOpenParams struct {
	DeviceID string `json:"device_id"`
	PSM      uint16 `json:"psm"`
}
type L2CAPChannelParams struct {
	ChannelID string `json:"channel_id"`
}
type L2CAPReadParams struct {
	ChannelID string `json:"channel_id"`
	MaxBytes  int    `json:"max_bytes"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}
type L2CAPWriteParams struct {
	ChannelID string `json:"channel_id"`
	Data      string `json:"data"`
}
type RFCOMMOpenParams struct {
	DeviceID    string `json:"device_id"`
	ServiceUUID string `json:"service_uuid"`
}
type RFCOMMChannelParams struct {
	ChannelID string `json:"channel_id"`
}
type RFCOMMReadParams struct {
	ChannelID string `json:"channel_id"`
	MaxBytes  int    `json:"max_bytes"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}
type RFCOMMWriteParams struct {
	ChannelID string `json:"channel_id"`
	Data      string `json:"data"`
}

// GATTServicesParams names the device whose GATT services to list.
type GATTServicesParams struct {
	DeviceID string `json:"device_id"`
}

// GATTService is one service in a gatt.services result.
type GATTService struct {
	UUID            string   `json:"uuid"`
	Characteristics []string `json:"characteristics"`
}

// GATTCharacteristicParams selects a characteristic. ServiceUUID is needed
// only when the characteristic UUID appears in more than one service.
type GATTCharacteristicParams struct {
	DeviceID           string `json:"device_id"`
	ServiceUUID        string `json:"service_uuid,omitempty"`
	CharacteristicUUID string `json:"characteristic_uuid"`
}

type GATTWriteParams struct {
	GATTCharacteristicParams
	Data            string `json:"data"`
	WithoutResponse bool   `json:"without_response,omitempty"`
}

type GATTNextParams struct {
	SubscriptionID string `json:"subscription_id"`
	TimeoutMS      int    `json:"timeout_ms,omitempty"`
}

type GATTSubscriptionParams struct {
	SubscriptionID string `json:"subscription_id"`
}

// HIDOpenParams selects one HID collection of a device by its top-level
// usage page and usage; zero for both opens the first collection Betty can
// open.
type HIDOpenParams struct {
	DeviceID  string `json:"device_id"`
	UsagePage uint16 `json:"usage_page,omitempty"`
	Usage     uint16 `json:"usage,omitempty"`
}

// HIDCollection is the result of hid.open.
type HIDCollection struct {
	HandleID  string `json:"handle_id"`
	VendorID  uint16 `json:"vendor_id"`
	ProductID uint16 `json:"product_id"`
}

type HIDHandleParams struct {
	HandleID string `json:"handle_id"`
}

type HIDReadParams struct {
	HandleID  string `json:"handle_id"`
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

type HIDFeatureParams struct {
	HandleID string `json:"handle_id"`
	ReportID uint8  `json:"report_id"`
}

type StorageGetParams struct {
	Key string `json:"key"`
}
type StorageSetParams struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
