package engine

import (
	"bufio"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"
)

// tailBuffer is a bounded writer keeping only the last few KB of engine
// stderr, so a fatal engine error can be surfaced instead of discarded.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

const tailBufferLimit = 4096

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailBufferLimit {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-tailBufferLimit:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) tailText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// MoveTimeForNPS maps measured engine speed (nodes per second) to a thinking
// budget between 1 and 5 seconds: weaker hardware thinks briefly, stronger
// hardware thinks longer, within the adaptive range.
func MoveTimeForNPS(nps float64) time.Duration {
	const loNPS, hiNPS = 500_000.0, 8_000_000.0
	const loTime, hiTime = time.Second, 5 * time.Second
	if nps <= loNPS {
		return loTime
	}
	if nps >= hiNPS {
		return hiTime
	}
	frac := (nps - loNPS) / (hiNPS - loNPS)
	return loTime + time.Duration(frac*float64(hiTime-loTime))
}

// MoveTimeForCPUs is the fallback policy when calibration is unavailable.
func MoveTimeForCPUs(cpus int) time.Duration {
	switch {
	case cpus <= 2:
		return time.Second
	case cpus <= 4:
		return 2 * time.Second
	case cpus <= 8:
		return 3 * time.Second
	case cpus <= 16:
		return 4 * time.Second
	default:
		return 5 * time.Second
	}
}

// LogicalCPUCount is a variable so tests can simulate other machines.
var LogicalCPUCount = runtime.NumCPU

// lineReader reads engine output line by line without a size limit that
// could wedge on long info lines.
type lineReader struct {
	r *bufio.Reader
}

func newLineReader(r io.Reader) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(r, 64*1024)}
}

func (l *lineReader) readLine() (string, error) {
	var sb strings.Builder
	for {
		chunk, isPrefix, err := l.r.ReadLine()
		sb.Write(chunk)
		if err != nil {
			return "", err
		}
		if !isPrefix {
			return sb.String(), nil
		}
	}
}
