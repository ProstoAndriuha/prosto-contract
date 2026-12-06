// Package jsonschema parses JSON Schema (Draft 4 through 2020-12) into formal contract documents.
package jsonschema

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

// Adapter implements contract.Adapter for formal JSON Schema files.
type Adapter struct{}

// New creates a JSON Schema adapter.
func New() *Adapter { return &Adapter{} }

// Name returns the adapter identifier.
func (a *Adapter) Name() string { return "jsonschema" }

// Kind returns KindSchema to enforce separation from concrete sample payloads.
func (a *Adapter) Kind() contract.Kind { return contract.KindSchema }

// Extensions returns supported file extensions.
func (a *Adapter) Extensions() []string { return []string{".schema.json"} }

// Parse decodes a JSON Schema stream, resolving local JSON Pointer $refs safely.
func (a *Adapter) Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error) {
	limits = contract.NormalizeLimits(limits)
	data, err := contract.ReadLimited(r, limits.MaxBytes)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("jsonschema input is empty")
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("parse jsonschema: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("parse jsonschema: unexpected trailing content after root schema")
	}

	rootObj, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("parse jsonschema: root value must be a JSON object")
	}

	p := &parser{
		rootDoc:  rootObj,
		limits:   limits,
		visiting: make(map[string]bool),
	}

	rootNode, err := p.parseSchema("/", "", rootObj, 1)
	if err != nil {
		return nil, err
	}

	meta := map[string]string{}
	if s, ok := rootObj["$schema"].(string); ok && s != "" {
		meta["$schema"] = s
	}
	if id, ok := rootObj["$id"].(string); ok && id != "" {
		meta["$id"] = id
	}

	return &contract.Document{
		Format:   "jsonschema",
		Kind:     contract.KindSchema,
		Root:     rootNode,
		Metadata: meta,
	}, nil
}

type parser struct {
	rootDoc  map[string]any
	limits   contract.ParseLimits
	nodes    int
	visiting map[string]bool
}

func (p *parser) parseSchema(path, name string, raw any, depth int) (*contract.Node, error) {
	if depth > p.limits.MaxDepth {
		return nil, fmt.Errorf("jsonschema nesting depth exceeds limit of %d at %s", p.limits.MaxDepth, path)
	}
	p.nodes++
	if p.nodes > p.limits.MaxNodes {
		return nil, fmt.Errorf("jsonschema node count exceeds limit of %d", p.limits.MaxNodes)
	}

	if b, ok := raw.(bool); ok {
		node := &contract.Node{Path: path, Name: name}
		if b {
			node.Types = []contract.ValueType{contract.TypeAny}
		} else {
			node.Types = []contract.ValueType{contract.TypeNull}
		}
		return node, nil
	}

	obj, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("jsonschema node at %s must be an object or boolean", path)
	}

	// Resolve local JSON Pointer $ref if present.
	var activeRef string
	if refVal, hasRef := obj["$ref"]; hasRef {
		refStr, ok := refVal.(string)
		if !ok {
			return nil, fmt.Errorf("jsonschema $ref at %s must be a string", path)
		}
		if !strings.HasPrefix(refStr, "#") {
			return nil, fmt.Errorf("jsonschema external $ref %q at %s is not supported", refStr, path)
		}
		if p.visiting[refStr] {
			// Break recursive cycle safely without infinite expansion.
			return &contract.Node{
				Path:  path,
				Name:  name,
				Types: []contract.ValueType{contract.TypeAny},
			}, nil
		}
		target, err := resolveLocalRef(p.rootDoc, refStr)
		if err != nil {
			return nil, fmt.Errorf("jsonschema $ref at %s: %w", path, err)
		}
		p.visiting[refStr] = true
		activeRef = refStr
		defer delete(p.visiting, activeRef)
		obj = mergeRefObject(target, obj)
	}

	node := &contract.Node{
		Path: path,
		Name: name,
	}

	types, nullable, err := parseTypes(obj, path)
	if err != nil {
		return nil, err
	}
	node.Types = types
	node.Nullable = nullable

	if apRaw, ok := obj["additionalProperties"]; ok {
		switch ap := apRaw.(type) {
		case bool:
			v := ap
			node.AdditionalProperties = &v
		case map[string]any:
			v := true
			node.AdditionalProperties = &v
		}
	}

	if reqRaw, ok := obj["required"]; ok {
		reqSlice, ok := reqRaw.([]any)
		if !ok {
			return nil, fmt.Errorf("jsonschema required at %s must be an array", path)
		}
		node.Required = make(map[string]bool, len(reqSlice))
		for _, item := range reqSlice {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("jsonschema required entry at %s must be a string", path)
			}
			node.Required[s] = true
		}
	}

	if propsRaw, ok := obj["properties"]; ok {
		propsMap, ok := propsRaw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("jsonschema properties at %s must be an object", path)
		}
		if len(node.Types) == 0 {
			node.Types = []contract.ValueType{contract.TypeObject}
		}
		node.Properties = make(map[string]*contract.Node, len(propsMap))
		keys := make([]string, 0, len(propsMap))
		for k := range propsMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child, err := p.parseSchema(contract.JoinPointer(path, k), k, propsMap[k], depth+1)
			if err != nil {
				return nil, err
			}
			node.Properties[k] = child
		}
	}

	if itemsRaw, ok := obj["items"]; ok {
		if len(node.Types) == 0 {
			node.Types = []contract.ValueType{contract.TypeArray}
		}
		itemsPath := path + "[]"
		if path == "/" {
			itemsPath = "/[]"
		}
		switch it := itemsRaw.(type) {
		case map[string]any, bool:
			child, err := p.parseSchema(itemsPath, "[]", it, depth+1)
			if err != nil {
				return nil, err
			}
			node.Items = child
		}
	}

	if len(node.Types) == 0 {
		node.Types = []contract.ValueType{contract.TypeAny}
	}

	constraints, err := parseConstraints(obj, path)
	if err != nil {
		return nil, err
	}
	node.Constraints = constraints

	return node, nil
}

func resolveLocalRef(root map[string]any, ref string) (map[string]any, error) {
	if ref == "#" || ref == "#/" {
		return root, nil
	}
	ptr := strings.TrimPrefix(ref, "#")
	if !strings.HasPrefix(ptr, "/") {
		return nil, fmt.Errorf("invalid local pointer %q", ref)
	}
	segments := strings.Split(ptr[1:], "/")
	var cur any = root
	for _, seg := range segments {
		unescaped := strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("cannot traverse non-object at %q in %q", unescaped, ref)
		}
		next, exists := m[unescaped]
		if !exists {
			return nil, fmt.Errorf("reference target %q not found", ref)
		}
		cur = next
	}
	target, ok := cur.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("reference target %q is not a schema object", ref)
	}
	return target, nil
}

func mergeRefObject(target, overlay map[string]any) map[string]any {
	merged := make(map[string]any, len(target)+len(overlay))
	for k, v := range target {
		merged[k] = v
	}
	for k, v := range overlay {
		if k == "$ref" {
			continue
		}
		merged[k] = v
	}
	return merged
}

func parseTypes(obj map[string]any, path string) ([]contract.ValueType, bool, error) {
	var types []contract.ValueType
	nullable := false
	if n, ok := obj["nullable"].(bool); ok && n {
		nullable = true
	}

	rawType, hasType := obj["type"]
	if !hasType {
		return nil, nullable, nil
	}

	switch t := rawType.(type) {
	case string:
		vt, err := normalizeSchemaType(t, path)
		if err != nil {
			return nil, false, err
		}
		if vt == contract.TypeNull {
			nullable = true
		}
		types = []contract.ValueType{vt}
	case []any:
		seen := make(map[contract.ValueType]bool, len(t))
		for _, item := range t {
			s, ok := item.(string)
			if !ok {
				return nil, false, fmt.Errorf("jsonschema type array element at %s must be string", path)
			}
			vt, err := normalizeSchemaType(s, path)
			if err != nil {
				return nil, false, err
			}
			if vt == contract.TypeNull {
				nullable = true
				continue
			}
			if !seen[vt] {
				seen[vt] = true
				types = append(types, vt)
			}
		}
		if len(types) == 0 && nullable {
			types = []contract.ValueType{contract.TypeNull}
		}
		sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	default:
		return nil, false, fmt.Errorf("jsonschema type at %s must be string or array", path)
	}

	return types, nullable, nil
}

func normalizeSchemaType(s, path string) (contract.ValueType, error) {
	switch s {
	case "object":
		return contract.TypeObject, nil
	case "array":
		return contract.TypeArray, nil
	case "string":
		return contract.TypeString, nil
	case "integer":
		return contract.TypeInteger, nil
	case "number":
		return contract.TypeNumber, nil
	case "boolean":
		return contract.TypeBoolean, nil
	case "null":
		return contract.TypeNull, nil
	default:
		return "", fmt.Errorf("unsupported jsonschema type %q at %s", s, path)
	}
}

func parseConstraints(obj map[string]any, path string) (contract.Constraints, error) {
	var c contract.Constraints
	var err error

	if c.MinLength, err = optInt(obj, "minLength", path); err != nil {
		return c, err
	}
	if c.MaxLength, err = optInt(obj, "maxLength", path); err != nil {
		return c, err
	}
	if c.MinItems, err = optInt(obj, "minItems", path); err != nil {
		return c, err
	}
	if c.MaxItems, err = optInt(obj, "maxItems", path); err != nil {
		return c, err
	}
	if c.Minimum, err = optFloat(obj, "minimum", path); err != nil {
		return c, err
	}
	if c.Maximum, err = optFloat(obj, "maximum", path); err != nil {
		return c, err
	}
	if c.ExclusiveMinimum, err = optFloatOrBoolBound(obj, "exclusiveMinimum", "minimum", path); err != nil {
		return c, err
	}
	if c.ExclusiveMaximum, err = optFloatOrBoolBound(obj, "exclusiveMaximum", "maximum", path); err != nil {
		return c, err
	}

	if v, ok := obj["pattern"].(string); ok {
		c.Pattern = &v
	}
	if v, ok := obj["format"].(string); ok {
		c.Format = &v
	}
	if v, ok := obj["uniqueItems"].(bool); ok {
		c.UniqueItems = &v
	}
	if v, ok := obj["deprecated"].(bool); ok {
		c.Deprecated = v
	}

	if constVal, ok := obj["const"]; ok {
		s := canonicalScalar(constVal)
		c.Const = &s
	}

	if enumRaw, ok := obj["enum"]; ok {
		arr, ok := enumRaw.([]any)
		if !ok {
			return c, fmt.Errorf("jsonschema enum at %s must be an array", path)
		}
		vals := make([]string, 0, len(arr))
		for _, item := range arr {
			vals = append(vals, canonicalScalar(item))
		}
		sort.Strings(vals)
		c.Enum = vals
	}

	return c, nil
}

func optInt(obj map[string]any, key, path string) (*int, error) {
	raw, ok := obj[key]
	if !ok {
		return nil, nil
	}
	num, ok := raw.(json.Number)
	if !ok {
		return nil, fmt.Errorf("jsonschema %s at %s must be an integer", key, path)
	}
	v, err := strconv.Atoi(num.String())
	if err != nil {
		return nil, fmt.Errorf("jsonschema %s at %s must be an integer: %w", key, path, err)
	}
	return &v, nil
}

func optFloat(obj map[string]any, key, path string) (*float64, error) {
	raw, ok := obj[key]
	if !ok {
		return nil, nil
	}
	num, ok := raw.(json.Number)
	if !ok {
		return nil, fmt.Errorf("jsonschema %s at %s must be a number", key, path)
	}
	v, err := num.Float64()
	if err != nil {
		return nil, fmt.Errorf("jsonschema %s at %s must be a number: %w", key, path, err)
	}
	return &v, nil
}

func optFloatOrBoolBound(obj map[string]any, key, fallbackKey, path string) (*float64, error) {
	raw, ok := obj[key]
	if !ok {
		return nil, nil
	}
	if b, isBool := raw.(bool); isBool {
		if !b {
			return nil, nil
		}
		return optFloat(obj, fallbackKey, path)
	}
	return optFloat(obj, key, path)
}

func canonicalScalar(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
