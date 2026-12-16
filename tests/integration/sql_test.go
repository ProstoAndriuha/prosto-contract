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

func TestCLISQLCompatibility(t *testing.T) {
	dir := t.TempDir()
	write := func(t *testing.T, name, contents string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	original := write(t, "original.sql", `
CREATE TABLE users (
    id bigint PRIMARY KEY,
    email varchar(255) NOT NULL,
    nickname varchar(40),
    age integer
);
CREATE TABLE audit_log (id bigint, message text);
`)
	tests := []struct {
		name     string
		next     string
		code     int
		findings []string
	}{
		{"formatting only", "create table users (id BIGINT primary key, email VARCHAR(255) not null, nickname VARCHAR(40), age INT);\ncreate table audit_log (id bigint, message text);", 0, nil},
		{"dropped table", "CREATE TABLE users (id bigint PRIMARY KEY, email varchar(255) NOT NULL, nickname varchar(40), age integer);", 1,
			[]string{"PC002 /audit_log error"}},
		{"dropped column", "CREATE TABLE users (id bigint PRIMARY KEY, email varchar(255) NOT NULL, age integer); CREATE TABLE audit_log (id bigint, message text);", 1,
			[]string{"PC002 /users/nickname error"}},
		{"narrowed types", "CREATE TABLE users (id integer PRIMARY KEY, email varchar(100) NOT NULL, nickname varchar(40), age integer); CREATE TABLE audit_log (id bigint, message text);", 1,
			[]string{"PC007 /users/email error", "PC007 /users/id error", "PC007 /users/id error"}},
		{"widened types", "CREATE TABLE users (id numeric PRIMARY KEY, email text NOT NULL, nickname varchar(80), age bigint); CREATE TABLE audit_log (id bigint, message text);", 0,
			[]string{"PC008 /users/age info", "PC008 /users/age info", "PC008 /users/email info", "PC008 /users/id info", "PC008 /users/id info", "PC008 /users/nickname info"}},
		{"changed type", "CREATE TABLE users (id bigint PRIMARY KEY, email varchar(255) NOT NULL, nickname varchar(40), age text); CREATE TABLE audit_log (id bigint, message text);", 1,
			[]string{"PC001 /users/age error", "PC008 /users/age info", "PC008 /users/age info"}},
		{"null to not null", "CREATE TABLE users (id bigint PRIMARY KEY, email varchar(255) NOT NULL, nickname varchar(40) NOT NULL DEFAULT '', age integer); CREATE TABLE audit_log (id bigint, message text);", 1,
			[]string{"PC013 /users/nickname error"}},
		{"new required column", "CREATE TABLE users (id bigint PRIMARY KEY, email varchar(255) NOT NULL, nickname varchar(40), age integer, plan text NOT NULL); CREATE TABLE audit_log (id bigint, message text);", 1,
			[]string{"PC004 /users/plan info", "PC005 /users/plan error"}},
		{"new column with default", "CREATE TABLE users (id bigint PRIMARY KEY, email varchar(255) NOT NULL, nickname varchar(40), age integer, plan text NOT NULL DEFAULT 'free'); CREATE TABLE audit_log (id bigint, message text);", 0,
			[]string{"PC004 /users/plan info"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := write(t, "next.sql", tt.next)
			var stdout, stderr bytes.Buffer
			code := cli.Execute([]string{"check", original, next, "--format", "json"}, &stdout, &stderr, cli.BuildInfo{})
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d; stderr=%s; stdout=%s", code, tt.code, &stderr, &stdout)
			}
			var result report.Result
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Adapter != "sql" || result.Kind != "schema" || result.Passed != (tt.code == 0) || result.ExitCode != tt.code {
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
