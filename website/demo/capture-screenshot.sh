#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
SHOT_DIR="/tmp/aside-shot-demo"
REPO_DIR="$SHOT_DIR/relay"
STORE_DIR="$SHOT_DIR/store"
BIN="$SHOT_DIR/aside"
RAW_PNG="$ROOT_DIR/website/docs/assets/aside.png"

rm -rf "$SHOT_DIR"
mkdir -p "$REPO_DIR/client" "$REPO_DIR/http" "$STORE_DIR/ui"

echo "Building real Aside binary..."
(cd "$ROOT_DIR" && go build -o "$BIN" ./cmd/aside)

echo "Creating disposable Git fixture at $REPO_DIR..."
cat > "$REPO_DIR/go.mod" <<'EOF'
module relay

go 1.25.5
EOF

cat > "$REPO_DIR/README.md" <<'EOF'
# relay

Resilient Go HTTP client with bounded retries.
EOF

cat > "$REPO_DIR/client/policy.go" <<'EOF'
package client

import (
	"context"
	"errors"
	"time"
)

const (
	baseDelay = 100 * time.Millisecond
	maxDelay  = 3 * time.Second
)

type Op func() error

type Budget struct {
	remaining int
}

func (b *Budget) Allow() bool {
	if b == nil {
		return true
	}
	if b.remaining <= 0 {
		return false
	}
	b.remaining--
	return true
}

type Policy struct {
	MaxAttempts int
	Budget      *Budget
}

func isRetryable(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled)
}
EOF

cat > "$REPO_DIR/client/retry.go" <<'EOF'
package client

import (
	"context"
	"fmt"
	"time"
)

func retryDelay(n int) time.Duration {
	delay := baseDelay << n
	return min(delay, maxDelay)
}

func (p Policy) Do(ctx context.Context, fn Op) error {
	for n := 0; n < p.MaxAttempts; n++ {
		err := fn()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		time.Sleep(retryDelay(n))
	}
	return fmt.Errorf("failed after %d attempts", p.MaxAttempts)
}
EOF

cat > "$REPO_DIR/http/transport.go" <<'EOF'
package http

import "net/http"

type Transport struct {
	Base http.RoundTripper
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}
EOF

git -C "$REPO_DIR" init -q -b main
git -C "$REPO_DIR" config user.name "Demo"
git -C "$REPO_DIR" config user.email "demo@example.com"
git -C "$REPO_DIR" add .
git -C "$REPO_DIR" commit -q -m "Initial retry policy"
git -C "$REPO_DIR" checkout -q -b feat/retry-budget

# Working changes across 5 files
cat > "$REPO_DIR/README.md" <<'EOF'
# relay

Resilient Go HTTP client with bounded retry budgets and context-aware backoff.

## Retry budgets

Configure `Policy.Budget` to cap retry storms across concurrent callers.
EOF

cat > "$REPO_DIR/client/policy.go" <<'EOF'
package client

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	baseDelay = 100 * time.Millisecond
	maxDelay  = 3 * time.Second
)

type Op func() error

type Budget struct {
	mu        sync.Mutex
	remaining int
}

func NewBudget(limit int) *Budget {
	return &Budget{remaining: limit}
}

func (b *Budget) Allow() bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.remaining <= 0 {
		return false
	}
	b.remaining--
	return true
}

type Policy struct {
	MaxAttempts int
	Budget      *Budget
}

func isRetryable(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled)
}
EOF

cat > "$REPO_DIR/client/retry.go" <<'EOF'
package client

import (
	"context"
	"fmt"
	"time"
)

func (p Policy) Do(ctx context.Context, fn Op) error {
	for n := 0; n < p.MaxAttempts; n++ {
		err := fn()
		if err == nil {
			return nil
		}
		if !isRetryable(err) || !p.Budget.Allow() {
			return err
		}
		if waitErr := sleep(ctx, retryDelay(n)); waitErr != nil {
			return waitErr
		}
	}
	return fmt.Errorf("failed after %d attempts", p.MaxAttempts)
}

func retryDelay(n int) time.Duration {
	delay := baseDelay << n
	return min(delay, maxDelay)
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
EOF

cat > "$REPO_DIR/client/retry_test.go" <<'EOF'
package client

import (
	"context"
	"errors"
	"testing"
)

func TestPolicyRespectsBudget(t *testing.T) {
	p := Policy{
		MaxAttempts: 5,
		Budget:      NewBudget(1),
	}
	calls := 0
	err := p.Do(context.Background(), func() error {
		calls++
		return errors.New("boom")
	})
	if err == nil || calls != 2 {
		t.Fatalf("got calls=%d err=%v, want 2 attempts", calls, err)
	}
}
EOF

cat > "$REPO_DIR/http/transport.go" <<'EOF'
package http

import (
	"net/http"
	"relay/client"
)

type Transport struct {
	Base   http.RoundTripper
	Policy client.Policy
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}
EOF

# Verify fixture compiles and tests pass
(cd "$REPO_DIR" && go test ./...)

REVIEW_JSON="$(ASIDE_DATA_DIR="$STORE_DIR" "$BIN" review open --repo "$REPO_DIR")"
REVIEW_ID="$(printf '%s' "$REVIEW_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"

cat > "$STORE_DIR/ui/prefs.json" <<'EOF'
{
  "sidebar_ratio": 0.27
}
EOF

cat > "$SHOT_DIR/config.yaml" <<'EOF'
theme: lantern
nerd-fonts: true
launcher: custom
send-command: "true"
EOF

cat > "$SHOT_DIR/run-aside.sh" <<EOF
#!/usr/bin/env bash
exec env COLORTERM=truecolor TERM=xterm-256color ASIDE_DATA_DIR="$STORE_DIR" "$BIN" --repo "$REPO_DIR" --config "$SHOT_DIR/config.yaml"
EOF
chmod +x "$SHOT_DIR/run-aside.sh"

# Step 1: Mark client/policy.go seen and submit Thread 1 on client/retry.go line 15
cat > "$SHOT_DIR/step1.tape" <<'EOF'
Output "/tmp/aside-shot-demo/step1.mp4"
Set Shell "bash"
Set FontFamily "JetBrainsMono Nerd Font Mono"
Set FontSize 19
Set Width 1400
Set Height 1540
Set Padding 8
Set Framerate 24
Set TypingSpeed 18ms
Set CursorBlink false
Set Theme { "name": "Aside Lantern", "background": "#17152b", "foreground": "#d8d3e8", "cursor": "#f6ab6c", "black": "#17152b", "brightBlack": "#48426a", "red": "#f07a82", "brightRed": "#f07a82", "green": "#b3d68a", "brightGreen": "#b3d68a", "yellow": "#f3d27c", "brightYellow": "#f3d27c", "blue": "#86cfe0", "brightBlue": "#86cfe0", "magenta": "#f297b5", "brightMagenta": "#f297b5", "cyan": "#86cfe0", "brightCyan": "#86cfe0", "white": "#d8d3e8", "brightWhite": "#ffffff" }

Type "bash /tmp/aside-shot-demo/run-aside.sh"
Enter
Sleep 1.8s
Enter
Sleep 0.4s
Type "m"
Sleep 0.3s
Type "n"
Sleep 0.4s
Type ":15"
Enter
Sleep 0.35s
Type "c"
Sleep 0.35s
Type "Will p.Budget.Allow() panic if a caller leaves Budget unset?"
Sleep 0.3s
Ctrl+S
Sleep 0.35s
Type "f"
Sleep 0.7s
Type "q"
Sleep 0.3s
EOF

echo "Creating Thread 1 and seen state via real Aside..."
vhs "$SHOT_DIR/step1.tape" >/dev/null

# Have Claude reply inline to Thread 1 (keeping status open)
FEEDBACK_JSON="$(ASIDE_DATA_DIR="$STORE_DIR" "$BIN" review feedback --repo "$REPO_DIR" --id "$REVIEW_ID" --format json)"
THREAD_ID="$(printf '%s' "$FEEDBACK_JSON" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d["threads"][0]["id"])')"

ASIDE_DATA_DIR="$STORE_DIR" "$BIN" review reply \
  --repo "$REPO_DIR" \
  --id "$REVIEW_ID" \
  --thread "$THREAD_ID" \
  --author claude \
  --status open \
  --body 'No — `Budget.Allow` handles a nil receiver (`if b == nil { return true }`).' >/dev/null

# Step 2: Add pending draft on L34 (`case <-time.After(d):`) and select moved hunk so badges + blue rail light up!
cat > "$SHOT_DIR/step2.tape" <<'EOF'
Output "/tmp/aside-shot-demo/step2.mp4"
Set Shell "bash"
Set FontFamily "JetBrainsMono Nerd Font Mono"
Set FontSize 19
Set Width 1400
Set Height 1540
Set Padding 8
Set Framerate 24
Set TypingSpeed 16ms
Set CursorBlink false
Set Theme { "name": "Aside Lantern", "background": "#17152b", "foreground": "#d8d3e8", "cursor": "#f6ab6c", "black": "#17152b", "brightBlack": "#48426a", "red": "#f07a82", "brightRed": "#f07a82", "green": "#b3d68a", "brightGreen": "#b3d68a", "yellow": "#f3d27c", "brightYellow": "#f3d27c", "blue": "#86cfe0", "brightBlue": "#86cfe0", "magenta": "#f297b5", "brightMagenta": "#f297b5", "cyan": "#86cfe0", "brightCyan": "#86cfe0", "white": "#d8d3e8", "brightWhite": "#ffffff" }

Hide
Type "bash /tmp/aside-shot-demo/run-aside.sh"
Enter
Sleep 2.0s
Enter
Sleep 0.4s
Type "]"
Sleep 0.4s
Type ":34"
Enter
Sleep 0.35s
Type "c"
Sleep 0.35s
Type "Use time.NewTimer(d) so canceled waits don't leak timers:"
Enter
Enter
Type "```go"
Enter
Type "timer := time.NewTimer(d)"
Enter
Type "defer timer.Stop()"
Enter
Type "```"
Sleep 0.35s
Ctrl+S
Sleep 0.5s
# Select the moved retryDelay block so `Moved to L25`, `Moved from L9`, and the blue rail light up!
Type "["
Sleep 0.35s
Type "K"
Sleep 0.35s
Type "K"
Sleep 0.35s
Type "k"
Sleep 0.4s
Show
Sleep 0.6s
EOF
printf 'Screenshot "%s"\nSleep 0.3s\nHide\nType "q"\nSleep 0.2s\n' "$RAW_PNG" >> "$SHOT_DIR/step2.tape"

echo "Capturing zoomed-in full-window screenshot to $RAW_PNG..."
vhs "$SHOT_DIR/step2.tape" >/dev/null
ls -lh "$RAW_PNG"
