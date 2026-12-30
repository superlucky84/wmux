#!/bin/sh
set -eu
umask 077
export PATH="/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin:$PATH"
unset TMUX TMUX_PANE CODEX_THREAD_ID CODEX_SESSION_ID
cd "$(dirname "$0")/.."
bin="$PWD/bin/event-preview"
mkdir -p "$bin"
export WMUX_HOME="$bin/state"
sock="$WMUX_HOME/preview.sock"
mkdir -p "$WMUX_HOME"
if ! tmux -S "$sock" has-session -t '=preview' 2>/dev/null; then
    go build -o "$bin/wmux" ./cmd/wmux
    go build -tags duo -o "$bin/wmux-duo" ./cmd/wmux-duo
    project=$(mktemp -d /tmp/wmux-preview.XXXXXXXX)
    tmux -S "$sock" -f /dev/null new-session -d -s preview -n daemon -c "$project" "$bin/wmux" daemon run
    i=0
    until "$bin/wmux" tower list >/dev/null 2>&1; do
        i=$((i+1))
        if [ "$i" -gt 60 ]; then echo '미리보기 데몬 시작 실패'; exit 1; fi
        sleep 0.1
    done
    "$bin/wmux" keys install --socket "$sock" --yes
    tmux -S "$sock" new-window -t preview: -n wmux -c "$project" "$bin/wmux" ui
    tmux -S "$sock" set-option -t preview status-right 'Ctrl+L → n → Ctrl+E 두 번 = 데모'
fi
exec tmux -S "$sock" attach-session -t '=preview'
