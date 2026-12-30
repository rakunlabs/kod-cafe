VERSION := $(shell git describe --tags --match "v*" 2>/dev/null || echo v0.0.0)
LDFLAGS := -X github.com/rakunlabs/kod-cafe/internal/config.Version=$(VERSION) \
	-X main.commit=$(shell git rev-parse --short HEAD) -X main.date=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)

.DEFAULT_GOAL := help

.PHONY: build
build: ## Build dist/kod-cafe
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $(LDFLAGS)" -o dist/kod-cafe ./cmd/kod-cafe

.PHONY: test
test: ## Run all tests
	go vet ./...
	go test -race ./...

.PHONY: help
help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "%-10s %s\n", $$1, $$2}'
