package dxx

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// validateSourceTree applies the archive safety limits to a Git checkout.
func validateSourceTree(root string) error {
	var entries int
	var totalSize int64
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		entries++
		if entries > maxArchiveEntries {
			return fmt.Errorf("source checkout has more than %d entries", maxArchiveEntries)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("source checkout contains symlink %q", path)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("source checkout contains unsupported file %q", path)
		}
		if info.Size() > maxArchiveFile {
			return fmt.Errorf("source checkout file %q exceeds size limit", path)
		}
		totalSize += info.Size()
		if totalSize > maxUncompressedArchive {
			return fmt.Errorf("source checkout exceeds size limit")
		}
		return nil
	})
}
