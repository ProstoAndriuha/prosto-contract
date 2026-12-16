package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/internal/cli"
	"github.com/ProstoAndriuha/prosto-contract/pkg/report"
)

func TestCLIGraphQLCompatibility(t *testing.T) {
	dir := t.TempDir()
	write := func(t *testing.T, name, contents string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const (
		query   = "type Query { user(id: ID!): User users(first: Int): [User!]! }\n"
		user    = "type User { id: ID! name: String email: String! age: Int }\n"
		legacy  = "type Legacy { x: Int }\n"
		newUser = "input NewUser { name: String! nickname: String }\n"
		role    = "enum Role { ADMIN USER }\n"
	)
	original := write(t, "original.graphql", query+user+legacy+newUser+role)
	tests := []struct {
		name     string
		next     string
		code     int
		findings []string
	}{
		{"formatting only", "# reordered\nenum Role {\n  ADMIN,\n  USER\n}\n" + newUser + legacy + "\"Someone\"\ntype User {\n  id: ID!\n  name: String\n  email: String!\n  age: Int\n}\n" + query, 0, nil},
		{"removed type", query + user + newUser + role, 1,
			[]string{"PC002 /Legacy error"}},
		{"removed field", query + "type User { id: ID! name: String age: Int }\n" + legacy + newUser + role, 1,
			[]string{"PC002 /User/email error"}},
		{"changed field type", query + "type User { id: ID! name: String email: String! age: String }\n" + legacy + newUser + role, 1,
			[]string{"PC001 /User/age error"}},
		{"new required argument", "type Query { user(id: ID!): User users(first: Int, after: String!): [User!]! }\n" + user + legacy + newUser + role, 1,
			[]string{"PC004 /Query/users(after) info", "PC005 /Query/users(after) error"}},
		{"new optional argument", "type Query { user(id: ID!): User users(first: Int, after: String): [User!]! }\n" + user + legacy + newUser + role, 0,
			[]string{"PC004 /Query/users(after) info"}},
		{"argument became required", "type Query { user(id: ID!): User users(first: Int!): [User!]! }\n" + user + legacy + newUser + role, 1,
			[]string{"PC005 /Query/users(first) error", "PC013 /Query/users(first) error"}},
		{"new output field", query + "type User { id: ID! name: String email: String! age: Int bio: String! }\n" + legacy + newUser + role, 0,
			[]string{"PC004 /User/bio info"}},
		{"input field became required", query + user + legacy + "input NewUser { name: String! nickname: String! }\n" + role, 1,
			[]string{"PC005 /NewUser/nickname error", "PC013 /NewUser/nickname error"}},
		{"removed enum value", query + user + legacy + newUser + "enum Role { ADMIN }\n", 1,
			[]string{"PC009 /Role error"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := write(t, "next.graphql", tt.next)
			var stdout, stderr bytes.Buffer
			code := cli.Execute([]string{"check", original, next, "--format", "json"}, &stdout, &stderr, cli.BuildInfo{})
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d; stderr=%s; stdout=%s", code, tt.code, &stderr, &stdout)
			}
			var result report.Result
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Adapter != "graphql" || result.Kind != "schema" || result.Passed != (tt.code == 0) || result.ExitCode != tt.code {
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
}
