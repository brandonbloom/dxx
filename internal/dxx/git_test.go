package dxx

import "testing"

func TestParseGitTarget(t *testing.T) {
	target, err := parseGitTarget("git+ssh://git@example.com/group/tool.git?ref=main")
	if err != nil {
		t.Fatal(err)
	}
	if target.remote != "ssh://git@example.com/group/tool.git" || target.ref != "main" {
		t.Fatalf("target = %#v", target)
	}
	if _, err := parseGitTarget("git+https://user:secret@example.com/tool.git"); err == nil {
		t.Fatal("password-bearing URL accepted")
	}
}
