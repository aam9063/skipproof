GOLANGCI_VERSION := v2.14.0
ACTIONLINT_VERSION := v1.7.12
ZIZMOR_VERSION := 1.33.1
GOLANGCI ?= golangci-lint
# Offline by default; CI passes an empty value and a token for the online audits.
ZIZMOR_FLAGS ?= --offline
BIN := bin/skipproof

.PHONY: build typecheck lint test arch check e2e tools lint-workflows fixtures test-soundness

build:
	CGO_ENABLED=0 go build -trimpath -o $(BIN) ./cmd/skipproof

typecheck:
	go vet -tags e2e ./...

lint:
	test -z "$$(gofmt -l .)"
	$(GOLANGCI) run ./...

test:
	go test ./...

arch:
	go test -count=1 ./internal/archtest

check: typecheck lint test arch

e2e: build
	go test -count=1 -tags e2e ./e2e

tools:
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	go install github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION)

lint-workflows:
	actionlint
	zizmor $(ZIZMOR_FLAGS) .github/workflows

fixtures:
	@echo "make fixtures: not implemented until M1" >&2; exit 1

test-soundness:
	@echo "make test-soundness: not implemented until M2" >&2; exit 1
