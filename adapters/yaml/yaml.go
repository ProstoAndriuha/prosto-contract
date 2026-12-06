// Package yamladapter parses YAML documents into normalized contract samples.
package yamladapter

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"gopkg.in/yaml.v3"
)

// Adapter implements contract.Adapter for YAML configuration and data samples.
type Adapter struct{}

// New creates a YAML sample adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "yaml" }

// Kind returns KindSample to keep YAML samples distinct from formal schemas.
func (a *Adapter) Kind() contract.Kind { return contract.KindSample }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".yaml", ".yml"} }

// Parse decodes a YAML stream using yaml.Node AST to preserve types and limit alias expansion.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("yaml input is empty")
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	var docNode yaml.Node
	if err := dec.Decode(&docNode); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}

	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse yaml: multi-document YAML streams are not supported")
	}

	if docNode.Kind == 0 {
		return nil, errors.New("yaml input contains no document")
	}

	nodes := 0
	root, err := buildNode("/", "", &docNode, 1, &nodes, limits)
	if err != nil {
		return nil, err
	}

	return &contract.Document{
		Format: "yaml",
		Kind:   contract.KindSample,
		Root:   root,
	}, nil
}

func buildNode(path, name string, n *yaml.Node, depth int, nodes *int, limits contract.ParseLimits) (*contract.Node, error) {
	if n == nil {
		return nil, nil
	}
	if depth > limits.MaxDepth {
		return nil, fmt.Errorf("yaml nesting depth exceeds limit of %d at %s", limits.MaxDepth, path)
	}
	*nodes++
	if *nodes > limits.MaxNodes {
		return nil, fmt.Errorf("yaml node count exceeds limit of %d", limits.MaxNodes)
	}

	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, errors.New("yaml document is empty")
		}
		return buildNode(path, name, n.Content[0], depth, nodes, limits)

	case yaml.AliasNode:
		if n.Alias == nil {
			return nil, fmt.Errorf("yaml unresolved alias at %s", path)
		}
		return buildNode(path, name, n.Alias, depth+1, nodes, limits)

	case yaml.MappingNode:
		if len(n.Content)%2 != 0 {
			return nil, fmt.Errorf("yaml mapping at %s has odd number of nodes", path)
		}
		out := &contract.Node{
			Path:       path,
			Name:       name,
			Types:      []contract.ValueType{contract.TypeObject},
			Properties: make(map[string]*contract.Node, len(n.Content)/2),
		}
		for i := 0; i < len(n.Content); i += 2 {
			kNode := n.Content[i]
			vNode := n.Content[i+1]
			key := kNode.Value
			if kNode.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("yaml non-scalar mapping key at %s is not supported", path)
			}
			child, err := buildNode(contract.JoinPointer(path, key), key, vNode, depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			out.Properties[key] = child
		}
		return out, nil

	case yaml.SequenceNode:
		out := &contract.Node{
			Path:  path,
			Name:  name,
			Types: []contract.ValueType{contract.TypeArray},
		}
		itemsPath := path + "[]"
		if path == "/" {
			itemsPath = "/[]"
		}
		var merged *contract.Node
		for _, item := range n.Content {
			elem, err := buildNode(itemsPath, "[]", item, depth+1, nodes, limits)
			if err != nil {
				return nil, err
			}
			merged = contract.MergeSampleNodes(merged, elem)
		}
		out.Items = merged
		return out, nil

	case yaml.ScalarNode:
		vt := scalarType(n)
		out := &contract.Node{
			Path:      path,
			Name:      name,
			Types:     []contract.ValueType{vt},
			Nullable:  vt == contract.TypeNull,
			ValueHash: contract.HashScalar(vt, n.Value),
		}
		return out, nil

	default:
		return nil, fmt.Errorf("unsupported yaml node kind %d at %s", n.Kind, path)
	}
}

func scalarType(n *yaml.Node) contract.ValueType {
	switch n.ShortTag() {
	case "!!null":
		return contract.TypeNull
	case "!!bool":
		return contract.TypeBoolean
	case "!!int":
		return contract.TypeInteger
	case "!!float":
		return contract.TypeNumber
	default:
		return contract.TypeString
	}
}
