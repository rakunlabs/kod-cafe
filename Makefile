VERSION := $(shell git describe --tags --match "v*" 2>/dev/null || echo v0.0.0)
LDFLAGS := -X github.com/rakunlabs/kod-cafe/internal/config.Version=$(VERSION) \
	-X main.commit=$(shell git rev-parse --short HEAD) -X main.date=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)

.DEFAULT_GOAL := help

.PHONY: build-ui
build-ui: ## Build the pages from _ui into internal/server/dist
	cd _ui && pnpm install --frozen-lockfile && pnpm build

.PHONY: run
run: ## Run the server at :8080 for run-ui, with its data in kod-cafe.db
	KOD_CAFE_EXTERNAL_URL=http://localhost:3000 KOD_CAFE_SIGNUP=true \
		KOD_CAFE_TICKET_KEY=$${KOD_CAFE_TICKET_KEY:-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA} go run ./cmd/kod-cafe

.PHONY: run-ui
run-ui: ## Run the pages at http://localhost:3000, which change as you edit them
	cd _ui && pnpm dev

.PHONY: build
build: build-ui ## Build dist/kod-cafe
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $(LDFLAGS)" -o dist/kod-cafe ./cmd/kod-cafe

.PHONY: test
test: ## Run all tests, and check the types of the pages
	cd _ui && pnpm check
	go vet ./...
	go test -race ./...

.PHONY: help
help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "%-10s %s\n", $$1, $$2}'
