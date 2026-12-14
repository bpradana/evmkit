# Contributing

Use Go 1.25 or newer. Run contributor commands from your evmkit checkout. Run `gofmt` on changed files and `make check` before opening a pull request. Use `make test`, `make lint`, `make vet`, or `make gen-check` to run one check across the workspace. CI uses golangci-lint v2.16.0 with `wsl_v5` enabled. The suite runs without an external RPC, wallet, or Docker. Put each struct field on its own line and expand non-empty code blocks, including deferred closures. CI checks this style with `evmkit-vet -multiline`.

For each `name.go`, add its tests in `name_test.go` in the same directory. Cover successful calls, invalid inputs, boundary values, and failure recovery where those paths apply. Keep unit tests deterministic and use `evmtest` or `httptest` for provider behavior. The SQLite integration test runs when CGO is enabled. Set `EVM_TEST_REDIS` to a Redis 7.2 or newer endpoint with AOF enabled to run the Redis integration tests.

For API changes, update the Go doc comment, the relevant guide, and the changelog. A pull request should describe the behavior affected and how it was verified. Open an issue for design discussions, with a minimal example and the chain and provider involved.

Do not include private keys, provider credentials, or signed transaction bytes in issues or test output. [Security policy](SECURITY.md)

## Adapter and testnet checks

The SQLite integration test runs when CGO is enabled. Set `EVM_TEST_REDIS` to a disposable Redis 7.2 or newer instance with AOF enabled to exercise the Redis adapter tests. The read-only testnet smoke checks use `EVM_TEST_RPC` and `EVM_TEST_CHAIN_ID`.

To run only the example tests in your evmkit checkout, use `go test ./docs/examples/...`. Readers working in their own Go modules can follow the [published example instructions](docs/examples/README.md).

## Maintain native ABI bindings

Edit the native binding templates to change the emitted Go layout. The [file template](cmd/evmkit/templates/bindings.go.tmpl) defines the package, imports, and binding interfaces. The [member templates](cmd/evmkit/templates/members.go.tmpl) define methods, events, typed errors, and deployment. The [ABI model](cmd/evmkit/native.go) resolves names, types, and ordering before rendering. Keep the output deterministic so `evmkit gen --check` can detect stale bindings.

## Publish a release

Add a changelog section such as `## v0.1.0`. After merging the release changes to `main`, push matched tags for the root and optional modules. For v0.2.0, publish `v0.2.0`, `cmd/evmkit/v0.2.0`, `cmd/evmkit-vet/v0.2.0`, `journal/redis/v0.2.0`, `journal/sql/v0.2.0`, `nonce/redis/v0.2.0`, and `signer/v0.2.0` on the same commit. Update inter-module requirements when cutting a later release. The [release workflow](.github/workflows/release.yml) runs the race suite, builds both CLI commands for Linux, macOS, and Windows on amd64 and arm64, and publishes the archives and SPDX SBOMs. It signs the checksum manifest through GitHub artifact attestations. Use the release run to monitor the build and publication.

Push the optional module tags first, then push the root tag by itself to trigger the workflow. GitHub Actions skips tag events when a push contains more than three tags. For an existing root tag with no release run, dispatch the workflow with `gh workflow run release.yml --ref main -f tag=v0.2.0`. The workflow builds from the supplied tag.

Download `SHA256SUMS` and the archive you want from the release. Verify the manifest with `gh attestation verify SHA256SUMS --repo bpradana/evmkit`. On systems with GNU Coreutils, check the files you downloaded with `sha256sum --check --ignore-missing SHA256SUMS`.
