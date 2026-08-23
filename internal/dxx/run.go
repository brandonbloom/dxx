package dxx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/tailscale/hujson"
)

// Run executes dxx with command-line arguments and the supplied environment.
func Run(ctx context.Context, arguments, environment []string, stderr io.Writer) error {
	parsed, err := parseCommand(arguments, environment)
	if err != nil {
		return err
	}
	if parsed.clean {
		if parsed.reload {
			return fmt.Errorf("--reload does not apply to dxx clean")
		}
		return cleanCache(parsed.cacheDir, parsed.dryRun, stderr)
	}
	target, err := ParseTarget(parsed.specifier)
	if err != nil {
		return err
	}
	switch target.Kind {
	case "package":
		if parsed.packageMode || parsed.reload {
			return fmt.Errorf("--package and --reload apply only to source-backed module specifiers")
		}
		return runDeno(ctx, denoXArguments(target.Specifier, parsed.forwarded), "", environment)
	case "script":
		if parsed.packageMode || parsed.reload {
			return fmt.Errorf("--package and --reload apply only to source-backed module specifiers")
		}
		return runDeno(ctx, denoRunArguments(target.Specifier, parsed.forwarded, nil), "", environment)
	case "github", "git":
		root, err := sourceRoot(ctx, target, parsed, environment)
		if err != nil {
			return err
		}
		entry, configPath, err := selectEntrypoint(root, parsed.binary)
		if err != nil {
			return err
		}
		configArguments := make([]string, 0, 3)
		if configPath != "" {
			configArguments = append(configArguments, "--config", configPath)
		}
		lockArguments, err := sourceDenoArguments(root, configPath)
		if err != nil {
			return err
		}
		configArguments = append(configArguments, lockArguments...)
		return runDeno(ctx, denoRunArguments(entry, parsed.forwarded, configArguments), root, withoutAcquisitionCredentials(environment))
	default:
		return fmt.Errorf("internal error: unsupported target kind %q", target.Kind)
	}
}

type command struct {
	specifier   string
	binary      string
	packageMode bool
	reload      bool
	clean       bool
	dryRun      bool
	cacheDir    string
	forwarded   []string
}

func parseCommand(arguments, environment []string) (command, error) {
	result := command{cacheDir: environmentValue(environment, "DXX_CACHE_DIR")}
	index := 0
	for index < len(arguments) {
		switch arguments[index] {
		case "--help", "-h":
			return command{}, fmt.Errorf("usage: dxx [--cache-dir <path>] [--reload] <module-specifier> [deno options] [--] [arguments]\n       dxx [--cache-dir <path>] [--reload] --package <source-module-specifier> <export> [deno options] [--] [arguments]")
		case "--reload":
			result.reload = true
			index++
		case "--package", "-p":
			if index+2 >= len(arguments) || strings.HasPrefix(arguments[index+2], "-") {
				return command{}, fmt.Errorf("--package requires a source module specifier and export name")
			}
			result.specifier = arguments[index+1]
			result.binary = arguments[index+2]
			result.packageMode = true
			index += 3
			goto targetFound
		case "--cache-dir":
			if index+1 == len(arguments) {
				return command{}, fmt.Errorf("--cache-dir requires a path")
			}
			result.cacheDir = arguments[index+1]
			index += 2
		default:
			if strings.HasPrefix(arguments[index], "--cache-dir=") {
				result.cacheDir = strings.TrimPrefix(arguments[index], "--cache-dir=")
				if result.cacheDir == "" {
					return command{}, fmt.Errorf("--cache-dir requires a path")
				}
				index++
			} else if strings.HasPrefix(arguments[index], "--package=") {
				result.specifier = strings.TrimPrefix(arguments[index], "--package=")
				if result.specifier == "" || index+1 == len(arguments) || strings.HasPrefix(arguments[index+1], "-") {
					return command{}, fmt.Errorf("--package requires a source module specifier and export name")
				}
				result.binary = arguments[index+1]
				result.packageMode = true
				index += 2
				goto targetFound
			} else if strings.HasPrefix(arguments[index], "-") {
				return command{}, fmt.Errorf("dxx options must precede the module specifier")
			} else {
				result.specifier = arguments[index]
				index++
				if result.specifier == "clean" {
					result.clean = true
				}
				goto targetFound
			}
		}
	}
	return command{}, fmt.Errorf("a module specifier is required")

targetFound:
	for index < len(arguments) {
		argument := arguments[index]
		if result.clean {
			if argument == "--dry-run" {
				result.dryRun = true
				index++
				continue
			}
			return command{}, fmt.Errorf("dxx clean accepts only --dry-run")
		}
		if argument == "--" {
			result.forwarded = append(result.forwarded, arguments[index:]...)
			break
		}
		if argument == "--entry" || strings.HasPrefix(argument, "--entry=") {
			return command{}, fmt.Errorf("--entry is unsupported; use --package <source-module-specifier> <export>")
		}
		result.forwarded = append(result.forwarded, argument)
		index++
	}
	return result, nil
}

func sourceRoot(ctx context.Context, target Target, parsed command, environment []string) (string, error) {
	cache, err := newCache(parsed.cacheDir)
	if err != nil {
		return "", err
	}
	switch target.Kind {
	case "github":
		canonical := "github:" + strings.ToLower(target.Owner) + "/" + strings.ToLower(target.Repository)
		if !parsed.reload {
			if resolution, found := cache.lookup(canonical, target.Selector, "github"); found {
				return cache.sourceRoot(canonical, resolution.ResolvedRevision), nil
			}
		}
		var lastErr error
		for _, token := range githubTokens(environment) {
			client := newGitHubClient(token)
			resolution, resolveErr := client.resolve(ctx, target)
			if resolveErr != nil {
				lastErr = resolveErr
				var status *githubHTTPError
				if errors.As(resolveErr, &status) && status.status == 401 {
					continue
				}
				return "", resolveErr
			}
			root, installErr := cache.install(resolution.CanonicalSpecifier, resolution, func(destination string) error {
				archiveErr := client.populate(ctx, target, resolution.ResolvedRevision, destination)
				var status *githubHTTPError
				if token != "" && errors.As(archiveErr, &status) && status.status == 401 {
					return populateGitHub(ctx, target, resolution.ResolvedRevision, destination, token)
				}
				return archiveErr
			})
			if installErr == nil {
				return root, nil
			}
			lastErr = installErr
			var status *githubHTTPError
			if !errors.As(installErr, &status) || status.status != 401 {
				return "", installErr
			}
		}
		return "", lastErr
	case "git":
		git, err := parseGitTarget(target.Specifier)
		if err != nil {
			return "", err
		}
		if !parsed.reload {
			if resolution, found := cache.lookup(git.canonical, git.ref, "git"); found {
				return cache.sourceRoot(git.canonical, resolution.ResolvedRevision), nil
			}
		}
		resolution, err := resolveGit(ctx, git)
		if err != nil {
			return "", err
		}
		return cache.install(resolution.CanonicalSpecifier, resolution, func(destination string) error {
			return populateGit(ctx, git, resolution.ResolvedRevision, destination)
		})
	}
	return "", fmt.Errorf("internal error: no source adapter for %q", target.Kind)
}

func (c *cache) lookup(canonical, requested, adapter string) (Resolution, bool) {
	entries, err := os.ReadDir(filepath.Join(c.root, "entries", hashString(canonical)))
	if err != nil {
		return Resolution{}, false
	}
	var result Resolution
	found := false
	for _, entry := range entries {
		if !entry.IsDir() || !c.complete(canonical, entry.Name()) {
			continue
		}
		encoded, err := os.ReadFile(filepath.Join(c.entryDir(canonical, entry.Name()), "resolution.json"))
		if err != nil {
			continue
		}
		var resolution Resolution
		if json.Unmarshal(encoded, &resolution) != nil || resolution.CanonicalSpecifier != canonical || resolution.RequestedRevision != requested || resolution.Adapter != adapter || resolution.ResolvedRevision != entry.Name() {
			continue
		}
		if !found || resolution.RetrievedAt.After(result.RetrievedAt) {
			result, found = resolution, true
		}
	}
	return result, found
}

func selectEntrypoint(sourceRoot, binary string) (string, string, error) {
	configPath := ""
	for _, name := range []string{"deno.json", "deno.jsonc"} {
		candidate := filepath.Join(sourceRoot, name)
		if _, err := os.Stat(candidate); err == nil {
			configPath = candidate
			break
		} else if !os.IsNotExist(err) {
			return "", "", fmt.Errorf("inspect Deno configuration: %w", err)
		}
	}
	entry := ""
	if configPath != "" {
		configured, err := configuredEntrypoint(configPath, binary)
		if err != nil {
			return "", "", err
		}
		entry = configured
	}
	if entry == "" {
		if binary == "" {
			return "", "", fmt.Errorf("source-backed module specifier requires a default deno.json export")
		}
		return "", "", fmt.Errorf("source-backed module specifier has no export %q", exportKey(binary))
	}
	entry, err := validEntrypoint(entry)
	if err != nil {
		return "", "", err
	}
	fullPath := filepath.Join(sourceRoot, filepath.FromSlash(entry))
	if err := ensureWithin(sourceRoot, fullPath); err != nil {
		return "", "", err
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		return "", "", fmt.Errorf("stat entrypoint %q: %w", fullPath, err)
	}
	if info.IsDir() {
		return "", "", fmt.Errorf("entrypoint %q is a directory", entry)
	}
	return fullPath, configPath, nil
}

type denoConfiguration struct {
	Exports        json.RawMessage `json:"exports"`
	Lock           json.RawMessage `json:"lock"`
	NodeModulesDir *string         `json:"nodeModulesDir"`
}

func configuredEntrypoint(configPath, binary string) (string, error) {
	configuration, err := readDenoConfiguration(configPath)
	if err != nil {
		return "", err
	}
	key := exportKey(binary)
	exports := bytes.TrimSpace(configuration.Exports)
	if len(exports) == 0 || bytes.Equal(exports, []byte("null")) {
		return "", nil
	}
	var entry string
	if json.Unmarshal(exports, &entry) == nil {
		if binary != "" {
			return "", nil
		}
		return entry, nil
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(exports, &entries); err != nil {
		return "", fmt.Errorf("parse Deno exports: expected a path or exports map: %w", err)
	}
	defaultEntry, found := entries[key]
	if !found {
		return "", nil
	}
	if err := json.Unmarshal(defaultEntry, &entry); err != nil {
		return "", fmt.Errorf("parse Deno default export: expected a path: %w", err)
	}
	return entry, nil
}

func exportKey(binary string) string {
	if binary == "" {
		return "."
	}
	return "./" + binary
}

func readDenoConfiguration(configPath string) (denoConfiguration, error) {
	encoded, err := os.ReadFile(configPath)
	if err != nil {
		return denoConfiguration{}, fmt.Errorf("read Deno configuration: %w", err)
	}
	var configuration denoConfiguration
	standard, err := hujson.Standardize(encoded)
	if err != nil {
		return denoConfiguration{}, fmt.Errorf("parse Deno configuration: %w", err)
	}
	if err := json.Unmarshal(standard, &configuration); err != nil {
		return denoConfiguration{}, fmt.Errorf("parse Deno configuration: %w", err)
	}
	return configuration, nil
}

func sourceDenoArguments(sourceRoot, configPath string) ([]string, error) {
	var configuration denoConfiguration
	var err error
	if configPath != "" {
		configuration, err = readDenoConfiguration(configPath)
		if err != nil {
			return nil, err
		}
	}
	if configuration.NodeModulesDir != nil && *configuration.NodeModulesDir != "none" {
		return nil, fmt.Errorf("nodeModulesDir %q is unsupported for source-backed execution; use \"none\"", *configuration.NodeModulesDir)
	}
	if configuration.NodeModulesDir == nil {
		if _, err := os.Stat(filepath.Join(sourceRoot, "package.json")); err == nil {
			return nil, fmt.Errorf("a source root with package.json must set nodeModulesDir to \"none\" for source-backed execution")
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("inspect package.json: %w", err)
		}
	}
	if lock := bytes.TrimSpace(configuration.Lock); len(lock) > 0 {
		if bytes.Equal(lock, []byte("false")) {
			return []string{"--no-lock"}, nil
		}
		return []string{"--frozen"}, nil
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, "deno.lock")); err == nil {
		return []string{"--frozen"}, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect Deno lockfile: %w", err)
	}
	return []string{"--no-lock"}, nil
}

func denoRunArguments(entry string, forwarded, config []string) []string {
	before, after := splitArguments(forwarded)
	arguments := []string{"run"}
	arguments = append(arguments, config...)
	arguments = append(arguments, before...)
	arguments = append(arguments, entry)
	arguments = append(arguments, after...)
	return arguments
}

func denoXArguments(specifier string, forwarded []string) []string {
	before, after := splitArguments(forwarded)
	arguments := []string{"x"}
	arguments = append(arguments, before...)
	arguments = append(arguments, specifier)
	arguments = append(arguments, after...)
	return arguments
}

func splitArguments(arguments []string) ([]string, []string) {
	for index, argument := range arguments {
		if argument == "--" {
			return arguments[:index], arguments[index+1:]
		}
	}
	return arguments, nil
}

func runDeno(ctx context.Context, arguments []string, directory string, environment []string) error {
	deno, err := resolveDeno()
	if err != nil {
		return err
	}
	command := exec.CommandContext(ctx, deno, arguments...)
	command.Dir = directory
	command.Env = environment
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("run deno: %w", err)
	}
	return nil
}

func resolveDeno() (string, error) {
	deno, err := exec.LookPath("deno")
	if err != nil {
		return "", fmt.Errorf("find deno: %w", err)
	}
	if !strings.Contains(filepath.ToSlash(deno), "/mise/shims/") {
		return deno, nil
	}
	for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
		candidate := filepath.Join(directory, "deno")
		if strings.Contains(filepath.ToSlash(candidate), "/mise/shims/") {
			continue
		}
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("find a Deno executable outside the Mise shim directory")
}

func githubTokens(environment []string) []string {
	var tokens []string
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if token := environmentValue(environment, name); token != "" {
			tokens = appendUnique(tokens, token)
		}
	}
	if environmentValue(environment, "HOME") != "" || environmentValue(environment, "GH_CONFIG_DIR") != "" {
		command := exec.Command("gh", "auth", "token")
		command.Env = withoutAcquisitionCredentials(environment)
		output, err := command.Output()
		if err == nil {
			tokens = appendUnique(tokens, strings.TrimSpace(string(output)))
		}
	}
	if len(tokens) == 0 {
		return []string{""}
	}
	return tokens
}

func appendUnique(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func withoutAcquisitionCredentials(environment []string) []string {
	result := make([]string, 0, len(environment))
	for _, value := range environment {
		if strings.HasPrefix(value, "GITHUB_TOKEN=") || strings.HasPrefix(value, "GH_TOKEN=") {
			continue
		}
		result = append(result, value)
	}
	return result
}

func environmentValue(environment []string, key string) string {
	prefix := key + "="
	for _, value := range environment {
		if strings.HasPrefix(value, prefix) {
			return strings.TrimPrefix(value, prefix)
		}
	}
	return ""
}
