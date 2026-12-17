#!/usr/bin/env bash
set -euo pipefail

source /tmp/aside-hero-demo/env.sh
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
SOCK="aside-hero-$$"

export COLORTERM=truecolor
export TERM=xterm-256color

tmux -L "$SOCK" -f /dev/null new-session -d -s hero \
  "COLORTERM=truecolor TERM=xterm-256color bash '$SCRIPT_DIR/claude-pane.sh'"

# Truecolor 24-bit RGB pass-through + Lantern-matched minimal split divider
tmux -L "$SOCK" set-option -g status off
tmux -L "$SOCK" set-option -g default-terminal "xterm-256color"
tmux -L "$SOCK" set-option -ga terminal-overrides ",xterm-256color:Tc,*256col*:Tc"
tmux -L "$SOCK" set-option -as terminal-features ",*:RGB"
tmux -L "$SOCK" set-environment -g COLORTERM truecolor
tmux -L "$SOCK" set-option -g pane-border-style "fg=#48426a,bg=#17152b"
tmux -L "$SOCK" set-option -g pane-active-border-style "fg=#48426a,bg=#17152b"
tmux -L "$SOCK" set-option -g pane-border-lines single
tmux -L "$SOCK" set-option -g window-style "bg=#17152b"
tmux -L "$SOCK" set-option -g window-active-style "bg=#17152b"

# Split real Aside to the right (68% width), matching `aside show`
tmux -L "$SOCK" split-window -h -p 68 -t hero:0.0 \
  "COLORTERM=truecolor TERM=xterm-256color ASIDE_DATA_DIR='$STORE_DIR' '$ASIDE_BIN' --repo '$REPO_DIR' --review '$REVIEW_ID' --config '$DEMO_DIR/config.yaml' --owner claude --owner-host custom"

# Keep focus in Aside (right pane) so VHS keystrokes drive real Aside
tmux -L "$SOCK" select-pane -t hero:0.1

exec tmux -L "$SOCK" attach-session -t hero
