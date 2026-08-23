package dxx

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxCompressedArchive   = 256 << 20
	maxUncompressedArchive = 1 << 30
	maxArchiveFile         = 64 << 20
	maxArchiveEntries      = 100_000
)

// extractGitHubArchive extracts the single root directory emitted by GitHub's
// tarball endpoint into destination.
func extractGitHubArchive(reader io.Reader, destination string) error {
	limited := &io.LimitedReader{R: reader, N: maxCompressedArchive + 1}
	gzipReader, err := gzip.NewReader(limited)
	if err != nil {
		return fmt.Errorf("open source archive: %w", err)
	}
	defer gzipReader.Close()
	tarReader := tar.NewReader(gzipReader)
	var root string
	var extractedSize int64
	entries := 0
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read source archive: %w", err)
		}
		if header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		entries++
		if entries > maxArchiveEntries {
			return fmt.Errorf("source archive has more than %d entries", maxArchiveEntries)
		}
		if header.Size < 0 || header.Size > maxArchiveFile {
			return fmt.Errorf("source archive entry %q exceeds size limit", header.Name)
		}
		extractedSize += header.Size
		if extractedSize > maxUncompressedArchive {
			return fmt.Errorf("source archive exceeds uncompressed size limit")
		}
		name, err := archiveName(header.Name)
		if err != nil {
			return err
		}
		component, remainder, _ := strings.Cut(name, "/")
		if root == "" {
			root = component
		}
		if component != root {
			return fmt.Errorf("source archive has multiple top-level entries")
		}
		if remainder == "" {
			if header.Typeflag != tar.TypeDir {
				return fmt.Errorf("source archive root %q is not a directory", root)
			}
			continue
		}
		if header.Typeflag == tar.TypeLink {
			return fmt.Errorf("source archive entry %q is a hard link", header.Name)
		}
		if header.Typeflag != tar.TypeDir && header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA && header.Typeflag != tar.TypeSymlink {
			return fmt.Errorf("source archive entry %q has unsupported type", header.Name)
		}
		output := filepath.Join(destination, filepath.FromSlash(remainder))
		if err := ensureNoSymlinkPath(destination, filepath.FromSlash(remainder)); err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(output, 0o755); err != nil {
				return fmt.Errorf("create source directory: %w", err)
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
				return fmt.Errorf("create source parent directory: %w", err)
			}
			if err := os.Symlink(header.Linkname, output); err != nil {
				return fmt.Errorf("create source symlink: %w", err)
			}
		default:
			if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
				return fmt.Errorf("create source parent directory: %w", err)
			}
			mode := header.FileInfo().Mode().Perm() & 0o777
			if mode == 0 {
				mode = 0o644
			}
			file, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return fmt.Errorf("create source file: %w", err)
			}
			_, copyErr := io.Copy(file, io.LimitReader(tarReader, header.Size+1))
			closeErr := file.Close()
			if copyErr != nil {
				return fmt.Errorf("extract source file: %w", copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close source file: %w", closeErr)
			}
		}
	}
	if limited.N == 0 {
		return fmt.Errorf("source archive exceeds compressed size limit")
	}
	if root == "" {
		return fmt.Errorf("source archive is empty")
	}
	return nil
}

func archiveName(name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return "", fmt.Errorf("unsafe source archive entry %q", name)
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe source archive entry %q", name)
	}
	return clean, nil
}

func ensureNoSymlinkPath(root, relativePath string) error {
	current := root
	for _, component := range strings.Split(relativePath, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect source archive path: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("source archive entry %q traverses a symlink", relativePath)
		}
	}
	return nil
}
