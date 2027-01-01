package engine

import (
	"sort"
	"strconv"
	"strings"
)

// ScoredMove is one MultiPV candidate: a UCI move and its score in
// centipawns from the side-to-move's perspective.
type ScoredMove struct {
	Move  string
	Score float64
}

// scoredMoves converts parsed candidates to ScoredMoves ordered by
// MultiPV index.
func scoredMoves(cands map[int]pvCandidate) []ScoredMove {
	idxs := make([]int, 0, len(cands))
	for idx := range cands {
		idxs = append(idxs, idx)
	}
	sort.Ints(idxs)
	out := make([]ScoredMove, 0, len(idxs))
	for _, idx := range idxs {
		out = append(out, ScoredMove{Move: cands[idx].move, Score: cands[idx].score})
	}
	return out
}

// pvCandidate is one MultiPV line's first move and score, in centipawns
// from the side-to-move's perspective (mate scores are mapped to very
// large positive/negative values).
type pvCandidate struct {
	move  string
	score float64
}

// parseMultiPVLine parses an "info ... multipv k score cp|mate ... pv ..."
// line. It reports false for any other line.
func parseMultiPVLine(line string) (int, pvCandidate, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 || fields[0] != "info" {
		return 0, pvCandidate{}, false
	}
	idx := 0
	cand := pvCandidate{}
	haveScore := false
	for i := 0; i+1 < len(fields); i++ {
		switch fields[i] {
		case "multipv":
			n, err := strconv.Atoi(fields[i+1])
			if err != nil {
				return 0, pvCandidate{}, false
			}
			idx = n
		case "score":
			switch fields[i+1] {
			case "cp":
				if i+2 >= len(fields) {
					return 0, pvCandidate{}, false
				}
				v, err := strconv.ParseFloat(fields[i+2], 64)
				if err != nil {
					return 0, pvCandidate{}, false
				}
				cand.score = v
				haveScore = true
				i++
			case "mate":
				if i+2 >= len(fields) {
					return 0, pvCandidate{}, false
				}
				n, err := strconv.Atoi(fields[i+2])
				if err != nil {
					return 0, pvCandidate{}, false
				}
				switch {
				case n > 0:
					cand.score = 1_000_000 - float64(n)
				case n < 0:
					cand.score = -1_000_000 - float64(n)
				default:
					cand.score = -1_000_000
				}
				haveScore = true
				i++
			}
		case "pv":
			cand.move = fields[i+1]
		}
	}
	if idx < 1 || cand.move == "" || !haveScore {
		return 0, pvCandidate{}, false
	}
	return idx, cand, true
}
