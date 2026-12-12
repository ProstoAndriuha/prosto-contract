package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/internal/cli"
	"github.com/ProstoAndriuha/prosto-contract/pkg/report"
)

func TestCLICSVCompatibility(t *testing.T) {
	dir := t.TempDir()
	write := func(t *testing.T, name, contents string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	original := write(t, "original.csv", "supplier_id,units,price\n0012,10,4.25\n0013,6,5.10\n")
	tests := []struct {
		name     string
		next     string
		code     int
		findings []string
	}{
		{"value edits", "supplier_id,units,price\n0012,14,8.50\n", 0, nil},
		{"added column", "supplier_id,units,price,note\n0012,10,4.25,backorder\n", 0, []string{"PC004 /note info"}},
		{"removed column", "supplier_id,units\n0012,10\n", 1, []string{"PC002 /price error"}},
		{"renamed column", "supplier_id,units,unit_price\n0012,10,4.25\n", 1, []string{"PC002 /price error", "PC004 /unit_price info"}},
		{"changed type", "supplier_id,units,price\n0012,10,4.25\n0013,6,TBD\n", 1, []string{"PC001 /price error"}},
		{"reordered columns", "units,supplier_id,price\n10,0012,4.25\n", 1, []string{"PC016 / error"}},
		{"header only", "supplier_id,units,price\n", 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := write(t, "next.csv", tt.next)
			var stdout, stderr bytes.Buffer
			code := cli.Execute([]string{"check", original, next, "--format", "json"}, &stdout, &stderr, cli.BuildInfo{})
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d; stderr=%s; stdout=%s", code, tt.code, &stderr, &stdout)
			}
			var result report.Result
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Adapter != "csv" || result.Kind != "sample" || result.Passed != (tt.code == 0) || result.ExitCode != tt.code {
				t.Fatalf("unexpected result: %+v", result)
			}
			var findings []string
			for _, f := range result.Findings {
				findings = append(findings, f.RuleID+" "+f.Path+" "+string(f.Severity))
			}
			if !slices.Equal(findings, tt.findings) {
				t.Errorf("findings = %v, want %v", findings, tt.findings)
			}
		})
	}
}
