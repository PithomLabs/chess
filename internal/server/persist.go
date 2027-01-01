package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/PithomLabs/chess/internal/system"
)

// savedGame is the on-disk snapshot of the current game, rewritten
// after every applied move so a restart resumes where play left off.
type savedGame struct {
	PlayerColor string   `json:"playerColor"` // "w" or "b"
	EngineID    string   `json:"engineId,omitempty"`
	Moves       []string `json:"moves"`
}

func currentGamePath(dirs system.Dirs) string {
	return filepath.Join(dirs.Config, "current-game.json")
}

// writeJSONAtomic marshals v and atomically replaces the file at path
// (temp file in the same directory + sync + rename), so a crash mid-write
// can never leave a torn file behind.
func writeJSONAtomic(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func writeSavedGame(dirs system.Dirs, saved savedGame) error {
	if saved.Moves == nil {
		saved.Moves = []string{}
	}
	return writeJSONAtomic(currentGamePath(dirs), saved)
}

// loadSavedGame reads the saved current game. A missing file reports
// found=false with no error; malformed content reports an error so the
// caller can log it and start fresh.
func loadSavedGame(dirs system.Dirs) (savedGame, bool, error) {
	data, err := os.ReadFile(currentGamePath(dirs))
	if errors.Is(err, os.ErrNotExist) {
		return savedGame{}, false, nil
	}
	if err != nil {
		return savedGame{}, false, err
	}
	var saved savedGame
	if err := json.Unmarshal(data, &saved); err != nil {
		return savedGame{}, false, fmt.Errorf("parse saved game: %w", err)
	}
	if saved.PlayerColor != "w" && saved.PlayerColor != "b" {
		return savedGame{}, false, fmt.Errorf("invalid saved playerColor %q", saved.PlayerColor)
	}
	if saved.Moves == nil {
		saved.Moves = []string{}
	}
	return saved, true, nil
}

// persistCurrentGame snapshots the current game to disk. Failures are
// logged only; gameplay never blocks or fails on a persistence error.
func (s *Server) persistCurrentGame() {
	st := s.game.Status()
	s.engineMu.Lock()
	activeID := s.activeID
	s.engineMu.Unlock()
	saved := savedGame{PlayerColor: st.PlayerColor, EngineID: activeID, Moves: st.Moves}
	if err := writeSavedGame(s.dirs, saved); err != nil {
		s.log.Printf("save current game: %v", err)
	}
}
