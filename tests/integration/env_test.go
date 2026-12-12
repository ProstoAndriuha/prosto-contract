package integration_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/internal/cli"
)

func TestCLIENV(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old config.env")
	newPath := filepath.Join(dir, ".env.example")
	if err := os.WriteFile(oldPath, []byte("TOKEN=secret-one\nLEGACY=secret-two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("PASSWORD=\"secret-one\" # same value\nREGION=secret-three\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, format := range []string{"text", "json", "markdown", "sarif"} {
		t.Run(format, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := cli.Execute([]string{"check", oldPath, newPath, "--format", format}, &stdout, &stderr, cli.BuildInfo{})
			if strings.Contains(stdout.String()+stderr.String(), "secret-") {
				t.Fatal("CLI exposed a raw value")
			}
			if code != 1 {
				t.Fatalf("exit code = %d, want 1; stderr=%s", code, stderr.String())
			}
			for _, want := range []string{"PC002", "/LEGACY", "PC003", "/TOKEN", "PC004", "/REGION"} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("missing %q in %s report", want, format)
				}
			}
		})
	}
}

func TestCLIENVInvalidValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template")
	if err := os.WriteFile(path, []byte("TOKEN=\"secret-value"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := cli.Execute([]string{"check", path, path, "--adapter", "env"}, &stdout, &stderr, cli.BuildInfo{})
	if code != 2 || !strings.Contains(stderr.String(), "line 1") || strings.Contains(stdout.String()+stderr.String(), "secret-value") {
		t.Fatal("expected a parse error with a line number and no raw value")
	}
}
