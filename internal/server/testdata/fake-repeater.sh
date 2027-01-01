#!/bin/sh
# Fake engine that always tries to cycle its knight g8<->f6, offering a
# fresh developing alternative (d7d5) as the second MultiPV line. Used to
# prove the server overrules a repeating best move.
echo "id name Stockfish 99 (fake)"
echo "id author tests"
cycle="toF6"
while IFS= read -r line; do
  case "$line" in
    uci)
      echo "option name Threads type spin default 1 min 1 max 1024"
      echo "option name Hash type spin default 16 min 1 max 33554432"
      echo "option name MultiPV type spin default 1 min 1 max 500"
      echo uciok
      ;;
    isready)
      echo readyok
      ;;
    go\ nodes*)
      echo "bestmove e2e4"
      ;;
    go*)
      if [ "$cycle" = "toF6" ]; then
        best="g8f6"
        cycle="toG8"
      else
        best="f6g8"
        cycle="toF6"
      fi
      echo "info depth 10 multipv 1 score cp 30 nodes 1000 pv $best"
      echo "info depth 10 multipv 2 score cp 10 nodes 1000 pv d7d5"
      echo "bestmove $best"
      ;;
    quit)
      exit 0
      ;;
  esac
done
