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

func TestJSONSchemaCompositionAllOfOneOfAnyOf(t *testing.T) {
	a := jsonschema.New()
	schema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {
    "BaseEntity": {
      "type": "object",
      "required": ["id"],
      "properties": {
        "id": {"type": "string", "minLength": 2}
      }
    }
  },
  "allOf": [
    {"$ref": "#/$defs/BaseEntity"},
    {
      "type": "object",
      "required": ["email"],
      "properties": {
        "id": {"type": "string", "minLength": 5, "maxLength": 64},
        "email": {"type": "string", "format": "email"}
      }
    }
  ],
  "properties": {
    "nickname": {
      "anyOf": [
        {"type": "string", "maxLength": 40},
        {"type": "null"}
      ]
    },
    "contact": {
      "oneOf": [
        {"type": "string"},
        {"type": "integer"}
      ]
    }
  }
}`
	doc, err := a.Parse(strings.NewReader(schema), contract.DefaultLimits())
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}

	if !doc.Root.Required["id"] || !doc.Root.Required["email"] {
		t.Fatalf("expected allOf to union required keys, got %+v", doc.Root.Required)
	}
	idNode := doc.Root.Properties["id"]
	if idNode == nil || idNode.Constraints.MinLength == nil || *idNode.Constraints.MinLength != 5 {
		t.Fatalf("expected allOf to take stricter minLength=5, got %+v", idNode)
	}
	if idNode.Constraints.MaxLength == nil || *idNode.Constraints.MaxLength != 64 {
		t.Fatalf("expected allOf to preserve maxLength=64, got %+v", idNode)
	}

	nick := doc.Root.Properties["nickname"]
	if nick == nil || !nick.Nullable || len(nick.Types) != 1 || nick.Types[0] != contract.TypeString {
		t.Fatalf("expected nullable string for nickname, got %+v", nick)
	}
	if nick.Constraints.MaxLength == nil || *nick.Constraints.MaxLength != 40 {
		t.Fatalf("expected anyOf nullable branch to preserve maxLength=40, got %+v", nick.Constraints)
	}

	contact := doc.Root.Properties["contact"]
	if contact == nil || len(contact.Types) != 2 || contact.Types[0] != contract.TypeInteger || contact.Types[1] != contract.TypeString {
		t.Fatalf("expected [integer, string] union for contact, got %+v", contact)
	}

	// Non-array composition must fail cleanly.
	for _, bad := range []string{
		`{"allOf": {}}`,
		`{"oneOf": []}`,
		`{"anyOf": "invalid"}`,
	} {
		if _, err := a.Parse(strings.NewReader(bad), contract.DefaultLimits()); err == nil {
			t.Fatalf("expected error for invalid composition %s", bad)
		}
	}

	// Depth limit must still apply inside allOf/oneOf.
	if _, err := a.Parse(strings.NewReader(schema), contract.ParseLimits{MaxBytes: 8192, MaxDepth: 2, MaxNodes: 500}); err == nil {
		t.Fatal("expected depth limit error inside composition")
	}
}

func FuzzJSONSchemaAdapter(f *testing.F) {
	f.Add([]byte(`{"type":"object","properties":{"id":{"type":"integer"}}}`))
	f.Add([]byte(`{"$ref":"#/$defs/A","$defs":{"A":{"$ref":"#/$defs/A"}}}`))
	f.Add([]byte(`{"allOf":[{"type":"object","properties":{"id":{"type":"string"}}}],"anyOf":[{"type":"object"},{"type":"null"}]}`))
	f.Add([]byte(`{"oneOf":[{"type":"string","enum":["a"]},{"type":"integer"}]}`))

	a := jsonschema.New()
	limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 16, MaxNodes: 500}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = a.Parse(bytes.NewReader(data), limits)
	})
}
