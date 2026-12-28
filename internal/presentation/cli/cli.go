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
	"github.com/vladcuciureanu/betty/internal/presentation/ops"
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
	var op *ops.Op
	var opArgs ops.Args
	if command.resolve != nil {
		var positional []string
		if op, positional, err = command.resolve(args); err != nil {
			return c.fail(err)
		}
		if opArgs, err = c.bind(command, op, positional); err != nil {
			return c.fail(err)
		}
	}
	if err := validateFlags(opts, op); err != nil {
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
	streams := command.name == "serve" || (op != nil && op.Stream)
	if !streams {
		timeout = c.commandTimeout(command)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if op != nil {
		err = c.runOp(ctx, op, opArgs)
	} else {
		err = c.serve(ctx)
	}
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

// commands is the command table. Help is generated from it, in this order;
// most commands run one operation of ops.Table.
var commands = []command{
	opCommand("scan", ""),
	opCommand("list", ""),
	opCommand("inspect", ""),
	opCommand("get", "get <device> <property> | get --all <property>"),
	opCommand("set", ""),
	opCommand("watch", "watch <device> <property> [--interval 2s]"),
	opCommand("pair", ""),
	opCommand("unpair", ""),
	opCommand("connect", ""),
	opCommand("disconnect", ""),
	groupCommand("gatt", "use BLE GATT directly; see bt help gatt", gattNotes),
	{name: "adapter", usage: "adapter [power on|off | discoverable on|off | name <name>]", summary: "show or change the local Bluetooth adapter; see bt help adapter", details: adapterHelp, maxArgs: 2, resolve: adapterOp},
	{name: "serve", usage: "serve", summary: "answer JSON requests on stdin until it closes, for apps; see bt help serve", details: serve.Help, maxArgs: 0},
	opCommand("capabilities", ""),
	groupCommand("driver", "manage optional device drivers; see bt help driver", "See docs/DRIVER_PROTOCOL.md to write a driver."),
}

const gattNotes = `UUIDs may be 16-bit (2a19) or 128-bit. A characteristic UUID that appears in
several services is ambiguous: name the service too, as service/characteristic.
Writes use write-with-response (--with-response, the default) unless
--without-response is given.`

const adapterHelp = `Subcommands:
  bt adapter                       list local Bluetooth adapters
  bt adapter power on|off          turn the default adapter on or off
  bt adapter discoverable on|off   let nearby devices find this computer, or stop
  bt adapter name <name>           set the name nearby devices see

Changes print the adapter's state read back afterwards. Platforms differ:
Linux supports all of them, Windows only discoverable (its Bluetooth name is
the computer's name), and macOS only power; the rest fail with unsupported.`
