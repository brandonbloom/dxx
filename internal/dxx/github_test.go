package dxx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitHubResolveUsesDefaultBranch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/repos/acme/tool":
			writer.Write([]byte(`{"default_branch":"main"}`))
		case "/repos/acme/tool/commits/main":
			writer.Write([]byte(`{"sha":"0123456789012345678901234567890123456789"}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client := newGitHubClient("")
	client.apiBase = server.URL
	client.http = server.Client()
	resolution, err := client.resolve(context.Background(), Target{Kind: "github", Specifier: "github:acme/tool", Owner: "acme", Repository: "tool"})
	if err != nil {
		t.Fatal(err)
	}
	if resolution.ResolvedRevision != "0123456789012345678901234567890123456789" {
		t.Fatalf("resolved revision = %q", resolution.ResolvedRevision)
	}
	if resolution.RequestedRevision != "" {
		t.Fatalf("requested revision = %q", resolution.RequestedRevision)
	}
}
