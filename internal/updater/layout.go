package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/PithomLabs/chess/internal/system"
)

// Layout describes where one engine's installations live. The zero
// EngineID/BinaryName keeps the historical Stockfish layout.
type Layout struct {
	Dirs       system.Dirs
	EngineID   string // engines/<EngineID>; default "stockfish"
	BinaryName string // executable filename; default "stockfish"
}

func (l Layout) engineID() string {
	if l.EngineID == "" {
		return "stockfish"
	}
	return l.EngineID
}

func (l Layout) binaryName() string {
	if l.BinaryName == "" {
		return "stockfish"
	}
	return l.BinaryName
}

// EnginesRoot is the directory containing all versions of this engine.
func (l Layout) EnginesRoot() string {
	return filepath.Join(l.Dirs.Engines, l.engineID())
}

// VersionDir is the installation directory for one release tag.
func (l Layout) VersionDir(tag string) string {
	return filepath.Join(l.EnginesRoot(), tag)
}

// BinaryPath is the executable for one release tag.
func (l Layout) BinaryPath(tag string) string {
	return filepath.Join(l.VersionDir(tag), l.binaryName())
}

func (l Layout) currentFile() string {
	return filepath.Join(l.EnginesRoot(), "current-version")
}

// CurrentVersion reads the active release tag ("" when none is installed).
func (l Layout) CurrentVersion() (string, error) {
	data, err := os.ReadFile(l.currentFile())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read current version: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// Installed reports the active engine binary and its version tag.
func (l Layout) Installed() (binary, tag string, ok bool) {
	tag, err := l.CurrentVersion()
	if err != nil || tag == "" {
		return "", "", false
	}
	binary = l.BinaryPath(tag)
	if st, err := os.Stat(binary); err != nil || st.IsDir() {
		return "", "", false
	}
	return binary, tag, true
}

// SetCurrentVersion atomically switches the active release.
func (l Layout) SetCurrentVersion(tag string) error {
	if err := validTag(tag); err != nil {
		return err
	}
	if err := os.MkdirAll(l.EnginesRoot(), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(l.EnginesRoot(), ".current-version-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(tag + "\n"); err != nil {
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
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, l.currentFile())
}

// InstallBinary copies a validated executable into its version directory and
// returns the installed path. The active version is not switched here.
func (l Layout) InstallBinary(src, tag string) (string, error) {
	if err := validTag(tag); err != nil {
		return "", err
	}
	dir := l.VersionDir(tag)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := l.BinaryPath(tag)
	tmp := dest + ".tmp"
	if err := copyExecutable(src, tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dest, nil
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// validTag rejects anything that could escape the engines directory when
// used as a path element.
func validTag(tag string) error {
	if tag == "" || tag == "." || tag == ".." {
		return fmt.Errorf("invalid version tag %q", tag)
	}
	for _, r := range tag {
		if r == '.' || r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		return fmt.Errorf("invalid version tag %q", tag)
	}
	return nil
}
