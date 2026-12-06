package benchmarks_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	jsonadapter "github.com/ProstoAndriuha/prosto-contract/adapters/json"
	"github.com/ProstoAndriuha/prosto-contract/adapters/jsonschema"
	yamladapter "github.com/ProstoAndriuha/prosto-contract/adapters/yaml"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
)

func buildLargeJSON(n int, mutate bool) []byte {
	var b strings.Builder
	b.WriteString("{\n")
	for i := range n {
		if i > 0 {
			b.WriteString(",\n")
		}
		if mutate && i == n-1 {
			fmt.Fprintf(&b, `  "field_%04d": "changed"`, i)
		} else {
			fmt.Fprintf(&b, `  "field_%04d": %d`, i, i)
		}
	}
	b.WriteString("\n}")
	return []byte(b.String())
}

func buildLargeYAML(n int, mutate bool) []byte {
	var b strings.Builder
	for i := range n {
		if mutate && i == n-1 {
			fmt.Fprintf(&b, "field_%04d: \"changed\"\n", i)
		} else {
			fmt.Fprintf(&b, "field_%04d: %d\n", i, i)
		}
	}
	return []byte(b.String())
}

func buildLargeJSONSchema(n int) []byte {
	var b strings.Builder
	b.WriteString(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{`)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"prop_%04d":{"type":"string","minLength":1,"maxLength":128}`, i)
	}
	b.WriteString("}}")
	return []byte(b.String())
}

func BenchmarkJSONDiff500Fields(b *testing.B) {
	oldBytes := buildLargeJSON(500, false)
	newBytes := buildLargeJSON(500, true)
	a := jsonadapter.New()
	limits := contract.DefaultLimits()
	pol := policy.Default()

	b.ResetTimer()
	for range b.N {
		oldDoc, err := a.Parse(bytes.NewReader(oldBytes), limits)
		if err != nil {
			b.Fatal(err)
		}
		newDoc, err := a.Parse(bytes.NewReader(newBytes), limits)
		if err != nil {
			b.Fatal(err)
		}
		changes, err := diff.Compare(oldDoc, newDoc)
		if err != nil {
			b.Fatal(err)
		}
		_ = rules.Evaluate(changes, pol)
	}
}

func BenchmarkYAMLDiff500Fields(b *testing.B) {
	oldBytes := buildLargeYAML(500, false)
	newBytes := buildLargeYAML(500, true)
	a := yamladapter.New()
	limits := contract.DefaultLimits()
	pol := policy.Default()

	b.ResetTimer()
	for range b.N {
		oldDoc, err := a.Parse(bytes.NewReader(oldBytes), limits)
		if err != nil {
			b.Fatal(err)
		}
		newDoc, err := a.Parse(bytes.NewReader(newBytes), limits)
		if err != nil {
			b.Fatal(err)
		}
		changes, err := diff.Compare(oldDoc, newDoc)
		if err != nil {
			b.Fatal(err)
		}
		_ = rules.Evaluate(changes, pol)
	}
}

func BenchmarkJSONSchemaDiff500Props(b *testing.B) {
	oldBytes := buildLargeJSONSchema(500)
	newBytes := buildLargeJSONSchema(500)
	a := jsonschema.New()
	limits := contract.DefaultLimits()
	pol := policy.Default()

	b.ResetTimer()
	for range b.N {
		oldDoc, err := a.Parse(bytes.NewReader(oldBytes), limits)
		if err != nil {
			b.Fatal(err)
		}
		newDoc, err := a.Parse(bytes.NewReader(newBytes), limits)
		if err != nil {
			b.Fatal(err)
		}
		changes, err := diff.Compare(oldDoc, newDoc)
		if err != nil {
			b.Fatal(err)
		}
		_ = rules.Evaluate(changes, pol)
	}
}
