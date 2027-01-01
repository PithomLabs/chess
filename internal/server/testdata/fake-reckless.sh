#!/bin/sh
# Minimal fake Reckless UCI engine used by the Go tests.
echo "id name Reckless 9.9 (fake)"
echo "id author tests"
fen=""
while IFS= read -r line; do
  case "$line" in
    uci)
      echo "option name Threads type spin default 1 min 1 max 512"
      echo "option name Hash type spin default 16 min 1 max 262144"
      echo uciok
      ;;
    isready)
      echo readyok
      ;;
    position\ fen*)
      fen="${line#position fen }"
      ;;
    go*)
      turn=$(echo "$fen" | cut -d' ' -f2)
      if [ "$turn" = "w" ]; then
        echo "bestmove e2e4"
      else
        echo "bestmove e7e5"
      fi
      ;;
    quit)
      exit 0
      ;;
  esac
done
