package diff_test

import (
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
)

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
