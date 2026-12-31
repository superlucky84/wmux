#!/bin/sh
set -eu
umask 077
export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
unset TMUX TMUX_PANE CODEX_THREAD_ID CODEX_SESSION_ID WMUX_HOME
cd "$(dirname "$0")/.."
exec go run ./spikes/eventv2 setup
