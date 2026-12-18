package protoadapter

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

func keys(m map[string]*contract.Node) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func child(t *testing.T, parent *contract.Node, name string) *contract.Node {
	t.Helper()
	if parent == nil {
		t.Fatalf("parent of %q is nil", name)
	}
	node := parent.Properties[name]
	if node == nil {
		t.Fatalf("%q not found in %v", name, keys(parent.Properties))
	}
	return node
}

func format(n *contract.Node) string {
	if n.Constraints.Format == nil {
		return ""
	}
	return *n.Constraints.Format
}

const sample = `
// Leading comment
syntax = "proto3";

package acme.user.v1;

import "google/protobuf/timestamp.proto";
import public "acme/common.proto";

option go_package = "example.com/acme/user/v1;userv1";
option (acme.custom) = { name: "x" nested { a: 1 } };

/* A user account. */
message User {
  option deprecated = true;
  string id = 1;
  string email = 0x2 [json_name = "email", deprecated = true];
  sint64 balance = 3;
  Status status = 4;
  repeated string tags = 5 [packed = false];
  map<string, Address> addresses = 6;
  google.protobuf.Timestamp created_at = 7;
  acme.common.Money credit = 8;
  .acme.user.v1.User.Address home = 9;
  oneof contact {
    string phone = 10;
    Address office = 11;
  }
  optional double score = 12;
  repeated Status history = 13;
  fixed32 crc = 016;

  message Address { string city = 1; }
  enum Status {
    option allow_alias = true;
    STATUS_UNSPECIFIED = 0;
    STATUS_ACTIVE = 1;
    STATUS_ENABLED = 1 [deprecated = true];
    STATUS_GONE = -1;
    reserved 5 to 9, 100 to max;
    reserved "STATUS_OLD";
  }
  reserved 15, 20 to 25;
  reserved "legacy", "old_email";
  extensions 1000 to max;
}

extend google.protobuf.MessageOptions { string label = 50000; }

service UserService {
  option deprecated = false;
  rpc GetUser(GetUserRequest) returns (User);
  rpc Watch(stream GetUserRequest) returns (stream User) {
    option deprecated = true;
  };
}

message GetUserRequest { string id = 1; }
`

func TestParseMessagesEnumsAndServices(t *testing.T) {
	doc := parse(t, sample)
	if doc.Format != "proto" || doc.Kind != contract.KindSchema || doc.Metadata["package"] != "acme.user.v1" {
		t.Fatalf("unexpected document header: %s %s %v", doc.Format, doc.Kind, doc.Metadata)
	}
	wantRoot := []string{"acme.user.v1.GetUserRequest", "acme.user.v1.User", "acme.user.v1.User.Address", "acme.user.v1.User.Status", "acme.user.v1.UserService"}
	if got := keys(doc.Root.Properties); !slices.Equal(got, wantRoot) {
		t.Fatalf("root properties = %v, want %v", got, wantRoot)
	}

	user := child(t, doc.Root, "acme.user.v1.User")
	if !user.Constraints.Deprecated || user.Path != "/acme.user.v1.User" || !slices.Equal(user.Types, []contract.ValueType{contract.TypeObject}) {
		t.Fatalf("unexpected message node: %+v", user)
	}
	fields := []struct {
		name   string
		types  []contract.ValueType
		format string
	}{
		{"id", []contract.ValueType{contract.TypeString}, "field 1, length-delimited"},
		{"email", []contract.ValueType{contract.TypeString}, "field 2, length-delimited"},
		{"balance", []contract.ValueType{contract.TypeInteger}, "field 3, zigzag varint"},
		{"status", []contract.ValueType{contract.TypeString}, "field 4, enum acme.user.v1.User.Status"},
		{"tags", []contract.ValueType{contract.TypeArray}, "field 5, length-delimited"},
		{"addresses", []contract.ValueType{contract.TypeObject}, "field 6, map<length-delimited, message acme.user.v1.User.Address>"},
		{"created_at", []contract.ValueType{contract.TypeObject}, "field 7, message google.protobuf.Timestamp"},
		{"credit", []contract.ValueType{contract.TypeAny}, "field 8, type acme.common.Money"},
		{"home", []contract.ValueType{contract.TypeObject}, "field 9, message acme.user.v1.User.Address"},
		{"phone", []contract.ValueType{contract.TypeString}, "field 10, length-delimited, oneof contact"},
		{"office", []contract.ValueType{contract.TypeObject}, "field 11, message acme.user.v1.User.Address, oneof contact"},
		{"score", []contract.ValueType{contract.TypeNumber}, "field 12, double"},
		{"history", []contract.ValueType{contract.TypeArray}, "field 13, enum acme.user.v1.User.Status"},
		{"crc", []contract.ValueType{contract.TypeInteger}, "field 14, fixed32"}, // 016 is octal
	}
	for _, f := range fields {
		node := child(t, user, f.name)
		if !slices.Equal(node.Types, f.types) || format(node) != f.format {
			t.Errorf("%s: types %v format %q, want %v %q", f.name, node.Types, format(node), f.types, f.format)
		}
	}
	if !child(t, user, "email").Constraints.Deprecated || child(t, user, "id").Constraints.Deprecated {
		t.Fatal("field deprecation was not read from the field options")
	}
	tags := child(t, user, "tags")
	if tags.Items == nil || !slices.Equal(tags.Items.Types, []contract.ValueType{contract.TypeString}) || tags.Items.Path != "/acme.user.v1.User/tags[]" {
		t.Fatalf("unexpected repeated items: %+v", tags.Items)
	}
	for _, reserved := range []string{"legacy", "old_email"} {
		if node := child(t, user, reserved); !slices.Equal(node.Types, []contract.ValueType{contract.TypeAny}) {
			t.Fatalf("reserved name %s = %+v", reserved, node)
		}
	}

	status := child(t, doc.Root, "acme.user.v1.User.Status")
	wantEnum := []string{"STATUS_ACTIVE = 1", "STATUS_ENABLED = 1", "STATUS_GONE = -1", "STATUS_UNSPECIFIED = 0"}
	if !slices.Equal(status.Constraints.Enum, wantEnum) || !slices.Equal(status.Types, []contract.ValueType{contract.TypeString}) {
		t.Fatalf("unexpected enum node: %+v", status)
	}

	svc := child(t, doc.Root, "acme.user.v1.UserService")
	if svc.Constraints.Deprecated {
		t.Fatal("deprecated = false marked the service deprecated")
	}
	if got := format(child(t, svc, "GetUser")); got != "rpc (acme.user.v1.GetUserRequest) returns (acme.user.v1.User)" {
		t.Fatalf("GetUser signature = %q", got)
	}
	watch := child(t, svc, "Watch")
	if got := format(watch); got != "rpc (stream acme.user.v1.GetUserRequest) returns (stream acme.user.v1.User)" || !watch.Constraints.Deprecated {
		t.Fatalf("Watch = %q deprecated=%v", got, watch.Constraints.Deprecated)
	}
}

func TestParseOctalFieldNumber(t *testing.T) {
	doc := parse(t, "syntax = \"proto3\"; message M { fixed32 crc = 014; int32 hex = 0x1F; }")
	m := child(t, doc.Root, "M")
	if got := format(child(t, m, "crc")); got != "field 12, fixed32" {
		t.Fatalf("octal field number: %q", got)
	}
	if got := format(child(t, m, "hex")); got != "field 31, varint" {
		t.Fatalf("hex field number: %q", got)
	}
}

func TestParseProto2(t *testing.T) {
	doc := parse(t, `
syntax = "proto2";
message Order {
  required string id = 1;
  optional int32 quantity = 2 [default = 1];
  repeated group Line = 3 {
    required string sku = 4;
  }
  optional optional = 5;
  extensions 100 to 199;
}
message optional { optional string note = 1; }
`)
	order := child(t, doc.Root, "Order")
	if !order.Required["id"] || order.Required["quantity"] || len(order.Required) != 1 {
		t.Fatalf("required fields = %v", order.Required)
	}
	line := child(t, order, "line")
	if format(line) != "field 3, group Order.Line" || !slices.Equal(line.Types, []contract.ValueType{contract.TypeArray}) {
		t.Fatalf("group field = %q %v", format(line), line.Types)
	}
	if group := child(t, doc.Root, "Order.Line"); !child(t, doc.Root, "Order.Line").Required["sku"] || group.Properties["sku"] == nil {
		t.Fatalf("group message = %+v", group)
	}
	if got := format(child(t, order, "optional")); got != "field 5, message optional" {
		t.Fatalf("field typed by a message named like a label: %q", got)
	}
}

func TestTypeResolutionPrefersInnerScope(t *testing.T) {
	doc := parse(t, `
syntax = "proto3";
package a.b;
message Item { string id = 1; }
message Outer {
  message Item { int32 n = 1; }
  Item inner = 1;
  b.Item sibling = 2;
  .a.b.Item absolute = 3;
  Other later = 4;
}
message Other {}
`)
	outer := child(t, doc.Root, "a.b.Outer")
	want := map[string]string{
		"inner":    "field 1, message a.b.Outer.Item",
		"sibling":  "field 2, message a.b.Item",
		"absolute": "field 3, message a.b.Item",
		"later":    "field 4, message a.b.Other",
	}
	for name, f := range want {
		if got := format(child(t, outer, name)); got != f {
			t.Errorf("%s = %q, want %q", name, got, f)
		}
	}
}

func TestParseRejectsInvalidProto(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", "no message, enum or service"},
		{"only syntax", `syntax = "proto3"; package x;`, "no message, enum or service"},
		{"invalid encoding", "message M { string \xff = 1; }", "valid UTF-8"},
		{"unclosed comment", "message M {} /* note", "unterminated block comment"},
		{"unclosed string", `syntax = "proto3;`, "unterminated string"},
		{"unclosed message", "message M { string a = 1;", "unterminated message"},
		{"reused field number", "message M { string a = 1; int32 b = 1; }", "field number 1 of M is used by both a and b"},
		{"reserved field number", "message M { reserved 2 to 4; string a = 3; }", "uses reserved number 3"},
		{"reserved field name", `message M { reserved "a"; string a = 1; }`, "reserved or already used"},
		{"duplicate field name", "message M { string a = 1; int32 a = 2; }", "reserved or already used"},
		{"field number zero", "message M { string a = 0; }", "outside 1 to"},
		{"field number too large", "message M { string a = 536870912; }", "outside 1 to"},
		{"duplicate message", "message M {} message M {}", "defined more than once"},
		{"duplicate rpc", "service S { rpc A(M) returns (M); rpc A(M) returns (M); } message M {}", "rpc A is defined more than once"},
		{"empty enum", "enum E {}", "has no values"},
		{"missing equals", "message M { string a 1; }", `expected "="`},
		{"stray token", "message M {} }", "unexpected \"}\" at top level"},
		{"labelled oneof field", "message M { oneof o { repeated string a = 1; } }", "must not have a label"},
		{"unbalanced option", "option x = { a: 1 ;", "unterminated option"},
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
	const input = "message M { repeated string a = 1; message N { string b = 1; } }"
	tests := []struct {
		name   string
		limits contract.ParseLimits
		want   string
	}{
		{"byte limit", contract.ParseLimits{MaxBytes: int64(len(input)) - 1}, "maximum allowed size"},
		{"node limit", contract.ParseLimits{MaxNodes: 5}, "node count exceeds limit of 5"},
		{"nested message depth", contract.ParseLimits{MaxDepth: 2}, "depth exceeds limit of 2"},
		{"repeated items depth", contract.ParseLimits{MaxDepth: 3}, "depth exceeds limit of 3"},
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
	deep := strings.Repeat("message M { ", 100) + strings.Repeat("} ", 100)
	if _, err := New().Parse(strings.NewReader(deep), contract.DefaultLimits()); err == nil || !strings.Contains(err.Error(), "depth exceeds limit of 64") {
		t.Fatalf("deeply nested messages: %v", err)
	}
	many := strings.Repeat(";", 2000)
	if _, err := New().Parse(strings.NewReader(many), contract.ParseLimits{MaxNodes: 10}); err == nil || !strings.Contains(err.Error(), "token count exceeds limit") {
		t.Fatalf("token budget: %v", err)
	}
}

func TestAdapterMetadata(t *testing.T) {
	a := New()
	if a.Name() != "proto" || a.Kind() != contract.KindSchema || !slices.Equal(a.Extensions(), []string{".proto"}) {
		t.Fatalf("unexpected adapter metadata: %s %s %v", a.Name(), a.Kind(), a.Extensions())
	}
}

func FuzzProtoAdapter(f *testing.F) {
	f.Add(sample)
	f.Add(`syntax = "proto2"; message M { optional group G = 1 { required int32 a = 2; } extensions 10 to max; }`)
	f.Add(`edition = "2023"; message M { reserved a, b; map<int32, string> m = 1 [(x).y = { z: [1, 2] }]; }`)
	f.Add(`enum E { A = 0; B = -1 [deprecated = true]; reserved 2 to max; }`)
	f.Add(`service S { rpc A(stream .p.M) returns (M) { option (o) = "v"; } }`)
	f.Fuzz(func(t *testing.T, input string) {
		limits := contract.ParseLimits{MaxBytes: 4096, MaxDepth: 8, MaxNodes: 256}
		doc, err := New().Parse(strings.NewReader(input), limits)
		if err != nil {
			return
		}
		if len(doc.Root.Properties) == 0 {
			t.Fatal("parsed document has no definitions")
		}
		for name, node := range doc.Root.Properties {
			if node == nil || node.Name != name {
				t.Fatalf("invalid definition %q: %+v", name, node)
			}
			for field, child := range node.Properties {
				if child == nil || child.Name != field {
					t.Fatalf("invalid member %q of %q: %+v", field, name, child)
				}
			}
			for field := range node.Required {
				if node.Properties[field] == nil {
					t.Fatalf("required field %q of %q is missing", field, name)
				}
			}
		}
		again, err := New().Parse(strings.NewReader(input), limits)
		if err != nil || !reflect.DeepEqual(doc, again) {
			t.Fatal("parsing the same input twice yielded different contracts")
		}
	})
}
