// Package jsonadapter parses concrete JSON documents into normalized contract samples.
package jsonadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// Adapter implements contract.Adapter for concrete JSON payloads.
type Adapter struct{}

// New creates a JSON sample adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "json" }

// Kind returns KindSample to keep sample payloads separate from formal schemas.
func (a *Adapter) Kind() contract.Kind { return contract.KindSample }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".json"} }

// Parse decodes a JSON sample stream while enforcing byte, depth, and node limits.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("json input is empty")
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("parse json: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse json: unexpected trailing content after root value")
	}

	nodes := 0
	root, err := buildNode("/", "", raw, 1, &nodes, limits)
	if err != nil {
		return nil, err
	}

	return &contract.Document{
		Format: "json",
		Kind:   contract.KindSample,
		Root:   root,
	}, nil
}

func buildNode(path, name string, v any, depth int, nodes *int, limits contract.ParseLimits) (*contract.Node, error) {
	if depth > limits.MaxDepth {
		return nil, fmt.Errorf("json nesting depth exceeds limit of %d at %s", limits.MaxDepth, path)
	}
	*nodes++
	if *nodes > limits.MaxNodes {
		return nil, fmt.Errorf("json node count exceeds limit of %d", limits.MaxNodes)
	}

	node := &contract.Node{
		Path: path,
		Name: name,
	}

	switch val := v.(type) {
	case nil:
		node.Types = []contract.ValueType{contract.TypeNull}
		node.Nullable = true
		node.ValueHash = contract.HashScalar(contract.TypeNull, "null")
	case bool:
		node.Types = []contract.ValueType{contract.TypeBoolean}
		node.ValueHash = contract.HashScalar(contract.TypeBoolean, strconv.FormatBool(val))
	case string:
		node.Types = []contract.ValueType{contract.TypeString}
		node.ValueHash = contract.HashScalar(contract.TypeString, val)
	case json.Number:
		s := val.String()
		if strings.ContainsAny(s, ".eE") {
			node.Types = []contract.ValueType{contract.TypeNumber}
			node.ValueHash = contract.HashScalar(contract.TypeNumber, s)
		} else {
			node.Types = []contract.ValueType{contract.TypeInteger}
			node.ValueHash = contract.HashScalar(contract.TypeInteger, s)
		}
	case map[string]any:
		node.Types = []contract.ValueType{contract.TypeObject}
		node.Properties = make(map[string]*contract.Node, len(val))
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			childPath := contract.JoinPointer(path, k)
			child, err := buildNode(childPath, k, val[k], depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			node.Properties[k] = child
		}
	case []any:
		node.Types = []contract.ValueType{contract.TypeArray}
		itemsPath := path + "[]"
		if path == "/" {
			itemsPath = "/[]"
		}
		var merged *contract.Node
		for _, elem := range val {
			elemNode, err := buildNode(itemsPath, "[]", elem, depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			merged = contract.MergeSampleNodes(merged, elemNode)
		}
		node.Items = merged
	default:
		return nil, fmt.Errorf("unsupported json value type %T at %s", v, path)
	}

	return node, nil
}
