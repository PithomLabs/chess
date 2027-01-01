package server

import "math/rand/v2"

// openings is the built-in opening book: 15 popular lines as UCI move
// sequences from the starting position, alternating White and Black.
// One line is chosen at random per game; the engine follows it while
// the played moves match, then searches normally.
var openings = [][]string{
	// Italian Game
	{"e2e4", "e7e5", "g1f3", "b8c6", "f1c4", "f8c5"},
	// Ruy Lopez
	{"e2e4", "e7e5", "g1f3", "b8c6", "f1b5", "a7a6"},
	// Scotch Game
	{"e2e4", "e7e5", "g1f3", "b8c6", "d2d4", "e5d4"},
	// Petrov's Defense
	{"e2e4", "e7e5", "g1f3", "g8f6", "f3e5", "d7d6"},
	// Sicilian Defense
	{"e2e4", "c7c5", "g1f3", "d7d6", "d2d4", "c5d4"},
	// French Defense
	{"e2e4", "e7e6", "d2d4", "d7d5", "b1c3", "g8f6"},
	// Caro-Kann Defense
	{"e2e4", "c7c6", "d2d4", "d7d5", "b1c3", "d5e4"},
	// Scandinavian Defense
	{"e2e4", "d7d5", "e4d5", "d8d5", "b1c3", "d5a5"},
	// Pirc Defense
	{"e2e4", "g7g6", "d2d4", "f8g7", "b1c3", "d7d6"},
	// Alekhine's Defense
	{"e2e4", "g8f6", "e4e5", "f6d5", "d2d4", "d7d6"},
	// Queen's Gambit
	{"d2d4", "d7d5", "c2c4", "d5c4"},
	// London System
	{"d2d4", "d7d5", "c1f4", "g8f6", "e2e3", "e7e6"},
	// King's Indian setup
	{"d2d4", "g8f6", "c2c4", "g7g6", "b1c3", "f8g7"},
	// Dutch Defense
	{"d2d4", "f7f5", "g2g3", "g8f6", "f1g2", "e7e6"},
	// English Opening
	{"c2c4", "e7e5", "b1c3", "g8f6", "g2g3", "d7d5"},
}

// pickOpening returns the line for a new game. It is a variable so tests
// can substitute a fixed line.
var pickOpening = func() []string {
	return openings[rand.IntN(len(openings))]
}
