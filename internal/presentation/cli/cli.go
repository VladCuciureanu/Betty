// Package cli implements the bt command line over Betty's application.
package cli

import (
	"context"
	"errors"
	"io"
	"os/signal"
	"syscall"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/presentation/input"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
	"github.com/vladcuciureanu/betty/internal/presentation/serve"
)

// Setup is what a command asks of the platform it runs on.
type Setup struct {
	// Adapter is the adapter --adapter selects, or "".
	Adapter string
	// PairingIn is where pairing reads a person's answers; nil means nobody
	// can answer. PairingOut is where it asks.
	PairingIn  io.Reader
	PairingOut io.Writer
	// Debugf reports diagnostics, such as driver logs; nil when --verbose
	// is not given.
	Debugf func(format string, args ...any)
}

// Connect builds the application for a command once its arguments are
// valid. close releases what the application holds, such as driver
// processes.
type Connect func(Setup) (service *app.Service, close func(), err error)

type cli struct {
	service *app.Service
	render  renderer
	opts    options
	stdin   io.Reader
}

// Main runs bt with args and returns the process exit status. connect is
// called only once a command that needs the platform is about to run.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer, version string, connect Connect) (code int) {
	opts, rest, err := parseArgs(args)
	c := &cli{opts: opts, stdin: stdin, render: renderer{Out: stdout, Err: stderr, Mode: opts.mode, Verbose: opts.verbose}}
	// A bug reports an internal error and exits 1, rather than crashing with
	// Go's exit status 2, which scripts would read as a usage error.
	defer func() {
		if r := recover(); r != nil {
			err := app.Recovered(r)
			c.render.Debugf("%v", errors.Unwrap(err))
			code = c.fail(err)
		}
	}()
	if err != nil {
		return c.fail(err)
	}
	if opts.version || (len(rest) > 0 && rest[0] == "version") {
		return c.fail(c.render.Data(versionView{jsonapi.Version{Version: version}}))
	}
	if len(rest) == 0 || rest[0] == "help" {
		var topic *command
		if len(rest) > 1 {
			if topic = findCommand(rest[1]); topic == nil {
				return c.fail(unknownCommand(rest[1]))
			}
		}
		return c.fail(c.render.Data(helpView{jsonapi.Help{Text: helpText(topic)}}))
	}
	command := findCommand(rest[0])
	if command == nil {
		return c.fail(unknownCommand(rest[0]))
	}
	if opts.help {
		return c.fail(c.render.Data(helpView{jsonapi.Help{Text: helpText(command)}}))
	}
	if command.name == "serve" {
		// stdin carries requests, so pairing must never read from it.
		c.opts.nonInteractive = true
	}
	args = rest[1:]
	if err := command.checkArgs(args); err != nil {
		return c.fail(err)
	}
	if err := validateFlags(opts, command, args); err != nil {
		return c.fail(err)
	}
	setup := Setup{Adapter: c.opts.adapter, PairingOut: stderr}
	if !c.opts.nonInteractive {
		setup.PairingIn = stdin
	}
	if c.opts.verbose {
		setup.Debugf = c.render.Debugf
	}
	service, closeService, err := connect(setup)
	if closeService != nil {
		defer closeService()
	}
	if err != nil {
		return c.fail(err)
	}
	c.service = service

	interrupted, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, timeout := app.WithReporter(interrupted, c.render), time.Duration(0)
	streams := command.streams != nil && command.streams(args)
	if !streams {
		timeout = c.commandTimeout(command)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	err = command.run(c, ctx, args)
	if interrupted.Err() != nil && streams {
		// Interrupting a stream is how it is meant to end.
		return 0
	}
	return c.fail(app.ClassifyContextError(err, interrupted, timeout))
}

func (c *cli) commandTimeout(command *command) time.Duration {
	if command.name == "pair" && !c.opts.timeoutSet && !c.opts.nonInteractive {
		return defaultPairTimeout
	}
	return c.opts.timeout
}

// fail renders err, if any, and returns the exit status for it.
func (c *cli) fail(err error) int {
	if err != nil {
		c.render.Failure(input.WithDeadlineHint(err, timeoutHint))
	}
	return exitCode(err)
}

// timeoutHint tells people how to give a command longer.
const timeoutHint = "use --timeout to allow longer"

func streamsAlways([]string) bool { return true }

// commands is the command table. Help is generated from it, in this order.
var commands = []command{
	{name: "scan", usage: "scan", summary: "discover nearby devices", maxArgs: 0, run: (*cli).scan},
	{name: "list", usage: "list", summary: "list devices the OS already knows, without scanning", maxArgs: 0, run: (*cli).list},
	{name: "inspect", usage: "inspect <device>", summary: "show a device's state, properties, and capabilities", minArgs: 1, maxArgs: 1, run: (*cli).inspect},
	{name: "get", usage: "get <device> <property> | get --all <property>", summary: "read a property, such as battery, of one device or of every known device", minArgs: 1, maxArgs: 2, run: (*cli).get},
	{name: "set", usage: "set <device> <property> <value>", summary: "change a property and print the verified result", minArgs: 3, maxArgs: 3, run: (*cli).set},
	{name: "watch", usage: "watch <device> <property> [--interval 2s]", summary: "print a property whenever it changes, until interrupted", minArgs: 2, maxArgs: 2, run: (*cli).watch, streams: streamsAlways},
	{name: "pair", usage: "pair <device>", summary: "pair with a device", minArgs: 1, maxArgs: 1, run: mutation((*app.Service).Pair)},
	{name: "unpair", usage: "unpair <device>", summary: "remove a pairing", minArgs: 1, maxArgs: 1, run: mutation((*app.Service).Unpair)},
	{name: "connect", usage: "connect <device>", summary: "connect a paired device", minArgs: 1, maxArgs: 1, run: mutation((*app.Service).Connect)},
	{name: "disconnect", usage: "disconnect <device>", summary: "disconnect a device", minArgs: 1, maxArgs: 1, run: mutation((*app.Service).Disconnect)},
	{name: "gatt", usage: "gatt <device> services|characteristics|read|write|watch|mtu|descriptors|read-descriptor|write-descriptor ...", summary: "use BLE GATT directly; see bt help gatt", details: gattHelp, minArgs: 2, maxArgs: 5, run: (*cli).gatt, streams: func(args []string) bool { return len(args) > 1 && args[1] == "watch" }},
	{name: "adapter", usage: "adapter [power on|off | discoverable on|off | name <name>]", summary: "show or change the local Bluetooth adapter; see bt help adapter", details: adapterHelp, maxArgs: 2, run: (*cli).adapter},
	{name: "serve", usage: "serve", summary: "answer JSON requests on stdin until it closes, for apps; see bt help serve", details: serve.Help, maxArgs: 0, run: (*cli).serve, streams: streamsAlways},
	{name: "capabilities", usage: "capabilities", summary: "show which operations this platform supports", maxArgs: 0, run: (*cli).capabilities},
	{name: "driver", usage: "driver list|install|upgrade|remove|export-state|import-state|check ...", summary: "manage optional device drivers; see bt help driver", details: driverHelp, minArgs: 0, maxArgs: 3, run: (*cli).driverCommand},
}

const gattHelp = `Subcommands:
  bt gatt <device> services                       list primary services
  bt gatt <device> characteristics [service]      list characteristics, optionally of one service
  bt gatt <device> read <characteristic>          read a value, printed as hex
  bt gatt <device> write <characteristic> <hex>   write a value [--without-response]
  bt gatt <device> watch <characteristic>         print notifications until interrupted
  bt gatt <device> mtu                            show the ATT MTU the OS negotiated
  bt gatt <device> descriptors <characteristic>   list a characteristic's descriptors (Linux)
  bt gatt <device> read-descriptor <characteristic> <descriptor>
  bt gatt <device> write-descriptor <characteristic> <descriptor> <hex>

UUIDs may be 16-bit (2a19) or 128-bit. A characteristic UUID that appears in
several services is ambiguous: name the service too, as service/characteristic.
Writes use write-with-response (--with-response, the default) unless
--without-response is given.`

const driverHelp = `Subcommands:
  bt driver list                          list available drivers
  bt driver install <executable>          install a driver for this user
  bt driver upgrade <executable>          replace an installed driver, keeping its state
  bt driver remove <id>                   remove a user-installed driver
  bt driver export-state <id> <file>      save a driver's private state (mode 0600)
  bt driver import-state <id> <file>      replace a driver's private state
  bt driver check <executable>            check a driver against the protocol, without installing it

See docs/DRIVER_PROTOCOL.md to write a driver.`

const adapterHelp = `Subcommands:
  bt adapter                       list local Bluetooth adapters
  bt adapter power on|off          turn the default adapter on or off
  bt adapter discoverable on|off   let nearby devices find this computer, or stop
  bt adapter name <name>           set the name nearby devices see

Changes print the adapter's state read back afterwards. Platforms differ:
Linux supports all of them, Windows only discoverable (its Bluetooth name is
the computer's name), and macOS none; the rest fail with unsupported.`
