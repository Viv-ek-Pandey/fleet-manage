.PHONY: test vet fmt build run-api run-agent run-ui

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w $$(find cmd internal -name '*.go' -type f)

build:
	mkdir -p bin
	go build -o bin/api ./cmd/api
	go build -o bin/agent ./cmd/agent
	go build -o bin/ui ./cmd/ui

run-api:
	go run ./cmd/api

run-agent:
	go run ./cmd/agent

run-ui:
	go run ./cmd/ui
