#!/usr/bin/env bash
# Deixa o Ollama atender vários pedidos ao mesmo tempo:
# a resposta do professor, a tradução e as sugestões.
#
#   OLLAMA_PARALELO=3 (padrão)   pedidos ao mesmo tempo por modelo
#   OLLAMA_PARALELO=1            volta ao normal (tudo em fila)
#
# Descobre como o Ollama está rodando (app, brew services ou `ollama serve`
# num terminal), reinicia do jeito certo e confere no log do próprio Ollama
# se a configuração pegou. Se já estiver certo, não mexe em nada.
set -uo pipefail

N="${OLLAMA_PARALELO:-3}"
VARS=("OLLAMA_NUM_PARALLEL=$N" "OLLAMA_FLASH_ATTENTION=1" "OLLAMA_KV_CACHE_TYPE=q8_0")
LOG_PROPRIO="$HOME/.ollama/logs/professor-serve.log"

if [ "$(uname)" != "Darwin" ]; then
  echo "→ Ollama: fora do Mac, configure ${VARS[*]} no serviço do Ollama."
  exit 0
fi

pronto() { curl -fsS --max-time 2 http://127.0.0.1:11434/api/version >/dev/null 2>&1; }
esperar_subir() { for _ in $(seq 1 30); do pronto && return 0; sleep 1; done; return 1; }
esperar_cair() { for _ in $(seq 1 15); do pronto || return 0; sleep 1; done; return 1; }

# Logs onde o Ollama escreve a configuração ao iniciar ("server config ... OLLAMA_NUM_PARALLEL:3").
logs() {
  echo "$HOME/.ollama/logs/server.log"
  echo "$LOG_PROPRIO"
  command -v brew >/dev/null 2>&1 && echo "$(brew --prefix)/var/log/ollama.log"
}

# Qual paralelismo o Ollama que está rodando agora pegou? (vazio = não deu para saber)
paralelo_atual() {
  local melhor="" melhor_t=0 f linha t
  while read -r f; do
    [ -f "$f" ] || continue
    linha="$(grep -a "server config" "$f" 2>/dev/null | tail -1)"
    [ -n "$linha" ] || continue
    t="$(stat -f %m "$f" 2>/dev/null || echo 0)"
    if [ "$t" -ge "$melhor_t" ]; then melhor_t="$t"; melhor="$linha"; fi
  done < <(logs)
  echo "$melhor" | grep -o "OLLAMA_NUM_PARALLEL:[0-9]*" | cut -d: -f2
}

# Como o Ollama está rodando: app | brew | terminal | nenhum
como_roda() {
  local pid pai
  pid="$(pgrep -f "ollama serve" | head -1)"
  if [ -z "$pid" ]; then
    pgrep -x Ollama >/dev/null 2>&1 && { echo app; return; }
    echo nenhum; return
  fi
  pai="$(ps -o ppid= -p "$pid" | tr -d ' ')"
  if ps -o command= -p "$pai" 2>/dev/null | grep -qi "Ollama.app"; then echo app; return; fi
  if command -v brew >/dev/null 2>&1 && brew services list 2>/dev/null | grep -Eq "^ollama +started"; then echo brew; return; fi
  if ps -o command= -p "$pid" | grep -qi "Ollama.app"; then echo app; return; fi
  echo terminal
}

# 1) Vale para o app e para o brew services (tudo que o launchd abrir daqui para frente).
for kv in "${VARS[@]}"; do launchctl setenv "${kv%%=*}" "${kv#*=}"; done

# 2) Já está certo? Então não mexe.
if pronto && [ "$(paralelo_atual)" = "$N" ]; then
  echo "→ Ollama: $N pedidos ao mesmo tempo ✓"
  exit 0
fi

# 3) Reinicia do jeito certo para pegar a configuração.
modo="$(como_roda)"
case "$modo" in
  app)
    echo "→ Ollama: reiniciando o app para atender $N pedidos ao mesmo tempo..."
    osascript -e 'quit app "Ollama"' >/dev/null 2>&1
    esperar_cair
    open -a Ollama
    ;;
  brew)
    echo "→ Ollama: reiniciando o brew services para atender $N pedidos ao mesmo tempo..."
    brew services restart ollama >/dev/null
    ;;
  terminal)
    echo "→ Ollama: o que está rodando foi aberto com 'ollama serve' (num terminal), sem a configuração."
    echo "  Vou fechá-lo e abrir de novo em segundo plano, já com $N pedidos ao mesmo tempo."
    echo "  (Se aquele terminal mostrar que o Ollama parou, pode fechar: é normal.)"
    pkill -f "ollama serve"
    esperar_cair
    ;;
  nenhum)
    echo "→ Ollama: abrindo com $N pedidos ao mesmo tempo..."
    ;;
esac

if ! pronto; then
  if [ "$modo" != "terminal" ] && [ -d /Applications/Ollama.app ]; then
    open -a Ollama
  else
    mkdir -p "$(dirname "$LOG_PROPRIO")"
    # Ignora Ctrl+C e o fechamento do terminal: o Ollama continua quando você para o professor.
    (trap '' INT HUP; exec env "${VARS[@]}" ollama serve >>"$LOG_PROPRIO" 2>&1) &
  fi
fi

if ! esperar_subir; then
  echo "⚠ O Ollama não respondeu. Abra o app do Ollama e rode 'make ollama' de novo."
  exit 0
fi
sleep 1

atual="$(paralelo_atual)"
if [ "$atual" = "$N" ]; then
  echo "→ Ollama: $N pedidos ao mesmo tempo ✓"
elif [ -n "$atual" ]; then
  echo "⚠ O Ollama subiu com $atual pedido(s) ao mesmo tempo, não $N."
  echo "  Feche o Ollama (barra de menu → Quit) e rode 'make ollama' de novo."
else
  echo "→ Ollama: configurei $N pedidos ao mesmo tempo, mas não achei o log dele para confirmar."
fi
exit 0
