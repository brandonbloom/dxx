package dxx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSourceTreeRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("target", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := validateSourceTree(root); err == nil {
		t.Fatal("validateSourceTree accepted symlink")
	}
}
