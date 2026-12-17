// Package system provides platform helpers: application directories,
// hardware detection and the policies derived from them.
package system

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const AppName = "simple-chess"

// Dirs describes the application's private data layout.
type Dirs struct {
	Root    string // e.g. ~/.local/share/simple-chess
	Engines string // Root/engines
	Config  string // Root/config
	Tmp     string // Root/tmp
}

// DefaultDataDir returns the XDG data directory for the application.
func DefaultDataDir() (string, error) {
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, AppName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", AppName), nil
}

// ResolveDirs derives the full layout from the root data directory.
func ResolveDirs(root string) Dirs {
	return Dirs{
		Root:    root,
		Engines: filepath.Join(root, "engines"),
		Config:  filepath.Join(root, "config"),
		Tmp:     filepath.Join(root, "tmp"),
	}
}

// EnsureDirs creates the application directories if they do not exist.
func EnsureDirs(d Dirs) error {
	for _, dir := range []string{d.Root, d.Engines, d.Config, d.Tmp} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

// LogicalCPUs reports the number of logical processors.
func LogicalCPUs() int { return runtime.NumCPU() }

// MemoryInfo holds the memory figures read from the operating system.
type MemoryInfo struct {
	TotalMB     int
	AvailableMB int
}

// ReadMemoryInfo reads /proc/meminfo. It returns a zero value if the
// information is unavailable.
func ReadMemoryInfo() MemoryInfo {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return MemoryInfo{}
	}
	defer f.Close()
	var mi MemoryInfo
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			mi.TotalMB = kb / 1024
		case "MemAvailable:":
			mi.AvailableMB = kb / 1024
		}
	}
	return mi
}

// ThreadsFor applies the engine threading policy: logical CPUs minus one,
// clamped to [1, 8].
func ThreadsFor(logicalCPUs int) int {
	t := logicalCPUs - 1
	if t < 1 {
		t = 1
	}
	if t > 8 {
		t = 8
	}
	return t
}

// HashMBFor applies the engine hash policy: roughly 1/16 of physical RAM,
// clamped to [64 MB, 2 GB]. When available memory is known it also caps the
// hash at a quarter of what is currently available.
func HashMBFor(totalMB, availableMB int) int {
	if totalMB <= 0 {
		return 64
	}
	h := totalMB / 16
	if availableMB > 0 && h > availableMB/4 {
		h = availableMB / 4
	}
	if h < 64 {
		h = 64
	}
	if h > 2048 {
		h = 2048
	}
	return h
}
