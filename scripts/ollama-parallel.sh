#!/usr/bin/env bash
# Lets Ollama serve several requests at the same time:
# the teacher's answer, the translation and the suggestions.
#
#   OLLAMA_PARALLEL=3 (default)   requests at the same time per model
#   OLLAMA_PARALLEL=1             back to normal (everything queued)
#
# It finds out how Ollama is running (app, brew services or `ollama serve`
# in a terminal), restarts it the right way and checks in Ollama's own log
# that the setting took effect. If it is already right, it touches nothing.
set -uo pipefail

N="${OLLAMA_PARALLEL:-3}"
VARS=("OLLAMA_NUM_PARALLEL=$N" "OLLAMA_FLASH_ATTENTION=1" "OLLAMA_KV_CACHE_TYPE=q8_0")
OWN_LOG="$HOME/.ollama/logs/echo-teacher-serve.log"

if [ "$(uname)" != "Darwin" ]; then
  echo "→ Ollama: outside macOS, set ${VARS[*]} on the Ollama service."
  exit 0
fi

ready() { curl -fsS --max-time 2 http://127.0.0.1:11434/api/version >/dev/null 2>&1; }
wait_up() { for _ in $(seq 1 30); do ready && return 0; sleep 1; done; return 1; }
wait_down() { for _ in $(seq 1 15); do ready || return 0; sleep 1; done; return 1; }

# Logs where Ollama writes its configuration on start ("server config ... OLLAMA_NUM_PARALLEL:3").
logs() {
  echo "$HOME/.ollama/logs/server.log"
  echo "$OWN_LOG"
  command -v brew >/dev/null 2>&1 && echo "$(brew --prefix)/var/log/ollama.log"
}

# Which parallelism did the running Ollama pick up? (empty = unknown)
current_parallel() {
  local best="" best_t=0 f line t
  while read -r f; do
    [ -f "$f" ] || continue
    line="$(grep -a "server config" "$f" 2>/dev/null | tail -1)"
    [ -n "$line" ] || continue
    t="$(stat -f %m "$f" 2>/dev/null || echo 0)"
    if [ "$t" -ge "$best_t" ]; then best_t="$t"; best="$line"; fi
  done < <(logs)
  echo "$best" | grep -o "OLLAMA_NUM_PARALLEL:[0-9]*" | cut -d: -f2
}

# How Ollama is running: app | brew | terminal | none
how_it_runs() {
  local pid parent
  pid="$(pgrep -f "ollama serve" | head -1)"
  if [ -z "$pid" ]; then
    pgrep -x Ollama >/dev/null 2>&1 && { echo app; return; }
    echo none; return
  fi
  parent="$(ps -o ppid= -p "$pid" | tr -d ' ')"
  if ps -o command= -p "$parent" 2>/dev/null | grep -qi "Ollama.app"; then echo app; return; fi
  if command -v brew >/dev/null 2>&1 && brew services list 2>/dev/null | grep -Eq "^ollama +started"; then echo brew; return; fi
  if ps -o command= -p "$pid" | grep -qi "Ollama.app"; then echo app; return; fi
  echo terminal
}

# 1) Applies to the app and to brew services (everything launchd starts from now on).
for kv in "${VARS[@]}"; do launchctl setenv "${kv%%=*}" "${kv#*=}"; done

# 2) Already right? Then leave it alone.
if ready && [ "$(current_parallel)" = "$N" ]; then
  echo "→ Ollama: $N requests at the same time ✓"
  exit 0
fi

# 3) Restart the right way to pick up the setting.
mode="$(how_it_runs)"
case "$mode" in
  app)
    echo "→ Ollama: restarting the app to serve $N requests at the same time..."
    osascript -e 'quit app "Ollama"' >/dev/null 2>&1
    wait_down
    open -a Ollama
    ;;
  brew)
    echo "→ Ollama: restarting brew services to serve $N requests at the same time..."
    brew services restart ollama >/dev/null
    ;;
  terminal)
    echo "→ Ollama: the one running was started with 'ollama serve' (in a terminal), without the setting."
    echo "  Closing it and starting it again in the background, with $N requests at the same time."
    echo "  (If that terminal shows Ollama stopped, you can close it: that is expected.)"
    pkill -f "ollama serve"
    wait_down
    ;;
  none)
    echo "→ Ollama: starting with $N requests at the same time..."
    ;;
esac

if ! ready; then
  if [ "$mode" != "terminal" ] && [ -d /Applications/Ollama.app ]; then
    open -a Ollama
  else
    mkdir -p "$(dirname "$OWN_LOG")"
    # Ignores Ctrl+C and the terminal closing: Ollama keeps running when you stop the teacher.
    (trap '' INT HUP; exec env "${VARS[@]}" ollama serve >>"$OWN_LOG" 2>&1) &
  fi
fi

if ! wait_up; then
  echo "⚠ Ollama did not answer. Open the Ollama app and run 'make ollama' again."
  exit 0
fi
sleep 1

current="$(current_parallel)"
if [ "$current" = "$N" ]; then
  echo "→ Ollama: $N requests at the same time ✓"
elif [ -n "$current" ]; then
  echo "⚠ Ollama started with $current request(s) at the same time, not $N."
  echo "  Quit Ollama (menu bar → Quit) and run 'make ollama' again."
else
  echo "→ Ollama: set $N requests at the same time, but could not find its log to confirm."
fi
exit 0
