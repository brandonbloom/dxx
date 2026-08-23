package dxx

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type gitTarget struct {
	remote    string
	canonical string
	ref       string
}

func parseGitTarget(specifier string) (gitTarget, error) {
	raw := strings.TrimPrefix(strings.TrimPrefix(specifier, "git+"), "git+")
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "ssh") || parsed.Host == "" || parsed.Path == "" {
		return gitTarget{}, fmt.Errorf("invalid Git module specifier %q", specifier)
	}
	if parsed.User != nil {
		if _, hasPassword := parsed.User.Password(); hasPassword {
			return gitTarget{}, fmt.Errorf("Git module specifier must not contain a password")
		}
	}
	query := parsed.Query()
	for key := range query {
		if key != "ref" {
			return gitTarget{}, fmt.Errorf("unsupported Git module-specifier query parameter %q", key)
		}
	}
	if len(query["ref"]) > 1 {
		return gitTarget{}, fmt.Errorf("Git module specifier has multiple ref parameters")
	}
	ref := query.Get("ref")
	if ref == "" && query.Has("ref") {
		return gitTarget{}, fmt.Errorf("Git module specifier has an empty ref")
	}
	if unsupportedSemverSelector(ref) {
		return gitTarget{}, fmt.Errorf("semantic-version selectors are unsupported; use a Git ref or full commit identifier")
	}
	if shortCommitPattern.MatchString(ref) {
		return gitTarget{}, fmt.Errorf("short commit identifiers are unsupported; use a full commit identifier")
	}
	parsed.RawQuery = ""
	return gitTarget{remote: parsed.String(), canonical: "git+" + parsed.String(), ref: ref}, nil
}

func resolveGit(ctx context.Context, target gitTarget) (Resolution, error) {
	selector := target.ref
	argument := selector
	if argument == "" {
		argument = "HEAD"
	}
	output, err := runGit(ctx, "ls-remote", target.remote, argument)
	if err != nil {
		return Resolution{}, fmt.Errorf("resolve Git ref: %w", err)
	}
	var matches, peeledMatches []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || !commitPattern.MatchString(fields[0]) {
			continue
		}
		if strings.HasSuffix(fields[1], "^{}") {
			peeledMatches = append(peeledMatches, strings.ToLower(fields[0]))
			continue
		}
		matches = append(matches, strings.ToLower(fields[0]))
	}
	if len(peeledMatches) > 0 {
		matches = peeledMatches
	}
	if len(matches) != 1 {
		if len(matches) == 0 && commitPattern.MatchString(selector) {
			return Resolution{CanonicalSpecifier: target.canonical, RequestedRevision: selector, ResolvedRevision: strings.ToLower(selector), Adapter: "git"}, nil
		}
		if len(matches) == 0 {
			return Resolution{}, fmt.Errorf("Git ref %q was not found", argument)
		}
		return Resolution{}, fmt.Errorf("Git ref %q is ambiguous", argument)
	}
	return Resolution{CanonicalSpecifier: target.canonical, RequestedRevision: selector, ResolvedRevision: matches[0], Adapter: "git"}, nil
}

func populateGit(ctx context.Context, target gitTarget, revision, destination string) error {
	return populateGitRemote(ctx, target.remote, revision, destination, nil)
}

func populateGitRemote(ctx context.Context, remote, revision, destination string, environment []string) error {
	run := func(arguments ...string) error {
		return runGitCommandWithEnvironment(ctx, environment, arguments...)
	}
	if err := run("init", "--quiet", destination); err != nil {
		return fmt.Errorf("initialize Git checkout: %w", err)
	}
	if err := run("-C", destination, "remote", "add", "origin", remote); err != nil {
		return fmt.Errorf("configure Git remote: %w", err)
	}
	if err := run("-C", destination, "fetch", "--depth=1", "--no-tags", "origin", revision); err != nil {
		return fmt.Errorf("fetch resolved Git commit: %w", err)
	}
	if err := run("-C", destination, "checkout", "--quiet", "--detach", "FETCH_HEAD"); err != nil {
		return fmt.Errorf("checkout resolved Git commit: %w", err)
	}
	if err := os.RemoveAll(filepath.Join(destination, ".git")); err != nil {
		return fmt.Errorf("remove Git metadata from source cache: %w", err)
	}
	if err := validateSourceTree(destination); err != nil {
		return fmt.Errorf("validate Git checkout: %w", err)
	}
	return nil
}

func runGit(ctx context.Context, arguments ...string) (string, error) {
	return runGitWithEnvironment(ctx, nil, arguments...)
}

func runGitWithEnvironment(ctx context.Context, environment []string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", arguments...)
	if environment != nil {
		command.Env = environment
	}
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(arguments, " "), err)
	}
	return string(output), nil
}

func runGitCommand(ctx context.Context, arguments ...string) error {
	_, err := runGit(ctx, arguments...)
	return err
}

func runGitCommandWithEnvironment(ctx context.Context, environment []string, arguments ...string) error {
	_, err := runGitWithEnvironment(ctx, environment, arguments...)
	return err
}
