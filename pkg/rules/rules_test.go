package rules_test

import (
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
)

func TestEvaluateModesAndOverrides(t *testing.T) {
	changes := []diff.Change{
		{Type: diff.ChangePossibleRename, Path: "/name", Kind: contract.KindSample, Detail: "possible rename"},
		{Type: diff.ChangePropertyAdded, Path: "/username", Kind: contract.KindSample, Detail: "property added"},
		{Type: diff.ChangePropertyRemoved, Path: "/debug/token", Kind: contract.KindSample, Detail: "property removed"},
	}

	strictPol := policy.Policy{
		Mode:        policy.ModeStrict,
		FailOn:      "error",
		IgnorePaths: []string{"/debug/*"},
		Rules:       map[string]string{"PC004": "ignore"},
	}

	findings := rules.Evaluate(changes, strictPol)
	if len(findings) != 1 {
		t.Fatalf("got %d findings (%+v), want 1", len(findings), findings)
	}
	if findings[0].RuleID != "PC003" || findings[0].Severity != rules.SeverityError {
		t.Fatalf("strict mode should upgrade PC003 to error, got %+v", findings[0])
	}
}

func TestCatalogNonEmpty(t *testing.T) {
	cat := rules.Catalog()
	if len(cat) < 15 {
		t.Fatalf("expected at least 15 rules, got %d", len(cat))
	}
}
