// Package tomladapter parses TOML documents into normalized contract samples.
package tomladapter

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"time"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/pelletier/go-toml/v2"
)

// Adapter implements contract.Adapter for TOML configuration samples.
type Adapter struct{}

// New creates a TOML sample adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "toml" }

// Kind returns KindSample because a TOML document is concrete data.
func (a *Adapter) Kind() contract.Kind { return contract.KindSample }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".toml"} }

// Parse decodes a TOML sample and normalizes it within the contract limits.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("toml input is empty")
	}
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		// Decoder errors may contain input text. Keep secrets out of diagnostics.
		var decodeErr *toml.DecodeError
		if errors.As(err, &decodeErr) {
			line, column := decodeErr.Position()
			return nil, fmt.Errorf("invalid toml at line %d, column %d", line, column)
		}
		return nil, errors.New("invalid toml")
	}
	nodes := 0
	root, err := buildNode("/", "", raw, 1, &nodes, limits)
	if err != nil {
		return nil, err
	}
	return &contract.Document{Format: "toml", Kind: contract.KindSample, Root: root}, nil
}

func buildNode(path, name string, value any, depth int, nodes *int, limits contract.ParseLimits) (*contract.Node, error) {
	if depth > limits.MaxDepth {
		return nil, fmt.Errorf("toml nesting depth exceeds limit of %d at %s", limits.MaxDepth, path)
	}
	*nodes++
	if *nodes > limits.MaxNodes {
		return nil, fmt.Errorf("toml node count exceeds limit of %d", limits.MaxNodes)
	}

	node := &contract.Node{Path: path, Name: name}
	switch v := value.(type) {
	case map[string]any:
		node.Types = []contract.ValueType{contract.TypeObject}
		node.Properties = make(map[string]*contract.Node, len(v))
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			child, err := buildNode(contract.JoinPointer(path, key), key, v[key], depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			node.Properties[key] = child
		}
	case []any:
		node.Types = []contract.ValueType{contract.TypeArray}
		for _, elem := range v {
			child, err := buildNode(path+"[]", "[]", elem, depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			node.Items = contract.MergeSampleNodes(node.Items, child)
		}
	case []map[string]any:
		// The TOML decoder represents arrays of tables separately from inline arrays.
		node.Types = []contract.ValueType{contract.TypeArray}
		for _, elem := range v {
			child, err := buildNode(path+"[]", "[]", elem, depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			node.Items = contract.MergeSampleNodes(node.Items, child)
		}
	case string:
		setScalar(node, contract.TypeString, v)
	case bool:
		setScalar(node, contract.TypeBoolean, strconv.FormatBool(v))
	case int64:
		setScalar(node, contract.TypeInteger, strconv.FormatInt(v, 10))
	case float64:
		setScalar(node, contract.TypeNumber, strconv.FormatFloat(v, 'g', -1, 64))
	case time.Time:
		setScalar(node, contract.TypeString, v.Format(time.RFC3339Nano))
	case toml.LocalDate:
		setScalar(node, contract.TypeString, v.String())
	case toml.LocalTime:
		setScalar(node, contract.TypeString, v.String())
	case toml.LocalDateTime:
		setScalar(node, contract.TypeString, v.String())
	default:
		return nil, fmt.Errorf("unsupported toml value type %T at %s", value, path)
	}
	return node, nil
}

func setScalar(node *contract.Node, t contract.ValueType, encoded string) {
	node.Types = []contract.ValueType{t}
	node.ValueHash = contract.HashScalar(t, encoded)
}
