package report

import (
	"encoding/json"
	"io"
)

// JSONReporter renders structured indented JSON output.
type JSONReporter struct{}

// Name returns the reporter format identifier.
func (JSONReporter) Name() string { return "json" }

// Render writes deterministic JSON to w.
func (JSONReporter) Render(w io.Writer, res Result) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(res)
}
