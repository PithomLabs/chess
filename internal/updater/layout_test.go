package updater

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PithomLabs/chess/internal/system"
)

func testLayout(t *testing.T) Layout {
	t.Helper()
	dirs := system.ResolveDirs(t.TempDir())
	if err := system.EnsureDirs(dirs); err != nil {
		t.Fatal(err)
	}
	return Layout{Dirs: dirs}
}

func writeExecutable(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLayoutInstallAndActivate(t *testing.T) {
	l := testLayout(t)
	if _, _, ok := l.Installed(); ok {
		t.Fatal("nothing should be installed yet")
	}
	src := writeExecutable(t, t.TempDir(), "stockfish", "#!/bin/sh\nexit 0\n")
	if _, err := l.InstallBinary(src, "sf_19"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := l.Installed(); ok {
		t.Fatal("binary without an active version must not count as installed")
	}
	if err := l.SetCurrentVersion("sf_19"); err != nil {
		t.Fatal(err)
	}
	bin, tag, ok := l.Installed()
	if !ok || tag != "sf_19" {
		t.Fatalf("Installed() = %q, %q, %v", bin, tag, ok)
	}
	if bin != l.BinaryPath("sf_19") {
		t.Errorf("unexpected binary path %q", bin)
	}
}

func TestLayoutRejectsUnsafeTags(t *testing.T) {
	l := testLayout(t)
	for _, tag := range []string{"", ".", "..", "../evil", "a/b", "a b"} {
		if err := l.SetCurrentVersion(tag); err == nil {
			t.Errorf("tag %q should be rejected", tag)
		}
	}
}
