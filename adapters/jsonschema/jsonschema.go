// Package jsonschema parses JSON Schema (Draft 4 through 2020-12) into formal contract documents.
package jsonschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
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

	constraints, err := parseConstraints(obj, path)
	if err != nil {
		return nil, err
	}
	node.Constraints = constraints

	if allOfRaw, ok := obj["allOf"]; ok {
		allOfSlice, ok := allOfRaw.([]any)
		if !ok || len(allOfSlice) == 0 {
			return nil, fmt.Errorf("jsonschema allOf at %s must be a non-empty array", path)
		}
		for _, sub := range allOfSlice {
			subNode, err := p.parseSchema(path, name, sub, depth+1)
			if err != nil {
				return nil, err
			}
			mergeAllOfNode(node, subNode)
		}
	}

	for _, kw := range []string{"oneOf", "anyOf"} {
		if unionRaw, ok := obj[kw]; ok {
			if err := p.parseUnionKeyword(node, unionRaw, kw, path, name, depth); err != nil {
				return nil, err
			}
		}
	}

	if len(node.Types) == 0 {
		node.Types = []contract.ValueType{contract.TypeAny}
	}

	return node, nil
}

func (p *parser) parseUnionKeyword(dst *contract.Node, raw any, kw, path, name string, depth int) error {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return fmt.Errorf("jsonschema %s at %s must be a non-empty array", kw, path)
	}
	branches := make([]*contract.Node, 0, len(arr))
	for _, sub := range arr {
		branch, err := p.parseSchema(path, name, sub, depth+1)
		if err != nil {
			return err
		}
		branches = append(branches, branch)
	}
	mergeUnionBranches(dst, branches)
	return nil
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

func mergeAllOfNode(dst, src *contract.Node) {
	if src == nil {
		return
	}
	dst.Nullable = dst.Nullable || src.Nullable
	dst.Types = mergeAllOfTypes(dst.Types, src.Types)

	if src.AdditionalProperties != nil {
		if !*src.AdditionalProperties {
			v := false
			dst.AdditionalProperties = &v
		} else if dst.AdditionalProperties == nil {
			v := true
			dst.AdditionalProperties = &v
		}
	}

	if len(src.Required) > 0 {
		if dst.Required == nil {
			dst.Required = make(map[string]bool, len(src.Required))
		}
		for k, req := range src.Required {
			if req {
				dst.Required[k] = true
			}
		}
	}

	if len(src.Properties) > 0 {
		if dst.Properties == nil {
			dst.Properties = make(map[string]*contract.Node, len(src.Properties))
		}
		keys := make([]string, 0, len(src.Properties))
		for k := range src.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if existing, ok := dst.Properties[k]; ok {
				mergeAllOfNode(existing, src.Properties[k])
			} else {
				dst.Properties[k] = src.Properties[k]
			}
		}
	}

	if src.Items != nil {
		if dst.Items == nil {
			dst.Items = src.Items
		} else {
			mergeAllOfNode(dst.Items, src.Items)
		}
	}

	mergeStricterConstraints(&dst.Constraints, src.Constraints)
}

func mergeAllOfTypes(dst, src []contract.ValueType) []contract.ValueType {
	if isUnconstrainedTypes(src) {
		return dst
	}
	if isUnconstrainedTypes(dst) {
		return slices.Clone(src)
	}

	var out []contract.ValueType
	for _, dt := range dst {
		if slices.Contains(src, dt) {
			out = append(out, dt)
			continue
		}
		if dt == contract.TypeInteger && slices.Contains(src, contract.TypeNumber) {
			out = append(out, contract.TypeInteger)
		}
	}
	for _, st := range src {
		if st == contract.TypeInteger && slices.Contains(dst, contract.TypeNumber) && !slices.Contains(out, contract.TypeInteger) {
			out = append(out, contract.TypeInteger)
		}
	}
	if len(out) == 0 {
		return slices.Clone(src)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func isUnconstrainedTypes(types []contract.ValueType) bool {
	return len(types) == 0 || (len(types) == 1 && types[0] == contract.TypeAny)
}

func mergeStricterConstraints(dst *contract.Constraints, src contract.Constraints) {
	dst.MinLength = pickMaxInt(dst.MinLength, src.MinLength)
	dst.MaxLength = pickMinInt(dst.MaxLength, src.MaxLength)
	dst.MinItems = pickMaxInt(dst.MinItems, src.MinItems)
	dst.MaxItems = pickMinInt(dst.MaxItems, src.MaxItems)
	dst.Minimum = pickMaxFloat(dst.Minimum, src.Minimum)
	dst.ExclusiveMinimum = pickMaxFloat(dst.ExclusiveMinimum, src.ExclusiveMinimum)
	dst.Maximum = pickMinFloat(dst.Maximum, src.Maximum)
	dst.ExclusiveMaximum = pickMinFloat(dst.ExclusiveMaximum, src.ExclusiveMaximum)

	if dst.Pattern == nil && src.Pattern != nil {
		v := *src.Pattern
		dst.Pattern = &v
	}
	if dst.Format == nil && src.Format != nil {
		v := *src.Format
		dst.Format = &v
	}
	if dst.Const == nil && src.Const != nil {
		v := *src.Const
		dst.Const = &v
	}
	if src.UniqueItems != nil && *src.UniqueItems {
		v := true
		dst.UniqueItems = &v
	} else if dst.UniqueItems == nil && src.UniqueItems != nil {
		v := *src.UniqueItems
		dst.UniqueItems = &v
	}
	dst.Deprecated = dst.Deprecated || src.Deprecated

	if len(src.Enum) > 0 {
		if len(dst.Enum) == 0 {
			dst.Enum = slices.Clone(src.Enum)
		} else {
			var inter []string
			for _, v := range dst.Enum {
				if slices.Contains(src.Enum, v) {
					inter = append(inter, v)
				}
			}
			sort.Strings(inter)
			dst.Enum = inter
		}
	}
}

func pickMaxInt(a, b *int) *int {
	if a == nil {
		return copyIntPtr(b)
	}
	if b == nil {
		return a
	}
	v := max(*a, *b)
	return &v
}

func pickMinInt(a, b *int) *int {
	if a == nil {
		return copyIntPtr(b)
	}
	if b == nil {
		return a
	}
	v := min(*a, *b)
	return &v
}

func pickMaxFloat(a, b *float64) *float64 {
	if a == nil {
		return copyFloatPtr(b)
	}
	if b == nil {
		return a
	}
	v := max(*a, *b)
	return &v
}

func pickMinFloat(a, b *float64) *float64 {
	if a == nil {
		return copyFloatPtr(b)
	}
	if b == nil {
		return a
	}
	v := min(*a, *b)
	return &v
}

func copyIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func copyFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func mergeUnionBranches(dst *contract.Node, branches []*contract.Node) {
	var nonNull []*contract.Node
	hasNull := false
	typeSet := make(map[contract.ValueType]bool)

	if !isUnconstrainedTypes(dst.Types) {
		for _, t := range dst.Types {
			if t == contract.TypeNull {
				hasNull = true
			} else {
				typeSet[t] = true
			}
		}
	}

	for _, b := range branches {
		if b == nil {
			continue
		}
		if b.Nullable || slices.Contains(b.Types, contract.TypeNull) {
			hasNull = true
		}
		nonNullTypes := make([]contract.ValueType, 0, len(b.Types))
		for _, t := range b.Types {
			if t == contract.TypeNull || t == contract.TypeAny {
				continue
			}
			nonNullTypes = append(nonNullTypes, t)
			typeSet[t] = true
		}
		if len(nonNullTypes) > 0 || len(b.Properties) > 0 || b.Items != nil || len(b.Constraints.Enum) > 0 || b.Constraints.MinLength != nil || b.Constraints.MaxLength != nil {
			nonNull = append(nonNull, b)
		}
	}

	dst.Nullable = dst.Nullable || hasNull
	if len(typeSet) > 0 {
		types := make([]contract.ValueType, 0, len(typeSet))
		for t := range typeSet {
			types = append(types, t)
		}
		sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
		dst.Types = types
	} else if hasNull {
		dst.Types = []contract.ValueType{contract.TypeNull}
	}

	if len(nonNull) == 1 {
		savedTypes := dst.Types
		savedNullable := dst.Nullable
		mergeAllOfNode(dst, nonNull[0])
		dst.Types = savedTypes
		dst.Nullable = savedNullable
		return
	}

	if len(nonNull) > 1 {
		mergeMultiBranchUnion(dst, nonNull)
	}
}

func mergeMultiBranchUnion(dst *contract.Node, nonNull []*contract.Node) {
	allObjects := true
	var objBranches []*contract.Node
	for _, b := range nonNull {
		if slices.Contains(b.Types, contract.TypeObject) || len(b.Properties) > 0 {
			objBranches = append(objBranches, b)
		} else {
			allObjects = false
		}
	}

	if len(objBranches) > 0 {
		if dst.Properties == nil {
			dst.Properties = make(map[string]*contract.Node)
		}
		for _, ob := range objBranches {
			keys := make([]string, 0, len(ob.Properties))
			for k := range ob.Properties {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if existing, ok := dst.Properties[k]; ok {
					mergeUnionProp(existing, ob.Properties[k])
				} else {
					dst.Properties[k] = ob.Properties[k]
				}
			}
		}

		if allObjects {
			var commonReq map[string]bool
			for i, ob := range objBranches {
				if i == 0 {
					commonReq = make(map[string]bool, len(ob.Required))
					for k, req := range ob.Required {
						if req {
							commonReq[k] = true
						}
					}
					continue
				}
				for k := range commonReq {
					if !ob.Required[k] {
						delete(commonReq, k)
					}
				}
			}
			if len(commonReq) > 0 {
				if dst.Required == nil {
					dst.Required = make(map[string]bool, len(commonReq))
				}
				for k := range commonReq {
					dst.Required[k] = true
				}
			}
		}
	}

	// If every non-null branch defines an enum, union all allowed values.
	allHaveEnum := true
	enumSet := make(map[string]bool)
	for _, b := range nonNull {
		if len(b.Constraints.Enum) == 0 {
			allHaveEnum = false
			break
		}
		for _, v := range b.Constraints.Enum {
			enumSet[v] = true
		}
	}
	if allHaveEnum && len(enumSet) > 0 {
		for _, v := range dst.Constraints.Enum {
			enumSet[v] = true
		}
		vals := make([]string, 0, len(enumSet))
		for v := range enumSet {
			vals = append(vals, v)
		}
		sort.Strings(vals)
		dst.Constraints.Enum = vals
	}
}

func mergeUnionProp(dst, src *contract.Node) {
	if dst == nil || src == nil {
		return
	}
	mergeUnionBranches(dst, []*contract.Node{src})
}
