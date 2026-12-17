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
      ;;
    go*)
      if [ "$FAKE_CRASH" = "1" ]; then
        exit 3
      fi
      if [ -n "$FAKE_SLEEP" ]; then
        sleep "$FAKE_SLEEP"
      fi
      if [ -n "$FAKE_BESTMOVE" ]; then
        echo "bestmove $FAKE_BESTMOVE"
      else
        turn=$(echo "$fen" | cut -d' ' -f2)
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
