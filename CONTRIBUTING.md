# Contributing

Use Go 1.26 or newer. Run contributor commands from your evmkit checkout. Run `gofmt` on changed files and `make check` before opening a pull request. Use `make test`, `make lint`, `make vet`, or `make gen-check` to run one check across the workspace. CI uses golangci-lint v2.16.0 with `wsl_v5` enabled. The suite runs without an external RPC, wallet, or Docker. Put each struct field on its own line and expand non-empty code blocks, including deferred closures. CI checks this style with `evmkit-vet -multiline`.

For each `name.go`, add its tests in `name_test.go` in the same directory. Cover successful calls, invalid inputs, boundary values, and failure recovery where those paths apply. Keep unit tests deterministic and use `evmtest` or `httptest` for provider behavior. The SQLite integration test runs when CGO is enabled.

For API changes, update the Go doc comment, the relevant guide, and the changelog. A pull request should describe the behavior affected and how it was verified. Open an issue for design discussions, with a minimal example and the chain and provider involved.

Do not include private keys, provider credentials, or signed transaction bytes in issues or test output. [Security policy](SECURITY.md)

## Adapter and testnet checks

Set `EVM_TEST_POSTGRES` to a disposable PostgreSQL URL and `EVM_TEST_MYSQL` to a disposable MySQL driver DSN for SQL integration tests. Set `EVM_TEST_MYSQL_URL` to a MySQL URL for the CLI integration test. The read-only testnet smoke checks use `EVM_TEST_RPC` and `EVM_TEST_CHAIN_ID`.

To run only the example tests in your evmkit checkout, use `go test ./docs/examples/...`. Readers working in their own Go modules can follow the [published example instructions](docs/examples/README.md).

## Update package docs and the CLI reference

Use Go doc comments for public API signatures and behavior. Keep usage
examples in the relevant workflow guide or the optional module’s README.
The documentation snippet check compiles Go examples in both locations.

Run `make docs-reference` with Go 1.26 and Python 3 after changing a command
or a vet analyzer. The generated [CLI reference](docs/cli-reference.md)
comes from the workspace. Verify it with `make docs-reference-check`.

## Maintain native ABI bindings

Edit the native binding templates to change the emitted Go layout. The [file template](cmd/evmkit/templates/bindings.go.tmpl) defines the package, imports, and binding interfaces. The [member templates](cmd/evmkit/templates/members.go.tmpl) define methods, events, typed errors, and deployment. The [ABI model](cmd/evmkit/native.go) resolves names, types, and ordering before rendering. Keep the output deterministic so `evmkit gen --check` can detect stale bindings.

## Publish a release

1. In the v1.0.0 release commit, promote the changelog to the exact heading
   `## v1.0.0`. Keep historical changelog and benchmark references at their
   original versions.
2. Align inter-module requirements and the version-specific workspace
   replacements with the release version. Verify the workspace and isolated
   module checks in CI. Regenerate outputs if required by `make gen-check`.
3. Tag the same commit in all six modules. Push the optional module tags
   first in groups of at most three, then push the root tag on its own to
   trigger the release workflow.

| Module directory | Tag |
| --- | --- |
| Repository root | `v1.0.0` |
| `cmd/evmkit` | `cmd/evmkit/v1.0.0` |
| `cmd/evmkit-vet` | `cmd/evmkit-vet/v1.0.0` |
| `journal/sql` | `journal/sql/v1.0.0` |
| `indexer/orm` | `indexer/orm/v1.0.0` |
| `signer` | `signer/v1.0.0` |

The [release workflow](.github/workflows/release.yml) runs the race suite and
packages both CLI tools for Linux, macOS, and Windows on amd64 and arm64.
If the root tag exists and the workflow did not start, dispatch it with
`gh workflow run release.yml --ref main -f tag=v1.0.0`. Verify that the
release includes the archives, SPDX SBOMs, checksum manifest, and attestation.

Once all tags are available, verify that the SDK and both CLI modules resolve at `@latest`, then run the
payment recovery test from a clean module with `GOWORK=off`. Check that the optional
modules resolve through the Go proxy at the matching tag and that the
installed CLI can validate the external-contract project's configuration and
generate its bindings offline.

## Verify release assets

Download `SHA256SUMS` and the archive for your platform from the release.
Verify the manifest with `gh attestation verify SHA256SUMS --repo bpradana/evmkit`.
On systems with GNU Coreutils, verify the downloaded files with
`sha256sum --check --ignore-missing SHA256SUMS`.

On macOS, select the manifest entry for the archive you downloaded.

```sh
archive=evmkit_v1.0.0_darwin_arm64.tar.gz
awk -v archive="$archive" '$2 == archive {print}' SHA256SUMS | shasum -a 256 --check
```
