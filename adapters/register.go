// Package adapters provides the default registry of built-in ProstoContract format adapters.
package adapters

import (
	csvadapter "github.com/ProstoAndriuha/prosto-contract/adapters/csv"
	jsonadapter "github.com/ProstoAndriuha/prosto-contract/adapters/json"
	"github.com/ProstoAndriuha/prosto-contract/adapters/jsonschema"
	yamladapter "github.com/ProstoAndriuha/prosto-contract/adapters/yaml"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

// DefaultRegistry returns a Registry preloaded with all built-in adapters.
func DefaultRegistry() *contract.Registry {
	reg := contract.NewRegistry()
	_ = reg.Register(csvadapter.New())
	_ = reg.Register(jsonadapter.New())
	_ = reg.Register(jsonschema.New())
	_ = reg.Register(yamladapter.New())
	return reg
}
