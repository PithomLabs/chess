package engine

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseMultiPVLine(t *testing.T) {
	idx, cand, ok := parseMultiPVLine("info depth 10 multipv 2 score cp 10 nodes 1000 pv d2d4 d7d5")
	if !ok || idx != 2 || cand.move != "d2d4" || cand.score != 10 {
		t.Fatalf("cp line parsed as (%d, %+v, %v)", idx, cand, ok)
	}
	_, cand, ok = parseMultiPVLine("info depth 12 multipv 1 score mate 3 nodes 1000 pv e2e4")
	if !ok || cand.score <= 0 {
		t.Fatalf("winning mate should score positive, got %+v %v", cand, ok)
	}
	_, cand, ok = parseMultiPVLine("info depth 12 multipv 1 score mate -2 nodes 1000 pv e2e4")
	if !ok || cand.score >= 0 {
		t.Fatalf("losing mate should score negative, got %+v %v", cand, ok)
	}
	if _, _, ok := parseMultiPVLine("info depth 10 score cp 20 nodes 5 pv e2e4"); ok {
		t.Error("line without multipv index must not parse as a candidate")
	}
	if _, _, ok := parseMultiPVLine("bestmove e2e4"); ok {
		t.Error("bestmove line must not parse as a candidate")
	}
}

func TestSearchAcceptsMoveHistorySuffix(t *testing.T) {
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := m.Search(ctx, startFEN+" moves e2e4", 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if got != "e7e5" {
		t.Errorf("bestmove = %q, want e7e5", got)
	}
}

func TestEngineStderrSurfacedInLastError(t *testing.T) {
	t.Setenv("FAKE_STDERR_CRASH", "1")
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = m.Search(ctx, startFEN, 50*time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(m.Snapshot().LastError, "boom") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("lastError = %q, want engine stderr ('boom') surfaced", m.Snapshot().LastError)
}

func TestSearchCandidatesFallsBackToBestmove(t *testing.T) {
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	best, cands, err := m.SearchCandidates(ctx, startFEN, 50*time.Millisecond, 5)
	if err != nil {
		t.Fatal(err)
	}
	if best != "e2e4" {
		t.Errorf("fallback bestmove = %q, want e2e4", best)
	}
	if len(cands) != 0 {
		t.Errorf("candidates = %+v, want none without MultiPV lines", cands)
	}
}

func TestSearchCandidatesReturnsMultiPVLines(t *testing.T) {
	t.Setenv("FAKE_MULTIPV", "1")
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	best, cands, err := m.SearchCandidates(ctx, startFEN, 50*time.Millisecond, 5)
	if err != nil {
		t.Fatal(err)
	}
	if best != "e2e4" {
		t.Errorf("bestmove = %q, want e2e4", best)
	}
	want := []ScoredMove{
		{Move: "e2e4", Score: 30},
		{Move: "d2d4", Score: 10},
		{Move: "c2c4", Score: -80},
	}
	if len(cands) != len(want) {
		t.Fatalf("candidates = %+v, want %+v", cands, want)
	}
	for i := range want {
		if cands[i] != want[i] {
			t.Errorf("candidate %d = %+v, want %+v", i, cands[i], want[i])
		}
	}
}
