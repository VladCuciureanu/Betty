package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
	"github.com/vladcuciureanu/betty/internal/presentation/ops"
)

type Mode int

const (
	Human Mode = iota
	JSON
	Quiet
)

// renderer writes results to Out and failures, warnings, and diagnostics to
// Err. In JSON mode every line on either stream is one JSON envelope. It is
// the application's reporter for a command.
type renderer struct {
	Out, Err io.Writer
	Mode     Mode
	Verbose  bool
}

// humanWriter is implemented by results that print themselves in human
// mode. Other results print as indented JSON.
type humanWriter interface {
	WriteHuman(io.Writer) error
}

type envelope struct {
	SchemaVersion int            `json:"schema_version"`
	Data          any            `json:"data,omitempty"`
	Error         *jsonapi.Error `json:"error,omitempty"`
	Warning       *message       `json:"warning,omitempty"`
	Debug         *message       `json:"debug,omitempty"`
}

type message struct {
	Message string `json:"message"`
}

// Data prints a successful result. Quiet mode prints nothing.
func (r renderer) Data(data any) error {
	switch r.Mode {
	case Quiet:
		return nil
	case JSON:
		return json.NewEncoder(r.Out).Encode(envelope{SchemaVersion: jsonapi.SchemaVersion, Data: data})
	default:
		if v, ok := data.(humanWriter); ok {
			return v.WriteHuman(r.Out)
		}
		bytes, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(r.Out, string(bytes))
		return err
	}
}

// Warn reports a problem that did not stop the command, in every mode.
func (r renderer) Warn(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if r.Mode == JSON {
		_ = json.NewEncoder(r.Err).Encode(envelope{SchemaVersion: jsonapi.SchemaVersion, Warning: &message{text}})
		return
	}
	fmt.Fprintln(r.Err, "bt: warning:", text)
}

// Debugf reports a diagnostic, only when Verbose is set.
func (r renderer) Debugf(format string, args ...any) {
	if !r.Verbose {
		return
	}
	text := fmt.Sprintf(format, args...)
	if r.Mode == JSON {
		_ = json.NewEncoder(r.Err).Encode(envelope{SchemaVersion: jsonapi.SchemaVersion, Debug: &message{text}})
		return
	}
	fmt.Fprintln(r.Err, "bt: debug:", text)
}

// Failure prints err. In human mode it also lists the candidates of an
// ambiguous device match, so the user can retry with an exact ID.
func (r renderer) Failure(err error) {
	if r.Mode == JSON {
		_ = json.NewEncoder(r.Err).Encode(envelope{SchemaVersion: jsonapi.SchemaVersion, Error: jsonapi.FromError(err)})
		return
	}
	e := domain.AsError(err)
	fmt.Fprintln(r.Err, "bt:", e.Message)
	if details, ok := e.Details.(domain.AmbiguityDetails); ok {
		fmt.Fprintln(r.Err, "matching devices:")
		for _, match := range details.Matches {
			fmt.Fprintf(r.Err, "  %-28s %s%s\n", match.ID, match.Name, ops.DeviceState(match.Paired, match.Connected))
		}
	}
}
