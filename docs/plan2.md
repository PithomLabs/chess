## Architecture

- **Module** `github.com/PithomLabs/chess`, binary in `cmd/simple-chess/`.
- **Go stdlib HTTP server** bound to `127.0.0.1` on an ephemeral port; UI embedded with `go:embed`; browser opened via `xdg-open`, URL also printed. Graceful shutdown on SIGINT/SIGTERM (stop engine first).
- **Server-authoritative game** in memory: position, move history, player color, game generation. Rules via `corentings/chess/v2` (legality, castling, en passant, promotion, checkmate/stalemate/draws). Frontend `chess.js` (vendored, pinned, license kept) only highlights legal targets and renders.
- **Engine manager** (`internal/engine`): persistent Stockfish process, async UCI reader goroutine, option discovery, `isready/readyok`, FEN positions, `go movetime`, `bestmove` parsing, single-search mutex, `stop` + generation bump on new game, restart on crash, non-blocking HTTP.
- **Adaptive config**: Threads = clamp(NumCPU−1, 1, 8), Hash = clamp(RAM/16, 64 MB, 2 GB) applied only where the release exposes those options; short calibration search (~200 ms) estimates nps → 1–5 s thinking budget, CPU-tier fallback.
- **Updater** (`internal/updater`): latest stable release via GitHub API (cached; never hardcoded), asset by `runtime.GOARCH` (`stockfish-linux-<arch>-universal.tar.gz`), HTTPS download with progress, tar.gz extraction restricted to app dir (no absolute paths, `..`, or unsafe symlinks), explicit chmod, UCI validation, install to `engines/stockfish/<version>/`, atomic `current-version` switch, previous version kept for rollback. No shell scripts executed.
- **Data dir** `~/.local/share/simple-chess/` (config, engines, temp downloads). No root, no DB, no services.
- **API**: `GET /api/status`, `POST /api/game/new`, `POST /api/game/move`, `POST /api/engine/update`, `GET /api/engine/status`. CSRF token + strict Host/Origin checks on state-changing requests; no wildcard CORS; no filesystem/command endpoints.
- **UI**: title, engine status dot, board with coordinates, click + drag moves, legal-move dots, promotion picker, flip, New Game with White/Black choice, Download/Update button with progress bar, status/error line. Single screen, no clocks.

## Milestones

1. **M1 – Scaffold + UI + game**: git init, go.mod, main bootstrap, embedded board, moves, promotion, flip, new game, server-side rules, API + status polling.
2. **M2 – Engine**: UCI manager, adaptive Threads/Hash, calibration, auto-reply, cancellation, generation isolation, crash recovery.
3. **M3 – Updater**: release discovery, arch selection, download progress, safe extraction, validation, atomic install/rollback, UI wiring.
4. **M4 – Hardening + delivery**: fake-Stockfish unit tests, real-engine integration (`/usr/games/stockfish` and an actual `sf_19` download), `gofmt`, `go vet`, `go test ./...`, `-race`, headless-Chrome scripted UI check with screenshots, README + Makefile.

## Defaults I'll take unless you object

- No fallback to system-installed Stockfish; the app only uses its own managed engine (system binary used for tests only).
- Status/progress via polling (250–500 ms), no SSE/websockets.
- Unicode piece glyphs; MIT `LICENSE`; per-milestone git commits; `--no-open-browser` and `--data-dir` flags for testability.
- Engine cancelled and update serialized if you hit Update while Stockfish is thinking.
