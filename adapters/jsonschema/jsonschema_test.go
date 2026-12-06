package jsonschema_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/adapters/jsonschema"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestJSONSchemaRefAndCycleSafety(t *testing.T) {
	a := jsonschema.New()
	schema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {
    "Address": {
      "type": "object",
      "required": ["city"],
      "properties": {
        "city": {"type": "string", "minLength": 2}
      }
    },
    "Node": {
      "type": "object",
      "properties": {
        "next": {"$ref": "#/$defs/Node"}
      }
    }
  },
  "type": "object",
  "required": ["address"],
  "properties": {
    "address": {"$ref": "#/$defs/Address"},
    "tree": {"$ref": "#/$defs/Node"}
  }
}`
	doc, err := a.Parse(strings.NewReader(schema), contract.DefaultLimits())
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	addr := doc.Root.Properties["address"]
	if addr == nil || addr.Properties["city"] == nil || addr.Properties["city"].Constraints.MinLength == nil {
		t.Fatalf("expected $ref to resolve city minLength: %+v", addr)
	}
	if doc.Root.Properties["tree"].Properties["next"] == nil {
		t.Fatal("expected cyclic $ref to terminate safely")
	}

	// Unresolved $ref must fail.
	if _, err := a.Parse(strings.NewReader(`{"$ref": "#/$defs/Missing"}`), contract.DefaultLimits()); err == nil {
		t.Fatal("expected unresolved $ref error")
	}

	// Excessive depth must fail.
	if _, err := a.Parse(strings.NewReader(schema), contract.ParseLimits{MaxBytes: 4096, MaxDepth: 2, MaxNodes: 500}); err == nil {
		t.Fatal("expected depth limit error")
	}
}

func FuzzJSONSchemaAdapter(f *testing.F) {
	f.Add([]byte(`{"type":"object","properties":{"id":{"type":"integer"}}}`))
	f.Add([]byte(`{"$ref":"#/$defs/A","$defs":{"A":{"$ref":"#/$defs/A"}}}`))

	a := jsonschema.New()
	limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 16, MaxNodes: 500}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = a.Parse(bytes.NewReader(data), limits)
	})
}
