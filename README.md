# Simple Chess

A minimal local chess application: a Go web server plus a small browser UI for
playing against the Stockfish or Reckless engine. Either engine can be
downloaded and updated from the interface, configured automatically from
detected hardware.

## Features

- Play as White or Black against Stockfish or Reckless; the human has unlimited time.
- Switch opponents from the panel; the change applies at the next new game.
- Full legal chess rules (castling, en passant, promotion, check, checkmate,
  stalemate and draws) are enforced by the server.
- Adaptive engine configuration derived from detected hardware.
- One-click engine download/update from the official releases, validated
  before activation, with the previous version preserved for rollback.
- Board flipping, click-to-move and drag-and-drop, legal move highlighting.
- One executable with the UI embedded; no database, no external services.

![Simple Chess — playing against Stockfish (left) and Reckless (right)](chess.png)

## Requirements

- Linux (developed and verified on Linux Mint).
- Go 1.24 or newer, only to build from source.
- A modern browser.
- Internet access only when installing or updating an engine.

## Build

```sh
make build        # or: go build -o simple-chess ./cmd/simple-chess
```

## Run

```sh
./simple-chess
```

The app starts a localhost-only server, opens it in your default browser and
prints the URL as a fallback.

Flags:

| Flag | Meaning |
| --- | --- |
| `--port N` | Use a fixed port (default: a random free port) |
| `--data-dir DIR` | Override the application data directory |
| `--no-open-browser` | Do not launch a browser |

## Installing an engine

Pick an opponent in the panel (**Opponent** select), then click the download
button. The app:

1. Discovers the latest stable release from the engine's official GitHub
   releases (prereleases are never used).
2. Selects the Linux binary for your architecture and CPU — Stockfish's
   universal build, or Reckless's AVX-512/AVX2/generic build (Reckless is
   x86-64 only).
3. Downloads it with progress, verifies its SHA-256 checksum, extracts it
   safely and tests it over UCI.
4. Installs it into the data directory. It becomes your opponent at the
   next new game; the game in progress is never interrupted.

Updating uses the same button. A new engine is never activated before it
passes its UCI test, and the previous working version is kept on disk. If
the selected engine is not installed when a new game starts, an installed
engine plays instead and the panel says so.

## Data directory

`~/.local/share/simple-chess/` (or `$XDG_DATA_HOME/simple-chess`):

```
engines/stockfish/<version>/stockfish   installed engines (old versions kept)
engines/stockfish/current-version       active version tag
engines/reckless/<version>/reckless     Reckless, same layout
engines/reckless/current-version
config/stockfish-release.json           cached release information (per engine)
config/reckless-release.json
config/settings.json                    opponent selected for the next game
tmp/                                   downloads in progress
```

No root access or system-wide installation is needed.

## Engine configuration

The app detects logical CPUs and memory and applies sensible UCI settings:

- `Threads`: logical CPUs minus one, clamped to 1–8.
- `Hash`: about 1/16 of RAM, clamped to 64 MB–2 GB and respecting available
  memory.
- Thinking time: a short startup calibration search measures engine speed and
  maps it to a 1–5 second budget per move (CPU-count policy as fallback).

Only options actually advertised by the installed engine are applied. Both\nStockfish and Reckless expose `Threads` and `Hash`.

## Development

```sh
make check                     # go vet + go test + race detector
go test ./...                  # unit and API tests (fake UCI engine)
CHESS_STOCKFISH_BIN=/usr/games/stockfish go test ./internal/engine -run RealStockfish
make build && ./simple-chess --no-open-browser --data-dir /tmp/chess-dev
node scripts/ui-check.mjs http://127.0.0.1:<port> ui-check.png   # headless Chrome
```

The UI check drives the real page in headless Chrome over the DevTools
protocol (no npm dependencies) and saves a screenshot.

## Architecture

```
cmd/simple-chess/      entry point, flags, browser launch
internal/server/       HTTP API, game state, CSRF/host protection
internal/engine/       Stockfish UCI process manager, adaptive policy
internal/updater/      release discovery, safe download/extract/validate
internal/system/       XDG directories, CPU/memory detection
web/                   embedded HTML/CSS/JS, vendored chess.js
```

The Go server is authoritative for the game. The browser mirrors the position
with chess.js for rendering and legal-move highlighting. Engine searches are
tagged with a game generation and search sequence so a late reply can never
modify a restarted game.

## Security

- The server binds to `127.0.0.1` only.
- `Host` and `Origin` are validated; state-changing requests require a
  per-session token and JSON content type.
- Downloads use HTTPS from the official engine releases; archives are
  extracted with path-traversal and symlink protection; no shell scripts from
  downloads are ever executed. Engines are downloaded at runtime from their
  official releases (Stockfish GPL-3.0, Reckless AGPL-3.0), never bundled.

## License

MIT. The vendored chess.js is BSD-2-Clause (see
`web/vendor/CHESS_JS_LICENSE`). Stockfish itself is downloaded at runtime and
is GPL-3.0.
