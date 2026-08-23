# dxx specification

## Purpose

`dxx` is a drop-in extension of `dx` (`deno x`) for tools that live directly
in Git repositories. It adds source-backed module specifiers, resolves them to
immutable commits, and runs the repository's Deno entrypoint. It does not
publish packages, operate a registry, or install a Deno import loader.

Source-backed specifiers are command targets only. An executed repository may
use ordinary Deno imports, but `github:` and Git URLs never become valid import
schemes.

## Command interface

Except for source resolution and the cache commands below, `dxx` follows
[`deno x`](https://docs.deno.com/runtime/reference/cli/x/) grammar:

```text
dxx [deno x options] <module-specifier> [arguments...]
dxx [deno x options] --package <source-module-specifier> <binary> [arguments...]
dxx [--cache-dir <path>] clean [--dry-run]
```

Options precede the module specifier. Everything after it is an argument to the
executed program, including option-looking arguments and `--`; `dxx` does not
give `--` separator semantics.

Any target that is not source-backed is delegated to `deno x` unchanged, except
for the dxx-specific `clean` command and a leading `--cache-dir`, which is
rejected because it applies only to source-backed targets. This
includes bare npm package names, `npm:`, `jsr:`, URLs, and Deno's diagnostics
for local paths and unsupported schemes.

For a source-backed target, `--package` (or `-p`) selects a named command.
The binary name `cli` selects the `"./cli"` Deno export. Without `--package`,
`dxx` runs the default Deno export. GitHub and Git URLs do not have an inline
`package/binary` shorthand because `/` already identifies repository paths.

`--yes` (or `-y`) skips the source-backed confirmation prompt. `--cache-dir`
selects the source-cache directory for a source-backed target or `clean`;
`DXX_CACHE_DIR` supplies its default.

`--reload` (or `-r`, including its attached-value form) retains its Deno
meaning and is forwarded to Deno. For a source-backed mutable ref it also
re-resolves the ref and repopulates the resolved source cache entry.

For a source-backed target, every Deno option with a value uses its
attached-value form, such as `--allow-net=example.com` or
`--location=https://example.com`. This keeps the source module specifier
unambiguous without reproducing Deno's option parser.

`--help` (or `-h`) prints dxx's own options and source-target forms on standard
output, then delegates to `deno x --help`. After a source target, `--help` is an
argument to the executed program.

`dxx clean` removes the complete source cache. It is dxx-specific because this
cache is separate from Deno's dependency cache. `dxx clean --dry-run` reports
the target without removing it.

## Source-backed module specifiers

`dxx` accepts:

```text
github:<owner>/<repository>[@<ref>]
git+https://<host>/<path>.git?ref=<ref>
git+ssh://<user>@<host>/<path>.git?ref=<ref>
```

An omitted ref uses the remote default branch. A full 40-character commit
identifier is immutable. Every other selector is a Git ref.

The GitHub adapter resolves refs through GitHub's commit endpoint. The generic
Git adapter resolves with `git ls-remote` and rejects ambiguous results. Both
record the resolved full commit identifier before exposing source.

## Cache and refresh behavior

The source cache is private and local. A complete entry records the source
identity, requested ref, resolved commit, adapter, retrieval time, and layout
version. Entries are populated in a temporary directory and installed only
after successful validation.

A mutable selector is resolved once and remains pinned to that local commit
until `--reload`. `--reload` may replace the commit-keyed cache entry, repairing
an interrupted or modified checkout. It never changes the recorded identity of
another commit.

The cache grows as distinct commits are used. `dxx clean` is the only eviction
operation; dxx provides no selective cache eviction. Deno manages its own
dependency cache separately.

Concurrent population of one source identity and commit is protected by an
OS-agnostic file lock. No invocation executes a partial checkout.

## Threat model

After confirmation (or `--yes`), `dxx` treats a source target as approved for
execution. It does not sandbox that source beyond Deno's permission model,
constrain symlink targets, protect a writable source cache from a program with
write permission, or defend against a compromised approved repository.

Archive limits and malformed-path checks are robustness measures, not a
security boundary around approved source. Ref resolution may contact the remote
before confirmation; confirmation gates source download and cache creation.
Acquisition runs with the privileges of the `dxx` process, independently of
the Deno permissions requested for the executed program.

Credentials are a separate boundary: `dxx` never persists, prints, or forwards
them to the executed program.

## Acquisition and credentials

Acquisition enforces bounded archive and file sizes, rejects malformed archive
paths and hard links, and preserves symlinks. It does not run repository hooks,
package lifecycle scripts, Git hooks, or `deno task` while acquiring source.

GitHub retrieval uses `GITHUB_TOKEN`, `GH_TOKEN`, then the authenticated GitHub
CLI credential. A credential rejected with HTTP 401 or 404 falls through to the
next source. Credentials are never persisted, printed, or forwarded to the
Deno child process. SSH targets use the operating system's SSH agent and
host-key configuration.

## Deno execution

`dxx` runs the selected local export with the source root as its working
directory and its `deno.json` or `deno.jsonc` as the Deno configuration.
`dxx` does not rewrite imports.

The source configuration controls the lockfile and node-modules policy. dxx
uses a configured lockfile, or a root `deno.lock`, in frozen mode; otherwise it
passes `--no-lock`. A source-backed repository supports only
`nodeModulesDir: "none"`; a repository with `package.json` must set that value
explicitly. User-supplied `--config`, `--no-config`, lockfile flags, and
node-modules flags are rejected for source-backed execution rather than merged
or overridden.

Deno permission flags are forwarded without widening them. `dxx` does not make
the source cache read-only: a program granted `--allow-write` may modify its
cached checkout.

Before acquiring an uncached source target, dxx resolves its ref, then prompts
for confirmation when standard input is interactive. A declined prompt does
not download or cache source. It proceeds after `--yes` or when it cannot
prompt, matching `deno x`'s non-interactive behavior.

The executed Deno process's exit status is propagated unchanged.

## Scope limits

`dxx` does not provide a package registry, a project-level dxx lockfile,
SemVer resolution, source rewriting, local linking between source roots,
workspaces, additional source adapters, or Windows support.
