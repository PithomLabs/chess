package updater

import (
	"path/filepath"
	"testing"

	"github.com/PithomLabs/chess/internal/system"
)

func mustDef(t *testing.T, id string) EngineDef {
	t.Helper()
	def, ok := EngineByID(id)
	if !ok {
		t.Fatalf("engine %q not in catalogue", id)
	}
	return def
}

func TestCatalogueContainsStockfishAndReckless(t *testing.T) {
	sf := mustDef(t, "stockfish")
	if sf.Name != "Stockfish" || sf.BinaryName != "stockfish" || sf.Kind != AssetTarGz {
		t.Errorf("unexpected stockfish def: %+v", sf)
	}
	rec := mustDef(t, "reckless")
	if rec.Name != "Reckless" || rec.BinaryName != "reckless" || rec.Kind != AssetRawBinary {
		t.Errorf("unexpected reckless def: %+v", rec)
	}
	if _, ok := EngineByID("lc0"); ok {
		t.Error("lc0 must not be in the v1 catalogue")
	}
}

func TestEngineAssetSelection(t *testing.T) {
	sf := mustDef(t, "stockfish")
	for goarch, want := range map[string]string{
		"amd64":   "stockfish-linux-x86-64-universal.tar.gz",
		"arm64":   "stockfish-linux-arm64-universal.tar.gz",
		"riscv64": "stockfish-linux-riscv64-universal.tar.gz",
	} {
		got, err := sf.AssetName(goarch, system.CPUFeatures{})
		if err != nil || got != want {
			t.Errorf("stockfish AssetName(%q) = %q, %v; want %q", goarch, got, err, want)
		}
	}
	if _, err := sf.AssetName("386", system.CPUFeatures{}); err == nil {
		t.Error("stockfish 386 should be unsupported")
	}

	rec := mustDef(t, "reckless")
	cases := []struct {
		cpu  system.CPUFeatures
		want string
	}{
		{system.CPUFeatures{AVX512: true, AVX2: true}, "reckless-linux-avx512"},
		{system.CPUFeatures{AVX2: true}, "reckless-linux-avx2"},
		{system.CPUFeatures{}, "reckless-linux-generic"},
	}
	for _, c := range cases {
		got, err := rec.AssetName("amd64", c.cpu)
		if err != nil || got != c.want {
			t.Errorf("reckless AssetName(amd64, %+v) = %q, %v; want %q", c.cpu, got, err, c.want)
		}
	}
	if _, err := rec.AssetName("arm64", system.CPUFeatures{AVX2: true}); err == nil {
		t.Error("reckless arm64 has no official Linux binary and should be unsupported")
	}
}

func TestReleaseAssetForEngine(t *testing.T) {
	rec := mustDef(t, "reckless")
	rel := Release{TagName: "v0.9.0", Assets: []Asset{
		{Name: "reckless-linux-generic"},
		{Name: "reckless-linux-avx2", BrowserDownloadURL: "https://example.test/avx2"},
		{Name: "reckless-linux-avx512", BrowserDownloadURL: "https://example.test/avx512"},
	}}
	a, err := rel.AssetForEngine(rec, "amd64", system.CPUFeatures{AVX2: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.BrowserDownloadURL != "https://example.test/avx2" {
		t.Errorf("wrong asset picked: %+v", a)
	}
	if _, err := rel.AssetForEngine(rec, "arm64", system.CPUFeatures{}); err == nil {
		t.Error("missing arm64 asset should error before any download")
	}
}

func TestLayoutPerEngineIsolation(t *testing.T) {
	dirs := system.ResolveDirs(t.TempDir())
	if err := system.EnsureDirs(dirs); err != nil {
		t.Fatal(err)
	}
	sfLayout := Layout{Dirs: dirs, EngineID: "stockfish", BinaryName: "stockfish"}
	recDef := mustDef(t, "reckless")
	recLayout := Layout{Dirs: dirs, EngineID: recDef.ID, BinaryName: recDef.BinaryName}

	want := filepath.Join(dirs.Engines, "reckless", "v0.9.0", "reckless")
	if got := recLayout.BinaryPath("v0.9.0"); got != want {
		t.Errorf("reckless BinaryPath = %q, want %q", got, want)
	}
	src := writeExecutable(t, t.TempDir(), "reckless", "#!/bin/sh\nexit 0\n")
	if _, err := recLayout.InstallBinary(src, "v0.9.0"); err != nil {
		t.Fatal(err)
	}
	if err := recLayout.SetCurrentVersion("v0.9.0"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := recLayout.Installed(); !ok {
		t.Fatal("reckless should report installed")
	}
	if _, _, ok := sfLayout.Installed(); ok {
		t.Error("installing reckless must not mark stockfish installed")
	}
	// The zero-value layout keeps the historical stockfish paths.
	defLayout := Layout{Dirs: dirs}
	if got := defLayout.BinaryPath("sf_19"); got != filepath.Join(dirs.Engines, "stockfish", "sf_19", "stockfish") {
		t.Errorf("default layout BinaryPath = %q", got)
	}
}
