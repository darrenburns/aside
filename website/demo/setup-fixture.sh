#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
DEMO_DIR="/tmp/aside-hero-demo"
REPO_DIR="$DEMO_DIR/relay"
STORE_DIR="$DEMO_DIR/store"
BIN="$DEMO_DIR/aside"

rm -rf "$DEMO_DIR"
mkdir -p "$REPO_DIR/client" "$STORE_DIR"

echo "Building real Aside binary..."
(cd "$ROOT_DIR" && go build -o "$BIN" ./cmd/aside)

echo "Creating disposable Git fixture at $REPO_DIR..."
cat > "$REPO_DIR/go.mod" <<'EOF'
module relay

go 1.25.5
EOF

cat > "$REPO_DIR/client/limit.go" <<'EOF'
package client

import "time"

const (
	baseDelay = 100 * time.Millisecond
	maxDelay  = 3 * time.Second
)

type Budget struct {
	MaxAttempts int
}

func DefaultBudget() Budget {
	return Budget{MaxAttempts: 4}
}
EOF

# client/retry.go has a clean moved block (`retryDelay`) with compact lines
# so Aside shows full `Moved to L...` / `Moved from L...` badges and the rail wave.
cat > "$REPO_DIR/client/retry.go" <<'EOF'
package client

import (
	"context"
	"time"
)

func retryDelay(n int) time.Duration {
	delay := baseDelay << n
	return delay
}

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
	return context.Canceled
}
EOF

cat > "$REPO_DIR/client/retry_test.go" <<'EOF'
package client

import (
	"context"
	"testing"
)

func TestRunnerSucceeds(t *testing.T) {
	r := Runner{Attempts: 3}
	if err := r.Do(context.Background(), func() error { return nil }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
EOF

git -C "$REPO_DIR" init -q -b main
git -C "$REPO_DIR" config user.name "Demo"
git -C "$REPO_DIR" config user.email "demo@example.com"
git -C "$REPO_DIR" add .
git -C "$REPO_DIR" commit -q -m "Initial retry runner"
git -C "$REPO_DIR" checkout -q -b feat/retry-budget

# Working change 1: client/retry.go moves retryDelay below Do() and returns ctx.Err().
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
	return delay
}
EOF

# Working change 2: small edit in client/timeout.go (sorts after retry.go so retry.go opens first!)
cat > "$REPO_DIR/client/timeout.go" <<'EOF'
package client

import "time"

const defaultTimeout = 5 * time.Second
EOF

REVIEW_JSON="$(ASIDE_DATA_DIR="$STORE_DIR" "$BIN" review open --repo "$REPO_DIR")"
REVIEW_ID="$(printf '%s' "$REVIEW_JSON" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"

mkdir -p "$STORE_DIR/ui"
cat > "$STORE_DIR/ui/prefs.json" <<'EOF'
{
  "sidebar_ratio": 0.28
}
EOF

cat > "$DEMO_DIR/config.yaml" <<'EOF'
theme: lantern
nerd-fonts: true
launcher: custom
send-command: "true"
EOF

cat > "$DEMO_DIR/env.sh" <<EOF
export DEMO_DIR="$DEMO_DIR"
export REPO_DIR="$REPO_DIR"
export STORE_DIR="$STORE_DIR"
export ASIDE_DATA_DIR="$STORE_DIR"
export ASIDE_BIN="$BIN"
export REVIEW_ID="$REVIEW_ID"
EOF

echo "Fixture ready: review=$REVIEW_ID"
