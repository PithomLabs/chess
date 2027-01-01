package updater

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// ValidateUCI runs the candidate binary, performs the UCI handshake and a
// readiness check, and returns the engine identity. The engine's reported
// name must start with expectedPrefix. This proves the binary is
// executable on this machine before it is ever activated.
func ValidateUCI(ctx context.Context, binary, expectedPrefix string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary) // #nosec G204 -- candidate binary is validated before activation and never comes from HTTP input
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("candidate engine does not run: %w", err)
	}
	defer func() {
		_, _ = io.WriteString(stdin, "quit\n")
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	send := func(s string) error {
		_, err := io.WriteString(stdin, s+"\n")
		return err
	}

	if err := send("uci"); err != nil {
		return "", err
	}
	var name string
	deadline := time.Now().Add(20 * time.Second)
	for {
		if time.Now().After(deadline) {
			return "", fmt.Errorf("engine did not answer the UCI handshake")
		}
		if !sc.Scan() {
			return "", fmt.Errorf("engine closed its output during the UCI handshake: %v", sc.Err())
		}
		line := sc.Text()
		if strings.HasPrefix(line, "id name ") {
			name = strings.TrimSpace(strings.TrimPrefix(line, "id name "))
		}
		if line == "uciok" {
			break
		}
	}
	if name == "" || !strings.HasPrefix(name, expectedPrefix) {
		return "", fmt.Errorf("downloaded binary does not identify as %s (got %q)", expectedPrefix, name)
	}
	if err := send("isready"); err != nil {
		return "", err
	}
	for {
		if !sc.Scan() {
			return "", fmt.Errorf("engine closed its output during the readiness check")
		}
		if sc.Text() == "readyok" {
			break
		}
	}
	return name, nil
}
