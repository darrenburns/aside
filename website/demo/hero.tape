# Aside Hero Demo — Real Claude Code (left) + Real Aside (right) via tmux
# Run through website/demo/record.sh
# Uses 24fps so headless Chromium hits every frame cleanly at true 1.0x real-time speed.

Output "/tmp/aside-hero-demo/hero-raw.mp4"

Set Shell "bash"
Set FontFamily "JetBrainsMono Nerd Font Mono"
Set FontSize 19
Set Width 1860
Set Height 940
Set Padding 8
Set Framerate 24
Set TypingSpeed 48ms
Set CursorBlink false
Set Theme { "name": "Aside Lantern", "background": "#17152b", "foreground": "#d8d3e8", "cursor": "#f6ab6c", "black": "#17152b", "brightBlack": "#48426a", "red": "#f07a82", "brightRed": "#f07a82", "green": "#b3d68a", "brightGreen": "#b3d68a", "yellow": "#f3d27c", "brightYellow": "#f3d27c", "blue": "#86cfe0", "brightBlue": "#86cfe0", "magenta": "#f297b5", "brightMagenta": "#f297b5", "cyan": "#86cfe0", "brightCyan": "#86cfe0", "white": "#d8d3e8", "brightWhite": "#ffffff" }

# Launch clean truecolor tmux split: Claude Code (left 32%) + real Aside (right 68%)
Hide
Type "COLORTERM=truecolor bash website/demo/launch-tmux.sh"
Enter
Sleep 2.6s
# Dismiss Review overview into client/retry.go and select Hunk 1 (the moved retryDelay block)
Enter
Sleep 0.5s
Type "j"
Sleep 0.5s
Show

# Phase 1 (~0.0s–3.7s): Moved hunk (`Moved to L22` / `Moved from L8`) + real blue gutter rail wave
Sleep 1.8s
Type "%"
Sleep 1.2s
Down
Sleep 0.25s
Down
Sleep 0.45s

# Phase 2 (~3.7s–8.7s): Open inline composer (`c`), type feedback naturally, save pending draft (`Ctrl+S`)
Type "c"
Sleep 0.5s
Type "Cap retryDelay at maxDelay so retries never overflow."
Sleep 0.55s
Ctrl+S
Sleep 1.4s

# Phase 3 (~8.7s–10.5s): Submit (`f`) — real Dispatch Ascent + Signal Dispatch Braille decode + carrier wave
# AND wakes real `aside review wait` in the left Claude Code pane!
Type "f"

# Phase 4 & 5: Claude reads feedback, edits, runs `go test`, replies inline,
# and Aside plays its real Prism Horizon Ripple + Unveil + Round 2 banner,
# holding calmly after the toast clears so viewers can read the finished thread.
Sleep 14.2s

Hide
Type "q"
Sleep 0.3s
