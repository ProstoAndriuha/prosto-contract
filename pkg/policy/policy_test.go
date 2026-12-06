package policy_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
)

func TestPolicyLoadAndValidate(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".prosto-contract.yaml")
	content := `mode: strict
fail_on: warning
rules:
  PC004: ignore
  PC003: error
ignore_paths:
  - /metadata/*
  - /debug
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	pol, err := policy.Load(p)
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}
	if pol.Mode != policy.ModeStrict || pol.FailOn != "warning" {
		t.Fatalf("unexpected policy: %+v", pol)
	}
	if !pol.IsIgnoredPath("/metadata/request_id") || !pol.IsIgnoredPath("/debug") {
		t.Fatal("expected /metadata/request_id and /debug to be ignored")
	}
	if pol.IsIgnoredPath("/id") {
		t.Fatal("did not expect /id to be ignored")
	}
}

func TestPolicyInvalid(t *testing.T) {
	p := policy.Default()
	p.Mode = "unknown"
	if err := p.Validate(); err == nil {
		t.Fatal("expected error for invalid mode")
	}
}
