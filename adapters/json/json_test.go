package jsonadapter_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	jsonadapter "github.com/ProstoAndriuha/prosto-contract/adapters/json"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestJSONAdapterTypesAndLimits(t *testing.T) {
	a := jsonadapter.New()
	doc, err := a.Parse(strings.NewReader(`{"id": 123, "score": 9.5, "secret": "token_xyz_123"}`), contract.DefaultLimits())
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if doc.Root.Properties["id"].Types[0] != contract.TypeInteger {
		t.Fatalf("id type = %v, want integer", doc.Root.Properties["id"].Types)
	}
	if doc.Root.Properties["score"].Types[0] != contract.TypeNumber {
		t.Fatalf("score type = %v, want number", doc.Root.Properties["score"].Types)
	}

	serialized, _ := json.Marshal(doc)
	if bytes.Contains(serialized, []byte("token_xyz_123")) {
		t.Fatal("raw scalar value leaked into parsed contract document")
	}

	// Trailing tokens must fail.
	if _, err := a.Parse(strings.NewReader(`{"a":1}{"b":2}`), contract.DefaultLimits()); err == nil {
		t.Fatal("expected trailing token error")
	}

	// Oversized input must fail.
	if _, err := a.Parse(strings.NewReader(`{"a":"123456"}`), contract.ParseLimits{MaxBytes: 5, MaxDepth: 10, MaxNodes: 100}); err == nil {
		t.Fatal("expected max bytes error")
	}

	// Excessive nesting depth must fail.
	deep := strings.Repeat(`{"a":`, 10) + `1` + strings.Repeat(`}`, 10)
	if _, err := a.Parse(strings.NewReader(deep), contract.ParseLimits{MaxBytes: 1024, MaxDepth: 4, MaxNodes: 100}); err == nil {
		t.Fatal("expected max depth error")
	}
}

func FuzzJSONAdapter(f *testing.F) {
	f.Add([]byte(`{"id": 123, "items": [{"ok": true}]}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`{bad`))

	a := jsonadapter.New()
	limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 16, MaxNodes: 500}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = a.Parse(bytes.NewReader(data), limits)
	})
}
