package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PithomLabs/chess/internal/system"
)

func testDirs(t *testing.T) system.Dirs {
	t.Helper()
	dirs := system.ResolveDirs(t.TempDir())
	if err := system.EnsureDirs(dirs); err != nil {
		t.Fatal(err)
	}
	return dirs
}

func TestPreferencesDefaultToStockfish(t *testing.T) {
	if got := loadPreferences(testDirs(t)); got.EngineID != "stockfish" {
		t.Errorf("missing settings: got %+v, want stockfish default", got)
	}
}

func TestPreferencesRoundTrip(t *testing.T) {
	dirs := testDirs(t)
	if err := savePreferences(dirs, preferences{EngineID: "reckless"}); err != nil {
		t.Fatal(err)
	}
	if got := loadPreferences(dirs); got.EngineID != "reckless" {
		t.Errorf("after save: got %+v, want reckless", got)
	}
	data, err := os.ReadFile(filepath.Join(dirs.Config, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\"engine\":\"reckless\"}\n" {
		t.Errorf("settings.json = %q", data)
	}
}

func TestPreferencesCorruptOrUnknownFallBack(t *testing.T) {
	for _, body := range []string{"not json", `{"engine":"lc0"}`, `{"engine":""}`} {
		dirs := testDirs(t)
		if err := os.WriteFile(filepath.Join(dirs.Config, "settings.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := loadPreferences(dirs); got.EngineID != "stockfish" {
			t.Errorf("settings %q: got %+v, want stockfish fallback", body, got)
		}
	}
}
