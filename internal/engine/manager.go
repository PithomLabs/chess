// Package engine manages a persistent UCI engine process over the UCI
// protocol: startup handshake, option discovery, adaptive configuration,
// searches, cancellation and crash recovery.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotRunning is returned when an operation needs a live engine.
	ErrNotRunning = errors.New("engine is not running")
	// ErrNoBinary is returned when no engine executable is configured.
	ErrNoBinary = errors.New("engine binary is not installed")
	// ErrCrashed is returned when the engine process exits unexpectedly.
	ErrCrashed = errors.New("engine process exited unexpectedly")
)

// Option is one UCI option advertised by the engine.
type Option struct {
	Name    string
	Type    string
	Default string
	Min     int
	Max     int
}

// Info is the identity reported by the engine.
type Info struct {
	Name    string
	Version string
}

// Snapshot is a point-in-time, lock-free view of the engine state that is
// safe to serve over HTTP (it contains no filesystem paths).
type Snapshot struct {
	Running    bool    `json:"running"`
	Name       string  `json:"name"`
	Threads    int     `json:"threads"`
	HashMB     int     `json:"hashMB"`
	MoveTimeMS int     `json:"moveTimeMS"`
	NPS        float64 `json:"nps"`
	LastError  string  `json:"lastError,omitempty"`
}

// Manager owns a single engine process.
type Manager struct {
	opMu sync.Mutex // serializes UCI operations (init, search, restart)

	mu       sync.Mutex // protects the fields below
	binary   string
	threads  int
	hashMB   int
	moveTime time.Duration
	nps      float64

	cmd     *exec.Cmd
	stdin   io.WriteCloser
	lines   chan string
	waitCh  chan struct{}
	running bool

	opts    map[string]Option
	info    Info
	lastErr string
}

// New creates a manager for the given engine binary. The binary may be
// empty until an engine has been installed; threads and hashMB are the
// adaptive configuration to apply when the engine starts.
func New(binary string, threads, hashMB int) *Manager {
	return &Manager{
		binary:  binary,
		threads: threads,
		hashMB:  hashMB,
		opts:    map[string]Option{},
	}
}

// Binary returns the configured engine executable path.
func (m *Manager) Binary() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.binary
}

// MoveTime returns the calibrated thinking budget, falling back to a
// CPU-count policy when calibration has not produced a value.
func (m *Manager) MoveTime() time.Duration {
	m.mu.Lock()
	mt := m.moveTime
	m.mu.Unlock()
	if mt > 0 {
		return mt
	}
	return MoveTimeForCPUs(LogicalCPUCount())
}

// Snapshot returns a consistent view of the manager state.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Snapshot{
		Running:    m.running,
		Name:       m.info.Name,
		Threads:    m.threads,
		HashMB:     m.hashMB,
		MoveTimeMS: int(m.moveTime.Milliseconds()),
		NPS:        m.nps,
		LastError:  m.lastErr,
	}
}

// Options returns a copy of the discovered UCI options (used by tests and
// diagnostics).
func (m *Manager) Options() map[string]Option {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]Option, len(m.opts))
	for k, v := range m.opts {
		out[k] = v
	}
	return out
}

// Start launches the engine and performs the UCI handshake. It is a no-op
// when the engine is already running.
func (m *Manager) Start(ctx context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.startLocked(ctx)
}

// Restart stops the current process (if any), switches to binary and starts
// a fresh one. An empty binary keeps the current executable.
func (m *Manager) Restart(ctx context.Context, binary string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stopLocked()
	if binary != "" {
		m.mu.Lock()
		m.binary = binary
		m.mu.Unlock()
	}
	return m.startLocked(ctx)
}

// Close shuts the engine down gracefully.
func (m *Manager) Close() {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.stopLocked()
}

func (m *Manager) startLocked(ctx context.Context) error {
	m.mu.Lock()
	binary := m.binary
	running := m.running
	m.mu.Unlock()
	if binary == "" {
		return ErrNoBinary
	}
	if running {
		return nil
	}

	cmd := exec.Command(binary) // #nosec G204 -- path is controlled by the application, never by HTTP input
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("engine stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("engine stdout: %w", err)
	}
	// Capture stderr (bounded) instead of discarding it: fatal engine
	// errors (e.g. Stockfish's CRITICAL ERROR) otherwise surface only
	// as a bare "exit status 1".
	stderrBuf := &tailBuffer{}
	cmd.Stderr = stderrBuf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start engine: %w", err)
	}

	lines := make(chan string, 128)
	waitCh := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.stdin = stdin
	m.lines = lines
	m.waitCh = waitCh
	m.running = true
	m.opts = map[string]Option{}
	m.info = Info{}
	m.lastErr = ""
	m.mu.Unlock()

	go func() {
		defer close(lines)
		br := newLineReader(stdout)
		for {
			line, err := br.readLine()
			if err != nil {
				return
			}
			lines <- line
		}
	}()
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		m.running = false
		m.stdin = nil
		m.cmd = nil
		if err != nil {
			m.lastErr = "engine process exited: " + err.Error()
			if tail := stderrBuf.tailText(); tail != "" {
				m.lastErr += ": " + tail
			}
		}
		m.mu.Unlock()
		close(waitCh)
	}()

	initCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	if err := m.send("uci"); err != nil {
		m.stopLocked()
		return err
	}
	for {
		line, err := m.readLine(initCtx)
		if err != nil {
			m.stopLocked()
			return fmt.Errorf("UCI handshake: %w", err)
		}
		switch {
		case strings.HasPrefix(line, "id name "):
			name := strings.TrimSpace(strings.TrimPrefix(line, "id name "))
			info := Info{Name: name}
			if fields := strings.Fields(name); len(fields) > 1 {
				info.Version = fields[1]
			}
			m.mu.Lock()
			m.info = info
			m.mu.Unlock()
		case strings.HasPrefix(line, "option "):
			if opt, ok := parseOptionLine(line); ok {
				m.mu.Lock()
				m.opts[opt.Name] = opt
				m.mu.Unlock()
			}
		case line == "uciok":
		}
		if line == "uciok" {
			break
		}
	}

	m.applySpinLocked("Threads", m.Threads())
	m.applySpinLocked("Hash", m.HashMB())
	if _, ok := m.Options()["MultiPV"]; ok {
		_ = m.send("setoption name MultiPV value 1")
	}
	if _, ok := m.Options()["Ponder"]; ok {
		_ = m.send("setoption name Ponder value false")
	}

	if err := m.send("isready"); err != nil {
		m.stopLocked()
		return err
	}
	for {
		line, err := m.readLine(initCtx)
		if err != nil {
			m.stopLocked()
			return fmt.Errorf("engine readiness: %w", err)
		}
		if line == "readyok" {
			break
		}
	}

	m.calibrateLocked(ctx)
	return nil
}

// Threads returns the configured thread count.
func (m *Manager) Threads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.threads
}

// HashMB returns the configured transposition-table size.
func (m *Manager) HashMB() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hashMB
}

func (m *Manager) applySpinLocked(name string, value int) {
	m.mu.Lock()
	opt, ok := m.opts[name]
	m.mu.Unlock()
	if !ok {
		return
	}
	if opt.Type == "spin" {
		if opt.Min != 0 && value < opt.Min {
			value = opt.Min
		}
		if opt.Max != 0 && value > opt.Max {
			value = opt.Max
		}
	}
	_ = m.send(fmt.Sprintf("setoption name %s value %d", name, value))
}

// calibrateLocked measures engine speed with a short fixed-node search and
// derives the adaptive thinking budget. Failures are non-fatal. The node
// count is large enough that fixed startup overhead does not dominate
// the measurement (at 20k nodes Reckless measured 264k NPS against a
// sustained ~2-3M, pinning it to the 1s floor).
func (m *Manager) calibrateLocked(ctx context.Context) {
	const nodes = 500000
	if err := m.send("position startpos"); err != nil {
		return
	}
	start := time.Now()
	if err := m.send(fmt.Sprintf("go nodes %d", nodes)); err != nil {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		line, err := m.readLine(cctx)
		if err != nil {
			if cctx.Err() != nil {
				m.drainBestmove()
			}
			return
		}
		if strings.HasPrefix(line, "bestmove") {
			break
		}
	}
	elapsed := time.Since(start).Seconds()
	if elapsed <= 0 {
		return
	}
	nps := float64(nodes) / elapsed
	m.mu.Lock()
	m.nps = nps
	m.moveTime = MoveTimeForNPS(nps)
	m.mu.Unlock()
}

// Search asks the engine for the best move in the given FEN position,
// waiting at most movetime. Cancelling ctx stops the search and discards
// its result. The fen argument may carry a UCI " moves ..." suffix.
func (m *Manager) Search(ctx context.Context, fen string, movetime time.Duration) (string, error) {
	best, _, err := m.search(ctx, fen, movetime, 1)
	return best, err
}

// SearchCandidates additionally collects up to lines MultiPV candidate
// moves with their scores, ordered by MultiPV index. When the engine
// reports no usable MultiPV lines (or does not advertise the option),
// candidates is empty and best is the plain best move.
func (m *Manager) SearchCandidates(ctx context.Context, fen string, movetime time.Duration, lines int) (string, []ScoredMove, error) {
	if lines < 1 {
		lines = 1
	}
	return m.search(ctx, fen, movetime, lines)
}

func (m *Manager) search(ctx context.Context, fen string, movetime time.Duration, multipv int) (string, []ScoredMove, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	running := m.running
	m.mu.Unlock()
	if !running {
		if err := m.startLocked(ctx); err != nil {
			return "", nil, err
		}
	}
	if movetime <= 0 {
		movetime = MoveTimeForCPUs(LogicalCPUCount())
	}

	setMultiPV := func(n int) {
		if multipv > 1 {
			if _, ok := m.Options()["MultiPV"]; ok {
				_ = m.send(fmt.Sprintf("setoption name MultiPV value %d", n))
			}
		}
	}
	if multipv > 1 {
		setMultiPV(multipv)
	}

	if err := m.send("position fen " + fen); err != nil {
		setMultiPV(1)
		return "", nil, err
	}
	if err := m.send(fmt.Sprintf("go movetime %d", movetime.Milliseconds())); err != nil {
		setMultiPV(1)
		return "", nil, err
	}
	candidates := map[int]pvCandidate{}
	for {
		line, err := m.readLine(ctx)
		if err != nil {
			if ctx.Err() != nil {
				m.drainBestmove()
				setMultiPV(1)
				return "", nil, ctx.Err()
			}
			return "", nil, err
		}
		if multipv > 1 {
			if idx, cand, ok := parseMultiPVLine(line); ok {
				candidates[idx] = cand
			}
		}
		if strings.HasPrefix(line, "bestmove") {
			fields := strings.Fields(line)
			if len(fields) < 2 || fields[1] == "(none)" {
				setMultiPV(1)
				return "", nil, errors.New("engine reported no move")
			}
			setMultiPV(1)
			return fields[1], scoredMoves(candidates), nil
		}
	}
}

// drainBestmove sends stop and consumes output until the pending bestmove is
// received, keeping the protocol in sync after a cancelled search.
func (m *Manager) drainBestmove() {
	if err := m.send("stop"); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		line, err := m.readLine(ctx)
		if err != nil {
			return
		}
		if strings.HasPrefix(line, "bestmove") {
			return
		}
	}
}

func (m *Manager) send(cmd string) error {
	m.mu.Lock()
	stdin := m.stdin
	m.mu.Unlock()
	if stdin == nil {
		return ErrNotRunning
	}
	if _, err := io.WriteString(stdin, cmd+"\n"); err != nil {
		return fmt.Errorf("send %q: %w", cmd, err)
	}
	return nil
}

// readLine returns the next engine output line, honouring ctx cancellation
// and detecting a dead process (closed output stream).
func (m *Manager) readLine(ctx context.Context) (string, error) {
	m.mu.Lock()
	lines := m.lines
	m.mu.Unlock()
	if lines == nil {
		return "", ErrNotRunning
	}
	select {
	case line, ok := <-lines:
		if !ok {
			return "", ErrCrashed
		}
		return line, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (m *Manager) stopLocked() {
	m.mu.Lock()
	stdin := m.stdin
	waitCh := m.waitCh
	running := m.running
	m.mu.Unlock()
	if !running || waitCh == nil {
		return
	}
	if stdin != nil {
		_, _ = io.WriteString(stdin, "quit\n")
		_ = stdin.Close()
	}
	select {
	case <-waitCh:
	case <-time.After(3 * time.Second):
		m.mu.Lock()
		cmd := m.cmd
		m.mu.Unlock()
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-waitCh:
		case <-time.After(3 * time.Second):
		}
	}
}

func parseOptionLine(line string) (Option, bool) {
	rest, ok := strings.CutPrefix(line, "option name ")
	if !ok {
		return Option{}, false
	}
	name, tail, ok := strings.Cut(rest, " type ")
	if !ok {
		return Option{}, false
	}
	fields := strings.Fields(tail)
	if len(fields) == 0 {
		return Option{}, false
	}
	opt := Option{Name: name, Type: fields[0]}
	for i := 1; i+1 < len(fields); i++ {
		switch fields[i] {
		case "default":
			opt.Default = fields[i+1]
		case "min":
			opt.Min, _ = strconv.Atoi(fields[i+1])
		case "max":
			opt.Max, _ = strconv.Atoi(fields[i+1])
		}
	}
	return opt, true
}
