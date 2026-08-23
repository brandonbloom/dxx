package dxx

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type githubClient struct {
	apiBase string
	http    *http.Client
	token   string
}

type githubRepository struct {
	DefaultBranch string `json:"default_branch"`
}

type githubCommit struct {
	SHA string `json:"sha"`
}

type githubHTTPError struct {
	operation string
	status    int
}

func (err *githubHTTPError) Error() string {
	return fmt.Sprintf("%s: GitHub returned HTTP %d", err.operation, err.status)
}

func newGitHubClient(token string) *githubClient {
	return &githubClient{
		apiBase: "https://api.github.com",
		http: &http.Client{
			CheckRedirect: githubRedirectPolicy,
		},
		token: token,
	}
}

func (client *githubClient) resolve(ctx context.Context, target Target) (Resolution, error) {
	var selector = target.Selector
	if selector == "" {
		var repository githubRepository
		if err := client.getJSON(ctx, "/repos/"+target.Owner+"/"+target.Repository, &repository); err != nil {
			return Resolution{}, err
		}
		if repository.DefaultBranch == "" {
			return Resolution{}, fmt.Errorf("GitHub repository %s/%s has no default branch", target.Owner, target.Repository)
		}
		selector = repository.DefaultBranch
	}
	resolved := selector
	if !commitPattern.MatchString(selector) {
		var commit githubCommit
		if err := client.getJSON(ctx, "/repos/"+target.Owner+"/"+target.Repository+"/commits/"+url.PathEscape(selector), &commit); err != nil {
			return Resolution{}, err
		}
		resolved = commit.SHA
	}
	if !commitPattern.MatchString(resolved) {
		return Resolution{}, fmt.Errorf("GitHub returned invalid commit identifier for %s", target.Specifier)
	}
	return Resolution{
		CanonicalSpecifier: "github:" + strings.ToLower(target.Owner) + "/" + strings.ToLower(target.Repository),
		RequestedRevision:  target.Selector,
		ResolvedRevision:   strings.ToLower(resolved),
		Adapter:            "github",
	}, nil
}

func (client *githubClient) populate(ctx context.Context, target Target, revision, destination string) error {
	requestURL := client.apiBase + "/repos/" + target.Owner + "/" + target.Repository + "/tarball/" + revision
	request, err := client.newRequest(ctx, http.MethodGet, requestURL)
	if err != nil {
		return err
	}
	response, err := client.http.Do(request)
	if err != nil {
		return fmt.Errorf("download GitHub source archive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return &githubHTTPError{operation: "download GitHub source archive", status: response.StatusCode}
	}
	if err := extractGitHubArchive(response.Body, destination); err != nil {
		return fmt.Errorf("extract GitHub source archive: %w", err)
	}
	return nil
}

func (client *githubClient) getJSON(ctx context.Context, endpoint string, destination any) error {
	request, err := client.newRequest(ctx, http.MethodGet, client.apiBase+endpoint)
	if err != nil {
		return err
	}
	response, err := client.http.Do(request)
	if err != nil {
		return fmt.Errorf("request GitHub API: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return &githubHTTPError{operation: "request GitHub API", status: response.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(destination); err != nil {
		return fmt.Errorf("decode GitHub API response: %w", err)
	}
	return nil
}

func (client *githubClient) newRequest(ctx context.Context, method, requestURL string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, requestURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create GitHub request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "dxx")
	if client.token != "" {
		request.Header.Set("Authorization", "Bearer "+client.token)
	}
	return request, nil
}

func githubRedirectPolicy(request *http.Request, via []*http.Request) error {
	if request.URL.Scheme != "https" || !isGitHubArchiveHost(request.URL.Hostname()) {
		return fmt.Errorf("refuse unsafe GitHub archive redirect to %q", request.URL.Redacted())
	}
	if len(via) > 0 && request.URL.Hostname() != via[0].URL.Hostname() {
		request.Header.Del("Authorization")
	}
	return nil
}

func isGitHubArchiveHost(host string) bool {
	host = strings.ToLower(host)
	return host == "github.com" || host == "codeload.github.com" || strings.HasSuffix(host, ".github.com")
}
