package dxx

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

var commitPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
var shortCommitPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,39}$`)
var semverRangePattern = regexp.MustCompile(`^(?:[~^<>=*]|v?[0-9]+\.(?:x|X|\*)$|v?[0-9]+\.[0-9]+\.(?:x|X|\*)$)`)

// Target identifies a source-backed executable module.
type Target struct {
	Kind       string
	Specifier  string
	Owner      string
	Repository string
	Selector   string
}

// ParseTarget parses one source-backed dxx command target.
func ParseTarget(specifier string) (Target, error) {
	if strings.HasPrefix(specifier, "github:") {
		return parseGitHubTarget(specifier)
	}
	if strings.HasPrefix(specifier, "git+https://") || strings.HasPrefix(specifier, "git+ssh://") {
		return Target{Kind: "git", Specifier: specifier}, nil
	}
	return Target{}, fmt.Errorf("unsupported source-backed module specifier %q", specifier)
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
	if unsupportedSemverSelector(selector) {
		return Target{}, fmt.Errorf("semantic-version selectors are unsupported; use a Git ref or full commit identifier")
	}
	if shortCommitPattern.MatchString(selector) {
		return Target{}, fmt.Errorf("short commit identifiers are unsupported; use a full commit identifier")
	}
	return Target{
		Kind:       "github",
		Specifier:  specifier,
		Owner:      parts[0],
		Repository: parts[1],
		Selector:   selector,
	}, nil
}

func unsupportedSemverSelector(selector string) bool {
	return semverRangePattern.MatchString(selector) || strings.Contains(selector, "||")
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
