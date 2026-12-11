// Package csvadapter infers a column contract from a headered CSV sample.
package csvadapter

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// Adapter implements contract.Adapter for CSV samples.
type Adapter struct{}

// New creates a CSV sample adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "csv" }

// Kind returns KindSample because column types come from data.
func (a *Adapter) Kind() contract.Kind { return contract.KindSample }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".csv"} }

// Parse reads a header and infers types without retaining any cell values.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, errors.New("csv input is not valid UTF-8")
	}

	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if err := checkFieldBudget(data, limits.MaxNodes); err != nil {
		return nil, err
	}
	reader := csv.NewReader(bytes.NewReader(data))
	header, err := reader.Read()
	if errors.Is(err, io.EOF) {
		return nil, errors.New("csv input has no header")
	}
	if err != nil {
		return nil, fmt.Errorf("parse csv header: %w", err)
	}
	if limits.MaxDepth < 2 {
		return nil, fmt.Errorf("csv nesting depth exceeds limit of %d", limits.MaxDepth)
	}

	columns := make(map[string]*contract.Node, len(header))
	for i, name := range header {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("csv header column %d is blank", i+1)
		}
		if _, exists := columns[name]; exists {
			return nil, fmt.Errorf("csv header column %d repeats an earlier name", i+1)
		}
		columns[name] = &contract.Node{
			Path: contract.JoinPointer("/", name),
			Name: name,
		}
	}

	types := make([]contract.ValueType, len(header))
	reader.ReuseRecord = true
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse csv row: %w", err)
		}
		for i, value := range record {
			types[i] = mergeType(types[i], inferType(value))
		}
	}
	for i, name := range header {
		valueType := types[i]
		if valueType == "" {
			valueType = contract.TypeUnknown
		}
		columns[name].Types = []contract.ValueType{valueType}
	}

	return &contract.Document{
		Format: a.Name(),
		Kind:   a.Kind(),
		Root: &contract.Node{
			Path:          "/",
			Types:         []contract.ValueType{contract.TypeObject},
			Properties:    columns,
			PropertyOrder: header,
		},
	}, nil
}

// checkFieldBudget counts fields without allocating record metadata. The
// standard reader still validates CSV syntax and decodes the field values.
func checkFieldBudget(data []byte, maxNodes int) error {
	remaining := maxNodes - 1 // The root uses one node.
	headerWidth, width := 0, 0
	fieldStart, quoted := true, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if quoted {
			if c == '"' {
				if i+1 < len(data) && data[i+1] == '"' {
					i++
				} else {
					quoted = false
				}
			}
			continue
		}
		// Match the CSV reader's treatment of CRLF and a final CR.
		if c == '\r' && (i+1 == len(data) || data[i+1] == '\n') {
			continue
		}
		if c == '\n' {
			if headerWidth == 0 {
				headerWidth = width
			}
			width, fieldStart = 0, true
			continue
		}
		if width == 0 {
			width = 1
			remaining--
		}
		if c == ',' {
			width++
			remaining--
		}
		if remaining < 0 {
			return fmt.Errorf("csv node count exceeds limit of %d", maxNodes)
		}
		if headerWidth > 0 && width > headerWidth {
			return fmt.Errorf("parse csv row: %w", csv.ErrFieldCount)
		}
		quoted = fieldStart && c == '"'
		fieldStart = c == ','
	}
	return nil
}

var decimal = regexp.MustCompile(`^[+-]?((0|[1-9][0-9]*)(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

func inferType(value string) contract.ValueType {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return ""
	case strings.EqualFold(value, "true"), strings.EqualFold(value, "false"):
		return contract.TypeBoolean
	case decimal.MatchString(value):
		if strings.ContainsAny(value, ".eE") {
			return contract.TypeNumber
		}
		return contract.TypeInteger
	default:
		return contract.TypeString
	}
}

func mergeType(current, next contract.ValueType) contract.ValueType {
	switch {
	case current == "":
		return next
	case next == "", current == next:
		return current
	case current == contract.TypeInteger && next == contract.TypeNumber,
		current == contract.TypeNumber && next == contract.TypeInteger:
		return contract.TypeNumber
	default:
		return contract.TypeString
	}
}
