package dxx

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var commitPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// Target identifies the source system that supplies an executable module.
type Target struct {
	Kind       string
	Specifier  string
	Owner      string
	Repository string
	Selector   string
}

// ParseTarget classifies one dxx command target.
func ParseTarget(specifier string) (Target, error) {
	if strings.HasPrefix(specifier, "github:") {
		return parseGitHubTarget(specifier)
	}
	if strings.HasPrefix(specifier, "git+https://") || strings.HasPrefix(specifier, "git+ssh://") {
		return Target{Kind: "git", Specifier: specifier}, nil
	}
	if strings.HasPrefix(specifier, "npm:") || strings.HasPrefix(specifier, "jsr:") {
		return Target{Kind: "package", Specifier: specifier}, nil
	}
	if strings.HasPrefix(specifier, "blob:") || strings.HasPrefix(specifier, "node:") {
		return Target{}, fmt.Errorf("%q is not an executable dxx module specifier", specifier)
	}
	if strings.HasPrefix(specifier, "file:") || strings.HasPrefix(specifier, "http:") || strings.HasPrefix(specifier, "https:") || strings.HasPrefix(specifier, "data:") || isLocalPath(specifier) {
		return Target{Kind: "script", Specifier: specifier}, nil
	}
	return Target{}, fmt.Errorf("unsupported module specifier %q", specifier)
}

func parseGitHubTarget(specifier string) (Target, error) {
	body := strings.TrimPrefix(specifier, "github:")
	name, selector, hasSelector := strings.Cut(body, "@")
	parts := strings.Split(name, "/")
	if len(parts) != 2 || !validGitHubName(parts[0]) || !validGitHubName(parts[1]) {
		return Target{}, fmt.Errorf("invalid GitHub module specifier %q", specifier)
	}
	if hasSelector && selector == "" {
		return Target{}, fmt.Errorf("GitHub module specifier %q has an empty revision selector", specifier)
	}
	return Target{
		Kind:       "github",
		Specifier:  specifier,
		Owner:      parts[0],
		Repository: parts[1],
		Selector:   selector,
	}, nil
}

func validGitHubName(value string) bool {
	if value == "" || strings.ContainsAny(value, "?#:\\") || strings.Contains(value, "..") {
		return false
	}
	for _, r := range value {
		if !(r == '-' || r == '_' || r == '.' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9')) {
			return false
		}
	}
	return true
}

func isLocalPath(specifier string) bool {
	return strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../") || strings.HasPrefix(specifier, "/") || !strings.Contains(specifier, ":")
}

func validEntrypoint(entry string) (string, error) {
	if entry == "" {
		return "", fmt.Errorf("entrypoint is empty")
	}
	entry = strings.ReplaceAll(entry, "\\", "/")
	if strings.HasPrefix(entry, "/") {
		return "", fmt.Errorf("entrypoint %q must be relative", entry)
	}
	clean := path.Clean(entry)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("entrypoint %q escapes the source root", entry)
	}
	return clean, nil
}
