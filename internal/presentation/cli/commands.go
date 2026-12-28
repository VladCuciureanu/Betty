package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
	"github.com/vladcuciureanu/betty/internal/presentation/ops"
	"github.com/vladcuciureanu/betty/internal/presentation/serve"
)

type versionView struct{ jsonapi.Version }

func (v versionView) WriteHuman(w io.Writer) error {
	_, err := fmt.Fprintln(w, "bt "+v.Version.Version)
	return err
}

type helpView struct{ jsonapi.Help }

func (v helpView) WriteHuman(w io.Writer) error {
	_, err := fmt.Fprintln(w, v.Text)
	return err
}

// flagUsage shows the flags an operation takes, after its parameters.
var flagUsage = map[string]string{"watch": " [--interval 2s]", "gatt.write": " [--without-response]"}

// opUsage is how the command line spells op and its parameters.
func opUsage(op *ops.Op) string {
	words := []string{}
	params := op.Params
	switch group := op.Group(); {
	case group == "gatt":
		// The device comes before the operation: bt gatt <device> read.
		words = append(words, group, params[0].Usage, op.Word())
		params = params[1:]
	case group != "":
		words = append(words, group, op.Word())
	default:
		words = append(words, op.Name)
	}
	for _, p := range params {
		words = append(words, p.Usage)
	}
	return strings.Join(words, " ") + flagUsage[op.Name]
}

// opCommand is the command that runs the operation name, its arguments in
// the operation's order. usage replaces the generated usage when not "".
func opCommand(name, usage string) command {
	op := ops.Find(name)
	if op == nil {
		panic("cli: no operation " + name)
	}
	if usage == "" {
		usage = opUsage(op)
	}
	return command{name: name, usage: usage, summary: op.Summary, maxArgs: -1, resolve: func(args []string) (*ops.Op, []string, error) {
		return op, args, nil
	}}
}

// groupCommand is the command whose first word, after the device for gatt,
// names one of group's operations. Its help lists them.
func groupCommand(group, summary, notes string) command {
	operations := ops.InGroup(group)
	words := make([]string, len(operations))
	var help strings.Builder
	help.WriteString("Subcommands:\n")
	for i, op := range operations {
		words[i] = op.Word()
		usage := "bt " + opUsage(op)
		if len(usage) > 50 {
			fmt.Fprintf(&help, "  %s\n  %-50s %s\n", usage, "", op.Summary)
		} else {
			fmt.Fprintf(&help, "  %-50s %s\n", usage, op.Summary)
		}
	}
	help.WriteString("\n" + notes)
	usage := group + " " + strings.Join(words, "|") + " ..."
	if group == "gatt" {
		usage = group + " <device> " + strings.Join(words, "|") + " ..."
	}
	unknown := func(word string) error {
		return domain.NewError(domain.CodeUsage, "unknown %s operation %q; use %s, or %s", group, word, strings.Join(words[:len(words)-1], ", "), words[len(words)-1])
	}
	find := func(word string) *ops.Op {
		for _, op := range operations {
			if op.Word() == word {
				return op
			}
		}
		return nil
	}
	return command{name: group, usage: usage, summary: summary, details: help.String(), maxArgs: -1, resolve: func(args []string) (*ops.Op, []string, error) {
		if group == "gatt" {
			if len(args) < 2 {
				return nil, nil, domain.NewError(domain.CodeUsage, "usage: bt %s", usage)
			}
			op := find(args[1])
			if op == nil {
				return nil, nil, unknown(args[1])
			}
			return op, append([]string{args[0]}, args[2:]...), nil
		}
		if len(args) == 0 {
			// bt driver lists the drivers.
			return operations[0], nil, nil
		}
		op := find(args[0])
		if op == nil {
			return nil, nil, unknown(args[0])
		}
		return op, args[1:], nil
	}}
}

// adapterOp is bt adapter: the list, or a setting to change.
func adapterOp(args []string) (*ops.Op, []string, error) {
	switch len(args) {
	case 0:
		return ops.Find("adapter"), nil, nil
	case 2:
		return ops.Find("adapter.set"), args, nil
	}
	return nil, nil, domain.NewError(domain.CodeUsage, "usage: bt adapter [power on|off | discoverable on|off | name <name>]")
}

// bind gives op's parameters the positional arguments, in order.
func (c *cli) bind(command *command, op *ops.Op, positional []string) (ops.Args, error) {
	a := ops.Args{All: c.opts.all, WithoutResponse: c.opts.withoutResponse}
	var params []ops.Param
	for _, p := range op.Params {
		if !(a.All && p.Name == "device") {
			params = append(params, p)
		}
	}
	if len(positional) < len(op.Needs(a)) || len(positional) > len(params) {
		usage := opUsage(op)
		if op.Group() == "" || op.Name == "adapter.set" {
			usage = command.usage
		}
		return a, domain.NewError(domain.CodeUsage, "usage: bt %s", usage)
	}
	for i, value := range positional {
		a.Set(params[i].Name, value)
	}
	return a, nil
}

// runOp runs op and prints its results.
func (c *cli) runOp(ctx context.Context, op *ops.Op, a ops.Args) error {
	env := ops.Env{
		Emit:     func(r ops.Result) error { return c.render.Data(r) },
		Interval: c.opts.interval, ReadTimeout: c.opts.timeout, DeadlineHint: timeoutHint,
	}
	result, err := op.Run(ctx, c.service, a, env)
	if result != nil {
		if renderErr := c.render.Data(result); renderErr != nil {
			return renderErr
		}
	}
	return err
}

func (c *cli) serve(ctx context.Context) error {
	debug := renderer{Err: c.render.Err, Mode: JSON, Verbose: c.opts.verbose}
	return serve.Run(ctx, c.service, serve.Options{
		In: c.stdin, Out: c.render.Out, Debugf: debug.Debugf,
		Timeout: c.opts.timeout, Interval: c.opts.interval,
	})
}
