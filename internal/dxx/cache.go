package dxx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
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
	if root == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("find user cache directory: %w", err)
		}
		root = filepath.Join(userCache, "dxx")
	}
	for _, directory := range []string{root, filepath.Join(root, "entries"), filepath.Join(root, "locks"), filepath.Join(root, "tmp")} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, fmt.Errorf("create cache directory: %w", err)
		}
	}
	return &cache{root: root}, nil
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
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open cache lock: %w", err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock cache entry: %w", err)
	}
	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	return fn()
}

func (c *cache) install(canonical string, resolution Resolution, populate func(string) error) (string, error) {
	if c.complete(canonical, resolution.ResolvedRevision) {
		return c.sourceRoot(canonical, resolution.ResolvedRevision), nil
	}
	err := c.withLock(canonical, resolution.ResolvedRevision, func() error {
		if c.complete(canonical, resolution.ResolvedRevision) {
			return nil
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
		if err := os.Rename(temporary, final); err != nil {
			if c.complete(canonical, resolution.ResolvedRevision) {
				return nil
			}
			return fmt.Errorf("install cache entry: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if !c.complete(canonical, resolution.ResolvedRevision) {
		return "", errors.New("cache entry is incomplete after installation")
	}
	return c.sourceRoot(canonical, resolution.ResolvedRevision), nil
}

func hashString(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func sortedEnv(environment []string) []string {
	result := append([]string(nil), environment...)
	sort.Strings(result)
	return result
}
