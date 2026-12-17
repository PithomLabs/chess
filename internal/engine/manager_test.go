package engine

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStartDiscoversOptionsAndConfiguresEngine(t *testing.T) {
	bin := writeFakeEngine(t)
	logFile := filepathJoinTemp(t)
	t.Setenv("FAKE_OPTION_LOG", logFile)

	m := New(bin, 4, 128)
	defer m.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	opts := m.Options()
	if _, ok := opts["Threads"]; !ok {
		t.Errorf("Threads option not discovered: %v", opts)
	}
	if _, ok := opts["Hash"]; !ok {
		t.Errorf("Hash option not discovered")
	}
	snap := m.Snapshot()
	if !snap.Running {
		t.Errorf("engine should be running")
	}
	if snap.Name != "Stockfish 99 (fake)" {
		t.Errorf("engine name = %q", snap.Name)
	}
	if snap.MoveTimeMS < 1000 || snap.MoveTimeMS > 5000 {
		t.Errorf("calibrated move time out of the adaptive range: %dms", snap.MoveTimeMS)
	}

	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	applied := string(data)
	if !strings.Contains(applied, "setoption name Threads value 4") {
		t.Errorf("Threads not applied, log:\n%s", applied)
	}
	if !strings.Contains(applied, "setoption name Hash value 128") {
		t.Errorf("Hash not applied, log:\n%s", applied)
	}
	if !strings.Contains(applied, "setoption name MultiPV value 1") {
		t.Errorf("MultiPV not applied")
	}
	if !strings.Contains(applied, "setoption name Ponder value false") {
		t.Errorf("Ponder not applied")
	}
}

func TestStartClampsOptionsToEngineLimits(t *testing.T) {
	bin := writeFakeEngine(t)
	logFile := filepathJoinTemp(t)
	t.Setenv("FAKE_OPTION_LOG", logFile)

	m := New(bin, 5000, 1<<40)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(logFile)
	applied := string(data)
	if !strings.Contains(applied, "setoption name Threads value 1024") {
		t.Errorf("Threads should be clamped to engine max, log:\n%s", applied)
	}
	if !strings.Contains(applied, "setoption name Hash value 33554432") {
		t.Errorf("Hash should be clamped to engine max, log:\n%s", applied)
	}
}

func TestSearchReturnsBestmove(t *testing.T) {
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	best, err := m.Search(ctx, startFEN, time.Second)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if best != "e2e4" {
		t.Errorf("bestmove = %q, want e2e4", best)
	}
}

func TestSearchCancellationStopsAndKeepsEngineUsable(t *testing.T) {
	t.Setenv("FAKE_SLEEP", "0.4")
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	searchCtx, searchCancel := context.WithCancel(ctx)
	go func() {
		time.Sleep(100 * time.Millisecond)
		searchCancel()
	}()
	_, err := m.Search(searchCtx, startFEN, 5*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Search after cancel = %v, want context.Canceled", err)
	}

	// The protocol must be back in sync: the next search works.
	best, err := m.Search(ctx, blackToMoveFEN, time.Second)
	if err != nil {
		t.Fatalf("Search after cancellation: %v", err)
	}
	if best != "e7e5" {
		t.Errorf("bestmove = %q, want e7e5", best)
	}
}

func TestSearchDetectsCrash(t *testing.T) {
	t.Setenv("FAKE_CRASH", "1")
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := m.Search(ctx, startFEN, time.Second); err == nil {
		t.Fatal("Search should fail when the engine crashes")
	}
	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Running && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Snapshot().Running {
		t.Errorf("engine should be marked as not running after a crash")
	}
}

func TestConcurrentSearchesAreSerialized(t *testing.T) {
	t.Setenv("FAKE_SLEEP", "0.1")
	m := New(writeFakeEngine(t), 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.Search(ctx, startFEN, time.Second)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent search: %v", err)
		}
	}
}

func TestMissingBinary(t *testing.T) {
	m := New("", 1, 16)
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := m.Search(ctx, startFEN, time.Second); !errors.Is(err, ErrNoBinary) {
		t.Fatalf("Search = %v, want ErrNoBinary", err)
	}
}

func TestParseOptionLine(t *testing.T) {
	opt, ok := parseOptionLine("option name Hash type spin default 16 min 1 max 33554432")
	if !ok {
		t.Fatal("option not parsed")
	}
	if opt.Name != "Hash" || opt.Type != "spin" || opt.Default != "16" || opt.Min != 1 || opt.Max != 33554432 {
		t.Errorf("unexpected option: %+v", opt)
	}
}

func filepathJoinTemp(t *testing.T) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "options-*.log")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	return f.Name()
}
