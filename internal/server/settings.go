package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/PithomLabs/chess/internal/system"
	"github.com/PithomLabs/chess/internal/updater"
)

// preferences is the persisted user selection, stored in
// config/settings.json. EngineID is the engine chosen for the next new
// game; it never takes effect mid-game.
type preferences struct {
	EngineID string `json:"engine"`
}

const defaultEngineID = "stockfish"

func preferencesPath(dirs system.Dirs) string {
	return filepath.Join(dirs.Config, "settings.json")
}

// loadPreferences reads the persisted selection, falling back to the
// default engine when the file is missing, corrupt, or names an engine
// outside the catalogue.
func loadPreferences(dirs system.Dirs) preferences {
	p := preferences{EngineID: defaultEngineID}
	data, err := os.ReadFile(preferencesPath(dirs))
	if err != nil {
		return p
	}
	var stored preferences
	if err := json.Unmarshal(data, &stored); err != nil {
		return p
	}
	if _, ok := updater.EngineByID(stored.EngineID); ok {
		p.EngineID = stored.EngineID
	}
	return p
}

// savePreferences atomically replaces settings.json.
func savePreferences(dirs system.Dirs, p preferences) error {
	return writeJSONAtomic(preferencesPath(dirs), p)
}

var errUnknownEngine = errors.New("unknown engine")
