package integration_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/internal/cli"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestCLIPlanExampleJSON(t *testing.T) {
	root := repoRoot(t)
	oldPath := filepath.Join(root, "examples", "json", "old.json")
	newPath := filepath.Join(root, "examples", "json", "new.json")

	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", oldPath, newPath}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 1 {
		t.Fatalf("got exit code %d, want 1; stderr=%s\nstdout=%s", code, stderr.String(), stdout.String())
	}

	out := stdout.String()
	for _, want := range []string{
		"ProstoContract v0.1.0",
		"PC001  /id: integer → string",
		"PC002  /email: property removed",
		"PC003  /name: possible rename",
		"PC004  /username: property added",
		"2 errors · 1 warning · 1 information",
		"Exit code: 1",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in CLI output:\n%s", want, out)
		}
	}
}

func TestCLIJSONSchemaCompatibleAndBreaking(t *testing.T) {
	dir := t.TempDir()
	oldSchema := filepath.Join(dir, "old.schema.json")
	compatSchema := filepath.Join(dir, "compat.schema.json")
	breakSchema := filepath.Join(dir, "break.schema.json")

	if err := os.WriteFile(oldSchema, []byte(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "integer", "minimum": 10},
    "tag": {"type": "string", "minLength": 5}
  }
}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Compatible evolution: widen integer->number, relax minLength 5->2, add optional field.
	if err := os.WriteFile(compatSchema, []byte(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "number", "minimum": 1},
    "tag": {"type": "string", "minLength": 2},
    "note": {"type": "string"}
  }
}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Breaking evolution: add required property, restrict additionalProperties, narrow enum/minLength.
	if err := os.WriteFile(breakSchema, []byte(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "required": ["id", "tenant"],
  "additionalProperties": false,
  "properties": {
    "id": {"type": "integer", "minimum": 100},
    "tag": {"type": "string", "minLength": 10},
    "tenant": {"type": "string"}
  }
}`), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", oldSchema, compatSchema}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 0 {
		t.Fatalf("compatible schema check exited with %d: stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = cli.Execute([]string{"check", oldSchema, breakSchema, "--format", "sarif"}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 1 {
		t.Fatalf("breaking schema check exited with %d, want 1", code)
	}
	var sarif map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &sarif); err != nil {
		t.Fatalf("invalid SARIF output: %v", err)
	}
	if sarif["version"] != "2.1.0" {
		t.Fatalf("unexpected SARIF version: %v", sarif["version"])
	}
}

func TestCLIRejectsSampleVsSchemaAndSupportsPolicy(t *testing.T) {
	root := repoRoot(t)
	samplePath := filepath.Join(root, "examples", "json", "old.json")
	schemaPath := filepath.Join(root, "examples", "jsonschema", "old.schema.json")

	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", samplePath, schemaPath}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 2 {
		t.Fatalf("sample vs schema got exit code %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "separately") {
		t.Fatalf("expected clear separation error, got: %s", stderr.String())
	}

	// Policy override turning errors into ignored/warnings passes check.
	dir := t.TempDir()
	polPath := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(polPath, []byte(`mode: lenient
fail_on: error
rules:
  PC001: warning
  PC002: ignore
`), 0o600); err != nil {
		t.Fatal(err)
	}

	newSample := filepath.Join(root, "examples", "json", "new.json")
	stdout.Reset()
	stderr.Reset()
	code = cli.Execute([]string{"check", samplePath, newSample, "--policy", polPath, "--format", "json"}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 0 {
		t.Fatalf("expected exit code 0 with policy override, got %d; stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
}

func TestCLISubcommandsAndYAML(t *testing.T) {
	root := repoRoot(t)
	oldYAML := filepath.Join(root, "examples", "yaml", "old.yaml")
	newYAML := filepath.Join(root, "examples", "yaml", "new.yaml")

	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", oldYAML, newYAML, "--format", "markdown"}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 1 {
		t.Fatalf("expected exit code 1 for YAML breaking change, got %d", code)
	}
	if !strings.Contains(stdout.String(), "## ProstoContract Report — FAILED") {
		t.Fatalf("unexpected markdown output:\n%s", stdout.String())
	}

	for _, sub := range [][]string{{"adapters"}, {"rules"}, {"version"}} {
		stdout.Reset()
		stderr.Reset()
		if c := cli.Execute(sub, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"}); c != 0 {
			t.Fatalf("subcommand %v exited with %d: %s", sub, c, stderr.String())
		}
	}
}

func TestCLINestedArrayRegression(t *testing.T) {
	root := repoRoot(t)
	oldFix := filepath.Join(root, "tests", "fixtures", "nested_old.json")
	newFix := filepath.Join(root, "tests", "fixtures", "nested_new.json")

	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", oldFix, newFix}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"})
	if code != 1 {
		t.Fatalf("got exit code %d, want 1; stderr=%s", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "/users[]/role: string → integer") || !strings.Contains(out, "/users[]/active: property removed") {
		t.Fatalf("expected nested array findings, got:\n%s", out)
	}
}

func TestCLIJSONSchemaCompositionEvolution(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.schema.json")
	compatPath := filepath.Join(dir, "compat.schema.json")
	breakPath := filepath.Join(dir, "break.schema.json")

	oldSchema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {
    "Base": {
      "type": "object",
      "required": ["id"],
      "properties": {
        "id": {"type": "string"}
      }
    }
  },
  "allOf": [
    {"$ref": "#/$defs/Base"},
    {
      "type": "object",
      "properties": {
        "note": {
          "anyOf": [
            {"type": "string", "maxLength": 100},
            {"type": "null"}
          ]
        },
        "channel": {
          "oneOf": [
            {"type": "string"},
            {"type": "integer"}
          ]
        }
      }
    }
  ]
}`

	// Compatible: widen channel union to allow boolean and relax note maxLength.
	compatSchema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {
    "Base": {
      "type": "object",
      "required": ["id"],
      "properties": {
        "id": {"type": "string"}
      }
    }
  },
  "allOf": [
    {"$ref": "#/$defs/Base"},
    {
      "type": "object",
      "properties": {
        "note": {
          "anyOf": [
            {"type": "string", "maxLength": 200},
            {"type": "null"}
          ]
        },
        "channel": {
          "oneOf": [
            {"type": "string"},
            {"type": "integer"},
            {"type": "boolean"}
          ]
        }
      }
    }
  ]
}`

	// Breaking: add required via allOf (PC005), drop null from anyOf (PC013), drop integer from oneOf (PC001).
	breakSchema := `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {
    "Base": {
      "type": "object",
      "required": ["id"],
      "properties": {
        "id": {"type": "string"}
      }
    }
  },
  "allOf": [
    {"$ref": "#/$defs/Base"},
    {
      "type": "object",
      "required": ["tenant"],
      "properties": {
        "tenant": {"type": "string"},
        "note": {
          "anyOf": [
            {"type": "string", "maxLength": 100}
          ]
        },
        "channel": {
          "oneOf": [
            {"type": "string"}
          ]
        }
      }
    }
  ]
}`

	for p, body := range map[string]string{oldPath: oldSchema, compatPath: compatSchema, breakPath: breakSchema} {
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stdout, stderr bytes.Buffer
	if code := cli.Execute([]string{"check", oldPath, compatPath}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"}); code != 0 {
		t.Fatalf("compatible composition check exited %d: stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := cli.Execute([]string{"check", oldPath, breakPath}, &stdout, &stderr, cli.BuildInfo{Version: "0.1.0"}); code != 1 {
		t.Fatalf("breaking composition check exited %d, want 1", code)
	}
	out := stdout.String()
	for _, want := range []string{"PC001  /channel", "PC013  /note", "PC005  /tenant"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in breaking composition output:\n%s", want, out)
		}
	}
}

func TestCLIQuietHidesOnlyTextInfo(t *testing.T) {
	root := repoRoot(t)
	oldPath := filepath.Join(root, "examples", "json", "old.json")
	newPath := filepath.Join(root, "examples", "json", "new.json")

	check := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := cli.Execute(append([]string{"check", oldPath, newPath}, args...), &stdout, &stderr, cli.BuildInfo{})
		if code != 1 || stderr.Len() != 0 {
			t.Fatalf("check %v: code=%d stderr=%s", args, code, stderr.String())
		}
		return stdout.String()
	}
	full := check()
	infoLine := "✓ PC004  /username: property added\n"
	want := strings.Replace(full, infoLine, "", 1)
	if want == full || !strings.Contains(want, "2 errors · 1 warning · 1 information") {
		t.Fatalf("expected an info finding and complete summary in:\n%s", full)
	}
	for _, flag := range []string{"--quiet", "-q"} {
		if got := check(flag); got != want {
			t.Fatalf("%s changed more than the info row:\n%s", flag, got)
		}
	}
	for _, format := range []string{"json", "markdown", "sarif"} {
		if got := check("--format", format, "--quiet"); got != check("--format", format) {
			t.Fatalf("--quiet changed the %s report:\n%s", format, got)
		}
	}
}

func TestCLIQuietPreservesSuccessAndInputError(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.json")
	newPath := filepath.Join(dir, "new.json")
	if err := os.WriteFile(oldPath, []byte(`{"id":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte(`{"id":1,"tag":"new"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", "--quiet", oldPath, newPath}, &stdout, &stderr, cli.BuildInfo{})
	out := stdout.String()
	if code != 0 || stderr.Len() != 0 || strings.Contains(out, "PC004") ||
		!strings.Contains(out, "Compatibility check passed") || !strings.Contains(out, "1 information") {
		t.Fatalf("unexpected successful quiet check: code=%d stdout=%q stderr=%q", code, out, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = cli.Execute([]string{"check", "--quiet", oldPath, filepath.Join(dir, "missing.json")}, &stdout, &stderr, cli.BuildInfo{})
	if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "missing.json") {
		t.Fatalf("unexpected quiet input error: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}
