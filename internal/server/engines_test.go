package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corentings/chess/v2"
)

// installFakeEngine installs a fake UCI binary as the given engine's
// active version and returns its installed path.
func installFakeEngine(t *testing.T, s *Server, id, tag string) string {
	t.Helper()
	slot, ok := s.slots[id]
	if !ok {
		t.Fatalf("no slot for engine %q", id)
	}
	srcRel := filepath.Join("..", "engine", "testdata", "fake-stockfish.sh")
	if id == "reckless" {
		srcRel = filepath.Join("testdata", "fake-reckless.sh")
	}
	data, err := os.ReadFile(srcRel)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), id+"-"+tag)
	if err := os.WriteFile(src, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := slot.layout.InstallBinary(src, tag); err != nil {
		t.Fatal(err)
	}
	if err := slot.layout.SetCurrentVersion(tag); err != nil {
		t.Fatal(err)
	}
	return slot.layout.BinaryPath(tag)
}

func TestSelectAppliesAtNextNewGame(t *testing.T) {
	s := newTestServer(t)
	installFakeEngine(t, s, "stockfish", "sf_test")
	installFakeEngine(t, s, "reckless", "v9_test")
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, _ := postJSON(t, ts, s, "/api/engine/select", `{"engineId":"reckless"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("select status = %d", resp.StatusCode)
	}
	st := fetchStatus(t, ts)
	if st.Engine.SelectedID != "reckless" {
		t.Errorf("SelectedID = %q, want reckless", st.Engine.SelectedID)
	}
	if st.Engine.ID == "reckless" {
		t.Error("selection must not switch the active engine mid-game")
	}
	data, err := os.ReadFile(filepath.Join(s.dirs.Config, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "reckless") {
		t.Errorf("selection not persisted: %s", data)
	}

	resp, _ = postJSON(t, ts, s, "/api/game/new", `{"playerColor":"b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	st = waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 1 })
	if st.Engine.ID != "reckless" {
		t.Errorf("active engine after new game = %q, want reckless", st.Engine.ID)
	}
	if !strings.Contains(st.Engine.Name, "Reckless") {
		t.Errorf("engine name = %q, want Reckless", st.Engine.Name)
	}
}

func TestSelectUnknownEngineRejected(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp, _ := postJSON(t, ts, s, "/api/engine/select", `{"engineId":"lc0"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("select unknown status = %d, want 400", resp.StatusCode)
	}
}

func TestNewGameFallsBackWhenSelectedNotInstalled(t *testing.T) {
	s := newTestServer(t)
	installFakeEngine(t, s, "stockfish", "sf_test")
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, _ := postJSON(t, ts, s, "/api/engine/select", `{"engineId":"reckless"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("select status = %d", resp.StatusCode)
	}
	resp, _ = postJSON(t, ts, s, "/api/game/new", `{"playerColor":"b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 1 })
	if st.Engine.ID != "stockfish" {
		t.Errorf("fallback active engine = %q, want stockfish", st.Engine.ID)
	}
	if st.Engine.SelectedID != "reckless" {
		t.Errorf("SelectedID = %q, want reckless preserved", st.Engine.SelectedID)
	}
}

func TestActiveEngineUpdateDefersRestartUntilNewGame(t *testing.T) {
	s := newTestServer(t)
	v1 := installFakeEngine(t, s, "stockfish", "sf_v1")
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"w"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	st := fetchStatus(t, ts)
	if st.Engine.ID != "stockfish" || s.engine.Binary() != v1 {
		t.Fatalf("setup: active = %q binary = %q, want stockfish/v1", st.Engine.ID, s.engine.Binary())
	}

	v2 := installFakeEngine(t, s, "stockfish", "sf_v2")
	s.onEngineInstalled("stockfish", "sf_v2")
	st = fetchStatus(t, ts)
	if !st.Engine.PendingRestart {
		t.Error("update of the active engine should be pending")
	}
	if s.engine.Binary() != v1 {
		t.Errorf("running engine swapped mid-game: binary = %q, want v1 %q", s.engine.Binary(), v1)
	}

	resp, _ = postJSON(t, ts, s, "/api/game/new", `{"playerColor":"w"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second new game status = %d", resp.StatusCode)
	}
	st = fetchStatus(t, ts)
	if st.Engine.PendingRestart {
		t.Error("pending restart should clear at new game")
	}
	if s.engine.Binary() != v2 {
		t.Errorf("binary after new game = %q, want v2 %q", s.engine.Binary(), v2)
	}
}

func TestResultTextUsesOpponentName(t *testing.T) {
	g := NewGame(chess.White)
	g.SetOpponentName("Reckless")
	play := func(from, to string) {
		t.Helper()
		if err := g.HumanMove(from, to, ""); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(uci string) {
		t.Helper()
		_, gen, seq, ok := g.BeginEngineSearch()
		if !ok {
			t.Fatal("engine should move")
		}
		if err := g.EndEngineSearch(gen, seq, uci); err != nil {
			t.Fatal(err)
		}
	}
	play("f2", "f3")
	reply("e7e5")
	play("g2", "g4")
	reply("d8h4")
	st := g.Status()
	if !strings.Contains(st.ResultText, "Reckless wins") {
		t.Errorf("result text = %q, want Reckless wins", st.ResultText)
	}
}
