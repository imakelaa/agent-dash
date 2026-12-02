BINARY  := agent-dash
PKG     := ./cmd/agent-dash
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)


export CGO_ENABLED := 0

PLATFORMS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64

# Extra arguments for `make run`, e.g. make run ARGS="--project-dir ../repo".
ARGS ?=

.DEFAULT_GOAL := help

.PHONY: help build run install cross test cover fmt vet lint tidy check clean

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-8s\033[0m %s\n", $$1, $$2}'

build: ## Build the binary into ./bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) $(PKG)

run: build ## Build and run (pass flags with ARGS="...")
	./bin/$(BINARY) $(ARGS)

install: ## Install the binary into $GOBIN (or $GOPATH/bin)
	go install -trimpath -ldflags "$(LDFLAGS)" $(PKG)

cross: ## Build for every release platform into ./dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		out=dist/$(BINARY)_$${os}_$${arch}$$ext; \
		echo "  $$out"; \
		GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $$out $(PKG) || exit 1; \
	done

test: ## Run tests with the race detector (needs CGO and a C compiler)
	CGO_ENABLED=1 go test -race ./...

cover: ## Run tests and open a coverage report
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

fmt: ## Format code
	gofmt -s -w .

vet: ## Run go vet
	go vet ./...

lint: ## Run golangci-lint (https://golangci-lint.run)
	golangci-lint run

tidy: ## Tidy go.mod / go.sum
	go mod tidy

check: vet test ## Run vet, tests, gofmt and go.mod checks (CI entry point)
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:"; gofmt -l .; exit 1)
	@go mod tidy -diff >/dev/null || (echo "go.mod/go.sum not tidy; run make tidy"; go mod tidy -diff; exit 1)

clean: ## Remove build artifacts
	rm -rf bin dist coverage.out
