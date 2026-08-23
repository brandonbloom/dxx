package dxx

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractGitHubArchive(t *testing.T) {
	archive := makeArchive(t, []tar.Header{
		{Name: "repo-sha/", Typeflag: tar.TypeDir},
		{Name: "repo-sha/cli.ts", Typeflag: tar.TypeReg, Size: 18, Mode: 0o755},
	}, [][]byte{nil, []byte("console.log('ok')\n")})
	destination := t.TempDir()
	if err := extractGitHubArchive(bytes.NewReader(archive), destination); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(destination, "cli.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "console.log('ok')\n" {
		t.Fatalf("contents = %q", contents)
	}
}

func TestExtractGitHubArchiveRejectsTraversal(t *testing.T) {
	archive := makeArchive(t, []tar.Header{{Name: "repo-sha/../../outside", Typeflag: tar.TypeReg, Size: 1}}, [][]byte{[]byte("x")})
	if err := extractGitHubArchive(bytes.NewReader(archive), t.TempDir()); err == nil {
		t.Fatal("extractGitHubArchive succeeded")
	}
}

func TestExtractGitHubArchivePreservesSymlink(t *testing.T) {
	archive := makeArchive(t, []tar.Header{
		{Name: "repo-sha/", Typeflag: tar.TypeDir},
		{Name: "repo-sha/cli.ts", Typeflag: tar.TypeReg, Size: 18, Mode: 0o755},
		{Name: "repo-sha/tool.ts", Typeflag: tar.TypeSymlink, Linkname: "cli.ts"},
	}, [][]byte{nil, []byte("console.log('ok')\n"), nil})
	destination := t.TempDir()
	if err := extractGitHubArchive(bytes.NewReader(archive), destination); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(filepath.Join(destination, "tool.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if target != "cli.ts" {
		t.Fatalf("symlink target = %q", target)
	}
}

func TestExtractGitHubArchiveDoesNotWriteThroughSymlink(t *testing.T) {
	destination := t.TempDir()
	escapedDirectory := filepath.Join(filepath.Dir(destination), "escaped")
	if err := os.Mkdir(escapedDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	archive := makeArchive(t, []tar.Header{
		{Name: "repo-sha/", Typeflag: tar.TypeDir},
		{Name: "repo-sha/escape", Typeflag: tar.TypeSymlink, Linkname: "../escaped"},
		{Name: "repo-sha/escape/pwned.ts", Typeflag: tar.TypeReg, Size: 2},
	}, [][]byte{nil, nil, []byte("ok")})
	if err := extractGitHubArchive(bytes.NewReader(archive), destination); err == nil {
		t.Fatal("extractGitHubArchive wrote through a symlink")
	}
	if _, err := os.Stat(filepath.Join(escapedDirectory, "pwned.ts")); !os.IsNotExist(err) {
		t.Fatalf("escaped file error = %v", err)
	}
}

func makeArchive(t *testing.T, headers []tar.Header, contents [][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	for index, header := range headers {
		if err := tarWriter.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if len(contents[index]) > 0 {
			if _, err := tarWriter.Write(contents[index]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
