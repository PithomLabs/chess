package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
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
	ID             string               `json:"id,omitempty"` // active engine (this game)
	SelectedID     string               `json:"selectedId"`   // chosen for the next new game
	Installed      bool                 `json:"installed"`    // active engine installed
	Version        string               `json:"version,omitempty"`
	Engines        []EngineCatalogEntry `json:"engines"`
	PendingRestart bool                 `json:"pendingRestart,omitempty"`
	Update         updater.Status       `json:"update"` // selected engine's updater
}

// EngineCatalogEntry is one downloadable engine's public state.
type EngineCatalogEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Licence   string `json:"licence"`
	SourceURL string `json:"sourceUrl"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"` // download size, when known
}

func (s *Server) status() StatusResponse {
	s.engineMu.Lock()
	selectedID, activeID, pending := s.selectedID, s.activeID, s.pendingRestart
	s.engineMu.Unlock()

	entries := make([]EngineCatalogEntry, 0, len(updater.Catalogue))
	activeInstalled, activeVersion := false, ""
	for _, def := range updater.Catalogue {
		slot := s.slots[def.ID]
		_, tag, ok := slot.layout.Installed()
		size, _ := slot.updater.CachedAssetSize()
		entries = append(entries, EngineCatalogEntry{
			ID: def.ID, Name: def.Name, Licence: def.Licence, SourceURL: def.SourceURL,
			Installed: ok, Version: tag, SizeBytes: size,
		})
		if def.ID == activeID {
			activeInstalled, activeVersion = ok, tag
		}
	}
	upd := updater.Status{}
	if slot := s.slots[selectedID]; slot != nil {
		upd = slot.updater.Status()
	}
	return StatusResponse{
		Game: s.game.Status(),
		Engine: EngineStatus{
			Snapshot:       s.engine.Snapshot(),
			ID:             activeID,
			SelectedID:     selectedID,
			Installed:      activeInstalled || s.engine.Binary() != "",
			Version:        activeVersion,
			Engines:        entries,
			PendingRestart: pending,
			Update:         upd,
		},
	}
}

func (s *Server) selectedSlot() *engineSlot {
	s.engineMu.Lock()
	defer s.engineMu.Unlock()
	return s.slots[s.selectedID]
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
	s.activateSelectedEngine()
	s.game.NewGame(color)
	s.maybeEngineMove()
	s.persistCurrentGame()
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
	s.persistCurrentGame()
	writeJSON(w, http.StatusOK, s.status())
}

func (s *Server) handleUpdate(w http.ResponseWriter, _ *http.Request) {
	slot := s.selectedSlot()
	if slot == nil {
		writeError(w, http.StatusConflict, "no engine selected")
		return
	}
	// Downloads never disturb the running game: the new binary is only
	// swapped in at the next new game (see onEngineInstalled).
	if !slot.updater.Start(s.baseCtx) {
		writeError(w, http.StatusConflict, "a "+slot.def.Name+" download is already running")
		return
	}
	writeJSON(w, http.StatusAccepted, s.status())
}

// handleEngineSelect records the engine chosen for the next new game.
// It deliberately does not restart the engine or disturb any search:
// the active opponent changes only at a new game boundary.
func (s *Server) handleEngineSelect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EngineID string `json:"engineId"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if _, ok := updater.EngineByID(req.EngineID); !ok {
		writeError(w, http.StatusBadRequest, "unknown engine")
		return
	}
	if slot := s.slots[req.EngineID]; slot != nil && slot.updater.Status().Running {
		writeError(w, http.StatusConflict, "an engine download is already running")
		return
	}
	if err := savePreferences(s.dirs, preferences{EngineID: req.EngineID}); err != nil {
		s.log.Printf("save engine selection: %v", err)
		writeError(w, http.StatusInternalServerError, "could not save engine selection")
		return
	}
	s.engineMu.Lock()
	s.selectedID = req.EngineID
	s.engineMu.Unlock()
	writeJSON(w, http.StatusOK, s.status())
}

// openingPlies bounds the randomized opening phase: book moves while
// the game follows its line, then MultiPV picks within a 50cp margin
// until this many plies have been played, then normal best-move search.
// The same margin bounds repetition-avoidance substitutions at any phase.
const (
	openingPlies   = 12
	engineMarginCP = 50.0
)

// pickEngineMove chooses the move to play from the engine's candidates.
// During the opening it picks uniformly among in-margin fresh moves;
// afterwards it keeps the best move unless that move would create a
// third repetition, in which case it takes the best fresh in-margin
// move. createsThird may be nil (treated as never repeating).
func pickEngineMove(best string, cands []engine.ScoredMove, opening bool, createsThird func(string) bool, pick func(int) int) string {
	if len(cands) == 0 {
		return best
	}
	if createsThird == nil {
		createsThird = func(string) bool { return false }
	}
	bestScore := cands[0].Score
	for _, c := range cands[1:] {
		if c.Score > bestScore {
			bestScore = c.Score
		}
	}
	var qual, fresh []engine.ScoredMove
	for _, c := range cands {
		if c.Score >= bestScore-engineMarginCP {
			qual = append(qual, c)
			if !createsThird(c.Move) {
				fresh = append(fresh, c)
			}
		}
	}
	if opening {
		pool := fresh
		if len(pool) == 0 {
			pool = qual
		}
		if len(pool) == 0 || pick == nil {
			return best
		}
		i := pick(len(pool))
		i = ((i % len(pool)) + len(pool)) % len(pool)
		return pool[i].Move
	}
	if createsThird(best) && len(fresh) > 0 {
		choice := fresh[0]
		for _, c := range fresh[1:] {
			if c.Score > choice.Score {
				choice = c
			}
		}
		return choice.Move
	}
	return best
}

// maybeEngineMove starts an asynchronous engine search when it is the
// engine's turn. HTTP handlers never block on the search.
func (s *Server) maybeEngineMove() {
	fen, gen, seq, ok := s.game.BeginEngineSearch()
	if !ok {
		return
	}
	if s.engine.Binary() != "" {
		if move, booked := s.game.BookMove(); booked {
			if err := s.game.EndEngineSearch(gen, seq, move); err != nil {
				s.log.Printf("book move discarded: %v", err)
			} else {
				s.persistCurrentGame()
			}
			return
		}
	}
	opening := s.game.Status().MoveCount < openingPlies

	ctx, cancel := context.WithCancel(s.baseCtx)
	s.searchMu.Lock()
	if s.searchCancel != nil {
		s.searchCancel()
	}
	s.searchCancel = cancel
	s.searchMu.Unlock()

	go func() {
		defer cancel()
		best, cands, err := s.engine.SearchCandidates(ctx, fen, s.engine.MoveTime(), 5)
		if err != nil {
			s.game.FailEngineSearch(gen, seq)
			if ctx.Err() == nil {
				s.log.Printf("engine search failed: %v", err)
			}
			return
		}
		choice := pickEngineMove(best, cands, opening, s.game.CreatesThirdRepetition, rand.IntN)
		if err := s.game.EndEngineSearch(gen, seq, choice); err != nil {
			s.log.Printf("engine reply discarded: %v", err)
		} else {
			s.persistCurrentGame()
		}
	}()
}

// cancelSearch stops any running engine search and invalidates its reply.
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

// onEngineInstalled records a completed download. The running process is
// never swapped mid-game: an update to the active engine becomes pending
// until the next new game, and an install of the selected engine while
// no engine is active at all activates immediately so a waiting game can
// proceed.
func (s *Server) onEngineInstalled(id, _ string) {
	s.engineMu.Lock()
	if id == s.activeID {
		s.pendingRestart = true
		s.engineMu.Unlock()
		return
	}
	activateNow := s.activeID == "" && id == s.selectedID
	s.engineMu.Unlock()
	if activateNow {
		s.activateSelectedEngine()
		s.maybeEngineMove()
	}
}

// activateSelectedEngine switches the running process to the engine
// selected for this game boundary: the selection when installed, else
// the current active engine, else any installed engine in catalogue
// order. It is a no-op when nothing is installed or the right binary is
// already running.
func (s *Server) activateSelectedEngine() {
	s.engineMu.Lock()
	defer s.engineMu.Unlock()

	targetID := ""
	candidates := []string{s.selectedID, s.activeID}
	for _, def := range updater.Catalogue {
		candidates = append(candidates, def.ID)
	}
	for _, id := range candidates {
		if slot := s.slots[id]; slot != nil {
			if _, _, ok := slot.layout.Installed(); ok {
				targetID = id
				break
			}
		}
	}
	if targetID == "" {
		return
	}
	slot := s.slots[targetID]
	bin, _, _ := slot.layout.Installed()
	if targetID == s.activeID && !s.pendingRestart && s.engine.Binary() == bin {
		return
	}

	restart := func(path string) error {
		ctx, cancel := context.WithTimeout(s.baseCtx, 60*time.Second)
		defer cancel()
		return s.engine.Restart(ctx, path)
	}
	if err := restart(bin); err != nil {
		s.log.Printf("engine activation failed for %s: %v", slot.def.Name, err)
		// Best effort: put the previous engine back so play can continue.
		if prev := s.slots[s.activeID]; prev != nil {
			if prevBin, _, ok := prev.layout.Installed(); ok && prevBin != bin {
				_ = restart(prevBin)
			}
		}
		return
	}
	s.activeID = targetID
	s.pendingRestart = false
	s.game.SetOpponentName(slot.def.Name)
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
