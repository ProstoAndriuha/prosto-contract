// Package rules maps structural and schema changes to rule IDs and policy-adjusted findings.
package rules

import (
	"sort"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
)

// Severity represents the impact level of a Finding.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
	SeverityIgnore  Severity = "ignore"
)

// RuleMeta describes a built-in compatibility rule.
type RuleMeta struct {
	ID              string
	Name            string
	DefaultSeverity Severity
	Description     string
}

// Finding is a rule-evaluated compatibility outcome ready for reporting.
type Finding struct {
	RuleID     string          `json:"rule_id"`
	Severity   Severity        `json:"severity"`
	Path       string          `json:"path"`
	Message    string          `json:"message"`
	ChangeType diff.ChangeType `json:"change_type"`
}

var catalog = []RuleMeta{
	{ID: "PC001", Name: "type-changed", DefaultSeverity: SeverityError, Description: "Value or schema type changed incompatibly"},
	{ID: "PC002", Name: "property-removed", DefaultSeverity: SeverityError, Description: "Existing property was removed"},
	{ID: "PC003", Name: "possible-rename", DefaultSeverity: SeverityWarning, Description: "Removed property appears renamed to a sibling property"},
	{ID: "PC004", Name: "property-added", DefaultSeverity: SeverityInfo, Description: "New property was added"},
	{ID: "PC005", Name: "required-added", DefaultSeverity: SeverityError, Description: "Required property added in schema"},
	{ID: "PC006", Name: "required-removed", DefaultSeverity: SeverityInfo, Description: "Property is no longer required in schema"},
	{ID: "PC007", Name: "constraint-tightened", DefaultSeverity: SeverityError, Description: "Schema validation constraint became stricter"},
	{ID: "PC008", Name: "constraint-relaxed", DefaultSeverity: SeverityInfo, Description: "Schema validation constraint became more permissive"},
	{ID: "PC009", Name: "enum-removed", DefaultSeverity: SeverityError, Description: "Allowed enum value was removed"},
	{ID: "PC010", Name: "enum-added", DefaultSeverity: SeverityInfo, Description: "New allowed enum value was added"},
	{ID: "PC011", Name: "additional-properties-restricted", DefaultSeverity: SeverityError, Description: "additionalProperties restricted to false"},
	{ID: "PC012", Name: "additional-properties-relaxed", DefaultSeverity: SeverityInfo, Description: "additionalProperties relaxed to true"},
	{ID: "PC013", Name: "nullability-removed", DefaultSeverity: SeverityError, Description: "Nullable field no longer permits null"},
	{ID: "PC014", Name: "array-items-changed", DefaultSeverity: SeverityError, Description: "Array item type or schema changed incompatibly"},
	{ID: "PC015", Name: "deprecated-added", DefaultSeverity: SeverityWarning, Description: "Field or schema node marked as deprecated"},
	{ID: "PC016", Name: "property-reordered", DefaultSeverity: SeverityError, Description: "Existing CSV columns changed relative order"},
}

var metaByID = func() map[string]RuleMeta {
	m := make(map[string]RuleMeta, len(catalog))
	for _, r := range catalog {
		m[r.ID] = r
	}
	return m
}()

// Catalog returns a copy of all built-in compatibility rules in ID order.
func Catalog() []RuleMeta {
	out := make([]RuleMeta, len(catalog))
	copy(out, catalog)
	return out
}

// Evaluate applies pol to changes and returns deterministically sorted findings.
func Evaluate(changes []diff.Change, pol policy.Policy) []Finding {
	findings := make([]Finding, 0, len(changes))
	for _, ch := range changes {
		if pol.IsIgnoredPath(ch.Path) {
			continue
		}

		ruleID, baseSev := mapChangeToRule(ch.Type)
		sev := applyPolicySeverity(ruleID, baseSev, pol)
		if sev == SeverityIgnore {
			continue
		}

		findings = append(findings, Finding{
			RuleID:     ruleID,
			Severity:   sev,
			Path:       ch.Path,
			Message:    ch.Detail,
			ChangeType: ch.Type,
		})
	}

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		if findings[i].RuleID != findings[j].RuleID {
			return findings[i].RuleID < findings[j].RuleID
		}
		return findings[i].Message < findings[j].Message
	})
	return findings
}

func mapChangeToRule(ct diff.ChangeType) (string, Severity) {
	var id string
	switch ct {
	case diff.ChangeTypeChanged:
		id = "PC001"
	case diff.ChangePropertyRemoved:
		id = "PC002"
	case diff.ChangePossibleRename:
		id = "PC003"
	case diff.ChangePropertyAdded:
		id = "PC004"
	case diff.ChangeRequiredAdded:
		id = "PC005"
	case diff.ChangeRequiredRemoved:
		id = "PC006"
	case diff.ChangeConstraintTightened:
		id = "PC007"
	case diff.ChangeConstraintRelaxed:
		id = "PC008"
	case diff.ChangeEnumRemoved:
		id = "PC009"
	case diff.ChangeEnumAdded:
		id = "PC010"
	case diff.ChangeAdditionalPropsRestricted:
		id = "PC011"
	case diff.ChangeAdditionalPropsRelaxed:
		id = "PC012"
	case diff.ChangeNullabilityRemoved:
		id = "PC013"
	case diff.ChangeNullabilityAdded:
		return "PC008", SeverityInfo
	case diff.ChangeArrayItemsChanged:
		id = "PC014"
	case diff.ChangeDeprecatedAdded:
		id = "PC015"
	case diff.ChangePropertyReordered:
		id = "PC016"
	default:
		return "PC001", SeverityError
	}

	if meta, ok := metaByID[id]; ok {
		return id, meta.DefaultSeverity
	}
	return id, SeverityError
}

func applyPolicySeverity(ruleID string, base Severity, pol policy.Policy) Severity {
	sev := base
	switch pol.Mode {
	case policy.ModeStrict:
		if sev == SeverityWarning {
			sev = SeverityError
		}
	case policy.ModeLenient:
		if ruleID == "PC007" || ruleID == "PC011" {
			sev = SeverityWarning
		}
	}

	if override, ok := pol.Rules[ruleID]; ok {
		switch strings.ToLower(strings.TrimSpace(override)) {
		case "error":
			sev = SeverityError
		case "warning":
			sev = SeverityWarning
		case "info":
			sev = SeverityInfo
		case "ignore":
			sev = SeverityIgnore
		}
	}
	return sev
}
