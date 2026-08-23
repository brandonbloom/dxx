package dxx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSourceTreeAcceptsSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "target"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := validateSourceTree(root); err != nil {
		t.Fatal(err)
	}
}
