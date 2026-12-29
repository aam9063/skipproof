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
	# Not ".": walking .git would make the record of this check unusable.
	# Add new top-level directories of Go code here.
	test -z "$$(gofmt -l cmd internal e2e testdata)"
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
	zizmor $(ZIZMOR_FLAGS) .github/workflows action.yml

# Copies each fixture into its own git repository under a new temporary directory.
fixtures:
	@dir=$$(mktemp -d) && for f in testdata/repos/*; do \
		cp -R "$$f" "$$dir/" && ( cd "$$dir/$${f##*/}" && git init -q && git add -A && \
		git -c user.name=fixture -c user.email=fixture@invalid commit -qm fixture ) || exit 1; \
	done && echo "$$dir"

# Every safety rule, on the rules, the parser, the commands and the built binary.
test-soundness: build
	go test -count=1 ./internal/...
	go test -count=1 -tags e2e ./e2e
