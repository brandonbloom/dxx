package dxx

import "testing"

func TestParseTarget(t *testing.T) {
	tests := []struct {
		specifier string
		kind      string
		wantErr   bool
	}{
		{"github:crudetc/crude-spec", "github", false},
		{"github:crudetc/crude-spec@main", "github", false},
		{"github:crudetc/crude-spec@", "", true},
		{"github:crudetc/crude-spec@^1", "github", false},
		{"github:crudetc/crude-spec@~1", "github", false},
		{"github:crudetc/crude-spec@1.x", "github", false},
		{"github:crudetc/crude-spec@abcdef0", "github", false},
		{"github:crudetc/../spec", "", true},
		{"jsr:@std/http/file-server", "", true},
		{"https://example.com/tool.ts", "", true},
		{"./tool.ts", "", true},
		{"node:fs", "", true},
	}
	for _, test := range tests {
		t.Run(test.specifier, func(t *testing.T) {
			got, err := ParseTarget(test.specifier)
			if (err != nil) != test.wantErr {
				t.Fatalf("ParseTarget(%q) error = %v, wantErr %v", test.specifier, err, test.wantErr)
			}
			if got.Kind != test.kind {
				t.Fatalf("ParseTarget(%q) kind = %q, want %q", test.specifier, got.Kind, test.kind)
			}
		})
	}
}

func TestValidEntrypoint(t *testing.T) {
	if got, err := validEntrypoint("./cmd/main.ts"); err != nil || got != "cmd/main.ts" {
		t.Fatalf("validEntrypoint = %q, %v", got, err)
	}
	for _, entry := range []string{"", "/tmp/tool.ts", "../tool.ts", "a/../../tool.ts"} {
		if _, err := validEntrypoint(entry); err == nil {
			t.Errorf("validEntrypoint(%q) succeeded", entry)
		}
	}
}
