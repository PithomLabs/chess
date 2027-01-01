package server

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/corentings/chess/v2"

	"github.com/PithomLabs/chess/internal/system"
	"github.com/PithomLabs/chess/internal/updater"
)

func TestSavedGameRoundTrip(t *testing.T) {
	dirs := testDirs(t)
	want := savedGame{PlayerColor: "b", EngineID: "reckless", Moves: []string{"e2e4", "c7c5", "g1f3"}}
	if err := writeSavedGame(dirs, want); err != nil {
		t.Fatal(err)
	}
	got, found, err := loadSavedGame(dirs)
	if err != nil || !found {
		t.Fatalf("loadSavedGame = %+v, found=%v, err=%v", got, found, err)
	}
	if got.PlayerColor != want.PlayerColor || got.EngineID != want.EngineID || len(got.Moves) != len(want.Moves) {
		t.Fatalf("round trip mismatch: got %+v want %+v", got, want)
	}
	for i := range want.Moves {
		if got.Moves[i] != want.Moves[i] {
			t.Errorf("moves[%d] = %q, want %q", i, got.Moves[i], want.Moves[i])
		}
	}
}

func TestLoadSavedGameMissingCorruptInvalid(t *testing.T) {
	dirs := testDirs(t)
	if _, found, err := loadSavedGame(dirs); found || err != nil {
		t.Fatalf("missing file: found=%v err=%v, want false,nil", found, err)
	}
	path := filepath.Join(dirs.Config, "current-game.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, found, err := loadSavedGame(dirs); found || err == nil {
		t.Fatalf("corrupt file: found=%v err=%v, want false,error", found, err)
	}
	if err := os.WriteFile(path, []byte(`{"playerColor":"x","moves":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, found, err := loadSavedGame(dirs); found || err == nil {
		t.Fatalf("invalid color: found=%v err=%v, want false,error", found, err)
	}
}

func TestRestoreReplaysGame(t *testing.T) {
	g := NewGame(chess.White)
	if err := g.Restore(chess.Black, []string{"e2e4", "c7c5", "g1f3"}); err != nil {
		t.Fatal(err)
	}
	st := g.Status()
	if st.PlayerColor != "b" || st.MoveCount != 3 || st.Turn != "b" {
		t.Errorf("restored status = %+v", st)
	}
	want := []string{"e2e4", "c7c5", "g1f3"}
	if len(st.Moves) != len(want) {
		t.Fatalf("moves = %v, want %v", st.Moves, want)
	}
	for i := range want {
		if st.Moves[i] != want[i] {
			t.Errorf("moves[%d] = %q, want %q", i, st.Moves[i], want[i])
		}
	}
	if err := g.Restore(chess.White, []string{"e2e5"}); err == nil {
		t.Error("illegal saved move must error")
	}
}

func installFakeIntoLayout(t *testing.T, dirs system.Dirs, id, tag string) string {
	t.Helper()
	def, ok := updater.EngineByID(id)
	if !ok {
		t.Fatalf("unknown engine %q", id)
	}
	layout := updater.Layout{Dirs: dirs, EngineID: def.ID, BinaryName: def.BinaryName}
	data, err := os.ReadFile(filepath.Join("..", "engine", "testdata", "fake-stockfish.sh"))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "fake-"+id)
	if err := os.WriteFile(src, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := layout.InstallBinary(src, tag); err != nil {
		t.Fatal(err)
	}
	if err := layout.SetCurrentVersion(tag); err != nil {
		t.Fatal(err)
	}
	return layout.BinaryPath(tag)
}

func TestServerRestoresSavedGameOnStartup(t *testing.T) {
	dirs := testDirs(t)
	bin := installFakeIntoLayout(t, dirs, "stockfish", "sf_test")
	saved := savedGame{PlayerColor: "b", EngineID: "stockfish", Moves: []string{"e2e4", "c7c5"}}
	if err := writeSavedGame(dirs, saved); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Dirs: dirs, BaseCtx: context.Background(), Port: 0, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.cancelSearch()
		s.engine.Close()
		_ = s.listener.Close()
	})
	st := s.game.Status()
	if st.PlayerColor != "b" || st.MoveCount != 2 {
		t.Fatalf("restored game = %+v, want black-to-move after 2 plies", st)
	}
	if len(st.Moves) != 2 || st.Moves[0] != "e2e4" || st.Moves[1] != "c7c5" {
		t.Errorf("restored moves = %v", st.Moves)
	}
	if s.engine.Binary() != bin {
		t.Errorf("active binary = %q, want saved engine %q", s.engine.Binary(), bin)
	}
	if s.status().Engine.ID != "stockfish" {
		t.Errorf("active engine id = %q, want stockfish (saved)", s.status().Engine.ID)
	}
}

func TestServerStartsFreshOnCorruptSavedGame(t *testing.T) {
	dirs := testDirs(t)
	if err := os.WriteFile(filepath.Join(dirs.Config, "current-game.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Dirs: dirs, BaseCtx: context.Background(), Port: 0, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.cancelSearch()
		s.engine.Close()
		_ = s.listener.Close()
	})
	if st := s.game.Status(); st.MoveCount != 0 || len(st.Moves) != 0 {
		t.Errorf("corrupt save should start fresh, got %+v", st)
	}
}

func TestGamePersistedAfterMoves(t *testing.T) {
	s, ts := newEngineBackedServer(t)
	setPicker(t, nil)
	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"w"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	resp, _ = postJSON(t, ts, s, "/api/game/move", `{"from":"e2","to":"e4"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("move status = %d", resp.StatusCode)
	}
	waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 2 })
	deadline := time.Now().Add(5 * time.Second)
	for {
		saved, found, err := loadSavedGame(s.dirs)
		if err == nil && found && len(saved.Moves) == 2 {
			if saved.PlayerColor != "w" || saved.Moves[0] != "e2e4" {
				t.Fatalf("saved game = %+v", saved)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("game not persisted after engine reply (found=%v err=%v)", found, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
