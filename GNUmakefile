TF ?= $(shell command -v tofu || command -v terraform)

default: fmt lint test

build:
	go build -v ./...

install: build
	go install -v ./...

lint:
	golangci-lint run

generate:
	TF=$(TF) ./tools/generate.sh

fmt:
	gofmt -s -w -e .

# The suite runs against an in-process mock API and never needs credentials.
test:
	TF=$(TF) ./tools/test.sh

.PHONY: default build install lint generate fmt test
