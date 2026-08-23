# dxx

`dxx` runs Deno tools from native module specifiers and source-backed module
specifiers. A source-backed target is resolved to an immutable commit, stored
in a private local cache, and run with its checked-in Deno configuration.

## Build

```sh
go build -o dxx .
```

## Platform support

`dxx` supports macOS and Linux. Windows is unsupported.

## Run a source-backed tool

```sh
dxx github:owner/repository -- --help
dxx --reload --package github:owner/repository@main cli -- serve
dxx --package git+ssh://git@example.com/group/tool.git?ref=main cli -- --help
```

Source-backed invocation follows [`deno x`'s command grammar](https://docs.deno.com/runtime/reference/cli/x/).
The difference is source resolution: `dxx` accepts `github:` and Git module
specifiers, caches their resolved checkouts, and maps a named command to a
`deno.json` export (for example, `cli` to `"./cli"`).

GitHub retrieval reads `GITHUB_TOKEN`, `GH_TOKEN`, or the authenticated GitHub
CLI credential. It tries distinct credentials in that order after an HTTP 401.
Credentials are used only for GitHub API and archive requests; `dxx` removes
environment-provided GitHub credentials from the Deno child process. Generic
SSH targets use the operating system's SSH agent and host-key configuration.

`DXX_CACHE_DIR` selects the source-cache location. Without it, `dxx` uses the
platform user cache directory. `--reload` resolves a source-backed mutable ref
again; immutable commit directories are never overwritten.

`dxx clean` removes the entire `dxx` source cache. `dxx clean --dry-run`
reports the cache directory without deleting it. There is no selective cache
eviction; Deno's dependency cache remains managed by Deno.

`dxx` does not make cached source read-only or copy it before execution. A tool
given Deno's `--allow-write` permission can modify its cached source root.

Source-backed execution accepts only `nodeModulesDir: "none"`; repositories
with a `package.json` must set it explicitly. This policy has configuration
test coverage but no end-to-end node-module smoke test.

## Delegate native Deno targets

```sh
dxx jsr:@std/http/file-server --allow-net -- --help
dxx npm:create-vite -- --help
dxx https://example.com/tool.ts --allow-net -- --help
```

`npm:` and `jsr:` delegate to `deno x`. Local paths, `file:`, `http:`,
`https:`, and `data:` delegate to `deno run`. `github:` remains a command
target only; it is not installed as a Deno import scheme.
