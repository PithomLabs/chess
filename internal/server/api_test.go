package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PithomLabs/chess/internal/engine"
	"github.com/PithomLabs/chess/internal/system"
)

func fakeEnginePath(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "engine", "testdata", "fake-stockfish.sh"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "fake-stockfish")
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dirs := system.ResolveDirs(t.TempDir())
	if err := system.EnsureDirs(dirs); err != nil {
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
	return s
}

func newEngineBackedServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	// Keep the opening book out of the shared fake-engine tests so their
	// expected moves stay deterministic; opening tests opt in via setPicker.
	pickOpening = func() []string { return nil }
	s := newTestServer(t)
	s.engine = engine.New(fakeEnginePath(t), 1, 16)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts
}

func postJSON(t *testing.T, ts *httptest.Server, s *Server, path, body string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Chess-Token", s.Token())
	req.Header.Set("Origin", ts.URL)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func fetchStatus(t *testing.T, ts *httptest.Server) StatusResponse {
	t.Helper()
	resp, err := http.Get(ts.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st StatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func waitStatus(t *testing.T, ts *httptest.Server, cond func(StatusResponse) bool) StatusResponse {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := fetchStatus(t, ts)
		if cond(st) {
			return st
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("condition not reached; last status: %+v", fetchStatus(t, ts))
	return StatusResponse{}
}

func TestIndexServedWithToken(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), s.Token()) || strings.Contains(string(body), "{{TOKEN}}") {
		t.Error("index page does not contain the injected token")
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("index should not be cached: %q", resp.Header.Get("Cache-Control"))
	}
}

func TestStateChangingRequestsAreProtected(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	cases := []struct {
		name   string
		mutate func(*http.Request)
		want   int
	}{
		{"missing token", func(r *http.Request) { r.Header.Del("X-Chess-Token") }, http.StatusForbidden},
		{"wrong token", func(r *http.Request) { r.Header.Set("X-Chess-Token", "deadbeef") }, http.StatusForbidden},
		{"missing origin", func(r *http.Request) { r.Header.Del("Origin") }, http.StatusForbidden},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{"wrong port origin", func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:1") }, http.StatusForbidden},
		{"non json", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusUnsupportedMediaType},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/game/new", strings.NewReader(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Chess-Token", s.Token())
			req.Header.Set("Origin", ts.URL)
			c.mutate(req)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != c.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, c.want)
			}
		})
	}
}

func TestForeignHostRejected(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign Host header: status = %d, want 403", resp.StatusCode)
	}
}

func TestNoPermissiveCORS(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("unexpected CORS header %q", got)
	}
}

func TestNewGameAsBlackEngineMovesFirst(t *testing.T) {
	s, ts := newEngineBackedServer(t)
	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 1 })
	if st.Game.Turn != "b" || st.Game.PlayerColor != "b" {
		t.Errorf("unexpected game state: %+v", st.Game)
	}
	if st.Game.LastMove != "e2e4" {
		t.Errorf("engine first move = %q", st.Game.LastMove)
	}
}

func TestMoveAndEngineReply(t *testing.T) {
	s, ts := newEngineBackedServer(t)
	resp, _ := postJSON(t, ts, s, "/api/game/move", `{"from":"e2","to":"e4"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	st := waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.MoveCount == 2 })
	if st.Game.LastMove != "e7e5" || st.Game.Turn != "w" {
		t.Errorf("unexpected state after engine reply: %+v", st.Game)
	}
}

func TestMoveValidation(t *testing.T) {
	s, ts := newEngineBackedServer(t)
	cases := []struct {
		body string
		want int
	}{
		{`{"from":"e2","to":"e5"}`, http.StatusConflict},
		{`{"from":"z9","to":"e4"}`, http.StatusBadRequest},
		{`{"from":"e2","to":"e4","promotion":"x"}`, http.StatusBadRequest},
		{`{"from":"e2","to":"e4","extra":1}`, http.StatusBadRequest},
		{`not json`, http.StatusBadRequest},
	}
	for _, c := range cases {
		resp, data := postJSON(t, ts, s, "/api/game/move", c.body)
		if resp.StatusCode != c.want {
			t.Errorf("body %q: status = %d (%s), want %d", c.body, resp.StatusCode, strings.TrimSpace(string(data)), c.want)
		}
	}
}

func TestStaleEngineReplyDoesNotLeakIntoNewGame(t *testing.T) {
	t.Setenv("FAKE_SLEEP", "0.6")
	s, ts := newEngineBackedServer(t)

	resp, _ := postJSON(t, ts, s, "/api/game/move", `{"from":"e2","to":"e4"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	waitStatus(t, ts, func(st StatusResponse) bool { return st.Game.EngineThinking })

	resp, _ = postJSON(t, ts, s, "/api/game/new", `{"playerColor":"w"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new game status = %d", resp.StatusCode)
	}

	time.Sleep(1200 * time.Millisecond)
	st := fetchStatus(t, ts)
	if st.Game.MoveCount != 0 {
		t.Fatalf("stale engine move leaked into the new game: %+v", st.Game)
	}
	if st.Game.EngineThinking {
		t.Errorf("engine thinking flag still set: %+v", st.Game)
	}
}

func TestUsableWithoutInstalledEngine(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, _ := postJSON(t, ts, s, "/api/game/new", `{"playerColor":"b"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	time.Sleep(100 * time.Millisecond)
	st := fetchStatus(t, ts)
	if st.Engine.Installed {
		t.Error("engine should not be installed in this test")
	}
	if st.Game.EngineThinking {
		t.Errorf("engine thinking must clear when Stockfish is missing: %+v", st.Game)
	}
	if st.Game.Turn != "w" {
		t.Errorf("expected the engine's turn to be pending: %+v", st.Game)
	}
}
