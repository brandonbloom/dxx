package dxx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCacheInstall(t *testing.T) {
	cache, err := newCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	resolution := Resolution{
		CanonicalSpecifier: "github:acme/tool",
		RequestedRevision:  "main",
		ResolvedRevision:   "0123456789012345678901234567890123456789",
		Adapter:            "github",
	}
	source, created, err := cache.install(resolution.CanonicalSpecifier, resolution, false, nil, func(destination string) error {
		if err := os.MkdirAll(destination, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(destination, "cli.ts"), []byte("export {}\n"), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := cache.sourceRoot(resolution.CanonicalSpecifier, resolution.ResolvedRevision)
	if source != want {
		t.Fatalf("source = %q, want %q", source, want)
	}
	if !created {
		t.Fatal("cache install did not report a new entry")
	}
	if _, err := os.Stat(filepath.Join(source, "cli.ts")); err != nil {
		t.Fatal(err)
	}
	if !cache.complete(resolution.CanonicalSpecifier, resolution.ResolvedRevision) {
		t.Fatal("cache entry is incomplete")
	}
}

func TestCacheInstallConfirmsBeforePopulation(t *testing.T) {
	cache, err := newCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	resolution := Resolution{CanonicalSpecifier: "github:acme/tool", ResolvedRevision: "0123456789012345678901234567890123456789", Adapter: "github"}
	populated := false
	_, _, err = cache.install(resolution.CanonicalSpecifier, resolution, false, func() error {
		return errors.New("declined")
	}, func(destination string) error {
		populated = true
		return os.MkdirAll(destination, 0o755)
	})
	if err == nil {
		t.Fatal("cache install accepted declined confirmation")
	}
	if populated {
		t.Fatal("cache install populated source before confirmation")
	}
	if cache.complete(resolution.CanonicalSpecifier, resolution.ResolvedRevision) {
		t.Fatal("cache install created an entry after declined confirmation")
	}
}

func TestCacheInstallReplacesEntry(t *testing.T) {
	cache, err := newCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	resolution := Resolution{CanonicalSpecifier: "github:acme/tool", ResolvedRevision: "0123456789012345678901234567890123456789", Adapter: "github"}
	populate := func(contents string) func(string) error {
		return func(destination string) error {
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(destination, "tool.ts"), []byte(contents), 0o644)
		}
	}
	if _, _, err := cache.install(resolution.CanonicalSpecifier, resolution, false, nil, populate("old")); err != nil {
		t.Fatal(err)
	}
	source, created, err := cache.install(resolution.CanonicalSpecifier, resolution, true, nil, populate("new"))
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("replacement reported a new entry")
	}
	contents, err := os.ReadFile(filepath.Join(source, "tool.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "new" {
		t.Fatalf("contents = %q", contents)
	}
}

func TestCleanCache(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "entry"), []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := cleanCache(root, true, &output); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("dry run removed cache: %v", err)
	}
	if output.Len() == 0 {
		t.Fatal("dry run produced no output")
	}
	if err := cleanCache(root, false, &output); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("cache remains after clean: %v", err)
	}
}
