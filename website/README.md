# Aside Documentation Website

The documentation website is generated from the plain Markdown files in `website/docs/` using the Go static site generator in `website/gen/` (powered by `goldmark`, `chroma/v2`, `yaml.v3`, and Aside's built-in themes from `internal/app/aside_themes.go`).

## Commands

Run from the repository root:

```sh
# Build the static site into website/dist/
go run ./website/gen

# Build and serve locally with automatic rebuilds on Markdown edits
go run ./website/gen --serve 127.0.0.1:8080

# Validate Markdown, frontmatter, assets, and all internal links/anchors
go run ./website/gen --check

# Build with canonical and Open Graph URLs for production (e.g. GitHub Pages)
go run ./website/gen --base-url https://darrenburns.github.io/aside

# Re-record the real Aside + Claude Code hero terminal video (requires vhs, tmux, ffmpeg)
bash website/demo/record.sh

# Re-capture the full-window Aside screenshot used with interactive hotspots (requires vhs)
bash website/demo/capture-screenshot.sh
```

## Deployment

Pushes to `main` touching `website/**` or `internal/app/aside_themes.go` automatically validate, build, and deploy to GitHub Pages via `.github/workflows/docs.yaml`. In GitHub, set **Settings → Pages → Source** to **GitHub Actions** once to enable it.

## Authoring docs

- Add or edit Markdown pages under `website/docs/`.
- Register new pages and ordering in `website/docs/_nav.yaml`.
- Use standard relative `.md` links (for example `[Configuration](./configuration.md#themes)`): the generator rewrites them to clean URLs and fails the build if any page, anchor, or asset is missing.
- Standard GitHub alerts (`> [!NOTE]`, `> [!TIP]`, `> [!IMPORTANT]`, `> [!WARNING]`) render as Aside inline-thread callouts.
