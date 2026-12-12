package envadapter_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	envadapter "github.com/ProstoAndriuha/prosto-contract/adapters/env"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestENVAdapter(t *testing.T) {
	input := "  # comment\r\n\r\n" + `export TOKEN = secret-one=a#b  # ignored
QUOTED="  secret-two # \"quoted\"\n " # ignored
LITERAL='secret-three\n#'
EMPTY=
PORT=8080
PORT=9090`
	want := map[string]string{
		"TOKEN":   "secret-one=a#b",
		"QUOTED":  "  secret-two # \"quoted\"\n ",
		"LITERAL": `secret-three\n#`,
		"EMPTY":   "",
		"PORT":    "9090",
	}
	doc, err := envadapter.New().Parse(strings.NewReader(input), contract.ParseLimits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != contract.KindSample || doc.Format != "env" || doc.Root.Path != "/" || doc.Root.Types[0] != contract.TypeObject {
		t.Fatal("expected an env sample with an object root")
	}
	if len(doc.Root.Properties) != len(want) {
		t.Fatalf("got %d keys, want %d", len(doc.Root.Properties), len(want))
	}
	for key, value := range want {
		node := doc.Root.Properties[key]
		if node == nil || node.Name != key || node.Path != "/"+key || node.Types[0] != contract.TypeString {
			t.Errorf("missing or invalid string node for %s", key)
		} else if node.ValueHash != contract.HashScalar(contract.TypeString, value) {
			t.Errorf("unexpected hash for %s", key)
		}
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("secret-")) {
		t.Fatal("document contains a raw value")
	}
}

func TestENVInvalidAssignments(t *testing.T) {
	for _, line := range []string{"secret-value", "=secret-value", "1BAD=secret-value", `A="secret-value`, "A='secret-value' trailing"} {
		doc, err := envadapter.New().Parse(strings.NewReader("# comment\n"+line), contract.DefaultLimits())
		if doc != nil || err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "secret-value") {
			t.Fatal("expected a line number without input data on parse failure")
		}
	}
}

func TestENVLimits(t *testing.T) {
	a := envadapter.New()
	for _, tc := range []struct {
		input  string
		limits contract.ParseLimits
		want   string
	}{
		{"A=1", contract.ParseLimits{MaxBytes: 2}, "size"},
		{"A=1", contract.ParseLimits{MaxDepth: 1}, "depth"},
		{"A=1\nB=2", contract.ParseLimits{MaxNodes: 2}, "node count"},
		{"A=1\nA=2", contract.ParseLimits{MaxNodes: 2}, "node count"},
	} {
		if _, err := a.Parse(strings.NewReader(tc.input), tc.limits); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("expected %s error, got %v", tc.want, err)
		}
	}

	input := "LONG=" + strings.Repeat("x", 70<<10)
	limits := contract.ParseLimits{MaxBytes: int64(len(input)), MaxDepth: 2, MaxNodes: 2}
	if _, err := a.Parse(strings.NewReader(input), limits); err != nil {
		t.Fatalf("valid input at limits: %v", err)
	}
}

func FuzzENVAdapter(f *testing.F) {
	f.Add([]byte("# example\nA=1\nB='x#y'\n"))
	f.Add([]byte(`KEY="unterminated\`))
	a := envadapter.New()
	limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 2, MaxNodes: 100}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = a.Parse(bytes.NewReader(data), limits)
	})
}
