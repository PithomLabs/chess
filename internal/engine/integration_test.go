package engine

import (
	"context"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/corentings/chess/v2"
)

// TestRealStockfish exercises an actual Stockfish binary when one is
// provided:
//
//	CHESS_STOCKFISH_BIN=/usr/games/stockfish go test ./internal/engine -run RealStockfish
func TestRealStockfish(t *testing.T) {
	bin := os.Getenv("CHESS_STOCKFISH_BIN")
	if bin == "" {
		t.Skip("set CHESS_STOCKFISH_BIN to run against a real Stockfish")
	}
	m := New(bin, 2, 64)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	best, err := m.Search(ctx, startFEN, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !regexp.MustCompile(`^[a-h][1-8][a-h][1-8][qrbn]?$`).MatchString(best) {
		t.Fatalf("bestmove %q does not look like a UCI move", best)
	}

	opt, err := chess.FEN(startFEN)
	if err != nil {
		t.Fatal(err)
	}
	g := chess.NewGame(opt)
	mv, err := chess.UCINotation{}.Decode(g.Position(), best)
	if err != nil {
		t.Fatalf("engine returned unparsable move %q: %v", best, err)
	}
	if err := g.Move(mv, nil); err != nil {
		t.Fatalf("engine returned illegal move %q: %v", best, err)
	}

	// A second search from the resulting position keeps the same process
	// healthy across positions.
	best2, err := m.Search(ctx, g.FEN(), 300*time.Millisecond)
	if err != nil {
		t.Fatalf("second search: %v", err)
	}
	if best2 == "" {
		t.Fatal("second search returned no move")
	}
}
