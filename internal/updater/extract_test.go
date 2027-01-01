package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type tarEntry struct {
	name     string
	typeflag byte
	linkname string
	body     string
}

func writeTarGz(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Typeflag: tf, Linkname: e.linkname}
		if tf == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeArchive(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive.tar.gz")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractStockfish(t *testing.T) {
	body := "#!/bin/sh\necho hello\n"
	data := writeTarGz(t,
		tarEntry{name: "stockfish/", typeflag: tar.TypeDir},
		tarEntry{name: "stockfish/README.md", body: "docs"},
		tarEntry{name: "stockfish/stockfish-linux-x86-64-universal", body: body},
	)
	dest := t.TempDir()
	out, err := ExtractTarBinary(writeArchive(t, data), dest, "stockfish")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Errorf("extracted content = %q", got)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("extracted binary is not executable: %v", fi.Mode())
	}
}

func TestExtractStockfishRejectsUnsafeEntries(t *testing.T) {
	cases := map[string][]tarEntry{
		"path traversal":   {{name: "../evil", body: "x"}},
		"nested traversal": {{name: "stockfish/../../evil", body: "x"}},
		"absolute path":    {{name: "/tmp/evil", body: "x"}},
		"symlink":          {{name: "stockfish/link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}},
		"hardlink":         {{name: "stockfish/hard", typeflag: tar.TypeLink, linkname: "stockfish/other"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			dest := t.TempDir()
			if _, err := ExtractTarBinary(writeArchive(t, writeTarGz(t, entries...)), dest, "stockfish"); err == nil {
				t.Fatal("unsafe archive accepted")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil")); err == nil {
				t.Fatal("file escaped the extraction directory")
			}
		})
	}
}

func TestExtractStockfishMissingBinary(t *testing.T) {
	data := writeTarGz(t, tarEntry{name: "stockfish/README.md", body: "docs"})
	if _, err := ExtractTarBinary(writeArchive(t, data), t.TempDir(), "stockfish"); err == nil {
		t.Fatal("archive without a Stockfish binary should fail")
	}
}
