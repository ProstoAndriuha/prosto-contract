package report

import (
	"fmt"
	"io"

	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
)

// TextReporter renders human-friendly CLI output.
type TextReporter struct{}

// Name returns the reporter format identifier.
func (TextReporter) Name() string { return "text" }

// Render writes the formatted text report to w.
func (TextReporter) Render(w io.Writer, res Result) error {
	if _, err := fmt.Fprintf(w, "ProstoContract v%s\n", res.Version); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w, "Comparing data contracts..."); err != nil {
		return err
	}

	for _, f := range res.Findings {
		icon := severityIcon(f.Severity)
		if _, err := fmt.Fprintf(w, "%s %-5s  %s: %s\n", icon, f.RuleID, f.Path, f.Message); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if res.Passed {
		if _, err := fmt.Fprintln(w, "Compatibility check passed"); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(w, "Compatibility check failed"); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintf(w, "%s · %s · %d information\n",
		pluralize(res.Summary.Errors, "error", "errors"),
		pluralize(res.Summary.Warnings, "warning", "warnings"),
		res.Summary.Info,
	); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "Exit code: %d\n", res.ExitCode)
	return err
}

func severityIcon(sev rules.Severity) string {
	switch sev {
	case rules.SeverityError:
		return "✖"
	case rules.SeverityWarning:
		return "⚠"
	default:
		return "✓"
	}
}

func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}
