package server

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/corentings/chess/v2"

	"github.com/PithomLabs/chess/internal/engine"
	"github.com/PithomLabs/chess/internal/system"
)

func TestPositionKeyIgnoresCounters(t *testing.T) {
	a := positionKey("8/8/8/8/8/8/8/K6k w - - 0 1")
	b := positionKey("8/8/8/8/8/8/8/K6k w - - 17 42")
	if a != b {
		t.Errorf("keys differ only by counters: %q vs %q", a, b)
	}
	c := positionKey("8/8/8/8/8/8/8/K6k b - - 0 1")
	if a == c {
		t.Error("side to move must be part of the key")
	}
}

func playBoth(t *testing.T, g *Game, humanFrom, humanTo, engineUCI string) {
	t.Helper()
	if err := g.HumanMove(humanFrom, humanTo, ""); err != nil {
		t.Fatal(err)
	}
	_, gen, seq, ok := g.BeginEngineSearch()
	if !ok {
		t.Fatal("engine should search")
	}
	if err := g.EndEngineSearch(gen, seq, engineUCI); err != nil {
		t.Fatal(err)
	}
}

func TestCreatesThirdRepetitionKnightShuffle(t *testing.T) {
	g := NewGame(chess.White)
	// 1.Nf3 Nf6 — returning would be only the 2nd startpos occurrence.
	playBoth(t, g, "g1", "f3", "g8f6")
	if g.CreatesThirdRepetition("f6g8") {
		t.Error("second occurrence must be allowed")
	}
	// 2.Ng1 Ng8 (startpos again), 3.Nf3 Nf6 Ng1 — now Ng8 (ply 8) would
	// create the startpos for the third time.
	playBoth(t, g, "f3", "g1", "f6g8")
	playBoth(t, g, "g1", "f3", "g8f6")
	if err := g.HumanMove("f3", "g1", ""); err != nil {
		t.Fatal(err)
	}
	if !g.CreatesThirdRepetition("f6g8") {
		t.Error("move creating the third startpos occurrence must be flagged")
	}
	if g.CreatesThirdRepetition("d7d5") {
		t.Error("an unrelated developing move must not be flagged")
	}
}

func TestRepetitionGuardSubstitutesCyclingEngineMove(t *testing.T) {
	dirs := system.ResolveDirs(t.TempDir())
	if err := system.EnsureDirs(dirs); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Dirs: dirs, BaseCtx: context.Background(), Port: 0, Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", "fake-repeater.sh"))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "fake-repeater")
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	s.engine = engine.New(bin, 1, 16)
	defer s.engine.Close()
	t.Cleanup(func() { _ = s.listener.Close() })
	setPicker(t, nil)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"w"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}
	knight := "g1"
	substituted := false
	for round := 1; round <= 8 && !substituted; round++ {
		to := "f3"
		if knight == "f3" {
			to = "g1"
		}
		resp, _ := postJSON(t, ts, s, "/api/game/move", `{"from":"`+knight+`","to":"`+to+`","promotion":""}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("round %d human move rejected: %d", round, resp.StatusCode)
		}
		knight = to
		want := 2 * round
		st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount >= want && !st.Game.EngineThinking })
		if st.Game.GameOver {
			t.Fatalf("game over during cycle at round %d: %s", round, st.Game.ResultText)
		}
		if st.Game.LastMove == "d7d5" {
			substituted = true
		}
	}
	if !substituted {
		t.Fatal("engine cycled indefinitely; repetition guard never substituted")
	}
}

func TestPickEngineMoveOpeningExcludesRepeatingAndWorse(t *testing.T) {
	cands := []engine.ScoredMove{
		{Move: "e2e4", Score: 30},
		{Move: "d2d4", Score: 10},
		{Move: "c2c4", Score: -80},
	}
	repeats := func(m string) bool { return m == "e2e4" }
	for pickIdx := 0; pickIdx < 3; pickIdx++ {
		idx := pickIdx
		got := pickEngineMove("e2e4", cands, true, repeats, func(n int) int { return idx % n })
		if got != "d2d4" {
			t.Errorf("opening pick = %q, want the only fresh in-margin move d2d4", got)
		}
	}
}

func TestPickEngineMovePostOpeningIsDeterministic(t *testing.T) {
	cands := []engine.ScoredMove{
		{Move: "e2e4", Score: 30},
		{Move: "g1f3", Score: 25},
		{Move: "d2d4", Score: 10},
	}
	repeats := func(m string) bool { return m == "e2e4" }
	// pick would choose index 0 if consulted; post-opening must ignore it
	// and take the best fresh move.
	got := pickEngineMove("e2e4", cands, false, repeats, func(n int) int { return 2 % n })
	if got != "g1f3" {
		t.Errorf("post-opening pick = %q, want best fresh move g1f3", got)
	}
	// Best move does not repeat: keep it, whatever the picker says.
	got = pickEngineMove("e2e4", cands, false, func(string) bool { return false }, func(n int) int { return 2 % n })
	if got != "e2e4" {
		t.Errorf("non-repeating best move changed to %q", got)
	}
	// No candidates: best move stands even if it repeats.
	got = pickEngineMove("e2e4", nil, false, repeats, func(n int) int { return 0 })
	if got != "e2e4" {
		t.Errorf("no-candidate pick = %q, want e2e4", got)
	}
}
