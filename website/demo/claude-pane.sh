#!/usr/bin/env bash
set -euo pipefail
exec 2>"/tmp/aside-hero-demo/claude.err"

# Runs inside the right-hand tmux pane beside real Aside.
# Blocks on real `aside review wait`, edits the real fixture repo, runs `go test`,
# and posts a real reply + addressed status + Round 2 capture into ASIDE_DATA_DIR.

source /tmp/aside-hero-demo/env.sh

RST=$'\033[0m'
BOLD=$'\033[1m'
DIM=$'\033[38;2;157;151;185m'
MUTED=$'\033[38;2;111;105;146m'
TEXT=$'\033[38;2;216;211;232m'
AMBER=$'\033[38;2;246;171;108m'
CYAN=$'\033[38;2;134;207;224m'
GREEN=$'\033[38;2;179;214;138m'
RED=$'\033[38;2;240;122;130m'
BG_CARD=$'\033[48;2;32;29;55m'
BG_DEL=$'\033[48;2;56;30;45m'
BG_ADD=$'\033[48;2;32;52;48m'

clear
printf "\033[?25l"

printf " %s%sClaude Code%s  %s● aside mcp%s\n" "$BOLD" "$AMBER" "$RST" "$GREEN" "$RST"
printf " %s─────────────────────────────────────────────%s\n\n" "$MUTED" "$RST"
printf " %s● %saside review wait%s\n" "$CYAN" "$TEXT" "$RST"
printf " %s  ⎿ Listening on feat/retry-budget…%s\n" "$DIM" "$RST"

# Block for real until `f` is pressed in Aside on the left pane.
FEEDBACK_JSON="$("$ASIDE_BIN" review wait --repo "$REPO_DIR" --id "$REVIEW_ID" --timeout 2m)"

THREAD_ID="$(printf '%s' "$FEEDBACK_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["threads"][0]["id"])')"
ANCHOR_LOC="$(printf '%s' "$FEEDBACK_JSON" | python3 -c 'import json,sys
a = json.load(sys.stdin)["threads"][0]["anchor"]
p = a.get("path", "")
s = a.get("start")
e = a.get("end")
if s and e and s != e:
    print("%s:%s-%s" % (p, s, e))
elif s:
    print("%s:%s" % (p, s))
else:
    print(p)
')"

# Let Aside's Signal Dispatch Braille animation & carrier wave play cleanly first.
sleep 1.05

printf "\n %s%s ❯ Address Aside feedback (%s) %s\n\n" "$BG_CARD" "$AMBER" "$ANCHOR_LOC" "$RST"
sleep 0.75

printf " %s● %s%saside_feedback%s%s(review: \"%s\")%s\n" "$CYAN" "$BOLD" "$TEXT" "$RST" "$DIM" "${REVIEW_ID:0:8}" "$RST"
printf " %s  ⎿ 1 open thread · %s%s%s\n" "$DIM" "$TEXT" "$ANCHOR_LOC" "$RST"
sleep 0.90

# Apply the real code fix to the fixture repo.
cat > "$REPO_DIR/client/retry.go" <<'EOF'
package client

import (
	"context"
	"time"
)

type Runner struct {
	Attempts int
}

func (r Runner) Do(ctx context.Context, fn func() error) error {
	for n := 0; n < r.Attempts; n++ {
		if err := fn(); err == nil {
			return nil
		}
		time.Sleep(retryDelay(n))
	}
	return ctx.Err()
}

func retryDelay(n int) time.Duration {
	delay := baseDelay << n
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}
EOF

printf "\n %s● %s%sEdit%s%s(client/retry.go)%s\n" "$CYAN" "$BOLD" "$TEXT" "$RST" "$DIM" "$RST"
printf "   %s%s- return delay                %s\n" "$BG_DEL" "$RED" "$RST"
printf "   %s%s+ if delay > maxDelay {       %s\n" "$BG_ADD" "$GREEN" "$RST"
printf "   %s%s+     return maxDelay         %s\n" "$BG_ADD" "$GREEN" "$RST"
printf "   %s%s+ }                           %s\n" "$BG_ADD" "$GREEN" "$RST"
sleep 0.95

# Run real `go test -count=1 ./client` on the fixture repo.
TEST_OUT="$(cd "$REPO_DIR" && go test -count=1 ./client 2>&1 | head -n 1)"
printf "\n %s● %s%sBash%s%s(go test ./client)%s\n" "$CYAN" "$BOLD" "$TEXT" "$RST" "$DIM" "$RST"
printf "   %s⎿ %s%s\n" "$GREEN" "$TEST_OUT" "$RST"
sleep 0.85

# Post the real Round 2 snapshot, reply, and addressed status in one tight burst
# so Aside picks up the updated diff and reply cleanly together.
REPLY_FILE="$DEMO_DIR/reply.md"
cat > "$REPLY_FILE" <<'EOF'
Capped `retryDelay` at `maxDelay` so retries never overflow (`go test ./client` passes).
EOF

"$ASIDE_BIN" review open --repo "$REPO_DIR" >/dev/null
"$ASIDE_BIN" review reply --repo "$REPO_DIR" --id "$REVIEW_ID" --thread "$THREAD_ID" --author claude --body-file "$REPLY_FILE" >/dev/null
"$ASIDE_BIN" review status --repo "$REPO_DIR" --id "$REVIEW_ID" --thread "$THREAD_ID" --author claude --status addressed >/dev/null

printf "\n %s● %s%saside_reply%s%s(status: \"addressed\")%s\n" "$CYAN" "$BOLD" "$TEXT" "$RST" "$DIM" "$RST"
printf "   %s⎿ Reply posted inline · Round 2 ready%s\n\n" "$AMBER" "$RST"
printf " %s✓ %sCapped %sretryDelay%s at %smaxDelay%s and\n   replied inline in Aside.%s\n" "$GREEN" "$TEXT" "$CYAN" "$TEXT" "$CYAN" "$TEXT" "$RST"

# Keep pane open cleanly until the recording finishes.
sleep 30
