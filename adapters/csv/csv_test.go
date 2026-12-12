package csvadapter

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestParseInfersColumnTypes(t *testing.T) {
	input := "\xef\xbb\xbfsupplier_id,units,total,approved,notes,unknown,\"area/~\"\r\n" +
		"0012,0,12,true,\"packed, inspected\",,west\r\n" +
		"0013,-3,12.5,FALSE,\"priority\nshipment\", ,42\r\n" +
		"0014,4,1e2,,,," + "\r\n"
	doc, err := New().Parse(strings.NewReader(input), contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if doc.Format != "csv" || doc.Kind != contract.KindSample || !slices.Equal(doc.Root.Types, []contract.ValueType{contract.TypeObject}) {
		t.Fatalf("unexpected document: %+v", doc)
	}
	order := []string{"supplier_id", "units", "total", "approved", "notes", "unknown", "area/~"}
	if !slices.Equal(doc.Root.PropertyOrder, order) {
		t.Fatalf("column order = %v, want %v", doc.Root.PropertyOrder, order)
	}
	want := map[string]contract.ValueType{
		"supplier_id": contract.TypeString,
		"units":       contract.TypeInteger,
		"total":       contract.TypeNumber,
		"approved":    contract.TypeBoolean,
		"notes":       contract.TypeString,
		"unknown":     contract.TypeUnknown,
		"area/~":      contract.TypeString,
	}
	for name, valueType := range want {
		node := doc.Root.Properties[name]
		if node == nil || !slices.Equal(node.Types, []contract.ValueType{valueType}) || node.ValueHash != "" {
			t.Errorf("column %q = %+v, want type %q without retained data", name, node, valueType)
		}
	}
	if path := doc.Root.Properties["area/~"].Path; path != "/area~1~0" {
		t.Errorf("escaped path = %q, want /area~1~0", path)
	}
}

func TestParseRejectsInvalidCSV(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "\n", "no header"},
		{"invalid encoding", "id,\xff\n1,2\n", "valid UTF-8"},
		{"blank column", "id, \n1,2\n", "column 2 is blank"},
		{"duplicate column", "id,id\n1,2\n", "column 2 repeats"},
		{"unclosed header quote", "\"id,price", "parse csv header"},
		{"short row", "id,price\n1\n", "wrong number of fields"},
		{"long row", "id,price\n1,2,3\n", "wrong number of fields"},
		{"unclosed value quote", "id,price\n1,\"xyz", "parse csv row"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Parse(strings.NewReader(tt.input), contract.DefaultLimits())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestParseLimits(t *testing.T) {
	const input = "id,price\n1,2\n"
	tests := []struct {
		name   string
		limits contract.ParseLimits
		want   string
	}{
		{"byte limit", contract.ParseLimits{MaxBytes: int64(len(input)) - 1}, "maximum allowed size"},
		{"depth limit", contract.ParseLimits{MaxDepth: 1}, "nesting depth"},
		{"header limit", contract.ParseLimits{MaxNodes: 2}, "node count"},
		{"cell limit", contract.ParseLimits{MaxNodes: 4}, "node count"},
		{"exact limits", contract.ParseLimits{MaxBytes: int64(len(input)), MaxDepth: 2, MaxNodes: 5}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Parse(strings.NewReader(input), tt.limits)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestFieldBudgetBeforeDecodingWideRecords(t *testing.T) {
	// The unclosed quotes would give a syntax error if decoding happened first.
	t.Run("header width", func(t *testing.T) {
		input := "id," + strings.Repeat(",", 2000) + "\""
		_, err := New().Parse(strings.NewReader(input), contract.ParseLimits{MaxNodes: 100})
		if err == nil || !strings.Contains(err.Error(), "node count") {
			t.Fatalf("got %v, want node count error", err)
		}
	})
	t.Run("data width", func(t *testing.T) {
		input := "id,price\n1,2," + strings.Repeat(",", 2000) + "\""
		_, err := New().Parse(strings.NewReader(input), contract.DefaultLimits())
		if err == nil || !strings.Contains(err.Error(), "wrong number of fields") {
			t.Fatalf("got %v, want field count error", err)
		}
	})
}

func TestFieldBudgetWithQuotedMultilineRecords(t *testing.T) {
	input := "\r\nid,\"item,name\"\r\n\r\n1,\"line \"\"one\"\"\r\n\r\n, two\"\r\n\r\n2,ok\r"
	doc, err := New().Parse(strings.NewReader(input), contract.ParseLimits{MaxNodes: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(doc.Root.PropertyOrder, []string{"id", "item,name"}) {
		t.Fatalf("wrong header: %v", doc.Root.PropertyOrder)
	}
	_, err = New().Parse(strings.NewReader(input), contract.ParseLimits{MaxNodes: 6})
	if err == nil || !strings.Contains(err.Error(), "node count") {
		t.Fatalf("got %v, want node count error", err)
	}
}

func FuzzCSVAdapter(f *testing.F) {
	f.Add("id,price\n001,12.5\n")
	f.Add("id,notes\n001,\"line one\nline two\"\n")
	f.Add("id,id\n1,2\n")
	f.Add("id,price\n1\n")
	f.Fuzz(func(t *testing.T, input string) {
		limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 2, MaxNodes: 256}
		doc, err := New().Parse(strings.NewReader(input), limits)
		if err != nil {
			return
		}
		order := doc.Root.PropertyOrder
		properties := doc.Root.Properties
		if len(order) != len(properties) || len(order) == 0 {
			t.Fatalf("inconsistent header: %v with %d columns", order, len(properties))
		}
		for _, name := range order {
			node := properties[name]
			if node == nil || len(node.Types) != 1 || node.ValueHash != "" {
				t.Fatalf("invalid inferred column %q", name)
			}
		}
		again, err := New().Parse(strings.NewReader(input), limits)
		if err != nil || !reflect.DeepEqual(doc, again) {
			t.Fatal("parsing the same sample twice yielded different contracts")
		}
	})
}
