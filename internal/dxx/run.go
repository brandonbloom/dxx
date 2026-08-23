package dxx

import (
	"bufio"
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
func Run(ctx context.Context, arguments, environment []string, output io.Writer) error {
	parsed, err := parseCommand(arguments, environment)
	if err != nil {
		return err
	}
	if parsed.delegate {
		if parsed.showHelp {
			printDXXHelp(output)
		}
		return runDeno(ctx, append([]string{"x"}, arguments...), "", environment)
	}
	if parsed.clean {
		if parsed.reload {
			return fmt.Errorf("--reload does not apply to dxx clean")
		}
		return cleanCache(parsed.cacheDir, parsed.dryRun, output)
	}
	target, err := ParseTarget(parsed.specifier)
	if err != nil {
		return err
	}
	if err := validateSourceDenoOptions(parsed.denoOptions); err != nil {
		return err
	}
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
	return runDeno(ctx, denoRunArguments(entry, parsed.denoOptions, configArguments, parsed.arguments), root, withoutAcquisitionCredentials(environment))
}

type command struct {
	specifier   string
	binary      string
	denoOptions []string
	arguments   []string
	reload      bool
	yes         bool
	clean       bool
	dryRun      bool
	cacheDir    string
	delegate    bool
	showHelp    bool
}

func parseCommand(arguments, environment []string) (command, error) {
	if result, found, err := parseCleanCommand(arguments, environment); found || err != nil {
		return result, err
	}

	target, found := sourceTarget(arguments)
	if !found {
		if hasLeadingCacheDirectory(arguments) {
			return command{}, fmt.Errorf("--cache-dir applies only to source-backed targets and dxx clean")
		}
		return command{cacheDir: environmentValue(environment, "DXX_CACHE_DIR"), delegate: true, showHelp: helpRequested(arguments)}, nil
	}

	result := command{cacheDir: environmentValue(environment, "DXX_CACHE_DIR"), specifier: target.specifier}
	options := arguments[:target.index]
	if target.packageOption {
		if target.separatePackageOption {
			options = arguments[:target.index-1]
		}
		if target.index+1 == len(arguments) || strings.HasPrefix(arguments[target.index+1], "-") {
			return command{}, fmt.Errorf("--package requires a source module specifier and export name")
		}
		result.binary = arguments[target.index+1]
		result.arguments = append(result.arguments, arguments[target.index+2:]...)
	} else {
		result.arguments = append(result.arguments, arguments[target.index+1:]...)
	}

	for index := 0; index < len(options); index++ {
		option := options[index]
		switch option {
		case "--cache-dir":
			if index+1 == len(options) {
				return command{}, fmt.Errorf("--cache-dir requires a path")
			}
			result.cacheDir = options[index+1]
			index++
		case "--yes", "-y":
			result.yes = true
		default:
			if strings.HasPrefix(option, "--cache-dir=") {
				result.cacheDir = strings.TrimPrefix(option, "--cache-dir=")
				if result.cacheDir == "" {
					return command{}, fmt.Errorf("--cache-dir requires a path")
				}
			} else if !strings.HasPrefix(option, "-") {
				return command{}, fmt.Errorf("source-backed targets require Deno option values in --option=value form")
			} else {
				result.denoOptions = append(result.denoOptions, option)
				if option == "--reload" || option == "-r" || strings.HasPrefix(option, "--reload=") || strings.HasPrefix(option, "-r=") {
					result.reload = true
				}
			}
		}
	}
	return result, nil
}

type sourceCommandTarget struct {
	specifier             string
	index                 int
	packageOption         bool
	separatePackageOption bool
}

func sourceTarget(arguments []string) (sourceCommandTarget, bool) {
	for index, argument := range arguments {
		if argument == "--" {
			break
		}
		if isSourceSpecifier(argument) {
			separatePackageOption := index > 0 && (arguments[index-1] == "--package" || arguments[index-1] == "-p")
			return sourceCommandTarget{specifier: argument, index: index, packageOption: separatePackageOption, separatePackageOption: separatePackageOption}, true
		}
		if strings.HasPrefix(argument, "--package=") {
			specifier := strings.TrimPrefix(argument, "--package=")
			if isSourceSpecifier(specifier) {
				return sourceCommandTarget{specifier: specifier, index: index, packageOption: true}, true
			}
		}
	}
	return sourceCommandTarget{}, false
}

func parseCleanCommand(arguments, environment []string) (command, bool, error) {
	result := command{cacheDir: environmentValue(environment, "DXX_CACHE_DIR")}
	sawYes := false
	index := 0
	for index < len(arguments) {
		switch argument := arguments[index]; {
		case argument == "--cache-dir":
			if index+1 == len(arguments) {
				return command{}, true, fmt.Errorf("--cache-dir requires a path")
			}
			result.cacheDir = arguments[index+1]
			index += 2
		case strings.HasPrefix(argument, "--cache-dir="):
			result.cacheDir = strings.TrimPrefix(argument, "--cache-dir=")
			if result.cacheDir == "" {
				return command{}, true, fmt.Errorf("--cache-dir requires a path")
			}
			index++
		case argument == "--yes" || argument == "-y":
			sawYes = true
			index++
		case argument == "clean":
			if sawYes {
				return command{}, true, fmt.Errorf("dxx clean accepts only --cache-dir and --dry-run")
			}
			result.clean = true
			for index++; index < len(arguments); index++ {
				if arguments[index] != "--dry-run" {
					return command{}, true, fmt.Errorf("dxx clean accepts only --dry-run")
				}
				result.dryRun = true
			}
			return result, true, nil
		default:
			return command{}, false, nil
		}
	}
	return command{}, false, nil
}

func hasLeadingCacheDirectory(arguments []string) bool {
	for _, argument := range arguments {
		if argument == "--" || !strings.HasPrefix(argument, "-") {
			return false
		}
		if argument == "--cache-dir" || strings.HasPrefix(argument, "--cache-dir=") {
			return true
		}
	}
	return false
}

func isSourceSpecifier(specifier string) bool {
	return strings.HasPrefix(specifier, "github:") || strings.HasPrefix(specifier, "git+https://") || strings.HasPrefix(specifier, "git+ssh://")
}

func validateSourceDenoOptions(options []string) error {
	for _, option := range options {
		name := option
		if before, _, found := strings.Cut(option, "="); found {
			name = before
		}
		switch name {
		case "-c", "--config", "--no-config":
			return fmt.Errorf("source-backed execution always uses the source root's Deno configuration")
		case "--lock", "--no-lock", "--frozen":
			return fmt.Errorf("source-backed execution controls lockfile options from the source root's Deno configuration")
		case "--node-modules-dir", "--node-modules-linker":
			return fmt.Errorf("source-backed execution controls nodeModulesDir from the source root's Deno configuration")
		}
	}
	return nil
}

func sourceRoot(ctx context.Context, target Target, parsed command, environment []string) (string, error) {
	cache, err := newCache(parsed.cacheDir)
	if err != nil {
		return "", err
	}
	confirmed := parsed.yes
	confirm := func() error {
		if confirmed {
			return nil
		}
		if err := confirmSource(target); err != nil {
			return err
		}
		confirmed = true
		return nil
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
				lastErr = withSelectorHint(target.Selector, resolveErr)
				var status *githubHTTPError
				if errors.As(resolveErr, &status) && (status.status == 401 || status.status == 404) {
					continue
				}
				return "", lastErr
			}
			root, _, installErr := cache.install(resolution.CanonicalSpecifier, resolution, parsed.reload, confirm, func(destination string) error {
				archiveErr := client.populate(ctx, target, resolution.ResolvedRevision, destination)
				var status *githubHTTPError
				if token != "" && errors.As(archiveErr, &status) && (status.status == 401 || status.status == 404) {
					return populateGitHub(ctx, target, resolution.ResolvedRevision, destination, token)
				}
				return archiveErr
			})
			if installErr == nil {
				return root, nil
			}
			lastErr = installErr
			var status *githubHTTPError
			if !errors.As(installErr, &status) || (status.status != 401 && status.status != 404) {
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
			return "", withSelectorHint(git.ref, err)
		}
		root, _, err := cache.install(resolution.CanonicalSpecifier, resolution, parsed.reload, confirm, func(destination string) error {
			return populateGit(ctx, git, resolution.ResolvedRevision, destination)
		})
		return root, err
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

func denoRunArguments(entry string, options, config, scriptArguments []string) []string {
	arguments := []string{"run"}
	arguments = append(arguments, options...)
	arguments = append(arguments, config...)
	arguments = append(arguments, entry)
	arguments = append(arguments, scriptArguments...)
	return arguments
}

func confirmSource(target Target) error {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		_, err := fmt.Fprintf(os.Stderr, "Unable to prompt; running source-backed target %s without confirmation\n", target.Specifier)
		return err
	}
	return confirmSourceInput(os.Stdin, os.Stderr, target)
}

func confirmSourceInput(input io.Reader, output io.Writer, target Target) error {
	if _, err := fmt.Fprintf(output, "Run source-backed target %s? [y/N] ", target.Specifier); err != nil {
		return err
	}
	response, err := bufio.NewReader(input).ReadString('\n')
	if err != nil && len(response) == 0 {
		if errors.Is(err, io.EOF) {
			_, writeErr := fmt.Fprintln(output, "Unable to prompt; running without confirmation")
			return writeErr
		}
		return fmt.Errorf("read source-backed execution confirmation: %w", err)
	}
	if strings.EqualFold(strings.TrimSpace(response), "y") || strings.EqualFold(strings.TrimSpace(response), "yes") {
		return nil
	}
	return errors.New("source-backed execution cancelled")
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
	// Resolve the real executable before running from an untrusted source root;
	// invoking the shim there would make Mise load that root's mise.toml.
	if strings.Contains(filepath.ToSlash(deno), "/mise/shims/") {
		output, err := exec.Command("mise", "where", "deno").Output()
		if err != nil {
			return "", fmt.Errorf("resolve Deno outside the Mise shim: %w", err)
		}
		installDirectory := strings.TrimSpace(string(output))
		if installDirectory == "" {
			return "", errors.New("Mise did not resolve a Deno executable")
		}
		resolved := filepath.Join(installDirectory, "bin", "deno")
		info, err := os.Stat(resolved)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			return "", fmt.Errorf("Mise resolved an invalid Deno executable %q", resolved)
		}
		return resolved, nil
	}
	return deno, nil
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

// helpRequested reports whether a delegated invocation asks for help, so that
// dxx can describe its own surface before deno x describes the rest.
func helpRequested(arguments []string) bool {
	for _, argument := range arguments {
		if argument == "--" {
			return false
		}
		if argument == "--help" || argument == "-h" || strings.HasPrefix(argument, "--help=") {
			return true
		}
	}
	return false
}

// printDXXHelp describes the surface dxx adds to deno x.
func printDXXHelp(output io.Writer) {
	fmt.Fprint(output, `dxx runs Deno tools from Git sources, extending deno x.

Source targets:
  github:<owner>/<repository>[@<ref>]
  git+https://<host>/<path>.git?ref=<ref>
  git+ssh://<user>@<host>/<path>.git?ref=<ref>

dxx options:
  --cache-dir <path>  source-cache directory; applies to source targets and clean
  -y, --yes           skip the source-target confirmation prompt
  clean [--dry-run]   remove the dxx source cache

For a source target, every Deno option that takes a value must use its attached
form, such as --allow-net=example.com. Everything after the source target is
passed to the executed tool.

deno x options follow.

`)
}

// looksLikeVersionRange reports whether a selector is spelled as a
// semantic-version range rather than as a Git ref.
func looksLikeVersionRange(selector string) bool {
	if selector == "" {
		return false
	}
	switch selector[0] {
	case '^', '~', '>', '<', '=', '*':
		return true
	}
	return strings.Contains(selector, "||")
}

// withSelectorHint explains a failed resolution whose selector reads as a
// semantic-version range. Git ref names cannot contain ^, ~, or *, and the hint
// is attached only after resolution has already failed, so it cannot displace a
// real ref that would have resolved.
func withSelectorHint(selector string, err error) error {
	if err == nil || !looksLikeVersionRange(selector) {
		return err
	}
	return fmt.Errorf("%w; semantic-version ranges are unsupported, use a Git ref or full commit identifier", err)
}
