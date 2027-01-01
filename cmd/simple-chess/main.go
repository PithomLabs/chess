// Command simple-chess runs a local chess application where a human plays
// against a UCI chess engine (Stockfish or Reckless) in the browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/PithomLabs/chess/internal/server"
	"github.com/PithomLabs/chess/internal/system"
)

func main() {
	var (
		dataDir   = flag.String("data-dir", "", "application data directory (default: XDG data directory)")
		port      = flag.Int("port", 0, "localhost port (0 picks a free port)")
		noBrowser = flag.Bool("no-open-browser", false, "do not open the web interface in a browser")
	)
	flag.Parse()

	root := *dataDir
	if root == "" {
		d, err := system.DefaultDataDir()
		if err != nil {
			fatal(err)
		}
		root = d
	}
	dirs := system.ResolveDirs(root)
	if err := system.EnsureDirs(dirs); err != nil {
		fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := log.New(os.Stdout, "", log.LstdFlags)
	srv, err := server.New(server.Options{Dirs: dirs, BaseCtx: ctx, Port: *port, Logger: logger})
	if err != nil {
		fatal(err)
	}

	url := srv.URL()
	fmt.Printf("Simple Chess is running at %s\n", url)
	fmt.Println("Press Ctrl+C to quit.")
	if !*noBrowser {
		if err := openBrowser(url); err != nil {
			logger.Printf("could not open a browser: %v (open %s manually)", err, url)
		}
	}
	if err := srv.Run(); err != nil {
		fatal(err)
	}
}

func openBrowser(url string) error {
	for _, candidate := range browserCandidates() {
		if _, err := exec.LookPath(candidate[0]); err != nil {
			continue
		}
		cmd := exec.Command(candidate[0], append(candidate[1:], url)...)
		if err := cmd.Start(); err != nil {
			continue
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	return errors.New("no browser opener found")
}

func browserCandidates() [][]string {
	return [][]string{
		{"xdg-open"},
		{"sensible-browser"},
		{"x-www-browser"},
		{"firefox"},
		{"google-chrome"},
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "simple-chess:", err)
	os.Exit(1)
}
