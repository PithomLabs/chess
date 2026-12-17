package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/corentings/chess/v2"

	"github.com/PithomLabs/chess/internal/engine"
	"github.com/PithomLabs/chess/internal/updater"
)

var squarePattern = regexp.MustCompile(`^[a-h][1-8]$`)

// StatusResponse is everything the browser needs to render the application.
type StatusResponse struct {
	Game   GameStatus   `json:"game"`
	Engine EngineStatus `json:"engine"`
}

// EngineStatus is the safe, path-free view of the engine and updater.
type EngineStatus struct {
	engine.Snapshot
	Installed bool           `json:"installed"`
	Version   string         `json:"version,omitempty"`
	Update    updater.Status `json:"update"`
}

func (s *Server) status() StatusResponse {
	_, tag, installed := s.layout.Installed()
	return StatusResponse{
		Game: s.game.Status(),
		Engine: EngineStatus{
			Snapshot:  s.engine.Snapshot(),
			Installed: installed,
			Version:   tag,
			Update:    s.updater.Status(),
		},
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.status())
}

func (s *Server) handleEngineStatus(w http.ResponseWriter, _ *http.Request) {
	st := s.status()
	writeJSON(w, http.StatusOK, st.Engine)
}

func (s *Server) handleNewGame(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlayerColor string `json:"playerColor"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	color := chess.White
	switch strings.ToLower(req.PlayerColor) {
	case "", "w", "white":
		color = chess.White
	case "b", "black":
		color = chess.Black
	default:
		writeError(w, http.StatusBadRequest, "playerColor must be \"w\" or \"b\"")
		return
	}
	s.cancelSearch()
	s.game.NewGame(color)
	s.maybeEngineMove()
	writeJSON(w, http.StatusOK, s.status())
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Promotion string `json:"promotion"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if !squarePattern.MatchString(req.From) || !squarePattern.MatchString(req.To) {
		writeError(w, http.StatusBadRequest, "from and to must be squares such as e2 and e4")
		return
	}
	promo := strings.ToLower(req.Promotion)
	switch promo {
	case "", "q", "r", "b", "n":
	default:
		writeError(w, http.StatusBadRequest, "promotion must be one of q, r, b, n")
		return
	}
	if err := s.game.HumanMove(req.From, req.To, promo); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.maybeEngineMove()
	writeJSON(w, http.StatusOK, s.status())
}

func (s *Server) handleUpdate(w http.ResponseWriter, _ *http.Request) {
	s.cancelSearch()
	if !s.updater.Start(s.baseCtx) {
		writeError(w, http.StatusConflict, "a Stockfish update is already running")
		return
	}
	writeJSON(w, http.StatusAccepted, s.status())
}

// maybeEngineMove starts an asynchronous Stockfish search when it is the
// engine's turn. HTTP handlers never block on the search.
func (s *Server) maybeEngineMove() {
	fen, gen, seq, ok := s.game.BeginEngineSearch()
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(s.baseCtx)
	s.searchMu.Lock()
	if s.searchCancel != nil {
		s.searchCancel()
	}
	s.searchCancel = cancel
	s.searchMu.Unlock()

	go func() {
		defer cancel()
		best, err := s.engine.Search(ctx, fen, s.engine.MoveTime())
		if err != nil {
			s.game.FailEngineSearch(gen, seq)
			if ctx.Err() == nil {
				s.log.Printf("engine search failed: %v", err)
			}
			return
		}
		if err := s.game.EndEngineSearch(gen, seq, best); err != nil {
			s.log.Printf("engine reply discarded: %v", err)
		}
	}()
}

// cancelSearch stops any running Stockfish search and invalidates its reply.
func (s *Server) cancelSearch() {
	s.searchMu.Lock()
	cancel := s.searchCancel
	s.searchCancel = nil
	s.searchMu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.game.CancelEngineSearch()
}

// onEngineInstalled restarts the engine on the newly activated binary and
// lets it move if the current game waits for it.
func (s *Server) onEngineInstalled(tag string) {
	ctx, cancel := context.WithTimeout(s.baseCtx, 60*time.Second)
	defer cancel()
	if err := s.engine.Restart(ctx, s.layout.BinaryPath(tag)); err != nil {
		s.log.Printf("engine restart after install: %v", err)
		return
	}
	s.maybeEngineMove()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any, optional bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if optional && errors.Is(err, io.EOF) {
			return true
		}
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}
