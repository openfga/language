BINARY_NAME=openfga-language
DOCKER_BINARY=docker
GO_BIN ?= $(shell go env GOPATH)/bin
GOLANGCI_LINT_VERSION ?= v1.64.8
.DEFAULT_GOAL := help

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-30s\033[0m %s\n", $$1, $$2}'


#-----------------------------------------------------------------------------------------------------------------------
# Rules (https://www.gnu.org/software/make/manual/html_node/Rule-Introduction.html#Rule-Introduction)
#-----------------------------------------------------------------------------------------------------------------------
$(GO_BIN)/golangci-lint:
	@echo "==> Installing golangci-lint within "${GO_BIN}""
	@go install -v github.com/golangci/golangci-lint/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

$(GO_BIN)/govulncheck:
	@echo "==> Installing govulncheck within "${GO_BIN}""
	@go install -v golang.org/x/vuln/cmd/govulncheck@latest

$(GO_BIN)/gofumpt:
	@echo "==> Installing gofumpt within "${GO_BIN}""
	@go install -v mvdan.cc/gofumpt@latest

#-----------------------------------------------------------------------------------------------------------------------
# Phony Rules(https://www.gnu.org/software/make/manual/html_node/Phony-Targets.html)
#-----------------------------------------------------------------------------------------------------------------------
all: build

build:
	go build ./...

clean: ## Clean project files
	go clean

# utils/equivalentchecks is a module of its own, so ./... skips it: test, lint and audit also run there.
test: ## Run Go tests
	go test ./... -count=1 -race
	cd utils/equivalentchecks && go test ./... -count=1 -race
	@# SDKs import utils/equivalentchecks, so it must have no requirements.
	@cd utils/equivalentchecks && test "$$(GOWORK=off go list -m all | wc -l)" -eq 1 || \
		(echo "utils/equivalentchecks must have no requirements:"; GOWORK=off go list -m all; exit 1)

generate-equivalent-checks-json: ## Regenerate tests/data/equivalent-checks-cases.json from the YAML
	go test ./transformer -run '^TestEquivalentChecksCases$$' -count=1 -update

lint: $(GO_BIN)/golangci-lint ## Lint Go source files
	@echo "==> Linting Go source files"
	@golangci-lint run -v --fix -c .golangci.yaml ./...
	@cd utils/equivalentchecks && golangci-lint run -v --fix -c ../../.golangci.yaml ./...

audit: $(GO_BIN)/govulncheck ## Audit Go source files
	@echo "==> Checking Go source files for vulnerabilities"
	govulncheck ./...
	cd utils/equivalentchecks && govulncheck ./...

format: $(GO_BIN)/gofumpt ## Format Go source files
	@echo "==> Formatting project files"
	gofumpt -w transformer/ errors/

all-tests: build audit lint test ## Run linting and tests