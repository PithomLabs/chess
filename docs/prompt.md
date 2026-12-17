Use the following as the implementation prompt for your coding agent. It gives the agent broad autonomy to make architectural decisions, implement the application, test it, fix defects, and deliver a working result without repeatedly asking for approval.

# Autonomous Implementation: Minimal Go + Stockfish Chess Web Application

## 1. Mission

Build a complete, working, extremely minimal chess application using Go and a local web interface.

The application must allow one human player to play chess against the Stockfish engine. It is intended to run locally on Linux Mint and open its interface automatically in the user's default web browser.

The goal is a small, reliable, pleasant-to-use application with minimal dependencies and minimal operational complexity.

**You are authorized to make implementation and technical decisions autonomously within this specification.**

Do not stop to ask for approval for ordinary technical decisions, implementation details, dependency choices, testing strategies, or non-structural problems.

Implement, test, investigate, fix, and improve the result until the acceptance criteria are satisfied.

## 2. Non-negotiable product requirements

### Application

1. Linux Mint is the only required operating-system target for v1.
2. The application must be web-based, not a desktop GUI application.
3. Go must power the local backend.
4. The frontend must be extremely simple.
5. The application must launch from one Go executable.
6. The application must automatically open in the default browser.
7. It must work entirely on the local computer.
8. No accounts, authentication services, databases, or cloud services are needed.
9. No Docker requirement for end users.
10. No Electron, Tauri, React, Vue, or other unnecessary frontend framework.

### Chess functionality

1. Human versus Stockfish only.
2. Human plays White by default.
3. Allow selecting Black when starting a new game.
4. Allow flipping the board independently of player color.
5. Support all legal chess moves.
6. Support castling, en passant, and pawn promotion.
7. Correctly handle check, checkmate, stalemate, and draws.
8. No visible chess clock or human move deadline.
9. Stockfish automatically makes its move after thinking.
10. No move-history panel or advanced analysis interface is necessary.

### Stockfish

1. Provide a Download / Update Stockfish button.
2. Retrieve the latest official stable Stockfish release dynamically.
3. Detect the computer architecture and select the appropriate Linux binary.
4. Download and configure Stockfish automatically.
5. Preserve the previously working installation until the new version is validated.
6. Configure engine parameters automatically using detected hardware capabilities.
7. No manually configured engine settings are required in v1.
8. The engine must operate as a local native process, not through a remote service.

Do not hardcode a particular Stockfish version as the latest version.

Always determine the latest stable release from an authoritative official Stockfish distribution source.

## 3. Architecture

Implement the simplest architecture that meets the requirements.

Preferred architecture:

- Backend: Go standard library HTTP server.
- Frontend: HTML, CSS, vanilla JavaScript.
- Chess rules: chess.js.
- Board: Minimal custom chessboard.
- Engine: Native Stockfish Linux executable.
- Engine protocol: UCI.
- Backend/frontend communication: Local HTTP and JSON.
- Static assets: Embedded into the Go executable using go:embed.
- Storage: Local filesystem.
- Database: None.

Avoid unnecessary abstractions, frameworks, services, and dependencies.

A reasonable project structure:

```
simple-chess/
├── cmd/
│   └── simple-chess/
│       └── main.go
├── internal/
│   ├── server/
│   ├── engine/
│   ├── updater/
│   └── system/
├── web/
│   ├── index.html
│   ├── css/
│   ├── js/
│   └── vendor/
├── go.mod
├── README.md
├── LICENSE
└── Makefile
```

You may adjust this structure if the existing repository or a demonstrably simpler design justifies doing so.

Keep the architecture small and maintainable.

The frontend must work without accessing third-party CDNs. Vendor the required chess.js distribution locally, pin its version, and retain its applicable license notices.

## 4. Local application lifecycle

On execution:

1. Determine the appropriate application data directory using Linux XDG conventions.
2. Create required directories.
3. Start the Go HTTP server.
4. Bind exclusively to 127.0.0.1.
5. Select an available local port.
6. Open the application URL in the default browser using the Linux desktop's browser-opening mechanism.
7. Print the application URL in the terminal as a fallback.
8. Handle normal process termination gracefully.

The user should not need to start a separate database, web server, or Stockfish service.

The application must remain usable even when Stockfish has not yet been downloaded. In that situation, display a clear message explaining that Stockfish needs installation and expose the Download Stockfish button.

Use a sensible application data location, such as:

```
~/.local/share/simple-chess/
```

Suggested engine layout:

```
~/.local/share/simple-chess/
└── engines/
    └── stockfish/
        ├── <version>/
        │   └── stockfish
        └── current-version
```

Keep configuration and temporary downloads in the application data directory.

No root permissions or system-wide installation should be necessary.

## 5. Stockfish engine management

Implement a proper UCI process manager.

Responsibilities:

- Locate the installed Stockfish binary.
- Start the engine process.
- Perform the UCI initialization handshake.
- Discover supported engine options.
- Configure Threads and Hash where supported.
- Use isready and wait for readyok.
- Send position information using FEN.
- Start searches.
- Parse bestmove responses.
- Handle engine termination and unexpected errors.
- Restart the engine safely when necessary.
- Prevent simultaneous searches against the same engine instance.
- Shut down the engine gracefully.

Use a persistent engine process rather than creating a new Stockfish process for every move.

The engine manager must not block unrelated HTTP requests while Stockfish is thinking.

Use appropriate goroutines, channels, context cancellation, and synchronization.

Do not assume that the engine responds instantly. Implement proper handling of asynchronous UCI output.

### Adaptive engine configuration

Detect:

- Logical CPU count.
- System memory.
- Available memory where practical.
- Supported Stockfish engine options.

Recommended initial defaults:

| Parameter    | Initial policy                               |
| ------------ | -------------------------------------------- |
| Threads      | Logical CPUs minus one, minimum 1, maximum 8 |
| Hash         | Approximately 1/16 of physical RAM           |
| Minimum Hash | 64 MB where memory permits                   |
| Maximum Hash | 2 GB                                         |
| MultiPV      | 1                                            |
| Ponder       | Disabled                                     |

These are initial policies, not unconditional hardcoded values. Respect the machine's available memory and any constraints imposed by the engine.

Discover UCI options dynamically rather than assuming every Stockfish release exposes an identical set.

### Adaptive thinking

The human player has unlimited time to make moves.

There are no clocks, flag falls, or chess time controls.

Stockfish should select an appropriate automatic thinking duration based on detected device capabilities.

Use a sensible initial adaptive range of approximately 1–5 seconds per move.

A reasonable hardware policy is:

- Lower-powered hardware: shorter thinking duration.
- Mid-range hardware: moderate thinking duration.
- Higher-performance hardware: longer thinking duration.

You may improve this policy using an actual Stockfish performance calibration, provided calibration does not introduce a lengthy startup delay.

Use UCI search commands with an appropriate adaptive move duration.

The engine must automatically make its move once its search completes.

Do not expose complex thinking-time settings in the UI.

## 6. Stockfish download and updater

This is an important first-class feature.

The user should be able to install or update Stockfish using one button.

Implement the following workflow:

1. Discover the latest official stable Stockfish release.
2. Resolve the appropriate Linux binary for the detected architecture.
3. Download the release.
4. Report download progress.
5. Extract the archive safely.
6. Verify the binary architecture and executable permissions.
7. Perform an actual UCI initialization and readiness test.
8. Install the validated binary into a version-specific directory.
9. Atomically update the active-version reference.
10. Restart or initialize the engine.
11. Report success and the installed version.

Security and reliability requirements:

- Use HTTPS.
- Use official Stockfish distribution sources.
- Do not execute unverified downloaded shell scripts.
- Verify published checksums or signatures when provided.
- Restrict extraction to the intended application directory.
- Prevent archive path traversal and unsafe symlink extraction.
- Set executable permissions explicitly.
- Never delete the existing working version before validating its replacement.
- Preserve the previous installation for rollback.
- Handle interrupted downloads safely.
- Prevent concurrent update operations.
- Do not claim an update succeeded until the new engine passes its UCI test.

Do not silently download or replace the engine on every application launch.

The user explicitly controls installation and updating through the button.

When an update fails, preserve the current working engine and explain the problem.

If the computer is offline, the application should still work with its previously installed engine.

## 7. User interface

The entire application should fit comfortably into one browser screen.

The interface should contain only:

1. Application title.
2. Chessboard.
3. Current game status.
4. New Game button.
5. Flip Board button.
6. Download / Update Stockfish button.
7. Minimal engine status indicator.

The board must:

- Display all 64 squares.
- Use clear, attractive chess pieces.
- Support clicking and dragging pieces.
- Highlight legal destinations.
- Display the currently selected piece.
- Support pawn promotion.
- Flip orientation properly.
- Display coordinates appropriately.

The interface must be responsive and usable at normal desktop browser sizes.

Do not add:

- Online multiplayer.
- User accounts.
- Ratings.
- Chess clocks.
- Opening databases.
- Cloud APIs.
- Chat.
- Advanced analysis panels.
- Multiple engine configuration screens.
- Themes or elaborate customization.
- Advertisements.
- Unnecessary navigation.

The purpose is to play chess immediately, not operate a chess platform.

## 8. Backend/API design

Create a small, explicit API.

Suggested endpoints:

```
GET  /api/status
POST /api/game/new
POST /api/engine/move
POST /api/engine/update
GET  /api/engine/status
```

Adjust endpoints where necessary to simplify the design.

Requirements:

- Validate request payloads.
- Return meaningful errors.
- Prevent simultaneous conflicting engine operations.
- Do not expose filesystem paths or sensitive internal errors unnecessarily.
- Ensure engine moves are checked against the current position before application by the frontend.
- Do not allow an engine response from a stale game to modify a subsequently restarted game.

Use a game generation identifier or equivalent cancellation mechanism to handle the following situation:

1. Stockfish is thinking.
2. The user starts a new game.
3. The old Stockfish search finishes.
4. The old result must not be applied to the new game.

Security requirements:

- Bind exclusively to loopback.
- Do not enable unrestricted CORS.
- Validate Host and Origin for state-changing requests.
- Implement appropriate CSRF protection.
- Do not expose unrestricted filesystem or process-execution APIs.
- Do not provide endpoints that execute arbitrary commands.

This is a local application, but local HTTP endpoints must still be protected against unwanted cross-origin browser requests.

## 9. Reliability and error handling

Handle at least:

- Stockfish not installed.
- Stockfish executable missing.
- Unsupported architecture.
- Network unavailable.
- Download failure.
- Invalid release archive.
- Failed UCI initialization.
- Engine process crash.
- Invalid engine response.
- Engine search cancellation.
- User restarting during engine search.
- Browser refreshing.
- Application restarting.
- Memory configuration failure.
- No available browser opener.

Never leave the application in a permanently loading or unusable state following an engine failure.

Display useful error messages without exposing implementation internals.

## 10. Autonomous implementation instructions

Operate as the responsible senior engineer.

You have broad authority over implementation decisions within the product requirements.

Follow this sequence:

### Stage A — Inspect

- Inspect the current working directory and repository.
- Read existing project instructions, README, AGENTS.md, and relevant development conventions.
- Identify existing code that can be reused.
- Understand the current build and test environment.
- Establish the starting Git status.
- Preserve existing work.

Do not assume the repository is empty.

If no suitable repository exists, scaffold the project in the designated working directory.

### Stage B — Design and implement

Make the necessary implementation decisions yourself.

Do not produce a lengthy planning document instead of building the product.

Implement in dependency order:

1. Go application bootstrap.
2. Embedded frontend and local HTTP server.
3. Chessboard and game rules.
4. UCI engine process manager.
5. Engine configuration and adaptive thinking.
6. Stockfish download and update.
7. Browser integration.
8. Error handling and lifecycle management.
9. Documentation and packaging.

### Stage C — Verify

Write tests for:

- UCI process management.
- Engine initialization.
- Engine search and bestmove parsing.
- Engine cancellation.
- Game generation isolation.
- Download and archive validation.
- Atomic installation and rollback.
- Hardware detection.
- API validation.
- Frontend chess rules.
- Promotion.
- Castling.
- En passant.
- Checkmate.
- Stalemate.
- Draw conditions.
- Board flipping.

Use a fake Stockfish executable for deterministic unit and lifecycle tests.

When a real Stockfish binary is available, run actual engine integration tests.

Run:

```
gofmt
go vet ./...
go test ./...
```

Also run the race detector and appropriate frontend/browser tests where feasible.

Build and execute the actual application, not just its individual packages.

Do not treat successful compilation as proof that the application works.

### Stage D — Adversarial review

Review your own implementation as an independent security and reliability reviewer.

Specifically investigate:

- UCI deadlocks.
- Goroutine leaks.
- Stale engine responses.
- Data races.
- Unsafe archive extraction.
- Partial downloads.
- Failed updates destroying working installations.
- Engine resource exhaustion.
- Incorrect legal move handling.
- Localhost security weaknesses.
- Browser-refresh behavior.
- Startup/shutdown problems.

Fix the findings you can reproduce or substantiate.

Repeat the relevant tests after fixes.

### Stage E — Final delivery

Provide:

1. What was implemented.
2. Final project architecture.
3. Exact build and launch instructions.
4. How Stockfish installation and updating work.
5. Test commands and actual results.
6. Linux Mint compatibility verification.
7. Known limitations, if any.
8. Any remaining blockers with concrete evidence.

Include a README that lets the owner build and use the application without needing to understand its internals.

Provide the simplest possible user workflow, ideally:

```
./simple-chess
```

The executable should start the local server and open the browser.

## 11. Autonomy and escalation policy

This is an implementation assignment, not a request for another proposal.

You should continue autonomously through implementation, testing, debugging, and final verification.

You are authorized to:

- Choose suitable dependencies.
- Create and modify source files.
- Add tests.
- Refactor your own implementation.
- Fix defects.
- Improve error handling.
- Run local builds and tests.
- Download public dependencies and official Stockfish releases.
- Create documentation.
- Make reasonable design decisions without waiting for approval.

Do not repeatedly ask the owner about minor decisions.

Use conservative, reversible defaults wherever requirements leave room for interpretation.

Do not broaden the scope or introduce unnecessary product features.

Stop and escalate only when genuinely blocked by something requiring owner authorization, unavailable credentials, an unavoidable destructive operation, or a structural decision that cannot be resolved within the stated product requirements.

Do not force-push, overwrite unrelated user work, delete existing project data, or change remote repository settings.

If a test or integration cannot be performed, report it explicitly rather than fabricating a successful result.

Do not declare completion while critical acceptance criteria remain unverified.

## 12. Definition of Done

The assignment is complete when:

- The Go application builds into one executable.
- Running it opens the local web interface.
- The interface works without an internet connection once the engine is installed.
- A human can play either White or Black.
- The board can be flipped independently.
- Chess rules are correctly enforced.
- Stockfish can be downloaded using one button.
- Stockfish can be updated using the same button.
- Engine installation is validated before activation.
- Stockfish starts automatically after installation.
- The engine responds automatically after human moves.
- Adaptive engine settings are applied.
- The human has no move deadline.
- There are no visible chess clocks.
- Engine errors are recoverable.
- No unnecessary services or databases are required.
- Automated tests pass.
- The application has been executed and manually or automatically verified in a browser.
- README and build instructions are complete.

**Final instruction: Prioritize a working, tested, minimal application over architectural sophistication. Make complexity invisible to the user. The best implementation is the smallest one that satisfies every requirement reliably.**

**My recommendation:** Let the agent finish the entire application, including real Stockfish installation and browser testing, before reviewing the result. Don't let it stop after producing scaffolding or a design document.