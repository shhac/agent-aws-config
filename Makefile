BINARY := agent-aws-config
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test test-integration lint dev tidy

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/agent-aws-config

test:
	go test ./... -count=1

# Runs the installed aws and aws-vault against throwaway files. Never touches
# ~/.aws or the keychain, and never contacts AWS.
test-integration:
	go test ./internal/cli -tags=integration -run 'AWSCLI|AWSVault' -count=1

lint:
	golangci-lint run ./...

dev:
	go run ./cmd/agent-aws-config $(ARGS)

tidy:
	go mod tidy
