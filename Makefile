MODULE := github.com/antiartificial/contextdb
BIN    := contextdb
GOFLAGS := -mod=readonly

.PHONY: all build test test-verbose test-core test-ingest test-retrieval bench bench-sourced bench-adversarial run lint tidy clean helm-lint cover cover-text help

all: build test ## Build, then run tests (default)

build: ## Build the binary to ./bin/contextdb
	@mkdir -p bin
	go build $(GOFLAGS) -o bin/$(BIN) ./cmd/$(BIN)

run: build ## Build and run the embedded server
	./bin/$(BIN)

test: ## Run all tests (short output)
	go test $(GOFLAGS) ./...

test-verbose: ## Run all tests with verbose output
	go test $(GOFLAGS) -v ./...

test-core: ## Run core package tests only
	go test $(GOFLAGS) -v ./internal/core/...

test-ingest: ## Run ingest (admission) tests only
	go test $(GOFLAGS) -v ./internal/ingest/...

test-retrieval: ## Run retrieval fusion tests only
	go test $(GOFLAGS) -v ./internal/retrieval/...

bench: ## Run LongMemEval, LoCoMo, and Contradiction-Stress benchmark suite
	bash scripts/run-benchmarks.sh

bench-sourced: ## Run sourced retrieval and token-budget quality evaluation
	go test $(GOFLAGS) -v -run TestV1SourcedEvalSuite ./bench/...

bench-adversarial: ## Run adversarial poisoning and temporal consistency tests
	go test $(GOFLAGS) -v ./bench/adversarial/...

helm-lint: ## Lint Helm chart
	helm lint deploy/helm/contextdb

cover: ## Run tests with coverage and write HTML report
	@mkdir -p .coverage
	go test $(GOFLAGS) -coverprofile=.coverage/coverage.out ./...
	go tool cover -html=.coverage/coverage.out -o .coverage/coverage.html
	@echo "Coverage report: .coverage/coverage.html"

cover-text: ## Show coverage summary in terminal
	@mkdir -p .coverage
	go test $(GOFLAGS) -coverprofile=.coverage/coverage.out ./...
	go tool cover -func=.coverage/coverage.out

tidy: ## Tidy go.mod and go.sum
	go mod tidy

lint: ## Run go vet
	go vet ./...

clean: ## Remove build artifacts
	rm -rf bin/ .coverage/

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'
