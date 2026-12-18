package domain

// Adapter is a local Bluetooth controller. A field the platform cannot report
// is omitted.
type Adapter struct {
	// ID names the adapter on this platform, for example "hci0".
	ID           string
	Name         string
	Address      string
	Powered      *bool
	Discoverable *bool
	Pairable     *bool
	// Default marks the adapter commands use.
	Default bool
}

// AdapterChange lists the adapter settings to change; nil fields stay as they
// are.
type AdapterChange struct {
	Powered      *bool
	Discoverable *bool
	Name         *string
}
