package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// DefaultReleaseURL is the authoritative source for the latest stable
// Stockfish release. The version is never hardcoded.
const DefaultReleaseURL = "https://api.github.com/repos/official-stockfish/Stockfish/releases/latest"

// Asset is one downloadable file of a release.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// Release is the subset of the GitHub release payload we rely on.
type Release struct {
	TagName    string  `json:"tag_name"`
	Name       string  `json:"name"`
	Prerelease bool    `json:"prerelease"`
	Draft      bool    `json:"draft"`
	Assets     []Asset `json:"assets"`
}

// AssetName maps a Go architecture to the official Stockfish Linux asset.
func AssetName(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "stockfish-linux-x86-64-universal.tar.gz", nil
	case "arm64":
		return "stockfish-linux-arm64-universal.tar.gz", nil
	case "riscv64":
		return "stockfish-linux-riscv64-universal.tar.gz", nil
	default:
		return "", fmt.Errorf("unsupported architecture %q: no official Stockfish Linux binary", goarch)
	}
}

// FetchLatestRelease queries the release API. Development snapshots and
// prereleases are rejected so only stable releases are ever installed.
func FetchLatestRelease(ctx context.Context, client *http.Client, url string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "simple-chess/1.0")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("check latest Stockfish release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("check latest Stockfish release: HTTP %d", resp.StatusCode)
	}
	var rel Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release information: %w", err)
	}
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("latest Stockfish release %q is a prerelease; only stable releases are installed", rel.TagName)
	}
	if rel.TagName == "" {
		return nil, fmt.Errorf("latest Stockfish release has no version tag")
	}
	return &rel, nil
}

// AssetFor returns the Linux asset matching the given Go architecture.
func (r *Release) AssetFor(goarch string) (Asset, error) {
	want, err := AssetName(goarch)
	if err != nil {
		return Asset{}, err
	}
	for _, a := range r.Assets {
		if a.Name == want {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("Stockfish release %s does not provide %s", r.TagName, want)
}

// ChecksumAsset looks for an optional published checksum file next to the
// archive (e.g. stockfish-linux-x86-64-universal.tar.gz.sha256).
func (r *Release) ChecksumAsset(archiveName string) (Asset, bool) {
	for _, suffix := range []string{".sha256", ".sha256sum"} {
		for _, a := range r.Assets {
			if a.Name == archiveName+suffix {
				return a, true
			}
		}
	}
	return Asset{}, false
}

// DefaultArch is the architecture used for asset selection.
var DefaultArch = runtime.GOARCH

// ParseChecksum extracts a hex SHA-256 digest from a checksum file's content.
func ParseChecksum(data string) (string, error) {
	fields := strings.Fields(data)
	if len(fields) == 0 {
		return "", fmt.Errorf("empty checksum file")
	}
	sum := strings.ToLower(fields[0])
	if len(sum) != 64 {
		return "", fmt.Errorf("malformed checksum %q", sum)
	}
	for _, r := range sum {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", fmt.Errorf("malformed checksum %q", sum)
		}
	}
	return sum, nil
}
