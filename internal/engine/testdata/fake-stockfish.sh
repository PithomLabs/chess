#!/bin/sh
# Minimal UCI engine used by the Go tests. Behaviour is controlled by
# environment variables:
#   FAKE_OPTION_LOG  file that receives every setoption line
#   FAKE_SLEEP       seconds to sleep before answering "go"
#   FAKE_CRASH       when set, exit on "go" instead of answering
#   FAKE_BESTMOVE    fixed bestmove instead of the side-to-move default

echo "id name Stockfish 99 (fake)"
echo "id author tests"
fen=""
while IFS= read -r line; do
  case "$line" in
    uci)
      echo "option name Threads type spin default 1 min 1 max 1024"
      echo "option name Hash type spin default 16 min 1 max 33554432"
      echo "option name MultiPV type spin default 1 min 1 max 500"
      echo "option name Ponder type check default false"
      echo uciok
      ;;
    isready)
      echo readyok
      ;;
    setoption*)
      if [ -n "$FAKE_OPTION_LOG" ]; then
        echo "$line" >> "$FAKE_OPTION_LOG"
      fi
      ;;
    position\ fen*)
      fen="${line#position fen }"
      turn=$(echo "$fen" | cut -d' ' -f2)
      case "$fen" in
        *" moves "*)
          moves="${fen#* moves }"
          set -- $moves
          if [ $(( $# % 2 )) -eq 1 ]; then
            if [ "$turn" = "w" ]; then turn="b"; else turn="w"; fi
          fi
          ;;
      esac
      ;;
    go*)
      if [ -n "$FAKE_STDERR_CRASH" ]; then
        echo "CRITICAL ERROR: boom" >&2
        exit 3
      fi
      if [ "$FAKE_CRASH" = "1" ]; then
        exit 3
      fi
      if [ -n "$FAKE_SLEEP" ]; then
        sleep "$FAKE_SLEEP"
      fi
      if [ -n "$FAKE_MULTIPV" ]; then
        echo "info depth 10 multipv 1 score cp 30 nodes 1000 pv e2e4 e7e5"
        echo "info depth 10 multipv 2 score cp 10 nodes 1000 pv d2d4 d7d5"
        echo "info depth 10 multipv 3 score cp -80 nodes 1000 pv c2c4 c7c5"
      fi
      if [ -n "$FAKE_BESTMOVE" ]; then
        echo "bestmove $FAKE_BESTMOVE"
      else
        if [ "$turn" = "w" ]; then
          echo "bestmove e2e4"
        else
          echo "bestmove e7e5"
        fi
      fi
      ;;
    quit)
      exit 0
      ;;
  esac
done
