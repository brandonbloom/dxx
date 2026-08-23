package dxx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseCommand(t *testing.T) {
	command, err := parseCommand([]string{"--reload", "--cache-dir", "/cache", "github:acme/tool", "--allow-net", "--", "--help"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !command.reload || command.cacheDir != "/cache" || command.binary != "" || command.packageMode {
		t.Fatalf("command = %#v", command)
	}
	if len(command.forwarded) != 3 || command.forwarded[2] != "--help" {
		t.Fatalf("forwarded = %#v", command.forwarded)
	}
}

func TestParsePackageCommand(t *testing.T) {
	command, err := parseCommand([]string{"--reload", "-p", "github:acme/tool", "cli", "--allow-net", "--", "--help"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !command.packageMode || command.specifier != "github:acme/tool" || command.binary != "cli" || !command.reload {
		t.Fatalf("command = %#v", command)
	}
	if len(command.forwarded) != 3 || command.forwarded[0] != "--allow-net" || command.forwarded[2] != "--help" {
		t.Fatalf("forwarded = %#v", command.forwarded)
	}
}

func TestParseCommandRejectsEntry(t *testing.T) {
	_, err := parseCommand([]string{"github:acme/tool", "--entry", "cli.ts"}, nil)
	if err == nil {
		t.Fatal("parseCommand accepted --entry")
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
	got := denoRunArguments("/source/cli.ts", []string{"--allow-net", "--", "serve"}, []string{"--config", "/source/deno.json"})
	want := []string{"run", "--config", "/source/deno.json", "--allow-net", "/source/cli.ts", "serve"}
	if len(got) != len(want) {
		t.Fatalf("arguments = %#v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("arguments = %#v, want %#v", got, want)
		}
	}
}

func TestDenoXArguments(t *testing.T) {
	got := denoXArguments("jsr:@scope/tool", []string{"--allow-net", "--", "serve"})
	want := []string{"x", "--allow-net", "jsr:@scope/tool", "serve"}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("arguments = %#v, want %#v", got, want)
		}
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

func TestSplitArguments(t *testing.T) {
	before, after := splitArguments([]string{"--allow-net", "--", "serve", "--port", "8080"})
	if len(before) != 1 || before[0] != "--allow-net" || len(after) != 3 || after[0] != "serve" {
		t.Fatalf("before = %#v, after = %#v", before, after)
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
