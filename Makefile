BINARY_NAME := mork
BIN_DIR := bin
GO := go

.PHONY: build test lint fmt fmt-check deadcode check

build:
	$(GO) build -o $(BIN_DIR)/$(BINARY_NAME) ./cmd/mork

test:
	$(GO) test -race ./...

lint:
	golangci-lint run ./...

fmt:
	golangci-lint fmt ./...

fmt-check:
	@out="$$(golangci-lint fmt --diff ./...)"; rc=$$?; \
	if [ -n "$$out" ]; then \
		echo "$$out"; \
		exit 1; \
	fi; \
	exit $$rc

deadcode:
	@set -e; \
	out="$$(deadcode ./...)"; \
	if [ -n "$$out" ]; then \
		echo "Dead code detected:"; \
		echo "$$out"; \
		exit 1; \
	fi

check: fmt-check lint deadcode test build
