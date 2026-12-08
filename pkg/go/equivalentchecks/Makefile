GO_BIN ?= $(shell go env GOPATH)/bin
.DEFAULT_GOAL := help

# This is a module of its own, so `go test ./...` in pkg/go skips it.

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'

# The linter's version and config are pkg/go's, so both modules are linted the same way.
# GOBIN makes go install put each tool in GO_BIN, where the recipes below run it.
$(GO_BIN)/golangci-lint $(GO_BIN)/govulncheck:
	@GOBIN="$(GO_BIN)" $(MAKE) -C .. $@

test: ## Vet and test the module
	go vet ./...
	go test ./... -count=1 -race

lint: $(GO_BIN)/golangci-lint ## Lint the module with pkg/go's config
	@echo "==> Linting Go source files"
	@"$(GO_BIN)/golangci-lint" run -v --fix -c ../.golangci.yaml ./...

audit: $(GO_BIN)/govulncheck ## Check the module for vulnerabilities
	@echo "==> Checking Go source files for vulnerabilities"
	"$(GO_BIN)/govulncheck" ./...

all-tests: audit lint test ## Run linting and tests

.PHONY: help test lint audit all-tests
