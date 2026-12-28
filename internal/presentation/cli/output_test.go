package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
)

func TestJSONEnvelope(t *testing.T) {
	var out bytes.Buffer
	r := renderer{Out: &out, Err: &out, Mode: JSON}
	if err := r.Data(map[string]string{"value": "ok"}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["schema_version"] != float64(1) {
		t.Fatalf("schema_version = %v", got["schema_version"])
	}
}
func TestJSONErrorEnvelope(t *testing.T) {
	var out, stderr bytes.Buffer
	r := renderer{Out: &out, Err: &stderr, Mode: JSON}
	r.Failure(domain.NewError(domain.CodeNotFound, "gone"))
	if out.Len() != 0 {
		t.Fatalf("failure wrote stdout: %q", out.String())
	}
	var got struct {
		Error jsonapi.Error `json:"error"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Error.Code != string(domain.CodeNotFound) {
		t.Fatalf("code = %q", got.Error.Code)
	}
	if got.Error.Retryable {
		t.Fatal("not-found errors must not be retryable")
	}
}
