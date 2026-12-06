package yamladapter_test

import (
	"bytes"
	"strings"
	"testing"

	yamladapter "github.com/ProstoAndriuha/prosto-contract/adapters/yaml"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestYAMLAdapterTypesAndAliasBombProtection(t *testing.T) {
	a := yamladapter.New()
	doc, err := a.Parse(strings.NewReader("port: 8080\nratio: 0.75\nenabled: true\n"), contract.DefaultLimits())
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if doc.Root.Properties["port"].Types[0] != contract.TypeInteger {
		t.Fatalf("port type = %v, want integer", doc.Root.Properties["port"].Types)
	}
	if doc.Root.Properties["ratio"].Types[0] != contract.TypeNumber {
		t.Fatalf("ratio type = %v, want number", doc.Root.Properties["ratio"].Types)
	}

	// Alias bomb (billion laughs style) must be stopped by MaxNodes.
	bomb := `a: &a ["x", "x", "x", "x", "x"]
b: &b [*a, *a, *a, *a, *a]
c: &c [*b, *b, *b, *b, *b]
d: &d [*c, *c, *c, *c, *c]
`
	if _, err := a.Parse(strings.NewReader(bomb), contract.ParseLimits{MaxBytes: 4096, MaxDepth: 32, MaxNodes: 100}); err == nil {
		t.Fatal("expected alias bomb to trigger node count limit")
	}

	// Multi-document YAML must fail cleanly.
	if _, err := a.Parse(strings.NewReader("a: 1\n---\nb: 2\n"), contract.DefaultLimits()); err == nil {
		t.Fatal("expected multi-document YAML error")
	}
}

func FuzzYAMLAdapter(f *testing.F) {
	f.Add([]byte("server:\n  port: 8080\n  tls: true\n"))
	f.Add([]byte("- a\n- b\n"))

	a := yamladapter.New()
	limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 16, MaxNodes: 500}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = a.Parse(bytes.NewReader(data), limits)
	})
}
