package server

import (
	"strings"
	"testing"

	"github.com/corentings/chess/v2"
)

const startFENForTest = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

func TestStatusExposesMoveHistory(t *testing.T) {
	g := NewGame(chess.White)
	if got := g.Status().Moves; len(got) != 0 {
		t.Fatalf("fresh game moves = %v, want empty", got)
	}
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	_, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	if err := g.EndEngineSearch(gen, seq, "e7e5"); err != nil {
		t.Fatal(err)
	}
	if err := g.HumanMove("g1", "f3", ""); err != nil {
		t.Fatal(err)
	}
	got := g.Status().Moves
	want := []string{"e2e4", "e7e5", "g1f3"}
	if len(got) != len(want) {
		t.Fatalf("moves = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("moves[%d] = %q, want %q (all: %v)", i, got[i], want[i], got)
		}
	}
	// Returned slice must be a copy, not the game's internal history.
	got[0] = "a2a3"
	if again := g.Status().Moves; again[0] != "e2e4" {
		t.Errorf("status history aliased internal state: %v", again)
	}
}

func TestBeginEngineSearchIncludesMoveHistory(t *testing.T) {
	g := NewGame(chess.White)
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	pos, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	// The moves must be replayable from the position they are appended
	// to: the origin FEN, not the current FEN (which already reflects
	// e2e4). Appending history to the current FEN makes strict engines
	// (Stockfish) exit with a critical illegal-move error.
	if !strings.HasPrefix(pos, startFENForTest) {
		t.Errorf("position = %q, want origin FEN prefix %q", pos, startFENForTest)
	}
	if !strings.HasSuffix(pos, " moves e2e4") {
		t.Errorf("position = %q, want suffix ' moves e2e4'", pos)
	}
	if err := g.EndEngineSearch(gen, seq, "e7e5"); err != nil {
		t.Fatal(err)
	}
	if err := g.HumanMove("g1", "f3", ""); err != nil {
		t.Fatal(err)
	}
	pos, _, _, ok = g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search again")
	}
	if !strings.HasSuffix(pos, " moves e2e4 e7e5 g1f3") {
		t.Errorf("position = %q, want full move history", pos)
	}
}

func mustGameFromFEN(t *testing.T, fen string, color chess.Color) *Game {
	t.Helper()
	opt, err := chess.FEN(fen)
	if err != nil {
		t.Fatal(err)
	}
	g := &Game{g: chess.NewGame(opt), playerColor: color}
	g.startFEN = g.g.FEN()
	return g
}

func TestHumanMoveRejectsIllegalAndOutOfTurn(t *testing.T) {
	g := NewGame(chess.White)
	if err := g.HumanMove("e2", "e5", ""); err == nil {
		t.Fatal("illegal move accepted")
	}
	if err := g.HumanMove("d7", "d5", ""); err == nil {
		t.Fatal("out-of-turn move accepted")
	}
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	if err := g.HumanMove("g1", "f3", ""); err == nil {
		t.Fatal("move made while it is the engine's turn")
	}
}

func TestEngineMoveFlow(t *testing.T) {
	g := NewGame(chess.White)
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	fen, gen, seq, ok := g.BeginEngineSearch()
	if !ok || fen == "" {
		t.Fatal("engine should be allowed to search after the human move")
	}
	if _, _, _, ok := g.BeginEngineSearch(); ok {
		t.Fatal("a second concurrent search was allowed")
	}
	if err := g.EndEngineSearch(gen, seq, "e7e5"); err != nil {
		t.Fatal(err)
	}
	st := g.Status()
	if st.MoveCount != 2 || st.Turn != "w" || st.EngineThinking {
		t.Errorf("unexpected status after engine reply: %+v", st)
	}
}

func TestStaleEngineReplyRejected(t *testing.T) {
	g := NewGame(chess.White)
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	_, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	g.NewGame(chess.White)
	if err := g.EndEngineSearch(gen, seq, "e7e5"); err == nil {
		t.Fatal("stale engine reply was applied to the new game")
	}
	if st := g.Status(); st.MoveCount != 0 || st.EngineThinking {
		t.Errorf("new game was modified: %+v", st)
	}
}

func TestCancelEngineSearch(t *testing.T) {
	g := NewGame(chess.White)
	if err := g.HumanMove("e2", "e4", ""); err != nil {
		t.Fatal(err)
	}
	_, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	g.CancelEngineSearch()
	if err := g.EndEngineSearch(gen, seq, "e7e5"); err == nil {
		t.Fatal("cancelled search reply was applied")
	}
	if g.Status().EngineThinking {
		t.Error("thinking flag not cleared")
	}
}

func TestCheckmateDetected(t *testing.T) {
	g := NewGame(chess.White)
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
	if !st.GameOver || st.Method != "checkmate" || st.Outcome != "0-1" {
		t.Errorf("checkmate not detected: %+v", st)
	}
	if !strings.Contains(st.ResultText, "Stockfish wins") {
		t.Errorf("result text = %q", st.ResultText)
	}
}

func TestPromotion(t *testing.T) {
	g := mustGameFromFEN(t, "8/P7/8/8/8/8/8/k6K w - - 0 1", chess.White)
	if err := g.HumanMove("a7", "a8", "q"); err != nil {
		t.Fatal(err)
	}
	if st := g.Status(); !strings.HasPrefix(st.FEN, "Q7") {
		t.Errorf("promotion not applied: %s", st.FEN)
	}
}

func TestEnPassant(t *testing.T) {
	g := mustGameFromFEN(t, "rnbqkbnr/ppp1p1pp/8/3pPp2/8/8/PPPP1PPP/RNBQKBNR w KQkq f6 0 3", chess.White)
	if err := g.HumanMove("e5", "f6", ""); err != nil {
		t.Fatal(err)
	}
	if st := g.Status(); !strings.HasPrefix(st.FEN, "rnbqkbnr/ppp1p1pp/5P2/3p4/") {
		t.Errorf("en passant not applied: %s", st.FEN)
	}
}

func TestCastling(t *testing.T) {
	g := mustGameFromFEN(t, "r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1", chess.White)
	if err := g.HumanMove("e1", "g1", ""); err != nil {
		t.Fatal(err)
	}
	if st := g.Status(); !strings.HasPrefix(st.FEN, "r3k2r/8/8/8/8/8/8/R4RK1") {
		t.Errorf("castling not applied: %s", st.FEN)
	}
}

func TestStalemateDetected(t *testing.T) {
	g := mustGameFromFEN(t, "7k/8/5Q1K/8/8/8/8/8 w - - 0 1", chess.White)
	if err := g.HumanMove("f6", "g6", ""); err != nil {
		t.Fatal(err)
	}
	st := g.Status()
	if !st.GameOver || st.Method != "stalemate" {
		t.Errorf("stalemate not detected: %+v", st)
	}
}

func TestInsufficientMaterial(t *testing.T) {
	g := mustGameFromFEN(t, "8/8/8/8/8/8/8/K6k w - - 0 1", chess.White)
	st := g.Status()
	if !st.GameOver || st.Method != "insufficient material" {
		t.Errorf("insufficient material not detected: %+v", st)
	}
}

func TestPlayerBlackEngineMovesFirst(t *testing.T) {
	g := NewGame(chess.Black)
	fen, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine (White) should move first when the human plays Black")
	}
	if !strings.Contains(fen, " w ") {
		t.Errorf("engine should search a white-to-move position: %q", fen)
	}
	if err := g.EndEngineSearch(gen, seq, "e2e4"); err != nil {
		t.Fatal(err)
	}
	if err := g.HumanMove("e7", "e5", ""); err != nil {
		t.Fatal(err)
	}
}
