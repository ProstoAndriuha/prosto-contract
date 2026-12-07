package report_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/report"
)

func TestSARIFOutput(t *testing.T) {
	var buf bytes.Buffer
	if err := (report.SARIFReporter{}).Render(&buf, sampleResult()); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema  string `json:"$schema"`
		Version string `json:"version"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name    string `json:"name"`
					Version string `json:"version"`
					Rules   []struct {
						ID string `json:"id"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID string `json:"ruleId"`
				Level  string `json:"level"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}

	const schema = "https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/schemas/sarif-schema-2.1.0.json"
	if doc.Version != "2.1.0" || doc.Schema != schema {
		t.Errorf("unexpected SARIF version %q or schema URI %q", doc.Version, doc.Schema)
	}
	if len(doc.Runs) != 1 {
		t.Fatalf("got %d runs, want 1", len(doc.Runs))
	}
	run := doc.Runs[0]
	if driver := run.Tool.Driver; driver.Name != "ProstoContract" || driver.Version != "0.1.0" {
		t.Errorf("unexpected SARIF driver name %q or version %q", driver.Name, driver.Version)
	}

	wantLevels := map[string]string{"PC001": "error", "PC002": "error", "PC003": "warning", "PC004": "note"}
	gotLevels := make(map[string]string, len(run.Results))
	ruleIDs := make(map[string]bool, len(run.Tool.Driver.Rules))
	for _, rule := range run.Tool.Driver.Rules {
		ruleIDs[rule.ID] = true
	}
	for _, result := range run.Results {
		if !ruleIDs[result.RuleID] {
			t.Errorf("result ruleId %q is not listed in the driver", result.RuleID)
		}
		gotLevels[result.RuleID] = result.Level
	}
	if len(run.Results) != len(wantLevels) || !maps.Equal(gotLevels, wantLevels) {
		t.Errorf("got %d results and levels %v, want %d results and levels %v",
			len(run.Results), gotLevels, len(wantLevels), wantLevels)
	}
}
