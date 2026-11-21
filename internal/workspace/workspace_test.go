package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, p, body string) {
	t.Helper()
	if e := os.WriteFile(p, []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
}
func TestPrepareExcludesSecretsSymlinksAndTracksChanges(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	dest := filepath.Join(root, "session")
	if e := os.Mkdir(src, 0700); e != nil {
		t.Fatal(e)
	}
	for _, d := range []string{".git", ".claude", "node_modules"} {
		if e := os.Mkdir(filepath.Join(src, d), 0700); e != nil {
			t.Fatal(e)
		}
	}
	put(t, filepath.Join(src, "main.go"), "package main\n")
	put(t, filepath.Join(src, ".env"), "PASSWORD=private")
	put(t, filepath.Join(src, ".mcp.json"), "{\"token\":\"secret\"}")
	put(t, filepath.Join(src, ".git", "config"), "secretremote")
	put(t, filepath.Join(src, ".claude", "settings.local.json"), "private")
	put(t, filepath.Join(src, "node_modules", "secret.txt"), "private")
	if e := os.Symlink(filepath.Join(root, "some-outside-file"), filepath.Join(src, "escaped")); e != nil {
		t.Fatal(e)
	}
	m, e := Prepare(src, dest)
	if e != nil {
		t.Fatal(e)
	}
	if len(m.Files) != 1 || len(m.Skipped) < 4 {
		t.Fatalf("expected one file and skips: %+v", m)
	}
	for _, name := range []string{".env", ".mcp.json", ".git/config", "escaped", ".claude/settings.local.json"} {
		if _, e := os.Lstat(filepath.Join(dest, "project", name)); !os.IsNotExist(e) {
			t.Errorf("secret copied: %s", name)
		}
	}
	if _, _, e := ValidateBundle(dest); e != nil {
		t.Fatal(e)
	}
	put(t, filepath.Join(dest, "project", "main.go"), "package changed\n")
	put(t, filepath.Join(dest, "project", "new.go"), "package new\n")
	changes, e := Changes(dest)
	if e != nil {
		t.Fatal(e)
	}
	if len(changes) != 2 || changes[0].Kind != "modified" || changes[1].Kind != "added" {
		t.Fatalf("unexpected changes: %+v", changes)
	}
	if len(m.Warning) < 20 {
		t.Fatal("missing privacy warning")
	}
}
func TestRejectBroadAndNested(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	os.Mkdir(src, 0700)
	if _, e := Prepare(src, filepath.Join(src, "inside")); e == nil {
		t.Fatal("nested destination allowed")
	}
	if _, e := Prepare("/", filepath.Join(root, "all")); e == nil {
		t.Fatal("root allowed")
	}
	if _, e := Prepare(src, src); e == nil {
		t.Fatal("identical allowed")
	}
}
func TestFailedPrepareDoesNotLeaveBundle(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	os.Mkdir(src, 0700)
	// Excessive size (sparse) should be skipped, not copied.
	f, e := os.Create(filepath.Join(src, "huge.bin"))
	if e != nil {
		t.Fatal(e)
	}
	if e := f.Truncate(maxFileSize + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	dest := filepath.Join(root, "output")
	m, e := Prepare(src, dest)
	if e != nil {
		t.Fatal(e)
	}
	if len(m.Files) != 0 || !strings.Contains(strings.Join(m.Skipped, " "), "large") {
		t.Fatal("large file copied")
	}
}
func TestInvalidBundleSymlink(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	os.Mkdir(src, 0700)
	dest := filepath.Join(root, "dest")
	if _, e := Prepare(src, dest); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(dest, "private-home")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(src, filepath.Join(dest, "private-home")); e != nil {
		t.Fatal(e)
	}
	if _, _, e := ValidateBundle(dest); e == nil {
		t.Fatal("symlink accepted")
	}
}
