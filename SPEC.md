# dxx specification

## 1. Purpose

`dxx` executes a Deno TypeScript or JavaScript entrypoint identified by a
module specifier. It extends Deno's native set of module specifiers with
source-backed specifiers such as `github:`. A command runs without first
publishing a package or operating a registry service.

`dxx` fetches a source-backed tool at an immutable revision, caches an ordinary
local checkout, and runs Deno against that checkout. The checkout's own
`deno.json` controls its imports and other Deno configuration.

`dxx` is not a package registry, package publisher, proxy, or general-purpose
Git client. It applies its source-backed module specifiers only to the command
target; it does not install a Deno loader. In particular, a program cannot use
`github:` in an ordinary `import` declaration merely because `dxx` accepts it
as a command target.

## 2. Goals

- Run a source-based Deno CLI directly from a repository without a release,
  compiled binary, publishing step, or remote service operated by `dxx`.
- Make a resolved invocation reproducible by recording and caching an immutable
  source revision.
- Support private repositories without relaying credentials through a third
  party.
- Preserve the source repository's Deno configuration, including import maps
  and lockfile settings.
- Make the source-backend interface forge-neutral. GitHub is an adapter, not
  part of the tool's identity.
- Keep the default model local and inspectable: source cache contents must be
  ordinary files, and resolution information must be readable by the user.

## 3. Non-goals

- Serving source to other machines or making a repository importable as a
  package dependency.
- Rewriting source into a publishable, remote-module form.
- Providing a `github:` scheme to Deno itself.
- Resolving one `dxx` target as a dependency of another target.
- Mutating the source repository, its remote, or its refs.
- Running arbitrary repository tasks by default.
- Supporting workspaces, source graphs, or package-manager behavior beyond
  what the invoked local Deno configuration already supports.
- Supporting Windows.

The leaf-node limitation is intentional. An executed source tree may depend on
ordinary `jsr:`, `npm:`, HTTPS, and relative modules as Deno permits, but it
does not become a reusable dependency address for another source tree.

## 4. Terminology

- **Module specifier:** A string accepted as the `dxx` command target. It is
  either a Deno-native module specifier or a source-backed module specifier
  such as `github:owner/repository` or a Git URL.
- **Source adapter:** The implementation for one source-backed module-specifier
  family. An adapter authenticates, resolves a requested revision to a commit,
  and obtains source for that commit.
- **Requested revision:** The branch, tag, commit, or version selector written
  in the module specifier.
- **Resolved revision:** The immutable commit identifier selected by an adapter.
- **Source root:** The cached directory containing the repository root at a
  resolved revision.
- **Entrypoint:** A file beneath the source root that `dxx` passes to `deno run`.

## 5. Command interface

The command shape is:

```text
dxx [dxx options] <module-specifier> [deno run options] [--] [arguments...]
dxx [dxx options] --package <source-module-specifier> <export> [deno run options] [--] [arguments...]
dxx [--cache-dir <path>] clean [--dry-run]
```

For example:

```sh
dxx github:owner/tool -- --help
dxx --package github:owner/tool@release-2026-08-23 cli -- serve --port 8080
dxx --reload --package github:owner/tool cli
```

For source-backed and script module specifiers, `dxx` options and the exact
forwarding grammar for `deno run` options must be unambiguous. Options that
affect resolution or caching belong to `dxx`; Deno permissions and runtime
options are forwarded to `deno run`. `--` separates the entrypoint's arguments
from wrapper and runtime options. For `npm:` and `jsr:` module specifiers,
`dxx` delegates directly to `deno x` and uses its command grammar.

Without `--package`, `dxx` runs the root `deno.json` default export:

```json
{
  "exports": "./cli.ts"
}
```

An exports map uses its `"."` value as the default export. `--package` (or
`-p`) separates a source module specifier from its command name, following
`deno x` package-and-binary grammar. The command name `cli` selects the
`"./cli"` export. The selected export must be a normalized relative file path
below the source root.

## 6. Module specifiers and source adapters

### 6.1 Deno-native module specifiers

`dxx` must delegate Deno-native module specifiers to Deno and must not resolve,
cache, or reinterpret them. The applicable native forms are:

- `npm:` and `jsr:` package specifiers: invoke `deno x` directly.
- Relative and absolute local paths, `file:`, `http:`, `https:`, and `data:`
  script specifiers: invoke `deno run` directly.
- `blob:` is a Deno module specifier, but a blob URL is scoped to the Deno
  process that created it and cannot be a `dxx` command target.
- `node:` identifies a Deno-supported Node built-in for imports, not an
  executable entrypoint, and cannot be a `dxx` command target.

Bare specifiers are not source-backed `dxx` targets. Inside an executed source
tree, Deno resolves them through that tree's own configuration; `dxx` does not
assign them registry semantics. Any other unsupported Deno-native form must
receive Deno's ordinary diagnostic rather than source-adapter resolution.

### 6.2 GitHub module specifier

The GitHub adapter accepts:

```text
github:<owner>/<repository>[@<selector>]
```

With no selector, the adapter resolves the repository's default branch. An
exact commit selector resolves that commit. A non-commit selector is resolved
as a GitHub ref, subject to the adapter's documented ambiguity rules.

The GitHub adapter may use the GitHub API to discover the default branch and
to fetch a commit-pinned source archive. It must authenticate private requests
with a user-controlled credential and must never persist, print, or pass that
credential to the executed program. Redirects from an authenticated archive
request must be validated before following them without credentials.

### 6.3 Generic Git module specifiers

The generic forms are Git URLs, including:

```text
git+https://<host>/<path>.git?ref=<ref>
git+ssh://<user>@<host>/<path>.git?ref=<ref>
```

The exact URL grammar, ref encoding, host-key behavior, and credential-provider
integration are source-adapter concerns. A Git adapter must resolve the
requested ref to a full immutable commit identifier before it exposes a source
root.

Every source adapter must preserve the same resolved-revision and source-root
contract; a source adapter need not use Git.

## 7. Revision and version semantics

`dxx` supports immutable commit selectors and mutable Git refs. An omitted
selector means the default branch at the time of resolution. A mutable ref is
always recorded together with its resolved commit.

SemVer ranges are deliberately not inferred from arbitrary Git refs. For
example, `@^1` must either be handled by an explicitly configured version
adapter or fail as unsupported; it must not silently mean a branch named
`^1` or a release tag.

SemVer resolution is not implied by the `github:` spelling. It requires a
version authority that can map versions to immutable commits and enumerate the
versions available to a range. Possible authorities include immutable release
tags or a durable local version index. The chosen authority must define
exact-version behavior across cache eviction and across machines before `dxx`
accepts SemVer ranges.

This separation keeps the simple path honest:

```text
module specifier + requested ref -> resolved commit -> cached source root -> execution
```

This keeps version resolution separate from the execution and cache model.

## 8. Source cache

`dxx` maintains a private local source cache. Its default location follows the
platform's user cache-directory convention and may be overridden by
`DXX_CACHE_DIR`.

Each complete entry records at least:

- canonical module-specifier identity;
- requested revision, if any;
- resolved immutable revision;
- adapter identity;
- retrieval time; and
- source-root layout version.

Source files are cached under a key that includes the canonical source identity
and resolved revision. A mutable ref must never overwrite the source directory
of an earlier resolved revision.

Population is transactional:

1. resolve the module specifier to an immutable revision;
2. obtain source into a fresh temporary directory;
3. validate the archive or checkout contents;
4. write the resolution record and completion marker; and
5. atomically install the completed directory under its cache key.

Concurrent invocations for the same key coordinate so that no invocation can
execute a partial checkout. Interrupted or invalid temporary entries are never
considered cache hits.

The cache is a convenience and an audit aid, not a release registry. `--reload`
re-resolves a mutable selector; it never changes an existing commit-keyed
source root. `dxx clean` removes the entire source cache and accepts `--dry-run`
to report that action without performing it. It has no selective eviction
options and must never delete user source directories outside `DXX_CACHE_DIR`.

`dxx` does not make cached source read-only or create a disposable execution
copy. A program granted Deno's `--allow-write` permission may write to its
cached source root.

## 9. Source safety

Adapters and archive extractors must treat source as untrusted until it is
executed. Before exposing a source root, `dxx` must enforce bounded archive and
file sizes and reject any archive entry that could escape the source root.
Hard links and symlinks are rejected.

`dxx` does not execute repository hooks, package lifecycle scripts, Git hooks,
or `deno task` as part of acquisition. It runs only the selected entrypoint.

## 10. Deno execution

After a cache hit or successful population, `dxx` invokes Deno with the selected
local entrypoint and the source root's configuration file, conceptually:

```text
deno run --config <source-root>/deno.json <source-root>/<entrypoint> ...
```

If the root uses `deno.jsonc`, that file is selected instead. `dxx` does not
rewrite import specifiers: local source plus its local configuration is the
reason import maps and relative aliases work without a publishing step.

`dxx` itself must not modify cached source. It honors a checked-in lockfile in
frozen mode and uses Deno's ordinary dependency cache for fetched dependencies.
Source-backed execution supports only `nodeModulesDir: "none"`. A source root
with `package.json` must set that value explicitly; other `nodeModulesDir`
values fail with a clear diagnostic.

Deno permissions remain visible in the command invocation. `dxx` must not add
`--allow-all` or otherwise widen permissions implicitly.

## 11. Credentials and privacy

Credentials belong to source adapters, never to the cached source tree or
resolution records. `dxx` must:

- obtain credentials from user-controlled credential providers or environment
  variables documented by the adapter;
- redact credentials from diagnostics, logs, process titles, URLs, and cache
  records;
- avoid forwarding acquisition credentials into the Deno child process; and
- use the least credential-bearing request sequence practical for private
  source retrieval.

For SSH-backed Git module specifiers, the operating system's SSH agent and host-key
configuration remain authoritative. `dxx` must not weaken host-key validation.

## 12. Locking and reproducibility

The source-cache resolution record makes a past local invocation inspectable,
but it does not by itself make a script reproducible on another machine.

An exact commit selector is reproducible as long as the source adapter can
retrieve that commit. `dxx` provides no project-level lockfile for mutable
selectors.

## 13. Excluded capabilities

The following capabilities are outside this specification:

- SemVer version adapters and a project-level `dxx` lockfile.
- A `dxx`-specific command registry beyond Deno exports.
- Local linking between independently resolved source roots.
- Source rewriting for diagnostics or publish-view compatibility.
- Additional source adapters.
