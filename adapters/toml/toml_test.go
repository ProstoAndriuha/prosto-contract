package tomladapter_test

import (
	"bytes"
	"strings"
	"testing"

	tomladapter "github.com/ProstoAndriuha/prosto-contract/adapters/toml"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestTOMLAdapter(t *testing.T) {
	input := `date = 2026-12-17
time = 20:00:00
local = 2026-12-17T20:00:00
offset = 2026-12-17T20:00:00Z
values = [1, "two"]

[server]
port = 8080
ratio = 0.25
tls = true
"key/with~symbols" = "secret demo value"

[[server.endpoints]]
path = "/index"
[[server.endpoints]]
path = "/health"
`
	a := tomladapter.New()
	doc, err := a.Parse(strings.NewReader(input), contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if doc.Format != "toml" || doc.Kind != contract.KindSample {
		t.Fatalf("unexpected document: %+v", doc)
	}
	for _, k := range []string{"date", "time", "local", "offset"} {
		if got := doc.Root.Properties[k]; len(got.Types) != 1 || got.Types[0] != contract.TypeString {
			t.Fatalf("%s: types = %v, want string", k, got.Types)
		}
	}
	server := doc.Root.Properties["server"]
	for key, want := range map[string]contract.ValueType{"port": contract.TypeInteger, "ratio": contract.TypeNumber, "tls": contract.TypeBoolean} {
		if got := server.Properties[key].Types[0]; got != want {
			t.Fatalf("%s: type = %s, want %s", key, got, want)
		}
	}
	scalar := server.Properties["key/with~symbols"]
	if scalar.Path != "/server/key~1with~0symbols" || scalar.ValueHash != contract.HashScalar(contract.TypeString, "secret demo value") {
		t.Fatalf("unexpected scalar node: %+v", scalar)
	}
	endpoints := server.Properties["endpoints"]
	if endpoints.Types[0] != contract.TypeArray || endpoints.Items.Properties["path"].Types[0] != contract.TypeString {
		t.Fatalf("unexpected endpoints: %+v", endpoints)
	}
	if got := doc.Root.Properties["values"].Items.Types; len(got) != 2 {
		t.Fatalf("mixed array item types = %v, want both integer and string", got)
	}
}

func TestTOMLAdapterLimits(t *testing.T) {
	a := tomladapter.New()
	cases := []struct {
		name, data string
		limits     contract.ParseLimits
	}{
		{"bytes", "value = 123\n", contract.ParseLimits{MaxBytes: 4}},
		{"depth", "[a.b]\nc = 1\n", contract.ParseLimits{MaxDepth: 3}},
		{"nodes", "values = [1, 2, 3]\n", contract.ParseLimits{MaxNodes: 4}},
		{"malformed", "value = not-a-toml-value\n", contract.DefaultLimits()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := a.Parse(strings.NewReader(c.data), c.limits); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func FuzzTOMLAdapter(f *testing.F) {
	f.Add([]byte("server.port = 8080\n"))
	f.Add([]byte("[[server]]\nport = 8080\n"))
	f.Add([]byte("dates = [2026-12-17, 15:38:43]\n"))
	a := tomladapter.New()
	limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 16, MaxNodes: 500}
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = a.Parse(bytes.NewReader(data), limits) })
}
