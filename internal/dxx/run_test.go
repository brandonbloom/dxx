package dxx

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCommand(t *testing.T) {
	command, err := parseCommand([]string{"--reload", "--cache-dir", "/cache", "--allow-net", "github:acme/tool", "--", "--help"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !command.reload || command.cacheDir != "/cache" || command.binary != "" || command.delegate {
		t.Fatalf("command = %#v", command)
	}
	if len(command.denoOptions) != 2 || command.denoOptions[1] != "--allow-net" {
		t.Fatalf("denoOptions = %#v", command.denoOptions)
	}
	if len(command.arguments) != 2 || command.arguments[0] != "--" {
		t.Fatalf("arguments = %#v", command.arguments)
	}
}

func TestParsePackageCommand(t *testing.T) {
	command, err := parseCommand([]string{"--reload", "--allow-net", "-p", "github:acme/tool", "cli", "--", "--help"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if command.specifier != "github:acme/tool" || command.binary != "cli" || !command.reload {
		t.Fatalf("command = %#v", command)
	}
	if len(command.denoOptions) != 2 || len(command.arguments) != 2 || command.arguments[0] != "--" {
		t.Fatalf("command = %#v", command)
	}
}

func TestParseCommandPreservesScriptArguments(t *testing.T) {
	command, err := parseCommand([]string{"github:acme/tool", "--entry", "cli.ts", "--", "--help"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(command.arguments) != 4 || command.arguments[0] != "--entry" || command.arguments[2] != "--" {
		t.Fatalf("arguments = %#v", command.arguments)
	}
}

func TestParseCleanCommand(t *testing.T) {
	command, err := parseCommand([]string{"--cache-dir", "/cache", "clean", "--dry-run"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !command.clean || !command.dryRun || command.cacheDir != "/cache" {
		t.Fatalf("command = %#v", command)
	}
}

func TestDenoRunArguments(t *testing.T) {
	got := denoRunArguments("/source/cli.ts", []string{"--allow-net"}, []string{"--config", "/source/deno.json"}, []string{"--", "serve"})
	want := []string{"run", "--allow-net", "--config", "/source/deno.json", "/source/cli.ts", "--", "serve"}
	if len(got) != len(want) {
		t.Fatalf("arguments = %#v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("arguments = %#v, want %#v", got, want)
		}
	}
}

func TestParseCommandDelegatesNonSourceTarget(t *testing.T) {
	command, err := parseCommand([]string{"--allow-net", "npm:cowsay", "hello"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !command.delegate || len(command.delegateArguments) != 3 {
		t.Fatalf("command = %#v", command)
	}
}

func TestDenoOptionWidth(t *testing.T) {
	width, err := denoOptionWidth([]string{"--config", "deno.json", "github:acme/tool"}, 0)
	if err != nil || width != 2 {
		t.Fatalf("denoOptionWidth = %d, %v", width, err)
	}
	width, err = denoOptionWidth([]string{"--allow-net", "github:acme/tool"}, 0)
	if err != nil || width != 1 {
		t.Fatalf("denoOptionWidth = %d, %v", width, err)
	}
	width, err = denoOptionWidth([]string{"--allow-net", "example.com", "github:acme/tool"}, 0)
	if err != nil || width != 1 {
		t.Fatalf("denoOptionWidth = %d, %v", width, err)
	}
}

func TestParseCommandStripsCacheDirectoryForDelegation(t *testing.T) {
	command, err := parseCommand([]string{"--cache-dir", "/cache", "npm:cowsay", "hello"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !command.delegate || len(command.delegateArguments) != 2 || command.delegateArguments[0] != "npm:cowsay" {
		t.Fatalf("command = %#v", command)
	}
}

func TestParseCommandDoesNotStealSourceTarget(t *testing.T) {
	command, err := parseCommand([]string{"--frozen", "github:acme/one", "github:acme/two"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if command.specifier != "github:acme/one" || len(command.arguments) != 1 || command.arguments[0] != "github:acme/two" {
		t.Fatalf("command = %#v", command)
	}
	if err := validateSourceDenoOptions(command.denoOptions); err == nil {
		t.Fatal("validateSourceDenoOptions accepted --frozen")
	}
}

func TestGitHubTokensPrefersEnvironmentAndRemovesDuplicates(t *testing.T) {
	tokens := githubTokens([]string{"GITHUB_TOKEN=first", "GH_TOKEN=first"})
	if len(tokens) == 0 || tokens[0] != "first" {
		t.Fatalf("tokens = %#v", tokens)
	}
	for _, token := range tokens[1:] {
		if token == "first" {
			t.Fatalf("tokens contain duplicate environment value: %#v", tokens)
		}
	}
}

func TestConfiguredEntrypointAcceptsJSONC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deno.jsonc")
	if err := os.WriteFile(path, []byte("{\n  // tool entrypoint\n  \"exports\": \"./cli.ts\",\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entry, err := configuredEntrypoint(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if entry != "./cli.ts" {
		t.Fatalf("entry = %q", entry)
	}
}

func TestConfiguredEntrypointUsesNamedExport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deno.json")
	if err := os.WriteFile(path, []byte(`{"exports":{".":"./mod.ts","./cli":"./cli.ts"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	entry, err := configuredEntrypoint(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if entry != "./mod.ts" {
		t.Fatalf("entry = %q", entry)
	}
	entry, err = configuredEntrypoint(path, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if entry != "./cli.ts" {
		t.Fatalf("entry = %q", entry)
	}
}

func TestConfirmSourceInput(t *testing.T) {
	var output bytes.Buffer
	target := Target{Specifier: "github:acme/tool"}
	if err := confirmSourceInput(bytes.NewBufferString("yes\n"), &output, target); err != nil {
		t.Fatal(err)
	}
	if err := confirmSourceInput(bytes.NewBufferString("no\n"), &output, target); err == nil {
		t.Fatal("confirmation accepted no")
	}
	if err := confirmSourceInput(bytes.NewBuffer(nil), &output, target); err != nil {
		t.Fatalf("confirmation rejected EOF: %v", err)
	}
}

func TestSourceDenoArguments(t *testing.T) {
	root := t.TempDir()
	configPath := filepath.Join(root, "deno.json")
	if err := os.WriteFile(configPath, []byte(`{"lock":{"path":"./tool.lock"},"nodeModulesDir":"none"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	arguments, err := sourceDenoArguments(root, configPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(arguments) != 1 || arguments[0] != "--frozen" {
		t.Fatalf("arguments = %#v", arguments)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sourceDenoArguments(root, configPath); err == nil {
		t.Fatal("sourceDenoArguments accepted implicit node_modules directory")
	}
}
