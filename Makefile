BINARY := bin/prosto-contract
VERSION ?= 0.1.1
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X main.Version=$(VERSION) -X main.Commit=$(COMMIT) -X main.Date=$(DATE)

.PHONY: all build test vet fuzz bench clean

all: vet test build

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/prosto-contract

vet:
	go vet ./...

test:
	go test -race -v ./...

fuzz:
	go test ./adapters/env -fuzz=FuzzENVAdapter -fuzztime=5s
	go test ./adapters/json -fuzz=FuzzJSONAdapter -fuzztime=5s
	go test ./adapters/yaml -fuzz=FuzzYAMLAdapter -fuzztime=5s
	go test ./adapters/jsonschema -fuzz=FuzzJSONSchemaAdapter -fuzztime=5s

bench:
	go test -bench=. -benchmem ./tests/benchmarks/...

clean:
	rm -rf bin/ dist/ coverage.out
