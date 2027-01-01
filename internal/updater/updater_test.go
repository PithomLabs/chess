package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const fakeStockfishScript = "#!/bin/sh\n" +
	"echo 'id name Stockfish 99 (test)'\n" +
	"while IFS= read -r line; do\n" +
	"  case \"$line\" in\n" +
	"    uci) echo uciok ;;\n" +
	"    isready) echo readyok ;;\n" +
	"    quit) exit 0 ;;\n" +
	"  esac\n" +
	"done\n"

type releaseFixture struct {
	tag        string
	archive    []byte
	checksum   string
	prerelease bool
}

func newReleaseServer(t *testing.T, fx *releaseFixture) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var ts *httptest.Server
	mux.HandleFunc("/release", func(w http.ResponseWriter, _ *http.Request) {
		rel := Release{TagName: fx.tag, Prerelease: fx.prerelease}
		rel.Assets = append(rel.Assets,
			Asset{Name: "stockfish-linux-x86-64-universal.tar.gz", BrowserDownloadURL: ts.URL + "/download", Size: int64(len(fx.archive))},
		)
		if fx.checksum != "" {
			rel.Assets = append(rel.Assets,
				Asset{Name: "stockfish-linux-x86-64-universal.tar.gz.sha256", BrowserDownloadURL: ts.URL + "/sha256"},
			)
		}
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(fx.archive)
	})
	mux.HandleFunc("/sha256", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, fx.checksum)
	})
	ts = httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func runUpdate(t *testing.T, u *Updater) Status {
	t.Helper()
	if !u.Start(context.Background()) {
		t.Fatal("update already running")
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		st := u.Status()
		if !st.Running && (st.Stage == "done" || st.Stage == "error") {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("update did not finish: %+v", u.Status())
	return Status{}
}

func newTestUpdater(t *testing.T, l Layout, ts *httptest.Server) *Updater {
	t.Helper()
	u := New(mustDef(t, "stockfish"), l, ts.Client())
	u.SetReleaseURL(ts.URL + "/release")
	u.SetArch("amd64")
	return u
}

func TestUpdateInstallsValidatedEngine(t *testing.T) {
	l := testLayout(t)
	archive := writeTarGz(t, tarEntry{name: "stockfish/stockfish-x86", body: fakeStockfishScript})
	sum := sha256.Sum256(archive)
	ts := newReleaseServer(t, &releaseFixture{tag: "sf_test", archive: archive, checksum: hex.EncodeToString(sum[:])})

	u := newTestUpdater(t, l, ts)
	var installedID, installedTag string
	u.SetOnInstalled(func(id, tag string) { installedID, installedTag = id, tag })

	st := runUpdate(t, u)
	if st.Stage != "done" {
		t.Fatalf("update failed: %+v", st)
	}
	if installedID != "stockfish" {
		t.Errorf("installed callback id = %q", installedID)
	}
	if installedTag != "sf_test" {
		t.Errorf("installed callback tag = %q", installedTag)
	}
	bin, tag, ok := l.Installed()
	if !ok || tag != "sf_test" {
		t.Fatalf("Installed() = %q, %q, %v", bin, tag, ok)
	}
	if _, err := ValidateUCI(context.Background(), bin, "Stockfish"); err != nil {
		t.Fatalf("installed engine should validate: %v", err)
	}
}

func TestUpdateChecksumMismatchLeavesNothingInstalled(t *testing.T) {
	l := testLayout(t)
	archive := writeTarGz(t, tarEntry{name: "stockfish/stockfish-x86", body: fakeStockfishScript})
	ts := newReleaseServer(t, &releaseFixture{tag: "sf_test", archive: archive, checksum: strings.Repeat("0", 64)})

	st := runUpdate(t, newTestUpdater(t, l, ts))
	if st.Stage != "error" {
		t.Fatalf("expected failure, got %+v", st)
	}
	if _, _, ok := l.Installed(); ok {
		t.Fatal("checksum mismatch must not install anything")
	}
}

func TestFailedUpdatePreservesWorkingInstallation(t *testing.T) {
	l := testLayout(t)
	good := writeTarGz(t, tarEntry{name: "stockfish/stockfish-x86", body: fakeStockfishScript})
	tsGood := newReleaseServer(t, &releaseFixture{tag: "sf_good", archive: good})
	if st := runUpdate(t, newTestUpdater(t, l, tsGood)); st.Stage != "done" {
		t.Fatalf("initial install failed: %+v", st)
	}

	brokenScript := "#!/bin/sh\nexit 1\n"
	broken := writeTarGz(t, tarEntry{name: "stockfish/stockfish-x86", body: brokenScript})
	tsBroken := newReleaseServer(t, &releaseFixture{tag: "sf_broken", archive: broken})
	st := runUpdate(t, newTestUpdater(t, l, tsBroken))
	if st.Stage != "error" {
		t.Fatalf("broken update should fail, got %+v", st)
	}

	bin, tag, ok := l.Installed()
	if !ok || tag != "sf_good" {
		t.Fatalf("previous installation lost: %q, %q, %v", bin, tag, ok)
	}
	if _, err := ValidateUCI(context.Background(), bin, "Stockfish"); err != nil {
		t.Fatalf("previous engine no longer works: %v", err)
	}
}

func TestUpdateUsesCacheWhenOffline(t *testing.T) {
	l := testLayout(t)
	archive := writeTarGz(t, tarEntry{name: "stockfish/stockfish-x86", body: fakeStockfishScript})
	ts := newReleaseServer(t, &releaseFixture{tag: "sf_cached", archive: archive})
	if st := runUpdate(t, newTestUpdater(t, l, ts)); st.Stage != "done" {
		t.Fatalf("initial install failed: %+v", st)
	}

	u := New(mustDef(t, "stockfish"), l, &http.Client{})
	u.SetReleaseURL("http://127.0.0.1:1/release") // unreachable
	u.SetArch("amd64")
	st := runUpdate(t, u)
	if st.Stage != "done" {
		t.Fatalf("offline update should fall back to the cached release, got %+v", st)
	}
}

func TestUpdateRejectsPrerelease(t *testing.T) {
	l := testLayout(t)
	archive := writeTarGz(t, tarEntry{name: "stockfish/stockfish-x86", body: fakeStockfishScript})
	ts := newReleaseServer(t, &releaseFixture{tag: "sf_dev", archive: archive, prerelease: true})
	st := runUpdate(t, newTestUpdater(t, l, ts))
	if st.Stage != "error" {
		t.Fatalf("prerelease must be rejected, got %+v", st)
	}
	if _, _, ok := l.Installed(); ok {
		t.Fatal("prerelease must not be installed")
	}
}
