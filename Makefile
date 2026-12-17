GO ?= go
GOLANGCI_LINT ?= golangci-lint
PACKAGES := ./... ./cmd/evmkit/... ./cmd/evmkit-vet/... ./journal/sql/... ./signer/... ./indexer/orm/...

.PHONY: check test lint vet gen-check

check: vet test lint gen-check

test:
	$(GO) test -race -cover $(PACKAGES)

lint:
	$(GOLANGCI_LINT) run $(PACKAGES)

vet:
	$(GO) vet $(PACKAGES)
	@set -eu; vettool=$$(mktemp); trap 'rm -f "$$vettool"' EXIT; \
		$(GO) build -o "$$vettool" ./cmd/evmkit-vet; \
		$(GO) vet -vettool="$$vettool" -multiline $(PACKAGES)

gen-check:
	$(GO) test ./cmd/evmkit -run 'Test(Generator|NativeGenerator)'
	$(GO) test ./cmd/evmkit/testdata/registry
	$(GO) run ./cmd/evmkit gen --check --indexer --abi docs/examples/indexregistry/Registry.json --pkg indexregistry --out docs/examples/indexregistry
	$(GO) run ./cmd/evmkit gen --check --indexer --abi docs/examples/indextransfers/ERC20.json --pkg indextransfers --out docs/examples/indextransfers

.PHONY: docs-reference docs-reference-check

docs-reference:
	python3 .github/scripts/generate-reference.py

docs-reference-check:
	python3 .github/scripts/generate-reference.py --check
