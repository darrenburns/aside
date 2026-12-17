#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
DEMO_DIR="/tmp/aside-hero-demo"
OUT_DIR="$ROOT_DIR/website/docs/assets"

chmod +x "$ROOT_DIR/website/demo/"*.sh

bash "$ROOT_DIR/website/demo/setup-fixture.sh"

echo "Recording real Aside + Claude Code workflow with VHS..."
(cd "$ROOT_DIR" && vhs website/demo/hero.tape)

mkdir -p "$OUT_DIR"

echo "Encoding crisp web-optimized MP4, WebM, and poster PNG..."
ffmpeg -y -i "$DEMO_DIR/hero-raw.mp4" \
  -c:v libx264 -preset slow -crf 18 -pix_fmt yuv420p -movflags +faststart \
  "$OUT_DIR/hero-demo.mp4" >/dev/null 2>&1

ffmpeg -y -i "$DEMO_DIR/hero-raw.mp4" \
  -c:v libvpx-vp9 -crf 24 -b:v 0 -row-mt 1 -pix_fmt yuv420p \
  "$OUT_DIR/hero-demo.webm" >/dev/null 2>&1

# Extract crisp poster image from the unobstructed final settled Round 2 frame
ffmpeg -y -sseof -0.35 -i "$OUT_DIR/hero-demo.mp4" -frames:v 1 -q:v 2 \
  "$OUT_DIR/hero-demo-poster.png" >/dev/null 2>&1

ls -lh "$OUT_DIR/hero-demo.mp4" "$OUT_DIR/hero-demo.webm" "$OUT_DIR/hero-demo-poster.png"
echo "Done!"
