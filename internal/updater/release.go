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

// Asset is one downloadable file of a release.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	// Digest is the GitHub-reported content digest, e.g.
	// "sha256:<hex>", when the API provides one.
	Digest string `json:"digest,omitempty"`
}

// Release is the subset of the GitHub release payload we rely on.
type Release struct {
	TagName    string  `json:"tag_name"`
	Name       string  `json:"name"`
	Prerelease bool    `json:"prerelease"`
	Draft      bool    `json:"draft"`
	Assets     []Asset `json:"assets"`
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
		return nil, fmt.Errorf("check latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("check latest release: HTTP %d", resp.StatusCode)
	}
	var rel Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release information: %w", err)
	}
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("latest release %q is a prerelease; only stable releases are installed", rel.TagName)
	}
	if rel.TagName == "" {
		return nil, fmt.Errorf("latest release has no version tag")
	}
	return &rel, nil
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

// AssetDigestHex returns the hex SHA-256 from the asset's GitHub digest
// field ("sha256:<hex>"), when present and well-formed.
func (a Asset) DigestHex() (string, bool) {
	hexpart, ok := strings.CutPrefix(a.Digest, "sha256:")
	if !ok {
		return "", false
	}
	v, err := ParseChecksum(hexpart)
	if err != nil {
		return "", false
	}
	return v, true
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
