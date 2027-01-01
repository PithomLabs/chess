// Package server wires the chess game, the engine manager, the updaters and
// the embedded browser UI into a localhost-only HTTP application.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/corentings/chess/v2"

	"github.com/PithomLabs/chess/internal/engine"
	"github.com/PithomLabs/chess/internal/system"
	"github.com/PithomLabs/chess/internal/updater"
	"github.com/PithomLabs/chess/web"
)

// Options configures a Server.
type Options struct {
	Dirs    system.Dirs
	BaseCtx context.Context
	Port    int
	Logger  *log.Logger
}

// engineSlot is one catalogue engine's on-disk layout and updater.
type engineSlot struct {
	def     updater.EngineDef
	layout  updater.Layout
	updater *updater.Updater
}

// Server is the local chess application.
type Server struct {
	dirs      system.Dirs
	baseCtx   context.Context
	log       *log.Logger
	token     string
	indexHTML string

	game   *Game
	engine *engine.Manager
	slots  map[string]*engineSlot

	// engineMu guards the selection state below. selectedID is the
	// engine chosen for the next new game; activeID is the engine
	// playing the current game. They differ only between a selection
	// change (or an active-engine update) and the next new game.
	engineMu       sync.Mutex
	selectedID     string
	activeID       string
	pendingRestart bool

	listener net.Listener
	mux      *http.ServeMux

	searchMu     sync.Mutex
	searchCancel context.CancelFunc
}

// New creates the application, opening its loopback listener.
func New(opts Options) (*Server, error) {
	if opts.Logger == nil {
		opts.Logger = log.New(os.Stderr, "", log.LstdFlags)
	}
	if opts.BaseCtx == nil {
		opts.BaseCtx = context.Background()
	}
	if err := system.EnsureDirs(opts.Dirs); err != nil {
		return nil, err
	}
	token, err := newToken()
	if err != nil {
		return nil, fmt.Errorf("generate session token: %w", err)
	}
	indexHTML, err := fs.ReadFile(web.FS, "index.html")
	if err != nil {
		return nil, err
	}

	mem := system.ReadMemoryInfo()
	slots := make(map[string]*engineSlot, len(updater.Catalogue))
	for _, def := range updater.Catalogue {
		layout := updater.Layout{Dirs: opts.Dirs, EngineID: def.ID, BinaryName: def.BinaryName}
		slots[def.ID] = &engineSlot{
			def:     def,
			layout:  layout,
			updater: updater.New(def, layout, &http.Client{}),
		}
	}
	selectedID := loadPreferences(opts.Dirs).EngineID
	activeID, binary := "", ""
	if slot := slots[selectedID]; slot != nil {
		binary, _, _ = slot.layout.Installed()
		if binary != "" {
			activeID = selectedID
		}
	}
	if activeID == "" {
		for _, def := range updater.Catalogue {
			if bin, _, ok := slots[def.ID].layout.Installed(); ok {
				activeID, binary = def.ID, bin
				break
			}
		}
	}
	// A persisted game resumes against its original opponent, even if
	// the selection has since changed (selection normally applies only
	// at new-game boundaries, and a restore is not one).
	saved, savedFound, savedErr := loadSavedGame(opts.Dirs)
	if savedErr != nil {
		opts.Logger.Printf("saved game ignored: %v", savedErr)
	}
	if savedFound && saved.EngineID != "" {
		if slot := slots[saved.EngineID]; slot != nil {
			if bin, _, ok := slot.layout.Installed(); ok {
				activeID, binary = saved.EngineID, bin
			}
		}
	}
	eng := engine.New(
		binary,
		system.ThreadsFor(system.LogicalCPUs()),
		system.HashMBFor(mem.TotalMB, mem.AvailableMB),
	)

	s := &Server{
		dirs:       opts.Dirs,
		baseCtx:    opts.BaseCtx,
		log:        opts.Logger,
		token:      token,
		indexHTML:  string(indexHTML),
		game:       NewGame(chess.White),
		engine:     eng,
		slots:      slots,
		selectedID: selectedID,
		activeID:   activeID,
	}
	for _, slot := range slots {
		slot.updater.SetOnInstalled(s.onEngineInstalled)
	}
	if slot := slots[activeID]; slot != nil {
		s.game.SetOpponentName(slot.def.Name)
	}
	if savedFound {
		color := chess.White
		if saved.PlayerColor == "b" {
			color = chess.Black
		}
		if err := s.game.Restore(color, saved.Moves); err != nil {
			opts.Logger.Printf("restore saved game failed, starting fresh: %v", err)
			s.game.NewGame(chess.White)
		}
	}
	s.mux = s.routes()

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", opts.Port))
	if err != nil {
		return nil, fmt.Errorf("listen on localhost: %w", err)
	}
	s.listener = ln
	return s, nil
}

// URL is the address of the running application.
func (s *Server) URL() string { return "http://" + s.listener.Addr().String() }

// Addr is the listener address.
func (s *Server) Addr() string { return s.listener.Addr().String() }

// Handler returns the secured HTTP handler (also used by tests).
func (s *Server) Handler() http.Handler { return s.secure(s.mux) }

// Token returns the per-session CSRF token (used by tests and the page).
func (s *Server) Token() string { return s.token }

// Run serves until ctx is cancelled and shuts the engine down cleanly.
func (s *Server) Run() error {
	if s.engine.Binary() != "" {
		go func() {
			if err := s.engine.Start(s.baseCtx); err != nil {
				s.log.Printf("engine start failed: %v", err)
				return
			}
			s.maybeEngineMove()
		}()
	}

	hs := &http.Server{Handler: s.Handler()}
	go func() {
		<-s.baseCtx.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(ctx)
	}()

	err := hs.Serve(s.listener)
	s.cancelSearch()
	s.engine.Close()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	for _, sub := range []string{"css", "js", "vendor"} {
		subFS, err := fs.Sub(web.FS, sub)
		if err != nil {
			continue
		}
		mux.Handle("GET /"+sub+"/", http.StripPrefix("/"+sub+"/", http.FileServerFS(subFS)))
	}
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/engine/status", s.handleEngineStatus)
	mux.HandleFunc("POST /api/game/new", s.handleNewGame)
	mux.HandleFunc("POST /api/game/move", s.handleMove)
	mux.HandleFunc("POST /api/engine/update", s.handleUpdate)
	mux.HandleFunc("POST /api/engine/select", s.handleEngineSelect)
	return mux
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	page := strings.ReplaceAll(s.indexHTML, "{{TOKEN}}", s.token)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

// secure rejects requests with a foreign Host header (DNS rebinding), and
// state-changing requests without a matching Origin, session token and JSON
// content type (CSRF).
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !validHost(r.Host) {
			writeError(w, http.StatusForbidden, "invalid host")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		default:
			if !validOrigin(r) {
				writeError(w, http.StatusForbidden, "invalid origin")
				return
			}
			token := r.Header.Get("X-Chess-Token")
			if subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) != 1 {
				writeError(w, http.StatusForbidden, "invalid session token")
				return
			}
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func validHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	return isLoopbackHostname(host)
}

func isLoopbackHostname(host string) bool {
	host = strings.Trim(strings.ToLower(host), "[]")
	switch host {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func validOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || !isLoopbackHostname(u.Hostname()) {
		return false
	}
	if _, hostPort, err := net.SplitHostPort(r.Host); err == nil {
		if u.Port() != hostPort {
			return false
		}
	}
	return true
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
