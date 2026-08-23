# dxx

`dxx` runs Deno tools from native module specifiers and source-backed module
specifiers. A source-backed target is resolved to an immutable commit, stored
in a private local cache, and run with its checked-in Deno configuration.

## Build

```sh
go build -o dxx .
```

## Run a source-backed tool

```sh
dxx github:owner/repository --entry ./cli.ts -- --help
dxx --reload github:owner/repository@main --entry ./cli.ts -- serve
dxx git+ssh://git@example.com/group/tool.git?ref=main --entry ./cli.ts
```

An omitted `--entry` uses `dxx.entry` from the source root's `deno.json` or
`deno.jsonc`.

```json
{
  "dxx": {
    "entry": "./cli.ts"
  }
}
```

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

## Delegate native Deno targets

```sh
dxx jsr:@std/http/file-server --allow-net -- --help
dxx npm:create-vite -- --help
dxx https://example.com/tool.ts --allow-net -- --help
```

`npm:` and `jsr:` delegate to `deno x`. Local paths, `file:`, `http:`,
`https:`, and `data:` delegate to `deno run`. `github:` remains a command
target only; it is not installed as a Deno import scheme.
