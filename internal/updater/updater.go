package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxArchiveSize bounds the downloaded release archive.
const maxArchiveSize = 512 << 20

// Status is the observable state of the updater.
type Status struct {
	Running bool   `json:"running"`
	Stage   string `json:"stage"` // idle|resolving|downloading|extracting|validating|installing|restarting|done|error
	Percent int    `json:"percent"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
	Version string `json:"version,omitempty"`
}

// Updater downloads, validates and installs official Stockfish releases.
type Updater struct {
	layout     Layout
	client     *http.Client
	releaseURL string
	goarch     string

	mu          sync.Mutex
	status      Status
	running     bool
	onInstalled func(tag string)
}

// New creates an updater. The release URL and architecture are injectable for
// tests through SetReleaseURL and SetArch.
func New(layout Layout, client *http.Client) *Updater {
	if client == nil {
		client = &http.Client{}
	}
	return &Updater{
		layout:     layout,
		client:     client,
		releaseURL: DefaultReleaseURL,
		goarch:     DefaultArch,
		status:     Status{Stage: "idle", Message: "Stockfish update is idle."},
	}
}

// SetReleaseURL overrides the release discovery endpoint (tests).
func (u *Updater) SetReleaseURL(url string) { u.releaseURL = url }

// SetArch overrides the architecture used for asset selection (tests).
func (u *Updater) SetArch(goarch string) { u.goarch = goarch }

// SetOnInstalled registers a callback invoked after a successful activation.
func (u *Updater) SetOnInstalled(fn func(tag string)) { u.onInstalled = fn }

// Layout exposes the install layout.
func (u *Updater) Layout() Layout { return u.layout }

// Status returns a snapshot of the update state.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

// Start begins an update in the background. It returns false when one is
// already running, which prevents concurrent update operations.
func (u *Updater) Start(ctx context.Context) bool {
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return false
	}
	u.running = true
	u.status = Status{Running: true, Stage: "resolving", Message: "Checking the latest Stockfish release…"}
	u.mu.Unlock()
	go u.run(ctx)
	return true
}

func (u *Updater) run(ctx context.Context) {
	err := u.runStages(ctx)
	u.mu.Lock()
	u.running = false
	u.status.Running = false
	if err != nil {
		u.status.Stage = "error"
		u.status.Error = err.Error()
		u.status.Message = "Update failed. " + err.Error()
	} else if u.status.Stage != "done" {
		u.status.Stage = "done"
		u.status.Percent = 100
	}
	u.mu.Unlock()
}

func (u *Updater) runStages(ctx context.Context) error {
	u.setStage("resolving", 0, "Checking the latest Stockfish release…")
	rel, cached, err := u.discover(ctx)
	if err != nil {
		return err
	}
	if cached {
		u.setMessage("Using cached release information (network unavailable).")
	}
	tag := rel.TagName
	if err := validTag(tag); err != nil {
		return err
	}
	asset, err := rel.AssetFor(u.goarch)
	if err != nil {
		return err
	}

	if cur, _ := u.layout.CurrentVersion(); cur == tag {
		if _, _, ok := u.layout.Installed(); ok {
			u.setStage("restarting", 98, "Stockfish "+tag+" is already installed.")
			if u.onInstalled != nil {
				u.onInstalled(tag)
			}
			u.setStage("done", 100, "Stockfish "+tag+" is ready.")
			return nil
		}
	}

	tmpDir := u.layout.Dirs.Tmp
	archive, err := os.CreateTemp(tmpDir, "stockfish-*.tar.gz")
	if err != nil {
		return fmt.Errorf("prepare download: %w", err)
	}
	archivePath := archive.Name()
	defer os.Remove(archivePath)

	digest := sha256.New()
	u.setStage("downloading", 0, "Downloading "+asset.Name+"…")
	n, err := u.download(ctx, asset.BrowserDownloadURL, io.MultiWriter(archive, digest), asset.Size)
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("downloaded Stockfish archive is empty")
	}

	if sumAsset, ok := rel.ChecksumAsset(asset.Name); ok {
		want, err := u.fetchChecksum(ctx, sumAsset.BrowserDownloadURL)
		if err != nil {
			return err
		}
		got := hex.EncodeToString(digest.Sum(nil))
		if got != want {
			return errors.New("checksum mismatch for the downloaded Stockfish archive")
		}
	}

	u.setStage("extracting", 88, "Extracting Stockfish…")
	extractDir, err := os.MkdirTemp(tmpDir, "engine-extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(extractDir)
	binary, err := ExtractStockfish(archivePath, extractDir)
	if err != nil {
		return err
	}

	u.setStage("validating", 92, "Testing the downloaded Stockfish…")
	engineName, err := ValidateUCI(ctx, binary)
	if err != nil {
		return fmt.Errorf("downloaded Stockfish failed validation: %w", err)
	}

	u.setStage("installing", 96, "Installing "+engineName+"…")
	if _, err := u.layout.InstallBinary(binary, tag); err != nil {
		return fmt.Errorf("install Stockfish: %w", err)
	}
	if err := u.layout.SetCurrentVersion(tag); err != nil {
		return fmt.Errorf("activate Stockfish %s: %w", tag, err)
	}

	u.setStage("restarting", 98, "Starting Stockfish…")
	if u.onInstalled != nil {
		u.onInstalled(tag)
	}
	u.setStage("done", 100, "Stockfish "+tag+" installed and ready.")
	return nil
}

func (u *Updater) setStage(stage string, percent int, message string) {
	u.mu.Lock()
	u.status.Running = true
	u.status.Stage = stage
	u.status.Percent = percent
	u.status.Message = message
	if stage == "done" || stage == "error" {
		u.status.Running = false
	}
	if v, err := u.layout.CurrentVersion(); err == nil && v != "" {
		u.status.Version = v
	}
	u.mu.Unlock()
}

func (u *Updater) setMessage(message string) {
	u.mu.Lock()
	u.status.Message = message
	u.mu.Unlock()
}

func (u *Updater) download(ctx context.Context, url string, w io.Writer, expected int64) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "simple-chess/1.0")
	resp, err := u.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("download Stockfish: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download Stockfish: HTTP %d", resp.StatusCode)
	}
	total := expected
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	if total > maxArchiveSize {
		return 0, fmt.Errorf("Stockfish archive is unexpectedly large (%d bytes)", total)
	}
	pw := &progressWriter{w: w, total: total, u: u}
	n, err := io.Copy(pw, io.LimitReader(resp.Body, maxArchiveSize+1))
	if err != nil {
		return n, fmt.Errorf("download Stockfish: %w", err)
	}
	if n > maxArchiveSize {
		return n, errors.New("Stockfish archive exceeds the size limit")
	}
	return n, nil
}

type progressWriter struct {
	w     io.Writer
	total int64
	done  int64
	u     *Updater
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	percent := 0
	if p.total > 0 {
		percent = int(p.done * 85 / p.total)
	}
	var msg string
	if p.total > 0 {
		msg = fmt.Sprintf("Downloading Stockfish… %s / %s", humanBytes(p.done), humanBytes(p.total))
	} else {
		msg = fmt.Sprintf("Downloading Stockfish… %s", humanBytes(p.done))
	}
	p.u.mu.Lock()
	p.u.status.Percent = percent
	p.u.status.Message = msg
	p.u.mu.Unlock()
	return n, err
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func (u *Updater) fetchChecksum(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "simple-chess/1.0")
	resp, err := u.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch checksum: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch checksum: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	return ParseChecksum(string(data))
}

func (u *Updater) cachePath() string {
	return filepath.Join(u.layout.Dirs.Config, "stockfish-release.json")
}

func (u *Updater) saveReleaseCache(rel *Release) {
	data, err := json.Marshal(rel)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(u.layout.Dirs.Config, ".release-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return
	}
	tmp.Close()
	_ = os.Rename(name, u.cachePath())
}

func (u *Updater) loadReleaseCache() (*Release, error) {
	data, err := os.ReadFile(u.cachePath())
	if err != nil {
		return nil, err
	}
	var rel Release
	if err := json.Unmarshal(data, &rel); err != nil {
		return nil, err
	}
	if rel.TagName == "" || rel.Prerelease || rel.Draft {
		return nil, errors.New("cached release information is not a stable release")
	}
	return &rel, nil
}

func (u *Updater) discover(ctx context.Context) (*Release, bool, error) {
	rel, err := FetchLatestRelease(ctx, u.client, u.releaseURL)
	if err == nil {
		u.saveReleaseCache(rel)
		return rel, false, nil
	}
	if cached, cerr := u.loadReleaseCache(); cerr == nil {
		return cached, true, nil
	}
	return nil, false, err
}
