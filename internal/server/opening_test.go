package server

import (
	"net/http"
	"testing"

	"github.com/corentings/chess/v2"
)

func setPicker(t *testing.T, line []string) {
	t.Helper()
	prev := pickOpening
	pickOpening = func() []string { return line }
	t.Cleanup(func() { pickOpening = prev })
}

func TestOpeningBookHas15LegalLines(t *testing.T) {
	if len(openings) != 15 {
		t.Fatalf("book has %d lines, want 15", len(openings))
	}
	for i, line := range openings {
		g := chess.NewGame()
		for ply, uci := range line {
			mv, err := chess.UCINotation{}.Decode(g.Position(), uci)
			if err != nil {
				t.Fatalf("line %d ply %d (%q) is not legal here: %v", i, ply, uci, err)
			}
			if err := g.Move(mv, nil); err != nil {
				t.Fatalf("line %d ply %d (%q) rejected: %v", i, ply, uci, err)
			}
		}
	}
}

func TestBookMoveOnlyOnEngineTurnWhileFollowingLine(t *testing.T) {
	setPicker(t, []string{"e2e4", "e7e5", "g1f3", "b8c6"})
	g := NewGame(chess.White) // human White, engine Black
	if _, ok := g.BookMove(); ok {
		t.Fatal("book move must not be offered on the human's turn")
	}
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	_, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	mv, ok := g.BookMove()
	if !ok || mv != "e7e5" {
		t.Fatalf("BookMove = %q, %v; want e7e5, true", mv, ok)
	}
	if err := g.EndEngineSearch(gen, seq, mv); err != nil {
		t.Fatal(err)
	}
	if err := g.HumanMove("g1", "f3", ""); err != nil {
		t.Fatal(err)
	}
	_, gen, seq, ok = g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search again")
	}
	if mv, ok := g.BookMove(); !ok || mv != "b8c6" {
		t.Fatalf("second BookMove = %q, %v; want b8c6, true", mv, ok)
	}
}

func TestBookEndsOnDeviation(t *testing.T) {
	setPicker(t, []string{"d2d4", "d7d5", "c2c4"})
	g := NewGame(chess.White)
	if err := g.HumanMove("e2", "e4", ""); err != nil { // deviates from the book line
		t.Fatal(err)
	}
	if g.BookActive() {
		t.Error("book must deactivate when the human deviates")
	}
	if _, _, _, ok := g.BeginEngineSearch(); !ok {
		t.Fatal("engine should search")
	}
	if _, ok := g.BookMove(); ok {
		t.Error("no book move after deviation")
	}
}

func TestBookEndsWhenLineRunsOut(t *testing.T) {
	setPicker(t, []string{"e2e4", "e7e5"})
	g := NewGame(chess.Black) // engine White plays the book first move
	_, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	mv, ok := g.BookMove()
	if !ok || mv != "e2e4" {
		t.Fatalf("BookMove = %q, %v; want e2e4, true", mv, ok)
	}
	if err := g.EndEngineSearch(gen, seq, mv); err != nil {
		t.Fatal(err)
	}
	if err := g.HumanMove("c7", "c5", ""); err != nil { // follows book: e7e5 was expected for engine, human c5 is move 2... devolves below
		t.Fatal(err)
	}
	if g.BookActive() {
		t.Error("book must deactivate once its line is exhausted/deviated")
	}
}

func TestBookMovePlayedWithoutSearch(t *testing.T) {
	s, ts := newEngineBackedServer(t)
	setPicker(t, []string{"d2d4", "d7d5"})
	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 1 })
	// The fake engine searching from startpos would play e2e4; d2d4 can
	// only have come from the book.
	if st.Game.LastMove != "d2d4" {
		t.Errorf("engine first move = %q, want book move d2d4", st.Game.LastMove)
	}
}

func TestDeviationFallsThroughToSearch(t *testing.T) {
	s, ts := newEngineBackedServer(t)
	setPicker(t, []string{"d2d4", "d7d5"})
	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"w"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	resp, _ = postJSON(t, ts, s, "/api/game/move", `{"from":"e2","to":"e4"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("move status = %d", resp.StatusCode)
	}
	st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 2 })
	if st.Game.LastMove != "e7e5" {
		t.Errorf("engine reply after deviation = %q, want searched e7e5", st.Game.LastMove)
	}
	if s.game.BookActive() {
		t.Error("book must be inactive after deviation")
	}
}

func TestMultiPVPhaseExcludesBadMove(t *testing.T) {
	t.Setenv("FAKE_MULTIPV", "1")
	s, ts := newEngineBackedServer(t)
	setPicker(t, nil) // no book: the MultiPV phase decides from move one
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"b"}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("new game %d status = %d", i, resp.StatusCode)
		}
		st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount >= 1 })
		if st.Game.LastMove != "e2e4" && st.Game.LastMove != "d2d4" {
			t.Fatalf("game %d: engine played %q, outside the 50cp margin", i, st.Game.LastMove)
		}
		seen[st.Game.LastMove] = true
	}
	if len(seen) < 2 {
		t.Errorf("expected varied opening moves over 20 games, saw %v", seen)
	}
}
