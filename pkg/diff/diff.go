// Package diff compares normalized contract documents and produces structured changes.
package diff

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// ChangeType classifies a structural or semantic difference between two contracts.
type ChangeType string

const (
	ChangeTypeChanged               ChangeType = "type_changed"
	ChangePropertyRemoved           ChangeType = "property_removed"
	ChangePropertyAdded             ChangeType = "property_added"
	ChangePropertyReordered         ChangeType = "property_reordered"
	ChangePossibleRename            ChangeType = "possible_rename"
	ChangeRequiredAdded             ChangeType = "required_added"
	ChangeRequiredRemoved           ChangeType = "required_removed"
	ChangeAdditionalPropsRestricted ChangeType = "additional_properties_restricted"
	ChangeAdditionalPropsRelaxed    ChangeType = "additional_properties_relaxed"
	ChangeConstraintTightened       ChangeType = "constraint_tightened"
	ChangeConstraintRelaxed         ChangeType = "constraint_relaxed"
	ChangeEnumRemoved               ChangeType = "enum_removed"
	ChangeEnumAdded                 ChangeType = "enum_added"
	ChangeNullabilityRemoved        ChangeType = "nullability_removed"
	ChangeNullabilityAdded          ChangeType = "nullability_added"
	ChangeArrayItemsChanged         ChangeType = "array_items_changed"
	ChangeDeprecatedAdded           ChangeType = "deprecated_added"
)

// Change represents a single atomic compatibility finding prior to rule evaluation.
type Change struct {
	Type     ChangeType
	Path     string
	Kind     contract.Kind
	Detail   string
	OldValue string
	NewValue string
}

// Compare computes deterministic compatibility changes between oldDoc and newDoc.
// Sample payloads and formal schemas are strictly separated and cannot be mixed.
func Compare(oldDoc, newDoc *contract.Document) ([]Change, error) {
	if oldDoc == nil || oldDoc.Root == nil {
		return nil, fmt.Errorf("old contract document is empty")
	}
	if newDoc == nil || newDoc.Root == nil {
		return nil, fmt.Errorf("new contract document is empty")
	}
	if oldDoc.Kind != newDoc.Kind {
		return nil, fmt.Errorf("cannot compare %s (%s) with %s (%s): structural samples and formal schemas must be checked separately",
			oldDoc.Format, oldDoc.Kind, newDoc.Format, newDoc.Kind)
	}

	var changes []Change
	compareNodes(oldDoc.Kind, "/", oldDoc.Root, newDoc.Root, &changes)
	return changes, nil
}

func compareNodes(kind contract.Kind, path string, oldNode, newNode *contract.Node, out *[]Change) {
	if oldNode == nil || newNode == nil {
		return
	}
	if kind == contract.KindSample &&
		(hasType(oldNode.Types, contract.TypeUnknown) || hasType(newNode.Types, contract.TypeUnknown)) {
		return
	}

	if oldNode.Nullable != newNode.Nullable {
		if oldNode.Nullable && !newNode.Nullable {
			*out = append(*out, Change{
				Type:   ChangeNullabilityRemoved,
				Path:   path,
				Kind:   kind,
				Detail: "nullability removed",
			})
		} else {
			*out = append(*out, Change{
				Type:   ChangeNullabilityAdded,
				Path:   path,
				Kind:   kind,
				Detail: "nullability added",
			})
		}
	}

	if !oldNode.Constraints.Deprecated && newNode.Constraints.Deprecated {
		*out = append(*out, Change{
			Type:   ChangeDeprecatedAdded,
			Path:   path,
			Kind:   kind,
			Detail: "marked as deprecated",
		})
	}

	typeChanged := false
	if !typesCompatible(kind, oldNode.Types, newNode.Types) {
		typeChanged = true
		*out = append(*out, Change{
			Type:     ChangeTypeChanged,
			Path:     path,
			Kind:     kind,
			Detail:   fmt.Sprintf("%s → %s", contract.FormatTypes(oldNode.Types), contract.FormatTypes(newNode.Types)),
			OldValue: contract.FormatTypes(oldNode.Types),
			NewValue: contract.FormatTypes(newNode.Types),
		})
	}

	if kind == contract.KindSchema {
		compareConstraints(path, oldNode.Constraints, newNode.Constraints, out)
		compareAdditionalProperties(path, oldNode.AdditionalProperties, newNode.AdditionalProperties, out)
	}

	if typeChanged {
		return
	}

	if hasType(oldNode.Types, contract.TypeObject) && hasType(newNode.Types, contract.TypeObject) {
		compareObjectNodes(kind, path, oldNode, newNode, out)
	}

	if hasType(oldNode.Types, contract.TypeArray) && hasType(newNode.Types, contract.TypeArray) {
		compareArrayItems(kind, path, oldNode.Items, newNode.Items, out)
	}
}

func compareObjectNodes(kind contract.Kind, path string, oldNode, newNode *contract.Node, out *[]Change) {
	removed := make([]string, 0)
	added := make([]string, 0)
	common := make([]string, 0)

	for k := range oldNode.Properties {
		if _, ok := newNode.Properties[k]; ok {
			common = append(common, k)
		} else {
			removed = append(removed, k)
		}
	}
	for k := range newNode.Properties {
		if _, ok := oldNode.Properties[k]; !ok {
			added = append(added, k)
		}
	}

	sort.Strings(removed)
	sort.Strings(added)
	sort.Strings(common)

	renameTargets := make(map[string]string)
	ordered := len(oldNode.PropertyOrder) > 0 && len(newNode.PropertyOrder) > 0
	if ordered {
		oldOrder := sharedPropertyOrder(oldNode.PropertyOrder, newNode.Properties)
		newOrder := sharedPropertyOrder(newNode.PropertyOrder, oldNode.Properties)
		if !slices.Equal(oldOrder, newOrder) {
			*out = append(*out, Change{
				Type:   ChangePropertyReordered,
				Path:   path,
				Kind:   kind,
				Detail: "existing columns changed order",
			})
		}
	} else {
		// Detect possible renames among removed and added sibling properties.
		usedAdded := make(map[string]bool, len(added))
		for _, remKey := range removed {
			remProp := oldNode.Properties[remKey]
			for _, addKey := range added {
				if usedAdded[addKey] {
					continue
				}
				addProp := newNode.Properties[addKey]
				if isPossibleRename(kind, remKey, remProp, addKey, addProp) {
					usedAdded[addKey] = true
					renameTargets[remKey] = addKey
					break
				}
			}
		}
	}

	for _, remKey := range removed {
		remPath := contract.JoinPointer(path, remKey)
		if target, ok := renameTargets[remKey]; ok {
			*out = append(*out, Change{
				Type:     ChangePossibleRename,
				Path:     remPath,
				Kind:     kind,
				Detail:   "possible rename",
				OldValue: remKey,
				NewValue: target,
			})
		} else {
			*out = append(*out, Change{
				Type:     ChangePropertyRemoved,
				Path:     remPath,
				Kind:     kind,
				Detail:   "property removed",
				OldValue: remKey,
			})
		}
	}

	for _, addKey := range added {
		addPath := contract.JoinPointer(path, addKey)
		*out = append(*out, Change{
			Type:     ChangePropertyAdded,
			Path:     addPath,
			Kind:     kind,
			Detail:   "property added",
			NewValue: addKey,
		})
		if kind == contract.KindSchema && newNode.Required[addKey] {
			*out = append(*out, Change{
				Type:     ChangeRequiredAdded,
				Path:     addPath,
				Kind:     kind,
				Detail:   "required property added",
				NewValue: addKey,
			})
		}
	}

	if kind == contract.KindSchema {
		for _, k := range common {
			wasReq := oldNode.Required[k]
			isReq := newNode.Required[k]
			if !wasReq && isReq {
				*out = append(*out, Change{
					Type:   ChangeRequiredAdded,
					Path:   contract.JoinPointer(path, k),
					Kind:   kind,
					Detail: "property became required",
				})
			} else if wasReq && !isReq {
				*out = append(*out, Change{
					Type:   ChangeRequiredRemoved,
					Path:   contract.JoinPointer(path, k),
					Kind:   kind,
					Detail: "property is no longer required",
				})
			}
		}
	}

	for _, k := range common {
		compareNodes(kind, contract.JoinPointer(path, k), oldNode.Properties[k], newNode.Properties[k], out)
	}
}

func sharedPropertyOrder(order []string, properties map[string]*contract.Node) []string {
	shared := make([]string, 0, len(order))
	for _, name := range order {
		if _, ok := properties[name]; ok {
			shared = append(shared, name)
		}
	}
	return shared
}

func compareArrayItems(kind contract.Kind, path string, oldItems, newItems *contract.Node, out *[]Change) {
	itemsPath := path + "[]"
	if path == "/" {
		itemsPath = "/[]"
	}

	if oldItems == nil && newItems == nil {
		return
	}
	if oldItems == nil && newItems != nil {
		if kind == contract.KindSchema {
			*out = append(*out, Change{
				Type:     ChangeArrayItemsChanged,
				Path:     itemsPath,
				Kind:     kind,
				Detail:   fmt.Sprintf("array items restricted to %s", contract.FormatTypes(newItems.Types)),
				NewValue: contract.FormatTypes(newItems.Types),
			})
		}
		return
	}
	if oldItems != nil && newItems == nil {
		if kind == contract.KindSchema {
			*out = append(*out, Change{
				Type:   ChangeConstraintRelaxed,
				Path:   itemsPath,
				Kind:   kind,
				Detail: "array item schema removed",
			})
		}
		return
	}

	if !typesCompatible(kind, oldItems.Types, newItems.Types) {
		*out = append(*out, Change{
			Type:     ChangeArrayItemsChanged,
			Path:     itemsPath,
			Kind:     kind,
			Detail:   fmt.Sprintf("array items %s → %s", contract.FormatTypes(oldItems.Types), contract.FormatTypes(newItems.Types)),
			OldValue: contract.FormatTypes(oldItems.Types),
			NewValue: contract.FormatTypes(newItems.Types),
		})
		return
	}

	if kind == contract.KindSchema {
		compareConstraints(itemsPath, oldItems.Constraints, newItems.Constraints, out)
		compareAdditionalProperties(itemsPath, oldItems.AdditionalProperties, newItems.AdditionalProperties, out)
	}
	if hasType(oldItems.Types, contract.TypeObject) && hasType(newItems.Types, contract.TypeObject) {
		compareObjectNodes(kind, itemsPath, oldItems, newItems, out)
	}
	if hasType(oldItems.Types, contract.TypeArray) && hasType(newItems.Types, contract.TypeArray) {
		compareArrayItems(kind, itemsPath, oldItems.Items, newItems.Items, out)
	}
}

func compareAdditionalProperties(path string, oldAP, newAP *bool, out *[]Change) {
	oldAllowed := oldAP == nil || *oldAP
	newAllowed := newAP == nil || *newAP
	if oldAllowed && !newAllowed {
		*out = append(*out, Change{
			Type:   ChangeAdditionalPropsRestricted,
			Path:   path,
			Kind:   contract.KindSchema,
			Detail: "additionalProperties changed to false",
		})
	} else if !oldAllowed && newAllowed {
		*out = append(*out, Change{
			Type:   ChangeAdditionalPropsRelaxed,
			Path:   path,
			Kind:   contract.KindSchema,
			Detail: "additionalProperties relaxed to true",
		})
	}
}

func compareConstraints(path string, oldC, newC contract.Constraints, out *[]Change) {
	compareIntMin(path, "minLength", oldC.MinLength, newC.MinLength, out)
	compareIntMax(path, "maxLength", oldC.MaxLength, newC.MaxLength, out)
	compareIntMin(path, "minItems", oldC.MinItems, newC.MinItems, out)
	compareIntMax(path, "maxItems", oldC.MaxItems, newC.MaxItems, out)

	compareFloatMin(path, "minimum", oldC.Minimum, newC.Minimum, out)
	compareFloatMax(path, "maximum", oldC.Maximum, newC.Maximum, out)
	compareFloatMin(path, "exclusiveMinimum", oldC.ExclusiveMinimum, newC.ExclusiveMinimum, out)
	compareFloatMax(path, "exclusiveMaximum", oldC.ExclusiveMaximum, newC.ExclusiveMaximum, out)

	compareStringConstraint(path, "pattern", oldC.Pattern, newC.Pattern, out)
	compareStringConstraint(path, "format", oldC.Format, newC.Format, out)

	if !boolPtrTrue(oldC.UniqueItems) && boolPtrTrue(newC.UniqueItems) {
		*out = append(*out, Change{
			Type:   ChangeConstraintTightened,
			Path:   path,
			Kind:   contract.KindSchema,
			Detail: "uniqueItems enabled",
		})
	} else if boolPtrTrue(oldC.UniqueItems) && !boolPtrTrue(newC.UniqueItems) {
		*out = append(*out, Change{
			Type:   ChangeConstraintRelaxed,
			Path:   path,
			Kind:   contract.KindSchema,
			Detail: "uniqueItems disabled",
		})
	}

	compareConst(path, oldC.Const, newC.Const, out)
	compareEnum(path, oldC.Enum, newC.Enum, out)
}

func compareIntMin(path, name string, oldV, newV *int, out *[]Change) {
	if oldV == nil && newV != nil {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s added (%d)", name, *newV)})
	} else if oldV != nil && newV == nil {
		*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s removed", name)})
	} else if oldV != nil && newV != nil {
		if *newV > *oldV {
			*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s increased (%d → %d)", name, *oldV, *newV)})
		} else if *newV < *oldV {
			*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s decreased (%d → %d)", name, *oldV, *newV)})
		}
	}
}

func compareIntMax(path, name string, oldV, newV *int, out *[]Change) {
	if oldV == nil && newV != nil {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s added (%d)", name, *newV)})
	} else if oldV != nil && newV == nil {
		*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s removed", name)})
	} else if oldV != nil && newV != nil {
		if *newV < *oldV {
			*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s decreased (%d → %d)", name, *oldV, *newV)})
		} else if *newV > *oldV {
			*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s increased (%d → %d)", name, *oldV, *newV)})
		}
	}
}

func compareFloatMin(path, name string, oldV, newV *float64, out *[]Change) {
	if oldV == nil && newV != nil {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s added (%g)", name, *newV)})
	} else if oldV != nil && newV == nil {
		*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s removed", name)})
	} else if oldV != nil && newV != nil {
		if *newV > *oldV {
			*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s increased (%g → %g)", name, *oldV, *newV)})
		} else if *newV < *oldV {
			*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s decreased (%g → %g)", name, *oldV, *newV)})
		}
	}
}

func compareFloatMax(path, name string, oldV, newV *float64, out *[]Change) {
	if oldV == nil && newV != nil {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s added (%g)", name, *newV)})
	} else if oldV != nil && newV == nil {
		*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s removed", name)})
	} else if oldV != nil && newV != nil {
		if *newV < *oldV {
			*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s decreased (%g → %g)", name, *oldV, *newV)})
		} else if *newV > *oldV {
			*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s increased (%g → %g)", name, *oldV, *newV)})
		}
	}
}

func compareStringConstraint(path, name string, oldV, newV *string, out *[]Change) {
	if oldV == nil && newV != nil {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s constraint added (%s)", name, *newV)})
	} else if oldV != nil && newV == nil {
		*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s constraint removed", name)})
	} else if oldV != nil && newV != nil && *oldV != *newV {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: fmt.Sprintf("%s changed (%s → %s)", name, *oldV, *newV)})
	}
}

func compareConst(path string, oldV, newV *string, out *[]Change) {
	if oldV == nil && newV != nil {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: "const constraint added"})
	} else if oldV != nil && newV == nil {
		*out = append(*out, Change{Type: ChangeConstraintRelaxed, Path: path, Kind: contract.KindSchema, Detail: "const constraint removed"})
	} else if oldV != nil && newV != nil && *oldV != *newV {
		*out = append(*out, Change{Type: ChangeConstraintTightened, Path: path, Kind: contract.KindSchema, Detail: "const value changed"})
	}
}

func compareEnum(path string, oldEnum, newEnum []string, out *[]Change) {
	if len(oldEnum) == 0 && len(newEnum) == 0 {
		return
	}
	if len(oldEnum) == 0 && len(newEnum) > 0 {
		*out = append(*out, Change{
			Type:   ChangeConstraintTightened,
			Path:   path,
			Kind:   contract.KindSchema,
			Detail: "enum constraint added",
		})
		return
	}
	if len(oldEnum) > 0 && len(newEnum) == 0 {
		*out = append(*out, Change{
			Type:   ChangeConstraintRelaxed,
			Path:   path,
			Kind:   contract.KindSchema,
			Detail: "enum constraint removed",
		})
		return
	}

	oldSet := make(map[string]bool, len(oldEnum))
	newSet := make(map[string]bool, len(newEnum))
	for _, v := range oldEnum {
		oldSet[v] = true
	}
	for _, v := range newEnum {
		newSet[v] = true
	}

	var removedVals, addedVals []string
	for v := range oldSet {
		if !newSet[v] {
			removedVals = append(removedVals, v)
		}
	}
	for v := range newSet {
		if !oldSet[v] {
			addedVals = append(addedVals, v)
		}
	}
	sort.Strings(removedVals)
	sort.Strings(addedVals)

	for _, v := range removedVals {
		*out = append(*out, Change{
			Type:     ChangeEnumRemoved,
			Path:     path,
			Kind:     contract.KindSchema,
			Detail:   fmt.Sprintf("enum value removed (%s)", v),
			OldValue: v,
		})
	}
	for _, v := range addedVals {
		*out = append(*out, Change{
			Type:     ChangeEnumAdded,
			Path:     path,
			Kind:     contract.KindSchema,
			Detail:   fmt.Sprintf("enum value added (%s)", v),
			NewValue: v,
		})
	}
}

func typesCompatible(kind contract.Kind, oldTypes, newTypes []contract.ValueType) bool {
	if slices.Equal(oldTypes, newTypes) {
		return true
	}
	if kind == contract.KindSample {
		return false
	}

	// Schema mode: TypeAny in new schema accepts anything.
	if len(newTypes) == 0 || hasType(newTypes, contract.TypeAny) {
		return true
	}
	if len(oldTypes) == 0 || hasType(oldTypes, contract.TypeAny) {
		return false
	}

	// Every type previously permitted must remain permitted in the new schema.
	for _, ot := range oldTypes {
		if hasType(newTypes, ot) {
			continue
		}
		if ot == contract.TypeInteger && hasType(newTypes, contract.TypeNumber) {
			continue
		}
		return false
	}
	return true
}

func hasType(types []contract.ValueType, target contract.ValueType) bool {
	return slices.Contains(types, target)
}

func boolPtrTrue(b *bool) bool {
	return b != nil && *b
}

func isPossibleRename(kind contract.Kind, oldName string, oldNode *contract.Node, newName string, newNode *contract.Node) bool {
	if oldNode == nil || newNode == nil {
		return false
	}
	if !slices.Equal(oldNode.Types, newNode.Types) {
		return false
	}
	if kind == contract.KindSample && oldNode.ValueHash != "" && oldNode.ValueHash == newNode.ValueHash {
		return true
	}
	return namesSimilar(oldName, newName)
}

func namesSimilar(a, b string) bool {
	la := strings.ToLower(strings.TrimSpace(a))
	lb := strings.ToLower(strings.TrimSpace(b))
	if la == "" || lb == "" || la == lb {
		return false
	}
	if len(la) >= 3 && len(lb) >= 3 && (strings.Contains(la, lb) || strings.Contains(lb, la)) {
		return true
	}
	if len(la) >= 4 && len(lb) >= 4 && levenshtein(la, lb) <= 2 {
		return true
	}
	return false
}

func levenshtein(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	dp := make([]int, len(rb)+1)
	for j := range dp {
		dp[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		prev := dp[0]
		dp[0] = i
		for j := 1; j <= len(rb); j++ {
			cur := dp[j]
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			dp[j] = min(dp[j]+1, dp[j-1]+1, prev+cost)
			prev = cur
		}
	}
	return dp[len(rb)]
}
