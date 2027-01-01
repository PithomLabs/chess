package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PithomLabs/chess/internal/system"
)

const fakeRecklessScript = "#!/bin/sh\n" +
	"echo 'id name Reckless 0.9.0 (test)'\n" +
	"while IFS= read -r line; do\n" +
	"  case \"$line\" in\n" +
	"    uci) echo uciok ;;\n" +
	"    isready) echo readyok ;;\n" +
	"    quit) exit 0 ;;\n" +
	"  esac\n" +
	"done\n"

func newRecklessServer(t *testing.T, raw []byte, digest string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var ts *httptest.Server
	mux.HandleFunc("/release", func(w http.ResponseWriter, _ *http.Request) {
		rel := Release{
			TagName: "v0.9.0",
			Assets: []Asset{
				{Name: "reckless-linux-generic", BrowserDownloadURL: ts.URL + "/download", Size: int64(len(raw)), Digest: digest},
				{Name: "reckless-linux-avx2", BrowserDownloadURL: ts.URL + "/download", Size: int64(len(raw)), Digest: digest},
				{Name: "reckless-linux-avx512", BrowserDownloadURL: ts.URL + "/download", Size: int64(len(raw)), Digest: digest},
			},
		}
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(raw)
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func newRecklessUpdater(t *testing.T, ts *httptest.Server) (*Updater, Layout) {
	t.Helper()
	def := mustDef(t, "reckless")
	dirs := system.ResolveDirs(t.TempDir())
	if err := system.EnsureDirs(dirs); err != nil {
		t.Fatal(err)
	}
	layout := Layout{Dirs: dirs, EngineID: def.ID, BinaryName: def.BinaryName}
	u := New(def, layout, ts.Client())
	u.SetReleaseURL(ts.URL + "/release")
	u.SetArch("amd64")
	u.SetCPUFeatures(system.CPUFeatures{AVX2: true})
	return u, layout
}

func TestUpdateInstallsRawRecklessBinary(t *testing.T) {
	raw := []byte(fakeRecklessScript)
	sum := sha256.Sum256(raw)
	ts := newRecklessServer(t, raw, "sha256:"+hex.EncodeToString(sum[:]))
	u, layout := newRecklessUpdater(t, ts)

	var gotID, gotTag string
	u.SetOnInstalled(func(id, tag string) { gotID, gotTag = id, tag })

	st := runUpdate(t, u)
	if st.Stage != "done" {
		t.Fatalf("update failed: %+v", st)
	}
	if gotID != "reckless" || gotTag != "v0.9.0" {
		t.Errorf("onInstalled = (%q, %q), want (reckless, v0.9.0)", gotID, gotTag)
	}
	bin, tag, ok := layout.Installed()
	if !ok || tag != "v0.9.0" {
		t.Fatalf("Installed() = %q, %q, %v", bin, tag, ok)
	}
	if strings.HasSuffix(bin, "stockfish") {
		t.Errorf("reckless binary path should end with reckless: %q", bin)
	}
	if _, err := ValidateUCI(context.Background(), bin, "Reckless"); err != nil {
		t.Fatalf("installed reckless should validate: %v", err)
	}
}

func TestUpdateRejectsRecklessDigestMismatch(t *testing.T) {
	raw := []byte(fakeRecklessScript)
	ts := newRecklessServer(t, raw, "sha256:"+strings.Repeat("0", 64))
	u, layout := newRecklessUpdater(t, ts)

	st := runUpdate(t, u)
	if st.Stage != "error" {
		t.Fatalf("expected failure, got %+v", st)
	}
	if _, _, ok := layout.Installed(); ok {
		t.Fatal("digest mismatch must not install anything")
	}
}

func TestValidateRejectsWrongEngineName(t *testing.T) {
	dir := t.TempDir()
	bin := writeExecutable(t, dir, "reckless", fakeStockfishScript)
	if _, err := ValidateUCI(context.Background(), bin, "Reckless"); err == nil {
		t.Fatal("a Stockfish-named binary must not validate as Reckless")
	}
}
