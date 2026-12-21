package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darrenburns/aside/internal/app"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildRealDocsSite(t *testing.T) {
	inDir := filepath.Join("..", "docs")
	outDir := t.TempDir()

	report, err := BuildSite(inDir, outDir)
	require.NoError(t, err)
	assert.Equal(t, 11, report.Pages)
	assert.Equal(t, len(app.AsideThemes()), report.Themes)
	assert.GreaterOrEqual(t, report.Assets, 5)

	expectedFiles := []string{
		"index.html",
		"404.html",
		"search-index.json",
		"assets/themes.css",
		"assets/style.css",
		"assets/site.js",
		"assets/favicon.svg",
		"assets/aside.png",
		"assets/hero-demo.mp4",
		"assets/hero-demo.webm",
		"assets/hero-demo-poster.png",
		"getting-started/index.html",
		"opening-reviews/index.html",
		"reviewing-diffs/index.html",
		"comments-and-threads/index.html",
		"walkthroughs/index.html",
		"agent-workflows/index.html",
		"configuration/index.html",
		"keyboard-shortcuts/index.html",
		"cli-and-mcp/index.html",
		"how-it-works/index.html",
	}
	for _, rel := range expectedFiles {
		info, statErr := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel)))
		require.NoError(t, statErr, "expected generated file %s", rel)
		assert.Greater(t, info.Size(), int64(0), "expected non-empty file %s", rel)
	}

	// Verify themes.css stays synchronized with internal/app/aside_themes.go.
	themesCSSBytes, err := os.ReadFile(filepath.Join(outDir, "assets", "themes.css"))
	require.NoError(t, err)
	themesCSS := string(themesCSSBytes)
	for _, th := range app.AsideThemes() {
		assert.Contains(t, themesCSS, `[data-theme="`+th.Name+`"]`)
		assert.Contains(t, themesCSS, th.Background.Hex())
		assert.Contains(t, themesCSS, th.Primary.Hex())
	}
	assert.Contains(t, themesCSS, `:root, [data-theme="lantern"]`)

	// Verify index.html real terminal video hero stage + overview screenshot.
	homeBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
	require.NoError(t, err)
	homeHTML := string(homeBytes)
	assert.Contains(t, homeHTML, `id="hero-video"`)
	assert.Contains(t, homeHTML, `assets/hero-demo.mp4`)
	assert.Contains(t, homeHTML, `assets/hero-demo.webm`)
	assert.Contains(t, homeHTML, `assets/hero-demo-poster.png`)
	assert.Contains(t, homeHTML, `data-chapter-start`)
	assert.Contains(t, homeHTML, `<img src="assets/aside.png"`)
	assert.Equal(t, 1, strings.Count(homeHTML, `<img src="assets/aside.png"`))
	assert.Contains(t, homeHTML, `data-annotated-shot`)
	assert.Contains(t, homeHTML, `data-pin-id="2"`)
	assert.Contains(t, homeHTML, `class="shot-popover"`)
	assert.Contains(t, homeHTML, `href="getting-started/"`)

	// Verify sculpted keycaps in keyboard-shortcuts page.
	keysBytes, err := os.ReadFile(filepath.Join(outDir, "keyboard-shortcuts", "index.html"))
	require.NoError(t, err)
	keysHTML := string(keysBytes)
	assert.Contains(t, keysHTML, `<kbd class="keycap">Ctrl+P</kbd>`)
	assert.Contains(t, keysHTML, `<div class="table-wrap"><table>`)
	assert.Contains(t, keysHTML, `href="../configuration/"`)

	// Verify clickable live theme chips in configuration page.
	cfgBytes, err := os.ReadFile(filepath.Join(outDir, "configuration", "index.html"))
	require.NoError(t, err)
	cfgHTML := string(cfgBytes)
	assert.Contains(t, cfgHTML, `data-set-theme="washi"`)
	assert.Contains(t, cfgHTML, `class="theme-inline-chip"`)

	// Verify Chroma syntax highlighting and copy buttons on code blocks.
	cliBytes, err := os.ReadFile(filepath.Join(outDir, "cli-and-mcp", "index.html"))
	require.NoError(t, err)
	cliHTML := string(cliBytes)
	assert.Contains(t, cliHTML, `class="code-panel"`)
	assert.Contains(t, cliHTML, `data-copy-code`)
	assert.Contains(t, cliHTML, `class="tok-`)

	// Verify search-index.json structure.
	searchBytes, err := os.ReadFile(filepath.Join(outDir, "search-index.json"))
	require.NoError(t, err)
	var docs []SearchDoc
	require.NoError(t, json.Unmarshal(searchBytes, &docs))
	assert.Len(t, docs, 11)
	assert.Equal(t, "index", docs[0].Slug)
	assert.NotEmpty(t, docs[0].Sections)
}

func TestBuildFailsOnBrokenLinks(t *testing.T) {
	cases := []struct {
		name      string
		markdown  string
		wantError string
	}{
		{
			name:      "missing page",
			markdown:  "---\ntitle: Home\n---\n# Home\n\nSee [Missing](./missing.md).\n",
			wantError: "broken page link",
		},
		{
			name:      "missing anchor",
			markdown:  "---\ntitle: Home\n---\n# Home\n\nSee [Nope](./index.md#nonexistent).\n",
			wantError: "broken anchor link",
		},
		{
			name:      "missing asset",
			markdown:  "---\ntitle: Home\n---\n# Home\n\n![Missing](./assets/does-not-exist.png)\n",
			wantError: "broken asset link",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inDir := t.TempDir()
			outDir := t.TempDir()
			nav := "sections:\n  - title: Start\n    items:\n      - slug: index\n        title: Home\n        file: index.md\n"
			require.NoError(t, os.WriteFile(filepath.Join(inDir, "_nav.yaml"), []byte(nav), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(inDir, "index.md"), []byte(tc.markdown), 0o644))

			_, err := BuildSite(inDir, outDir)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantError)
		})
	}
}

func TestRenderMarkdownCalloutsAndFrontmatter(t *testing.T) {
	_, themeMap := loadThemes()
	md := `---
title: Sample
description: Short summary.
section: Guide
order: 1
---

# Sample

> [!TIP]
> Press ` + "`f`" + ` to submit pending comments.

> [!WARNING]
> Do not combine flags.

## First Section

Plain paragraph.
`
	res, err := renderMarkdown("sample.md", "sample", false, "..", []byte(md), themeMap)
	require.NoError(t, err)
	assert.Equal(t, "Sample", res.Frontmatter.Title)
	assert.Equal(t, "Short summary.", res.Frontmatter.Description)
	assert.Contains(t, res.HTML, `thread-callout--tip`)
	assert.Contains(t, res.HTML, `thread-callout--warning`)
	assert.NotContains(t, res.HTML, `[!TIP]`)
	assert.NotContains(t, res.HTML, `[!WARNING]`)
	assert.True(t, res.HeadingIDs["first-section"])
	require.Len(t, res.TOC, 1)
	assert.Equal(t, "First Section", res.TOC[0].Text)
}

func TestBuildWithBaseURL(t *testing.T) {
	inDir := filepath.Join("..", "docs")

	t.Run("github pages subpath", func(t *testing.T) {
		outDir := t.TempDir()
		_, err := BuildSiteWithOptions(inDir, outDir, BuildOptions{
			BaseURL: "https://darrenburns.github.io/aside/",
		})
		require.NoError(t, err)

		homeBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
		require.NoError(t, err)
		homeHTML := string(homeBytes)
		assert.Contains(t, homeHTML, `<link rel="canonical" href="https://darrenburns.github.io/aside/" />`)
		assert.Contains(t, homeHTML, `<meta property="og:image" content="https://darrenburns.github.io/aside/assets/hero-demo-poster.png" />`)
		assert.Contains(t, homeHTML, `<meta name="twitter:card" content="summary_large_image" />`)

		guideBytes, err := os.ReadFile(filepath.Join(outDir, "getting-started", "index.html"))
		require.NoError(t, err)
		assert.Contains(t, string(guideBytes), `<link rel="canonical" href="https://darrenburns.github.io/aside/getting-started/" />`)

		nfBytes, err := os.ReadFile(filepath.Join(outDir, "404.html"))
		require.NoError(t, err)
		nfHTML := string(nfBytes)
		assert.Contains(t, nfHTML, `href="/aside/assets/style.css"`)
		assert.Contains(t, nfHTML, `href="/aside/getting-started/"`)
		assert.Contains(t, nfHTML, `data-root-prefix="/aside"`)
	})

	t.Run("custom root domain", func(t *testing.T) {
		outDir := t.TempDir()
		_, err := BuildSiteWithOptions(inDir, outDir, BuildOptions{
			BaseURL: "https://aside.dev",
		})
		require.NoError(t, err)

		homeBytes, err := os.ReadFile(filepath.Join(outDir, "index.html"))
		require.NoError(t, err)
		assert.Contains(t, string(homeBytes), `<link rel="canonical" href="https://aside.dev/" />`)
		assert.Contains(t, string(homeBytes), `<meta property="og:image" content="https://aside.dev/assets/hero-demo-poster.png" />`)

		nfBytes, err := os.ReadFile(filepath.Join(outDir, "404.html"))
		require.NoError(t, err)
		nfHTML := string(nfBytes)
		assert.Contains(t, nfHTML, `href="/assets/style.css"`)
		assert.Contains(t, nfHTML, `href="/getting-started/"`)
		assert.Contains(t, nfHTML, `data-root-prefix="/"`)
	})
}
