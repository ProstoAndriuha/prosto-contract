package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/internal/cli"
	"github.com/ProstoAndriuha/prosto-contract/pkg/report"
)

func TestCLIProtoCompatibility(t *testing.T) {
	dir := t.TempDir()
	write := func(t *testing.T, name, contents string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const header = "syntax = \"proto3\";\npackage shop.v1;\n"
	const service = "service Orders { rpc GetOrder(GetOrderRequest) returns (Order); }\nmessage GetOrderRequest { string id = 1; }\n"
	const status = "enum Status { STATUS_UNSPECIFIED = 0; STATUS_PAID = 1; STATUS_SHIPPED = 2; }\n"
	original := write(t, "original.proto", header+`
message Order {
  string id = 1;
  int64 total_cents = 2;
  string note = 3;
  Status status = 4;
}
`+status+service)
	tests := []struct {
		name     string
		next     string
		code     int
		findings []string
	}{
		{"formatting and comments only", header + "// orders\nmessage Order { string id = 1; int64 total_cents = 2; string note = 3; Status status = 4; }\n" + status + service, 0, nil},
		{"removed field", header + "message Order { string id = 1; int64 total_cents = 2; Status status = 4; }\n" + status + service, 1,
			[]string{"PC002 /shop.v1.Order/note error"}},
		{"removed field with reserved name and number", header + "message Order { string id = 1; int64 total_cents = 2; Status status = 4; reserved 3; reserved \"note\"; }\n" + status + service, 0,
			[]string{"PC008 /shop.v1.Order/note info"}},
		{"reused field number", header + "message Order { string id = 1; int64 total_cents = 2; string comment = 3; Status status = 4; }\n" + status + service, 1,
			[]string{"PC004 /shop.v1.Order/comment info", "PC002 /shop.v1.Order/note error"}},
		{"changed field number", header + "message Order { string id = 1; int64 total_cents = 5; string note = 3; Status status = 4; }\n" + status + service, 1,
			[]string{"PC007 /shop.v1.Order/total_cents error"}},
		{"wire type change", header + "message Order { string id = 1; sint64 total_cents = 2; string note = 3; Status status = 4; }\n" + status + service, 1,
			[]string{"PC007 /shop.v1.Order/total_cents error"}},
		{"wire compatible widening", header + "message Order { bytes id = 1; uint64 total_cents = 2; string note = 3; Status status = 4; }\n" + status + service, 0, nil},
		{"singular to repeated", header + "message Order { string id = 1; int64 total_cents = 2; repeated string note = 3; Status status = 4; }\n" + status + service, 1,
			[]string{"PC001 /shop.v1.Order/note error"}},
		{"removed enum value", header + "message Order { string id = 1; int64 total_cents = 2; string note = 3; Status status = 4; }\nenum Status { STATUS_UNSPECIFIED = 0; STATUS_PAID = 1; }\n" + service, 1,
			[]string{"PC009 /shop.v1.Status error"}},
		{"renamed rpc", header + "message Order { string id = 1; int64 total_cents = 2; string note = 3; Status status = 4; }\n" + status +
			"service Orders { rpc FetchOrder(GetOrderRequest) returns (Order); }\nmessage GetOrderRequest { string id = 1; }\n", 1,
			[]string{"PC004 /shop.v1.Orders/FetchOrder info", "PC002 /shop.v1.Orders/GetOrder error"}},
		{"streaming response", header + "message Order { string id = 1; int64 total_cents = 2; string note = 3; Status status = 4; }\n" + status +
			"service Orders { rpc GetOrder(GetOrderRequest) returns (stream Order); }\nmessage GetOrderRequest { string id = 1; }\n", 1,
			[]string{"PC007 /shop.v1.Orders/GetOrder error"}},
		{"new optional field", header + "message Order { string id = 1; int64 total_cents = 2; string note = 3; Status status = 4; string coupon = 6; }\n" + status + service, 0,
			[]string{"PC004 /shop.v1.Order/coupon info"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := write(t, "next.proto", tt.next)
			var stdout, stderr bytes.Buffer
			code := cli.Execute([]string{"check", original, next, "--format", "json"}, &stdout, &stderr, cli.BuildInfo{})
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d; stderr=%s; stdout=%s", code, tt.code, &stderr, &stdout)
			}
			var result report.Result
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Adapter != "proto" || result.Kind != "schema" || result.Passed != (tt.code == 0) || result.ExitCode != tt.code {
				t.Fatalf("unexpected result: %+v", result)
			}
			var findings []string
			for _, f := range result.Findings {
				findings = append(findings, f.RuleID+" "+f.Path+" "+string(f.Severity))
			}
			if !slices.Equal(findings, tt.findings) {
				t.Errorf("findings = %v, want %v", findings, tt.findings)
				for _, f := range result.Findings {
					t.Log(f.RuleID, f.Path, f.Message)
				}
			}
		})
	}

	t.Run("invalid proto", func(t *testing.T) {
		next := write(t, "broken.proto", header+"message Order { string id = 1; string note = 1; }\n")
		var stdout, stderr bytes.Buffer
		if code := cli.Execute([]string{"check", original, next}, &stdout, &stderr, cli.BuildInfo{}); code != 2 {
			t.Fatalf("exit code = %d, want 2; stderr=%s", code, &stderr)
		}
		if !strings.Contains(stderr.String(), "field number 1 of shop.v1.Order is used by both id and note") {
			t.Fatalf("stderr = %s", &stderr)
		}
	})
}
