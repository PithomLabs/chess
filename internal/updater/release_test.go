package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/PithomLabs/chess/internal/system"
)

func TestAssetNameMapping(t *testing.T) {
	cases := map[string]string{
		"amd64":   "stockfish-linux-x86-64-universal.tar.gz",
		"arm64":   "stockfish-linux-arm64-universal.tar.gz",
		"riscv64": "stockfish-linux-riscv64-universal.tar.gz",
	}
	sf := mustDef(t, "stockfish")
	for goarch, want := range cases {
		got, err := sf.AssetName(goarch, system.CPUFeatures{})
		if err != nil || got != want {
			t.Errorf("AssetName(%q) = %q, %v; want %q", goarch, got, err, want)
		}
	}
	if _, err := sf.AssetName("386", system.CPUFeatures{}); err == nil {
		t.Error("386 should be unsupported")
	}
}

func TestAssetFor(t *testing.T) {
	rel := Release{TagName: "sf_19", Assets: []Asset{
		{Name: "stockfish-windows-x86-64.zip"},
		{Name: "stockfish-linux-x86-64-universal.tar.gz", BrowserDownloadURL: "https://example.test/dl"},
	}}
	sf := mustDef(t, "stockfish")
	a, err := rel.AssetForEngine(sf, "amd64", system.CPUFeatures{})
	if err != nil {
		t.Fatal(err)
	}
	if a.BrowserDownloadURL != "https://example.test/dl" {
		t.Errorf("wrong asset: %+v", a)
	}
	if _, err := rel.AssetForEngine(sf, "arm64", system.CPUFeatures{}); err == nil {
		t.Error("missing arm64 asset should be an error")
	}
}

func TestChecksumAsset(t *testing.T) {
	rel := Release{Assets: []Asset{
		{Name: "stockfish-linux-x86-64-universal.tar.gz"},
		{Name: "stockfish-linux-x86-64-universal.tar.gz.sha256", BrowserDownloadURL: "https://example.test/sum"},
	}}
	a, ok := rel.ChecksumAsset("stockfish-linux-x86-64-universal.tar.gz")
	if !ok || a.BrowserDownloadURL != "https://example.test/sum" {
		t.Errorf("checksum asset not found: %+v %v", a, ok)
	}
}

func TestParseChecksum(t *testing.T) {
	valid := "ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12"
	if got, err := ParseChecksum(valid + "  stockfish.tar.gz\n"); err != nil || got != valid {
		t.Errorf("ParseChecksum = %q, %v", got, err)
	}
	for _, bad := range []string{"", "xyz", "ab12"} {
		if _, err := ParseChecksum(bad); err == nil {
			t.Errorf("checksum %q should be rejected", bad)
		}
	}
}

func TestFetchLatestReleaseRejectsPrerelease(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Release{TagName: "sf_20_dev", Prerelease: true})
	}))
	defer ts.Close()
	if _, err := FetchLatestRelease(context.Background(), ts.Client(), ts.URL); err == nil {
		t.Fatal("prerelease must be rejected")
	}
}

func TestFetchLatestReleaseOK(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(Release{TagName: "sf_19"})
	}))
	defer ts.Close()
	rel, err := FetchLatestRelease(context.Background(), ts.Client(), ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	if rel.TagName != "sf_19" {
		t.Errorf("tag = %q", rel.TagName)
	}
}
