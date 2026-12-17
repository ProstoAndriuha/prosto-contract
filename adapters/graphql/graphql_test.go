package graphqladapter

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func parse(t *testing.T, input string) *contract.Document {
	t.Helper()
	doc, err := New().Parse(strings.NewReader(input), contract.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func prop(t *testing.T, doc *contract.Document, typeName, key string) *contract.Node {
	t.Helper()
	typ := doc.Root.Properties[typeName]
	if typ == nil {
		t.Fatalf("type %q not found in %v", typeName, keys(doc.Root.Properties))
	}
	n := typ.Properties[key]
	if n == nil {
		t.Fatalf("%q not found in %v", key, keys(typ.Properties))
	}
	return n
}

func keys(m map[string]*contract.Node) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func format(n *contract.Node) string {
	if n.Constraints.Format == nil {
		return ""
	}
	return *n.Constraints.Format
}

const shop = `
"""
The shop's public API.
"""
schema { query: Query mutation: Mutation }

directive @auth(role: String = "user") repeatable on FIELD_DEFINITION | OBJECT

scalar DateTime @specifiedBy(url: "https://example.com/datetime")

# Every node has an id.
interface Node { id: ID! }

type User implements Node & Named @auth {
  id: ID!
  "Display name"
  name: String
  age: Int
  rating: Float!
  admin: Boolean!
  joined: DateTime
  role: Role!
  tags: [String!]!
  matrix: [[Int]]
  legacy: String @deprecated(reason: "use name")
}

interface Named { name: String }

enum Role { ADMIN, CUSTOMER @deprecated }

union SearchResult = | User | Order

type Order { id: ID! }

input OrderFilter {
  status: String!
  limit: Int! = 10
  after: DateTime
  ids: [ID!]
}

type Query {
  user(id: ID!, includeOrders: Boolean = false, locale: String): User
  search(text: String!, filter: OrderFilter = {limit: 5, ids: ["a", "b"]}): [SearchResult!]!
}

extend type Query {
  orders(filter: OrderFilter): [Order]
}
`

func TestParseTypesAndFields(t *testing.T) {
	doc := parse(t, shop)
	if doc.Format != "graphql" || doc.Kind != contract.KindSchema {
		t.Fatalf("unexpected document metadata: %s %s", doc.Format, doc.Kind)
	}
	wantTypes := []string{"DateTime", "Named", "Node", "Order", "OrderFilter", "Query", "Role", "SearchResult", "User"}
	if got := keys(doc.Root.Properties); !slices.Equal(got, wantTypes) {
		t.Fatalf("types = %v, want %v", got, wantTypes)
	}

	kinds := map[string]string{"DateTime": "scalar", "Named": "interface", "Order": "type", "OrderFilter": "input", "Role": "enum", "SearchResult": "union"}
	for name, kind := range kinds {
		if got := format(doc.Root.Properties[name]); got != kind {
			t.Errorf("%s kind = %q, want %q", name, got, kind)
		}
	}
	if got := doc.Root.Properties["Role"].Constraints.Enum; !slices.Equal(got, []string{"ADMIN", "CUSTOMER"}) {
		t.Errorf("Role values = %v", got)
	}
	if got := doc.Root.Properties["SearchResult"].Constraints.Enum; !slices.Equal(got, []string{"User", "Order"}) {
		t.Errorf("SearchResult members = %v", got)
	}

	user := doc.Root.Properties["User"]
	if user.Path != "/User" || len(user.Required) != 0 {
		t.Errorf("User node = %+v", user)
	}
	fields := []struct {
		key    string
		types  []contract.ValueType
		format string
	}{
		{"id", []contract.ValueType{contract.TypeString}, "ID"},
		{"name", []contract.ValueType{contract.TypeString}, ""},
		{"age", []contract.ValueType{contract.TypeInteger}, ""},
		{"rating", []contract.ValueType{contract.TypeNumber}, ""},
		{"admin", []contract.ValueType{contract.TypeBoolean}, ""},
		{"joined", []contract.ValueType{contract.TypeAny}, "DateTime"},
		{"role", []contract.ValueType{contract.TypeString}, "Role"},
		{"tags", []contract.ValueType{contract.TypeArray}, ""},
	}
	for _, f := range fields {
		n := prop(t, doc, "User", f.key)
		if !slices.Equal(n.Types, f.types) || format(n) != f.format || n.Nullable {
			t.Errorf("User.%s = %v %q nullable=%v", f.key, n.Types, format(n), n.Nullable)
		}
	}
	tags := prop(t, doc, "User", "tags")
	if tags.Items == nil || tags.Items.Path != "/User/tags[]" || !slices.Equal(tags.Items.Types, []contract.ValueType{contract.TypeString}) {
		t.Errorf("User.tags items = %+v", tags.Items)
	}
	matrix := prop(t, doc, "User", "matrix")
	if matrix.Items == nil || matrix.Items.Items == nil || matrix.Items.Items.Path != "/User/matrix[][]" {
		t.Errorf("User.matrix = %+v", matrix)
	}
	if !prop(t, doc, "User", "legacy").Constraints.Deprecated || prop(t, doc, "User", "name").Constraints.Deprecated {
		t.Error("only User.legacy should be deprecated")
	}

	search := prop(t, doc, "Query", "search")
	if !slices.Equal(search.Types, []contract.ValueType{contract.TypeArray}) || format(search.Items) != "SearchResult" ||
		!slices.Equal(search.Items.Types, []contract.ValueType{contract.TypeObject}) {
		t.Errorf("Query.search = %+v", search)
	}
	if n := prop(t, doc, "Query", "orders"); format(n.Items) != "Order" {
		t.Errorf("extended field Query.orders = %+v", n)
	}
}

func TestParseArgumentsAndInputs(t *testing.T) {
	doc := parse(t, shop)
	query := doc.Root.Properties["Query"]
	wantKeys := []string{"orders", "orders(filter)", "search", "search(filter)", "search(text)", "user", "user(id)", "user(includeOrders)", "user(locale)"}
	if got := keys(query.Properties); !slices.Equal(got, wantKeys) {
		t.Fatalf("Query properties = %v, want %v", got, wantKeys)
	}
	required := []string{}
	for k, v := range query.Required {
		if v {
			required = append(required, k)
		}
	}
	slices.Sort(required)
	if !slices.Equal(required, []string{"search(text)", "user(id)"}) {
		t.Errorf("required arguments = %v", required)
	}
	id := prop(t, doc, "Query", "user(id)")
	if id.Path != "/Query/user(id)" || id.Nullable || format(id) != "ID" {
		t.Errorf("user(id) = %+v", id)
	}
	if n := prop(t, doc, "Query", "user(locale)"); !n.Nullable {
		t.Error("an optional argument should be nullable")
	}
	if n := prop(t, doc, "Query", "search(filter)"); format(n) != "OrderFilter" || !slices.Equal(n.Types, []contract.ValueType{contract.TypeObject}) {
		t.Errorf("search(filter) = %+v", n)
	}

	filter := doc.Root.Properties["OrderFilter"]
	if !filter.Required["status"] || filter.Required["limit"] || filter.Required["after"] {
		t.Errorf("OrderFilter required = %v", filter.Required)
	}
	if prop(t, doc, "OrderFilter", "limit").Nullable || !prop(t, doc, "OrderFilter", "after").Nullable {
		t.Error("input field nullability does not follow !")
	}
	ids := prop(t, doc, "OrderFilter", "ids")
	if !ids.Nullable || ids.Items == nil || ids.Items.Nullable {
		t.Errorf("OrderFilter.ids = %+v items %+v", ids, ids.Items)
	}
}

func TestParseExtensionsAndEmptyBodies(t *testing.T) {
	doc := parse(t, `
type Query
extend type Query { a: Int }
extend type Query @key(fields: "a")
enum Mood
extend enum Mood { HAPPY }
input Empty
extend input Empty { x: Int! }
union U
extend union U = Query
scalar JSON
extend scalar JSON @specifiedBy(url: "x")
extend schema @link(url: "y") { subscription: Query }
`)
	if n := prop(t, doc, "Query", "a"); !slices.Equal(n.Types, []contract.ValueType{contract.TypeInteger}) {
		t.Errorf("Query.a = %+v", n)
	}
	if got := doc.Root.Properties["Mood"].Constraints.Enum; !slices.Equal(got, []string{"HAPPY"}) {
		t.Errorf("Mood = %v", got)
	}
	if !doc.Root.Properties["Empty"].Required["x"] {
		t.Error("Empty.x should be required")
	}
	if got := doc.Root.Properties["U"].Constraints.Enum; !slices.Equal(got, []string{"Query"}) {
		t.Errorf("U members = %v", got)
	}
}

func TestParseRejectsInvalidGraphQL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "  # nothing here\n", "no type definitions"},
		{"only directives", "directive @a on FIELD", "no type definitions"},
		{"operation", "query { user { id } }", "operation, not a schema"},
		{"anonymous operation", "{ user { id } }", "operation, not a schema"},
		{"invalid utf8", "type Q { a: Int }\xff", "not valid UTF-8"},
		{"unterminated string", "\"oops\ntype Q { a: Int }", "unterminated string"},
		{"unterminated block string", `"""never closed type Q { a: Int }`, "unterminated block string"},
		{"bad character", "type Q { a: Int% }", "unexpected character"},
		{"duplicate type", "type Q { a: Int } type Q { b: Int }", `type "Q" is defined more than once`},
		{"duplicate field", "type Q { a: Int } extend type Q { a: String }", `defines "a" more than once`},
		{"duplicate argument", "type Q { a(x: Int, x: Int): Int }", `argument "x" more than once`},
		{"kind mismatch", "type Q { a: Int } extend input Q { b: Int }", "extends type \"Q\" as input"},
		{"missing type", "type Q { a: }", "expected a type"},
		{"missing colon", "type Q { a Int }", `expected ":"`},
		{"unclosed list", "type Q { a: [Int }", `expected "]"`},
		{"unclosed body", "type Q { a: Int", "end of input"},
		{"unclosed default", "input I { a: [Int] = [1, 2 }", "unbalanced"},
		{"unknown keyword", "table Q { a: Int }", `unexpected "table"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Parse(strings.NewReader(tt.input), contract.DefaultLimits())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestParseLimits(t *testing.T) {
	const input = "type Q { a: Int b(x: [Int]): Int }"
	tests := []struct {
		name   string
		limits contract.ParseLimits
		want   string
	}{
		{"byte limit", contract.ParseLimits{MaxBytes: int64(len(input)) - 1}, "maximum allowed size"},
		{"node limit", contract.ParseLimits{MaxNodes: 5}, "node count exceeds limit of 5"},
		{"type depth", contract.ParseLimits{MaxDepth: 1}, "exceeds limit of 1"},
		{"list depth", contract.ParseLimits{MaxDepth: 3}, "depth exceeds limit of 3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New().Parse(strings.NewReader(input), tt.limits)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want error containing %q", err, tt.want)
			}
		})
	}
	if _, err := New().Parse(strings.NewReader(input), contract.ParseLimits{MaxNodes: 6, MaxDepth: 4}); err != nil {
		t.Fatalf("input within limits failed: %v", err)
	}
}

func TestAdapterMetadata(t *testing.T) {
	a := New()
	if a.Name() != "graphql" || a.Kind() != contract.KindSchema || !slices.Equal(a.Extensions(), []string{".graphql", ".graphqls", ".gql"}) {
		t.Fatalf("unexpected adapter metadata: %s %s %v", a.Name(), a.Kind(), a.Extensions())
	}
}

func FuzzGraphQLAdapter(f *testing.F) {
	f.Add(shop)
	f.Add("type Q { a(x: Int! = 1 @deprecated): [[String!]] }")
	f.Add("enum E { A B } union U = A | B input I { e: E = A }")
	f.Add(`"""doc \""" quote""" scalar S extend scalar S @x(y: {z: [1]})`)
	f.Fuzz(func(t *testing.T, input string) {
		limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 6, MaxNodes: 256}
		doc, err := New().Parse(strings.NewReader(input), limits)
		if err != nil {
			return
		}
		if len(doc.Root.Properties) == 0 {
			t.Fatal("parsed document has no types")
		}
		for name, typ := range doc.Root.Properties {
			if typ == nil || typ.Name != name || typ.Constraints.Format == nil {
				t.Fatalf("invalid type %q: %+v", name, typ)
			}
			for key := range typ.Required {
				if typ.Properties[key] == nil || typ.Properties[key].Nullable {
					t.Fatalf("required %q of %q is missing or nullable", key, name)
				}
			}
		}
		again, err := New().Parse(strings.NewReader(input), limits)
		if err != nil || !reflect.DeepEqual(doc, again) {
			t.Fatal("parsing the same input twice yielded different contracts")
		}
	})
}
