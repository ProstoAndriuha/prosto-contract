package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
)

// MarkdownReporter renders a GitHub-flavored Markdown report suitable for PR comments.
type MarkdownReporter struct{}

// Name returns the reporter format identifier.
func (MarkdownReporter) Name() string { return "markdown" }

// Render writes the Markdown report to w.
func (MarkdownReporter) Render(w io.Writer, res Result) error {
	status := "PASSED"
	if !res.Passed {
		status = "FAILED"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "## ProstoContract Report — %s\n\n", status)
	fmt.Fprintf(&b, "- **Version:** `v%s`\n", res.Version)
	fmt.Fprintf(&b, "- **Adapter:** `%s` (`%s`)\n", res.Adapter, res.Kind)
	fmt.Fprintf(&b, "- **Comparison:** `%s` → `%s`\n", res.OldPath, res.NewPath)
	fmt.Fprintf(&b, "- **Summary:** %d errors, %d warnings, %d info (exit code `%d`)\n\n",
		res.Summary.Errors, res.Summary.Warnings, res.Summary.Info, res.ExitCode)

	if len(res.Findings) == 0 {
		b.WriteString("_No changes detected._\n")
	} else {
		b.WriteString("| Severity | Rule | Path | Message |\n")
		b.WriteString("| :--- | :--- | :--- | :--- |\n")
		for _, f := range res.Findings {
			fmt.Fprintf(&b, "| %s | `%s` | `%s` | %s |\n",
				markdownSeverity(f.Severity),
				f.RuleID,
				escapeMD(f.Path),
				escapeMD(f.Message),
			)
		}
	}

	_, err := io.WriteString(w, b.String())
	return err
}

func markdownSeverity(sev rules.Severity) string {
	switch sev {
	case rules.SeverityError:
		return "✖ error"
	case rules.SeverityWarning:
		return "⚠ warning"
	default:
		return "✓ info"
	}
}

func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
