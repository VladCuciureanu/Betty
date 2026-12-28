// Package ops is the one table of what bt can do, shared by the command line
// and bt serve: each operation's parameters, its use case, and its result,
// which both prints for people and encodes as the JSON API.
package ops

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/input"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
)

// Result is what an operation returns: JSON for the API, and a text form
// for people. Encoding a Result as JSON gives JSON().
type Result interface {
	JSON() any
	WriteHuman(io.Writer) error
	MarshalJSON() ([]byte, error)
}

// Args are an operation's inputs, by parameter name.
type Args struct {
	Device, Property, Value, Setting string
	// Service narrows characteristics to one service, and qualifies
	// Characteristic when both are given.
	Service, Characteristic, Descriptor string
	// Data is a value to write, in hex.
	Data                 string
	Executable, ID, File string
	All, WithoutResponse bool
}

// Set sets the parameter name to value.
func (a *Args) Set(name, value string) {
	*a.field(name) = value
}

func (a *Args) get(name string) string { return *a.field(name) }

func (a *Args) field(name string) *string {
	fields := map[string]*string{
		"device": &a.Device, "property": &a.Property, "value": &a.Value, "setting": &a.Setting,
		"service": &a.Service, "characteristic": &a.Characteristic, "descriptor": &a.Descriptor, "data": &a.Data,
		"executable": &a.Executable, "id": &a.ID, "file": &a.File,
	}
	field, ok := fields[name]
	if !ok {
		panic("ops: no parameter " + name)
	}
	return field
}

// characteristic is the characteristic named, qualified by its service when
// one is given.
func (a Args) characteristic() string {
	if a.Service != "" && a.Characteristic != "" {
		return a.Service + "/" + a.Characteristic
	}
	return a.Characteristic
}

// Param is one of an operation's parameters, in the order the command line
// takes them.
type Param struct {
	Name string
	// Usage shows the parameter in usage lines, such as <device>.
	Usage    string
	Optional bool
}

var (
	device         = Param{Name: "device", Usage: "<device>"}
	property       = Param{Name: "property", Usage: "<property>"}
	characteristic = Param{Name: "characteristic", Usage: "[service/]<characteristic>"}
	descriptor     = Param{Name: "descriptor", Usage: "<descriptor>"}
	hexData        = Param{Name: "data", Usage: "<hex>"}
	executable     = Param{Name: "executable", Usage: "<executable>"}
	driverID       = Param{Name: "id", Usage: "<id>"}
	file           = Param{Name: "file", Usage: "<file>"}
)

// Env is what an operation needs besides its arguments.
type Env struct {
	// Emit sends each result of a stream.
	Emit func(Result) error
	// Interval paces watches that poll; ReadTimeout bounds each of their
	// reads.
	Interval, ReadTimeout time.Duration
	// Exclusive, when set, holds the device a watch reads, so its reads
	// never overlap another request's.
	Exclusive func(context.Context) (func(), error)
	// DeadlineHint tells people how to allow longer, for errors that ran
	// out of time.
	DeadlineHint string
}

// Op is one operation.
type Op struct {
	// Name is the operation's name in bt serve. A dot separates a group,
	// such as gatt, from the operation; the command line spells the
	// operation with hyphens for underscores.
	Name    string
	Params  []Param
	Summary string
	// Stream marks an operation that runs until it is cancelled.
	Stream bool
	// Local marks an operation that only the command line offers.
	Local bool
	Run   func(ctx context.Context, svc *app.Service, a Args, env Env) (Result, error)
}

// Required returns the parameters a needs but lacks. get --all reads every
// device, so it needs no device.
func (o *Op) Required(a Args) []string {
	var missing []string
	for _, p := range o.Params {
		if p.Optional || (a.All && p.Name == "device") {
			continue
		}
		if a.get(p.Name) == "" {
			missing = append(missing, p.Name)
		}
	}
	return missing
}

// Needs lists the parameters the operation needs, given a: get --all needs
// no device.
func (o *Op) Needs(a Args) []string {
	var names []string
	for _, p := range o.Params {
		if !p.Optional && !(a.All && p.Name == "device") {
			names = append(names, p.Name)
		}
	}
	return names
}

// Device is the device a works on, or "".
func (o *Op) Device(a Args) string {
	if !a.All && slices.ContainsFunc(o.Params, func(p Param) bool { return p.Name == "device" }) {
		return a.Device
	}
	return ""
}

// Word is the operation's name within its group on the command line, such
// as read-descriptor.
func (o *Op) Word() string {
	_, word, _ := strings.Cut(o.Name, ".")
	if word == "" {
		word = o.Name
	}
	return strings.ReplaceAll(word, "_", "-")
}

// Group is the group the operation belongs to, such as gatt, or "".
func (o *Op) Group() string {
	group, _, ok := strings.Cut(o.Name, ".")
	if !ok {
		return ""
	}
	return group
}

// Find returns the operation called name, or nil.
func Find(name string) *Op {
	for i := range Table {
		if Table[i].Name == name {
			return &Table[i]
		}
	}
	return nil
}

// InGroup returns the operations of group, in table order.
func InGroup(group string) []*Op {
	var out []*Op
	for i := range Table {
		if Table[i].Group() == group {
			out = append(out, &Table[i])
		}
	}
	return out
}

// Table lists every operation, in the order help shows them.
var Table = []Op{
	{Name: "scan", Summary: "discover nearby devices", Run: func(ctx context.Context, svc *app.Service, _ Args, _ Env) (Result, error) {
		return result(svc.Scan(ctx))(devicesView)
	}},
	{Name: "list", Summary: "list devices the OS already knows, without scanning", Run: func(ctx context.Context, svc *app.Service, _ Args, _ Env) (Result, error) {
		return result(svc.List(ctx))(devicesView)
	}},
	{Name: "inspect", Params: []Param{device}, Summary: "show a device's state, properties, and capabilities", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.Inspect(ctx, a.Device))(deviceView)
	}},
	{Name: "get", Params: []Param{device, property}, Summary: "read a property, such as battery, of one device or of every known device", Run: get},
	{Name: "set", Params: []Param{device, property, {Name: "value", Usage: "<value>"}}, Summary: "change a property and print the verified result", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.SetProperty(ctx, a.Device, a.Property, a.Value))(func(r app.PropertyValue) Result {
			return propertyView(jsonapi.FromSetProperty(r), r.Property)
		})
	}},
	{Name: "watch", Params: []Param{device, property}, Summary: "print a property whenever it changes, until interrupted", Stream: true, Run: func(ctx context.Context, svc *app.Service, a Args, env Env) (Result, error) {
		options := app.WatchOptions{Interval: env.Interval, ReadTimeout: env.ReadTimeout, Exclusive: env.Exclusive, Describe: func(err error) error {
			return input.WithDeadlineHint(err, env.DeadlineHint)
		}}
		return nil, svc.WatchProperty(ctx, a.Device, a.Property, options, func(e app.PropertyEvent) error {
			return env.Emit(propertyView(jsonapi.FromPropertyEvent(e), e.Property))
		})
	}},
	mutation("pair", "pair with a device", (*app.Service).Pair),
	mutation("unpair", "remove a pairing", (*app.Service).Unpair),
	mutation("connect", "connect a paired device", (*app.Service).Connect),
	mutation("disconnect", "disconnect a device", (*app.Service).Disconnect),
	{Name: "devices.watch", Summary: "report devices as they appear, change, and disappear", Stream: true, Run: func(ctx context.Context, svc *app.Service, _ Args, env Env) (Result, error) {
		return nil, svc.WatchDevices(ctx, env.Interval, func(e app.DeviceEvent) error {
			return env.Emit(eventView(jsonapi.FromDeviceEvent(e)))
		})
	}},

	{Name: "gatt.services", Params: []Param{device}, Summary: "list primary services", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.GATT.Services(ctx, a.Device))(gattServicesView)
	}},
	{Name: "gatt.characteristics", Params: []Param{device, {Name: "service", Usage: "[service]", Optional: true}}, Summary: "list characteristics, optionally of one service", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.GATT.Characteristics(ctx, a.Device, a.Service))(gattCharacteristicsView)
	}},
	{Name: "gatt.read", Params: []Param{device, characteristic}, Summary: "read a value, printed as hex", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.GATT.Read(ctx, a.Device, a.characteristic()))(gattValue)
	}},
	{Name: "gatt.write", Params: []Param{device, characteristic, hexData}, Summary: "write a value", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		value, err := input.Hex(a.Data)
		if err != nil {
			return nil, err
		}
		return result(svc.GATT.Write(ctx, a.Device, a.characteristic(), value, !a.WithoutResponse))(gattWriteView)
	}},
	{Name: "gatt.watch", Params: []Param{device, characteristic}, Summary: "print notifications until interrupted", Stream: true, Run: func(ctx context.Context, svc *app.Service, a Args, env Env) (Result, error) {
		return nil, svc.GATT.Watch(ctx, a.Device, a.characteristic(), func(v app.GATTValue) error {
			return env.Emit(gattValueView(jsonapi.FromGATTNotification(v)))
		})
	}},
	{Name: "gatt.mtu", Params: []Param{device}, Summary: "show the ATT MTU the OS negotiated", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.GATT.MTU(ctx, a.Device))(gattMTUView)
	}},
	{Name: "gatt.descriptors", Params: []Param{device, characteristic}, Summary: "list a characteristic's descriptors (Linux)", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.GATT.Descriptors(ctx, a.Device, a.characteristic()))(gattDescriptorsView)
	}},
	{Name: "gatt.read_descriptor", Params: []Param{device, characteristic, descriptor}, Summary: "read a descriptor's value", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.GATT.ReadDescriptor(ctx, a.Device, a.characteristic(), a.Descriptor))(gattValue)
	}},
	{Name: "gatt.write_descriptor", Params: []Param{device, characteristic, descriptor, hexData}, Summary: "write a descriptor's value", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		value, err := input.Hex(a.Data)
		if err != nil {
			return nil, err
		}
		return result(svc.GATT.WriteDescriptor(ctx, a.Device, a.characteristic(), a.Descriptor, value))(gattWriteView)
	}},

	{Name: "adapter", Summary: "list local Bluetooth adapters", Run: func(ctx context.Context, svc *app.Service, _ Args, _ Env) (Result, error) {
		return result(svc.Adapters.List(ctx))(adaptersView)
	}},
	{Name: "adapter.set", Params: []Param{{Name: "setting", Usage: "power|discoverable|name"}, {Name: "value", Usage: "<value>"}}, Summary: "change the default adapter", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		change, err := input.AdapterChange(a.Setting, a.Value)
		if err != nil {
			return nil, err
		}
		return result(svc.Adapters.Set(ctx, change))(adapterView)
	}},
	{Name: "capabilities", Summary: "show which operations this platform supports", Run: func(_ context.Context, svc *app.Service, _ Args, _ Env) (Result, error) {
		return capabilitiesView(svc.Capabilities()), nil
	}},

	{Name: "driver.list", Local: true, Summary: "list available drivers", Run: func(_ context.Context, svc *app.Service, _ Args, _ Env) (Result, error) {
		return result(svc.Drivers.List())(driversView)
	}},
	{Name: "driver.install", Local: true, Params: []Param{executable}, Summary: "install a driver for this user", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(svc.Drivers.Install(ctx, a.Executable))(func(d domain.Driver) Result { return driverView(d, "Installed") })
	}},
	{Name: "driver.upgrade", Local: true, Params: []Param{executable}, Summary: "replace an installed driver, keeping its state", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		d, err := svc.Drivers.Upgrade(ctx, a.Executable)
		if e := domain.AsError(err); e != nil && e.Code == domain.CodeNotFound {
			hinted := *e
			hinted.Message += "; use bt driver install"
			return nil, &hinted
		}
		return result(d, err)(func(d domain.Driver) Result { return driverView(d, "Upgraded") })
	}},
	{Name: "driver.remove", Local: true, Params: []Param{driverID}, Summary: "remove a user-installed driver", Run: func(_ context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		if err := svc.Drivers.Remove(a.ID); err != nil {
			return nil, err
		}
		return driverActionView(jsonapi.DriverAction{ID: a.ID, Action: "remove"}), nil
	}},
	{Name: "driver.export_state", Local: true, Params: []Param{driverID, file}, Summary: "save a driver's private state (mode 0600)", Run: func(_ context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		if err := svc.Drivers.ExportState(a.ID, a.File); err != nil {
			return nil, err
		}
		return driverActionView(jsonapi.DriverAction{ID: a.ID, Action: "export-state", File: a.File}), nil
	}},
	{Name: "driver.import_state", Local: true, Params: []Param{driverID, file}, Summary: "replace a driver's private state", Run: func(_ context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		if err := svc.Drivers.ImportState(a.ID, a.File); err != nil {
			return nil, err
		}
		return driverActionView(jsonapi.DriverAction{ID: a.ID, Action: "import-state", File: a.File}), nil
	}},
	{Name: "driver.check", Local: true, Params: []Param{executable}, Summary: "check a driver against the protocol, without installing it", Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		// The results show which checks failed, so they come with the error.
		results, err := svc.Drivers.Check(ctx, a.Executable)
		if results == nil {
			return nil, err
		}
		return driverChecksView(results), err
	}},
}

// result turns a use case's answer into a Result, through view on success.
func result[T any](value T, err error) func(view func(T) Result) (Result, error) {
	return func(view func(T) Result) (Result, error) {
		if err != nil {
			return nil, err
		}
		return view(value), nil
	}
}

func mutation(name, summary string, change func(*app.Service, context.Context, string) (app.Mutation, error)) Op {
	return Op{Name: name, Params: []Param{device}, Summary: summary, Run: func(ctx context.Context, svc *app.Service, a Args, _ Env) (Result, error) {
		return result(change(svc, ctx, a.Device))(mutationView)
	}}
}

func get(ctx context.Context, svc *app.Service, a Args, env Env) (Result, error) {
	if a.All {
		outcomes, err := svc.GetPropertyAll(ctx, a.Property)
		if err != nil {
			return nil, err
		}
		for i := range outcomes {
			if outcomes[i].Err != nil {
				outcomes[i].Err = domain.AsError(input.WithDeadlineHint(outcomes[i].Err, env.DeadlineHint))
			}
		}
		return propertyEntriesView(outcomes), nil
	}
	return result(svc.GetProperty(ctx, a.Device, a.Property))(func(r app.PropertyValue) Result {
		return propertyView(jsonapi.FromPropertyValue(r), r.Property)
	})
}

func gattValue(v app.GATTValue) Result { return gattValueView(jsonapi.FromGATTValue(v)) }

// eventView shows an event as its JSON.
func eventView[T any](data T) view[T] {
	return withHuman(data, func(w io.Writer) error {
		bytes, err := json.Marshal(data)
		if err != nil {
			return err
		}
		return line(string(bytes))(w)
	})
}
