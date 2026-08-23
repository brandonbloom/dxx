package dxx

import (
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
	source, err := cache.install(resolution.CanonicalSpecifier, resolution, func(destination string) error {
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
	if _, err := os.Stat(filepath.Join(source, "cli.ts")); err != nil {
		t.Fatal(err)
	}
	if !cache.complete(resolution.CanonicalSpecifier, resolution.ResolvedRevision) {
		t.Fatal("cache entry is incomplete")
	}
}
