#!/usr/bin/env python3
"""Compile Go examples in the guides and module READMEs."""

from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
GO_FENCE = re.compile(r"^```go[ \t]*\n(.*?)^```[ \t]*$", re.M | re.S)
CONTEXT = re.compile(r"<!-- go:check (.+) -->\s*$")
QUALIFIER = re.compile(r"\b([a-z][a-z0-9]*)\.")
IMPORTS = {
    "big": "math/big",
    "bind": "github.com/ethereum/go-ethereum/accounts/abi/bind",
    "chains": "github.com/bpradana/evmkit/chains",
    "common": "github.com/ethereum/go-ethereum/common",
    "context": "context",
    "contract": "github.com/bpradana/evmkit/contract",
    "errors": "errors",
    "evmkit": "github.com/bpradana/evmkit",
    "evmtest": "github.com/bpradana/evmkit/evmtest",
    "fmt": "fmt",
    "indexer": "github.com/bpradana/evmkit/indexer",
    "registry": "github.com/bpradana/evmkit/docs/examples/indexregistry",
    "middleware": "github.com/bpradana/evmkit/middleware",
    "orm": "github.com/bpradana/evmkit/indexer/orm",
    "gorm": "gorm.io/gorm",
    "os": "os",
    "signer": "github.com/bpradana/evmkit/signer",
    "slog": "log/slog",
    "sql": "database/sql",
    "sqljournal": "github.com/bpradana/evmkit/journal/sql",
    "testing": "testing",
    "time": "time",
    "tokens": "github.com/bpradana/evmkit/tokens",
    "types": "github.com/ethereum/go-ethereum/core/types",
    "units": "github.com/bpradana/evmkit/units",
    "userop": "github.com/bpradana/evmkit/userop",
}


def generate(path, out):
    markdown = path.read_text()
    for index, match in enumerate(GO_FENCE.finditer(markdown)):
        body = match[1].rstrip()
        location = path.relative_to(ROOT)
        line = markdown.count("\n", 0, match.start()) + 2
        if body.startswith("package "):
            source = body
        elif body.startswith("//go:generate ") and "\n" not in body:
            source = "package snippets\n\n" + body
        else:
            context = CONTEXT.search(markdown[:match.start()])
            if context is None:
                raise ValueError(f"{location}:{line}: declare inputs with <!-- go:check (...) -->")

            signature = context[1]
            names = sorted(set(QUALIFIER.findall(signature + "\n" + body)) & IMPORTS.keys())
            imports = "\n".join(f'import {name} "{IMPORTS[name]}"' for name in names)
            source = (
                f"package snippets\n\n{imports}\n\n"
                f"func snippet_{index}{signature} {{\n"
                f"//line {location}:{line}\n{body}\n}}\n"
            )

        # Isolate code blocks so example function and package names can repeat.
        folder = out / location.with_suffix("") / str(index)
        folder.mkdir(parents=True)
        filename = "snippet_test.go" if re.search(r"^func (Test|Example)\w*\(", body, re.M) else "snippet.go"
        (folder / filename).write_text(source)
        yield folder


def main():
    module_readmes = {
        manifest.with_name("README.md")
        for pattern in ("*/go.mod", "*/*/go.mod")
        for manifest in ROOT.glob(pattern)
        if manifest.with_name("README.md").is_file()
    }
    with tempfile.TemporaryDirectory(prefix="_check-doc-snippets-", dir=ROOT) as tmp:
        out = Path(tmp)
        folders = [
            "./" + str(folder.relative_to(ROOT))
            for path in sorted(set((ROOT / "docs").rglob("*.md")) | module_readmes)
            for folder in generate(path, out)
        ]
        if not folders:
            raise SystemExit("no Go code blocks in the guides or module READMEs")
        result = subprocess.run(["go", "test", *folders], cwd=ROOT, capture_output=True, text=True)
        if result.returncode:
            raise SystemExit(result.stderr + result.stdout)
        print(f"Checked {len(folders)} Go snippets")


if __name__ == "__main__":
    main()
