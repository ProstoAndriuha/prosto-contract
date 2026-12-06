package report_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
	"github.com/ProstoAndriuha/prosto-contract/pkg/report"
	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
)

func sampleResult() report.Result {
	findings := []rules.Finding{
		{RuleID: "PC001", Severity: rules.SeverityError, Path: "/id", Message: "integer → string", ChangeType: diff.ChangeTypeChanged},
		{RuleID: "PC002", Severity: rules.SeverityError, Path: "/email", Message: "property removed", ChangeType: diff.ChangePropertyRemoved},
		{RuleID: "PC003", Severity: rules.SeverityWarning, Path: "/name", Message: "possible rename", ChangeType: diff.ChangePossibleRename},
		{RuleID: "PC004", Severity: rules.SeverityInfo, Path: "/username", Message: "property added", ChangeType: diff.ChangePropertyAdded},
	}
	return report.BuildResult("0.1.0", "old.json", "new.json", "json", contract.KindSample, findings, policy.Default())
}

func TestTextReporterFormat(t *testing.T) {
	var buf bytes.Buffer
	if err := (report.TextReporter{}).Render(&buf, sampleResult()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"ProstoContract v0.1.0",
		"Comparing data contracts...",
		"✖ PC001  /id: integer → string",
		"✖ PC002  /email: property removed",
		"⚠ PC003  /name: possible rename",
		"✓ PC004  /username: property added",
		"Compatibility check failed",
		"2 errors · 1 warning · 1 information",
		"Exit code: 1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("text output missing %q:\n%s", want, out)
		}
	}
}

func TestReportersValidAndDeterministic(t *testing.T) {
	res := sampleResult()
	formats := []string{"text", "json", "markdown", "sarif"}

	for _, f := range formats {
		rep, err := report.NewReporter(f)
		if err != nil {
			t.Fatal(err)
		}
		var first bytes.Buffer
		if err := rep.Render(&first, res); err != nil {
			t.Fatal(err)
		}
		for range 50 {
			var next bytes.Buffer
			if err := rep.Render(&next, res); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(first.Bytes(), next.Bytes()) {
				t.Fatalf("format %s produced non-deterministic output", f)
			}
		}

		if f == "json" || f == "sarif" {
			var parsed map[string]any
			if err := json.Unmarshal(first.Bytes(), &parsed); err != nil {
				t.Fatalf("format %s produced invalid JSON: %v", f, err)
			}
			if f == "sarif" && parsed["version"] != "2.1.0" {
				t.Fatalf("unexpected sarif version: %v", parsed["version"])
			}
		}
	}
}
