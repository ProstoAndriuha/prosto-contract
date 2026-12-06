package contract_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	jsonadapter "github.com/ProstoAndriuha/prosto-contract/adapters/json"
	"github.com/ProstoAndriuha/prosto-contract/adapters/jsonschema"
	yamladapter "github.com/ProstoAndriuha/prosto-contract/adapters/yaml"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
)

func TestReadLimited(t *testing.T) {
	data, err := contract.ReadLimited(strings.NewReader("hello"), 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("got %q, want %q", string(data), "hello")
	}

	_, err = contract.ReadLimited(strings.NewReader("hello!"), 5)
	if err == nil {
		t.Fatal("expected error for oversized input, got nil")
	}
}

func TestJoinPointer(t *testing.T) {
	got := contract.JoinPointer("/", "a/b~c")
	if got != "/a~1b~0c" {
		t.Fatalf("got %q, want /a~1b~0c", got)
	}
	got2 := contract.JoinPointer("/users", "id")
	if got2 != "/users/id" {
		t.Fatalf("got %q, want /users/id", got2)
	}
}

func TestRegistryAndDetect(t *testing.T) {
	reg := contract.NewRegistry()
	if err := reg.Register(jsonadapter.New()); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(jsonschema.New()); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(yamladapter.New()); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(jsonadapter.New()); err == nil {
		t.Fatal("expected duplicate registration error")
	}

	a, err := reg.Detect("user.json", []byte(`{"id": 123, "name": "Andrei"}`))
	if err != nil || a.Name() != "json" {
		t.Fatalf("got (%v, %v), want json", a, err)
	}

	a, err = reg.Detect("user.json", []byte(`{"type":"object","properties":{"id":{"type":"integer"}},"required":["id"]}`))
	if err != nil || a.Name() != "jsonschema" {
		t.Fatalf("got (%v, %v), want jsonschema", a, err)
	}

	a, err = reg.Detect("config.yml", []byte("port: 8080\n"))
	if err != nil || a.Name() != "yaml" {
		t.Fatalf("got (%v, %v), want yaml", a, err)
	}
}

type dummyAdapter struct{ name string }

func (d dummyAdapter) Name() string        { return d.name }
func (d dummyAdapter) Kind() contract.Kind { return contract.KindSample }
func (d dummyAdapter) Extensions() []string {
	return nil
}
func (d dummyAdapter) Parse(_ io.Reader, _ contract.ParseLimits) (*contract.Document, error) {
	return &contract.Document{}, nil
}

func TestHashScalarNoRawLeak(t *testing.T) {
	secret := "sk_live_super_secret_token_999"
	h := contract.HashScalar(contract.TypeString, secret)
	if h == "" || bytes.Contains([]byte(h), []byte(secret)) {
		t.Fatalf("unexpected hash %q", h)
	}
}
