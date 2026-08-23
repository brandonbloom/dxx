package dxx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

const sourceLayoutVersion = 1

// Resolution records how a source-backed target became a cache entry.
type Resolution struct {
	CanonicalSpecifier string    `json:"canonicalSpecifier"`
	RequestedRevision  string    `json:"requestedRevision,omitempty"`
	ResolvedRevision   string    `json:"resolvedRevision"`
	Adapter            string    `json:"adapter"`
	RetrievedAt        time.Time `json:"retrievedAt"`
	SourceLayout       int       `json:"sourceLayoutVersion"`
}

type cache struct {
	root string
}

func newCache(root string) (*cache, error) {
	var err error
	root, err = cacheDirectory(root)
	if err != nil {
		return nil, err
	}
	for _, directory := range []string{root, filepath.Join(root, "entries"), filepath.Join(root, "locks"), filepath.Join(root, "tmp")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, fmt.Errorf("create cache directory: %w", err)
		}
	}
	return &cache{root: root}, nil
}

func cacheDirectory(root string) (string, error) {
	if root != "" {
		return root, nil
	}
	userCache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find user cache directory: %w", err)
	}
	return filepath.Join(userCache, "dxx"), nil
}

func cleanCache(root string, dryRun bool, output io.Writer) error {
	root, err := cacheDirectory(root)
	if err != nil {
		return err
	}
	if dryRun {
		_, err := fmt.Fprintf(output, "would remove dxx source cache %s\n", root)
		return err
	}
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect source cache: %w", err)
	}
	if !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("source cache %q is not a directory", root)
	}
	if err := os.RemoveAll(root); err != nil {
		return fmt.Errorf("remove source cache: %w", err)
	}
	return nil
}

func (c *cache) entryDir(canonical, revision string) string {
	identity := hashString(canonical)
	return filepath.Join(c.root, "entries", identity, revision)
}

func (c *cache) sourceRoot(canonical, revision string) string {
	return filepath.Join(c.entryDir(canonical, revision), "source")
}

func (c *cache) complete(canonical, revision string) bool {
	entry := c.entryDir(canonical, revision)
	if _, err := os.Stat(filepath.Join(entry, "complete")); err != nil {
		return false
	}
	if info, err := os.Stat(filepath.Join(entry, "source")); err != nil || !info.IsDir() {
		return false
	}
	return true
}

func (c *cache) withLock(canonical, revision string, fn func() error) error {
	lockPath := filepath.Join(c.root, "locks", hashString(canonical+"\x00"+revision)+".lock")
	lock := flock.New(lockPath)
	if err := lock.Lock(); err != nil {
		return fmt.Errorf("lock cache entry: %w", err)
	}
	defer lock.Close()
	return fn()
}

func (c *cache) install(canonical string, resolution Resolution, replace bool, confirm func() error, populate func(string) error) (string, bool, error) {
	if !replace && c.complete(canonical, resolution.ResolvedRevision) {
		return c.sourceRoot(canonical, resolution.ResolvedRevision), false, nil
	}
	created := false
	err := c.withLock(canonical, resolution.ResolvedRevision, func() error {
		exists := c.complete(canonical, resolution.ResolvedRevision)
		if exists && !replace {
			return nil
		}
		if !exists && confirm != nil {
			if err := confirm(); err != nil {
				return err
			}
		}
		temporary, err := os.MkdirTemp(filepath.Join(c.root, "tmp"), "entry-")
		if err != nil {
			return fmt.Errorf("create temporary cache entry: %w", err)
		}
		defer os.RemoveAll(temporary)
		source := filepath.Join(temporary, "source")
		if err := populate(source); err != nil {
			return err
		}
		if info, err := os.Stat(source); err != nil || !info.IsDir() {
			return errors.New("source adapter did not create a source root")
		}
		resolution.RetrievedAt = time.Now().UTC()
		resolution.SourceLayout = sourceLayoutVersion
		encoded, err := json.MarshalIndent(resolution, "", "  ")
		if err != nil {
			return fmt.Errorf("encode cache resolution: %w", err)
		}
		if err := os.WriteFile(filepath.Join(temporary, "resolution.json"), append(encoded, '\n'), 0o600); err != nil {
			return fmt.Errorf("write cache resolution: %w", err)
		}
		if err := os.WriteFile(filepath.Join(temporary, "complete"), nil, 0o600); err != nil {
			return fmt.Errorf("mark cache entry complete: %w", err)
		}
		final := c.entryDir(canonical, resolution.ResolvedRevision)
		if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
			return fmt.Errorf("create cache entry parent: %w", err)
		}
		if !exists {
			created = true
			if err := os.Rename(temporary, final); err != nil {
				if c.complete(canonical, resolution.ResolvedRevision) {
					return nil
				}
				return fmt.Errorf("install cache entry: %w", err)
			}
			return nil
		}
		backup := final + ".replaced"
		if err := os.RemoveAll(backup); err != nil {
			return fmt.Errorf("prepare cache replacement: %w", err)
		}
		if err := os.Rename(final, backup); err != nil {
			return fmt.Errorf("prepare cache replacement: %w", err)
		}
		if err := os.Rename(temporary, final); err != nil {
			if restoreErr := os.Rename(backup, final); restoreErr != nil {
				return fmt.Errorf("install replacement cache entry: %w (restore failed: %v)", err, restoreErr)
			}
			return fmt.Errorf("install replacement cache entry: %w", err)
		}
		if err := os.RemoveAll(backup); err != nil {
			return fmt.Errorf("remove replaced cache entry: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", false, err
	}
	if !c.complete(canonical, resolution.ResolvedRevision) {
		return "", false, errors.New("cache entry is incomplete after installation")
	}
	return c.sourceRoot(canonical, resolution.ResolvedRevision), created, nil
}

func hashString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
