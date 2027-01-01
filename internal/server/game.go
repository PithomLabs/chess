package server

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/corentings/chess/v2"
)

// GameStatus is the JSON view of the chess game.
type GameStatus struct {
	FEN            string   `json:"fen"`
	Turn           string   `json:"turn"`        // "w" or "b"
	PlayerColor    string   `json:"playerColor"` // human side
	InCheck        bool     `json:"inCheck"`
	GameOver       bool     `json:"gameOver"`
	Outcome        string   `json:"outcome,omitempty"`
	Method         string   `json:"method,omitempty"`
	ResultText     string   `json:"resultText,omitempty"`
	Generation     uint64   `json:"generation"`
	EngineThinking bool     `json:"engineThinking"`
	LastMove       string   `json:"lastMove,omitempty"`
	MoveCount      int      `json:"moveCount"`
	Moves          []string `json:"moves"` // played UCI moves, in order
}

// Game is the authoritative chess game. All mutation is serialized and every
// engine search is tagged with the game generation so a late engine reply can
// never modify a restarted game.
type Game struct {
	mu             sync.Mutex
	g              *chess.Game
	playerColor    chess.Color
	generation     uint64
	searchSeq      uint64
	engineThinking bool
	lastMove       string
	opponentName   string
	book           []string
	bookActive     bool
	history        []string // played UCI moves, in order
	startFEN       string   // origin position the history replays from
}

// standardStartFEN is the FEN every server game begins from. Engine
// searches replay the move history from this origin (see
// BeginEngineSearch).
const standardStartFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

// NewGame creates a fresh game where the human plays the given color.
func NewGame(playerColor chess.Color) *Game {
	book := pickOpening()
	return &Game{g: chess.NewGame(), playerColor: playerColor, opponentName: "Stockfish", book: book, bookActive: len(book) > 0, startFEN: standardStartFEN}
}

// SetOpponentName sets the display name used in result and status text.
func (g *Game) SetOpponentName(name string) {
	if name == "" {
		return
	}
	g.mu.Lock()
	g.opponentName = name
	g.mu.Unlock()
}

func (g *Game) opponentNameLocked() string {
	if g.opponentName == "" {
		return "the engine"
	}
	return g.opponentName
}

func colorChar(c chess.Color) string {
	if c == chess.White {
		return "w"
	}
	return "b"
}

// Status returns a consistent snapshot of the game.
func (g *Game) Status() GameStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statusLocked()
}

func (g *Game) statusLocked() GameStatus {
	pos := g.g.Position()
	st := GameStatus{
		FEN:            g.g.FEN(),
		Turn:           colorChar(pos.Turn()),
		PlayerColor:    colorChar(g.playerColor),
		Generation:     g.generation,
		EngineThinking: g.engineThinking,
		LastMove:       g.lastMove,
		MoveCount:      len(g.g.Moves()),
	}
	if moves := g.g.Moves(); len(moves) > 0 {
		st.InCheck = moves[len(moves)-1].HasTag(chess.Check)
	}
	st.Moves = make([]string, len(g.history))
	copy(st.Moves, g.history)
	if out := g.g.Outcome(); out != chess.NoOutcome {
		st.GameOver = true
		st.Outcome = string(out)
		st.Method = methodName(g.g.Method())
		st.ResultText = g.resultTextLocked(out, g.g.Method())
	}
	return st
}

func methodName(m chess.Method) string {
	switch m {
	case chess.Checkmate:
		return "checkmate"
	case chess.Stalemate:
		return "stalemate"
	case chess.ThreefoldRepetition:
		return "threefold repetition"
	case chess.FivefoldRepetition:
		return "fivefold repetition"
	case chess.FiftyMoveRule:
		return "fifty-move rule"
	case chess.SeventyFiveMoveRule:
		return "seventy-five-move rule"
	case chess.InsufficientMaterial:
		return "insufficient material"
	default:
		return "draw"
	}
}

func (g *Game) resultTextLocked(out chess.Outcome, method chess.Method) string {
	humanWon := (out == chess.WhiteWon && g.playerColor == chess.White) ||
		(out == chess.BlackWon && g.playerColor == chess.Black)
	switch out {
	case chess.WhiteWon, chess.BlackWon:
		if humanWon {
			return "Checkmate — you win!"
		}
		return fmt.Sprintf("Checkmate — %s wins.", g.opponentNameLocked())
	case chess.Draw:
		switch method {
		case chess.Stalemate:
			return "Draw by stalemate."
		case chess.ThreefoldRepetition:
			return "Draw by threefold repetition."
		case chess.FivefoldRepetition:
			return "Draw by fivefold repetition."
		case chess.FiftyMoveRule:
			return "Draw by the fifty-move rule."
		case chess.SeventyFiveMoveRule:
			return "Draw by the seventy-five-move rule."
		case chess.InsufficientMaterial:
			return "Draw by insufficient material."
		default:
			return "Draw."
		}
	default:
		return ""
	}
}

func (g *Game) overLocked() bool { return g.g.Outcome() != chess.NoOutcome }

// NewGame starts a fresh game, invalidating any running engine search.
// A random opening-book line is selected for this game.
func (g *Game) NewGame(playerColor chess.Color) GameStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation++
	g.searchSeq++
	g.engineThinking = false
	g.lastMove = ""
	g.playerColor = playerColor
	g.g = chess.NewGame()
	g.history = nil
	g.startFEN = standardStartFEN
	g.book = pickOpening()
	g.bookActive = len(g.book) > 0
	return g.statusLocked()
}

// Restore resets the game and replays saved UCI moves into it, for
// resuming a persisted game across a restart. Any illegal move aborts
// the restore with the game left partially replayed; callers should
// reset to a fresh game on error.
func (g *Game) Restore(playerColor chess.Color, moves []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation++
	g.searchSeq++
	g.engineThinking = false
	g.lastMove = ""
	g.playerColor = playerColor
	g.g = chess.NewGame()
	g.history = nil
	g.startFEN = standardStartFEN
	g.book = pickOpening()
	g.bookActive = len(g.book) > 0
	for _, uci := range moves {
		if err := g.applyLocked(uci); err != nil {
			return err
		}
	}
	return nil
}

// BookActive reports whether the game is still following its opening line.
func (g *Game) BookActive() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.bookActive
}

// BookMove returns the next opening-book move when it is the engine's
// turn and the game is still following the chosen line.
func (g *Game) BookMove() (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.bookActive || g.overLocked() || g.g.Position().Turn() == g.playerColor {
		return "", false
	}
	idx := len(g.g.Moves())
	if idx >= len(g.book) {
		return "", false
	}
	mv := g.book[idx]
	if _, err := (chess.UCINotation{}).Decode(g.g.Position(), mv); err != nil {
		g.bookActive = false
		return "", false
	}
	return mv, true
}

// positionKey reduces a FEN to the fields that define repetition
// identity: board, side to move, castling, and en passant. The halfmove
// clock and fullmove number are ignored.
func positionKey(fen string) string {
	fields := strings.Fields(fen)
	if len(fields) > 4 {
		fields = fields[:4]
	}
	return strings.Join(fields, " ")
}

// CreatesThirdRepetition reports whether playing uci would make the
// resulting position occur for the third time in this game.
func (g *Game) CreatesThirdRepetition(uci string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	aux := chess.NewGame()
	apply := func(u string) bool {
		mv, err := (chess.UCINotation{}).Decode(aux.Position(), u)
		if err != nil {
			return false
		}
		return aux.Move(mv, nil) == nil
	}
	for _, h := range g.history {
		if !apply(h) {
			return false
		}
	}
	if !apply(uci) {
		return false
	}
	key := positionKey(aux.FEN())
	count := 0
	for _, p := range aux.Positions() {
		if positionKey(p.String()) == key {
			count++
		}
	}
	return count >= 3
}

// HumanMove applies a move made by the human player.
func (g *Game) HumanMove(from, to, promotion string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.engineThinking {
		return fmt.Errorf("%s is still thinking", g.opponentNameLocked())
	}
	if g.overLocked() {
		return errors.New("the game is over")
	}
	if g.g.Position().Turn() != g.playerColor {
		return errors.New("it is not your turn")
	}
	return g.applyLocked(from + to + promotion)
}

func (g *Game) applyLocked(uci string) error {
	if g.bookActive {
		idx := len(g.g.Moves())
		if idx >= len(g.book) || uci != g.book[idx] {
			g.bookActive = false
		}
	}
	mv, err := chess.UCINotation{}.Decode(g.g.Position(), uci)
	if err != nil {
		return fmt.Errorf("illegal move %q", uci)
	}
	if err := g.g.Move(mv, nil); err != nil {
		return fmt.Errorf("illegal move %q", uci)
	}
	g.lastMove = uci
	g.history = append(g.history, uci)
	return nil
}

// BeginEngineSearch claims the engine turn. It returns the FEN to search,
// plus the generation and search sequence that the reply must match.
func (g *Game) BeginEngineSearch() (fen string, gen, seq uint64, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.engineThinking || g.overLocked() || g.g.Position().Turn() == g.playerColor {
		return "", 0, 0, false
	}
	g.searchSeq++
	g.engineThinking = true
	// Include the full move history so the engine can recognize
	// repetitions inside its own search. UCI replays "moves" on top of
	// the given FEN, so the FEN must be the game's origin position —
	// appending history to the current FEN double-applies every move
	// and strict engines (Stockfish) exit with a critical error.
	pos := g.g.FEN()
	if len(g.history) > 0 && g.startFEN != "" {
		pos = g.startFEN + " moves " + strings.Join(g.history, " ")
	}
	return pos, g.generation, g.searchSeq, true
}

// EndEngineSearch applies the engine's reply if it still belongs to the
// current game and search.
func (g *Game) EndEngineSearch(gen, seq uint64, uci string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if gen != g.generation || seq != g.searchSeq || !g.engineThinking {
		return errors.New("stale engine response discarded")
	}
	g.engineThinking = false
	return g.applyLocked(uci)
}

// FailEngineSearch clears the thinking flag for a failed search.
func (g *Game) FailEngineSearch(gen, seq uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if gen == g.generation && seq == g.searchSeq {
		g.engineThinking = false
	}
}

// CancelEngineSearch invalidates any running search.
func (g *Game) CancelEngineSearch() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.searchSeq++
	g.engineThinking = false
}

// PlayerColor returns the human side.
func (g *Game) PlayerColor() chess.Color {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.playerColor
}
