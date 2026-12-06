// Package report builds evaluation results and renders them to Text, JSON, Markdown, and SARIF.
package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
)

// Summary counts findings by severity.
type Summary struct {
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Info     int `json:"info"`
}

// Result is the complete, deterministic output of a contract compatibility check.
type Result struct {
	Version  string          `json:"version"`
	OldPath  string          `json:"old_path"`
	NewPath  string          `json:"new_path"`
	Adapter  string          `json:"adapter"`
	Kind     contract.Kind   `json:"kind"`
	Findings []rules.Finding `json:"findings"`
	Summary  Summary         `json:"summary"`
	Passed   bool            `json:"passed"`
	ExitCode int             `json:"exit_code"`
}

// Reporter formats a Result onto an output stream.
type Reporter interface {
	Name() string
	Render(w io.Writer, res Result) error
}

// BuildResult summarizes findings and computes Passed and ExitCode according to pol.
func BuildResult(version, oldPath, newPath, adapter string, kind contract.Kind, findings []rules.Finding, pol policy.Policy) Result {
	var sum Summary
	for _, f := range findings {
		switch f.Severity {
		case rules.SeverityError:
			sum.Errors++
		case rules.SeverityWarning:
			sum.Warnings++
		case rules.SeverityInfo:
			sum.Info++
		}
	}

	if findings == nil {
		findings = []rules.Finding{}
	}

	passed := sum.Errors == 0
	if strings.EqualFold(pol.FailOn, "warning") && sum.Warnings > 0 {
		passed = false
	}

	exitCode := 0
	if !passed {
		exitCode = 1
	}

	return Result{
		Version:  version,
		OldPath:  oldPath,
		NewPath:  newPath,
		Adapter:  adapter,
		Kind:     kind,
		Findings: findings,
		Summary:  sum,
		Passed:   passed,
		ExitCode: exitCode,
	}
}

// NewReporter returns a Reporter for the requested output format.
func NewReporter(format string) (Reporter, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "text":
		return TextReporter{}, nil
	case "json":
		return JSONReporter{}, nil
	case "markdown", "md":
		return MarkdownReporter{}, nil
	case "sarif":
		return SARIFReporter{}, nil
	default:
		return nil, fmt.Errorf("unsupported output format %q (expected text, json, markdown, or sarif)", format)
	}
}
