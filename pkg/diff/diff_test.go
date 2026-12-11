package diff_test

import (
	"slices"
	"strings"
	"testing"

	csvadapter "github.com/ProstoAndriuha/prosto-contract/adapters/csv"
	jsonadapter "github.com/ProstoAndriuha/prosto-contract/adapters/json"
	yamladapter "github.com/ProstoAndriuha/prosto-contract/adapters/yaml"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
)

func TestCompareCSVSharedColumnOrder(t *testing.T) {
	original := parseSample(t, csvadapter.New(), "id,units,price\n1,2,3\n")
	tests := []struct {
		name string
		next string
		want []string
	}{
		{"added between shared columns", "id,units,note,price\n1,2,new,3\n", []string{"property_added /note"}},
		{"removed between shared columns", "id,price\n1,3\n", []string{"property_removed /units"}},
		{"swapped shared columns", "units,id,price\n2,1,3\n", []string{"property_reordered /"}},
		{"swap with addition and removal", "price,note,id\n3,new,1\n", []string{"property_reordered /", "property_removed /units", "property_added /note"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := parseSample(t, csvadapter.New(), tt.next)
			changes, err := diff.Compare(original, next)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, change := range changes {
				got = append(got, string(change.Type)+" "+change.Path)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("changes = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompareCSVUnknownTypeAcrossFormats(t *testing.T) {
	blank := parseSample(t, csvadapter.New(), "id,units\n1,\n")
	typedCSV := parseSample(t, csvadapter.New(), "id,units\n1,5\n")
	json := parseSample(t, jsonadapter.New(), `{"units": 5, "id": 1}`)
	yaml := parseSample(t, yamladapter.New(), "units: 5\nid: 1\n")
	for _, pair := range [][2]*contract.Document{
		{blank, typedCSV},
		{typedCSV, blank},
		{blank, json},
		{json, blank},
		{blank, yaml},
		{yaml, blank},
	} {
		changes, err := diff.Compare(pair[0], pair[1])
		if err != nil || len(changes) != 0 {
			t.Errorf("%s -> %s: got %v, %v; want no changes", pair[0].Format, pair[1].Format, changes, err)
		}
	}
}

func TestCompareSampleAnyStillSignalsTypeChange(t *testing.T) {
	doc := &contract.Document{Format: "json", Kind: contract.KindSample, Root: &contract.Node{Types: []contract.ValueType{contract.TypeAny}}}
	typed := parseSample(t, yamladapter.New(), "12")
	changes, err := diff.Compare(doc, typed)
	if err != nil || len(changes) != 1 || changes[0].Type != diff.ChangeTypeChanged {
		t.Fatalf("got %v, %v; want one type change", changes, err)
	}
}

func parseSample(t *testing.T, adapter contract.Adapter, input string) *contract.Document {
	t.Helper()
	doc, err := adapter.Parse(strings.NewReader(input), contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestCompareRejectsKindMismatch(t *testing.T) {
	sample := &contract.Document{Format: "json", Kind: contract.KindSample, Root: &contract.Node{Path: "/"}}
	schema := &contract.Document{Format: "jsonschema", Kind: contract.KindSchema, Root: &contract.Node{Path: "/"}}
	if _, err := diff.Compare(sample, schema); err == nil {
		t.Fatal("expected error when comparing sample against schema")
	}
}

func TestCompareSchemaEvolution(t *testing.T) {
	minOld := 2
	minNew := 5
	apTrue := true
	apFalse := false

	oldDoc := &contract.Document{
		Format: "jsonschema",
		Kind:   contract.KindSchema,
		Root: &contract.Node{
			Path:                 "/",
			Types:                []contract.ValueType{contract.TypeObject},
			AdditionalProperties: &apTrue,
			Required:             map[string]bool{"id": true},
			Properties: map[string]*contract.Node{
				"id":     {Path: "/id", Types: []contract.ValueType{contract.TypeInteger}},
				"status": {Path: "/status", Types: []contract.ValueType{contract.TypeString}, Constraints: contract.Constraints{Enum: []string{`"active"`, `"paused"`}}},
				"title":  {Path: "/title", Types: []contract.ValueType{contract.TypeString}, Nullable: true, Constraints: contract.Constraints{MinLength: &minOld}},
			},
		},
	}

	newDoc := &contract.Document{
		Format: "jsonschema",
		Kind:   contract.KindSchema,
		Root: &contract.Node{
			Path:                 "/",
			Types:                []contract.ValueType{contract.TypeObject},
			AdditionalProperties: &apFalse,
			Required:             map[string]bool{"id": true, "tenant": true},
			Properties: map[string]*contract.Node{
				"id":     {Path: "/id", Types: []contract.ValueType{contract.TypeNumber}}, // widening integer -> number is compatible
				"status": {Path: "/status", Types: []contract.ValueType{contract.TypeString}, Constraints: contract.Constraints{Enum: []string{`"active"`}, Deprecated: true}},
				"title":  {Path: "/title", Types: []contract.ValueType{contract.TypeString}, Nullable: false, Constraints: contract.Constraints{MinLength: &minNew}},
				"tenant": {Path: "/tenant", Types: []contract.ValueType{contract.TypeString}},
			},
		},
	}

	changes, err := diff.Compare(oldDoc, newDoc)
	if err != nil {
		t.Fatalf("compare error: %v", err)
	}

	seen := map[diff.ChangeType]bool{}
	for _, ch := range changes {
		seen[ch.Type] = true
		if ch.Type == diff.ChangeTypeChanged && ch.Path == "/id" {
			t.Fatal("widening integer -> number in schema mode should be compatible")
		}
	}

	for _, want := range []diff.ChangeType{
		diff.ChangeAdditionalPropsRestricted,
		diff.ChangeRequiredAdded,
		diff.ChangeEnumRemoved,
		diff.ChangeDeprecatedAdded,
		diff.ChangeNullabilityRemoved,
		diff.ChangeConstraintTightened,
		diff.ChangePropertyAdded,
	} {
		if !seen[want] {
			t.Fatalf("expected change type %s in %+v", want, changes)
		}
	}
}
