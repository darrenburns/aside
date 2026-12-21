package main

import (
	"html/template"
)

type pageTemplateData struct {
	SiteTitle      string
	DefaultTheme   string
	ThemeNamesJSON template.JS
	CanonicalURL   string
	OGImageURL     string
	Page           *Page
	Nav            NavConfig
	TopNav         []TopNavItem
	FeaturedThemes []ThemeSpec
	AllThemes      []ThemeSpec
}

func parseTemplates() (*template.Template, error) {
	funcs := template.FuncMap{
		"pageHref": pageURL,
		"assetHref": func(rootPrefix, rel string) string {
			return joinRel(rootPrefix, "assets/"+rel)
		},
		"eqStr": func(a, b string) bool { return a == b },
	}
	t := template.New("site").Funcs(funcs)
	for name, src := range htmlTemplates {
		if _, err := t.New(name).Parse(src); err != nil {
			return nil, err
		}
	}
	return t, nil
}

var htmlTemplates = map[string]string{
	"head.html": `<!DOCTYPE html>
<html lang="en" data-theme="{{.DefaultTheme}}">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>{{if .Page.IsHome}}Aside — Shared Terminal Code Review for You and Your Agent{{else}}{{.Page.Title}} — Aside Docs{{end}}</title>
  <meta name="description" content="{{.Page.Description}}" />
  <meta property="og:type" content="website" />
  <meta property="og:site_name" content="Aside" />
  <meta property="og:title" content="{{if .Page.IsHome}}Aside — Shared Terminal Code Review for You and Your Agent{{else}}{{.Page.Title}} — Aside Docs{{end}}" />
  <meta property="og:description" content="{{.Page.Description}}" />{{if .CanonicalURL}}
  <link rel="canonical" href="{{.CanonicalURL}}" />
  <meta property="og:url" content="{{.CanonicalURL}}" />{{end}}{{if .OGImageURL}}
  <meta property="og:image" content="{{.OGImageURL}}" />
  <meta name="twitter:card" content="summary_large_image" />
  <meta name="twitter:title" content="{{if .Page.IsHome}}Aside — Shared Terminal Code Review for You and Your Agent{{else}}{{.Page.Title}} — Aside Docs{{end}}" />
  <meta name="twitter:description" content="{{.Page.Description}}" />
  <meta name="twitter:image" content="{{.OGImageURL}}" />{{end}}
  <link rel="icon" type="image/svg+xml" href="{{assetHref .Page.RootPrefix "favicon.svg"}}" />
  <script>
    (function () {
      var valid = {{.ThemeNamesJSON}};
      try {
        var saved = localStorage.getItem('aside-docs-theme');
        if (saved && valid.indexOf(saved) !== -1) {
          document.documentElement.setAttribute('data-theme', saved);
        }
      } catch (e) {}
    })();
  </script>
  <link rel="stylesheet" href="{{assetHref .Page.RootPrefix "themes.css"}}" />
  <link rel="stylesheet" href="{{assetHref .Page.RootPrefix "style.css"}}" />
</head>
<body data-root-prefix="{{.Page.RootPrefix}}" data-default-theme="{{.DefaultTheme}}">`,

	"header.html": `<header class="site-header">
  <div class="site-header-inner">
    <div class="header-left">
      <button type="button" class="icon-btn mobile-menu-btn" id="mobile-menu-open" aria-label="Open navigation" aria-expanded="false" aria-controls="docs-sidebar">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 7h16M4 12h16M4 17h16"/></svg>
      </button>
      <a class="brand-link" href="{{pageHref .Page.RootPrefix "index"}}">
        <span class="brand-badge">Aside</span>
        <span class="brand-sub">Docs</span>
      </a>
      <nav class="top-nav" aria-label="Primary">
        {{range .TopNav}}
        <a class="top-nav-link{{if eqStr $.Page.Section .Section}} active{{end}}" href="{{pageHref $.Page.RootPrefix .Slug}}">{{.Title}}</a>
        {{end}}
      </nav>
    </div>

    <div class="header-right">
      <button type="button" class="search-trigger" id="search-open" aria-label="Search documentation">
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
        <span class="search-trigger-label">Search docs…</span>
        <kbd class="search-trigger-kbd">⌘K</kbd>
      </button>

      <div class="theme-control" id="theme-control">
        <div class="theme-dots" role="group" aria-label="Quick theme switcher">
          {{range .FeaturedThemes}}
          <button
            type="button"
            class="theme-dot"
            data-set-theme="{{.Name}}"
            title="{{.Label}}{{if .IsLight}} (Light){{end}}"
            aria-label="Switch theme to {{.Label}}"
            style="background:{{.Primary}};box-shadow:inset 0 0 0 2px {{.Background}};"
          ></button>
          {{end}}
        </div>
        <button type="button" class="theme-menu-btn" id="theme-menu-toggle" aria-expanded="false" aria-haspopup="true" title="All 12 built-in Aside themes">
          <span id="active-theme-label">lantern</span>
          <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>
        </button>
        <div class="theme-popover" id="theme-popover" hidden>
          <div class="theme-popover-hdr">
            <span>Built-in Aside Themes</span>
            <span class="theme-popover-count">12 palettes</span>
          </div>
          <div class="theme-popover-grid">
            {{range .AllThemes}}
            <button type="button" class="theme-popover-item" data-set-theme="{{.Name}}">
              <span class="theme-popover-swatches">
                <span style="background:{{.Background}}"></span>
                <span style="background:{{.Primary}}"></span>
                <span style="background:{{.Secondary}}"></span>
              </span>
              <span class="theme-popover-meta">
                <strong>{{.Label}}</strong>
                {{if .IsLight}}<span class="theme-mode-pill">light</span>{{end}}
              </span>
            </button>
            {{end}}
          </div>
        </div>
      </div>

      <a class="icon-btn github-link" href="https://github.com/darrenburns/aside" target="_blank" rel="noopener noreferrer" aria-label="Aside on GitHub" title="GitHub">
        <svg width="17" height="17" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z"/></svg>
      </a>
    </div>
  </div>
</header>`,

	"footer.html": `<footer class="site-footer">
  <div class="site-footer-inner">
    <div class="footer-brand">
      <span class="brand-badge">Aside</span>
      <span>Inline terminal code review for you and your coding agent.</span>
    </div>
    <div class="footer-links">
      <a href="{{pageHref .Page.RootPrefix "getting-started"}}">Getting Started</a>
      <a href="{{pageHref .Page.RootPrefix "keyboard-shortcuts"}}">Shortcuts</a>
      <a href="{{pageHref .Page.RootPrefix "cli-and-mcp"}}">CLI &amp; MCP</a>
      <a href="https://github.com/darrenburns/aside" target="_blank" rel="noopener noreferrer">GitHub</a>
    </div>
  </div>
</footer>

<div class="modal-backdrop" id="search-modal" role="dialog" aria-modal="true" aria-label="Search documentation" hidden>
  <div class="search-dialog">
    <div class="search-input-row">
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
      <input type="search" id="search-input" placeholder="Search commands, shortcuts, themes, MCP tools…" autocomplete="off" spellcheck="false" />
      <kbd class="keycap">Esc</kbd>
    </div>
    <div class="search-results" id="search-results" role="listbox"></div>
    <div class="search-footer">
      <span><kbd class="keycap">↑</kbd> <kbd class="keycap">↓</kbd> navigate</span>
      <span><kbd class="keycap">Enter</kbd> open</span>
      <span><kbd class="keycap">Esc</kbd> close</span>
    </div>
  </div>
</div>

<div class="modal-backdrop" id="lightbox-modal" role="dialog" aria-modal="true" aria-label="Screenshot preview" hidden>
  <div class="lightbox-dialog">
    <button type="button" class="lightbox-close" id="lightbox-close" aria-label="Close preview">Esc</button>
    <img id="lightbox-img" src="" alt="" />
    <p id="lightbox-caption"></p>
  </div>
</div>

<div class="toast" id="site-toast" role="status" aria-live="polite"></div>
<script src="{{assetHref .Page.RootPrefix "site.js"}}" defer></script>
</body>
</html>`,

	"home.html": `{{template "head.html" .}}
{{template "header.html" .}}

<div class="drawer-backdrop" id="drawer-backdrop" hidden></div>
<aside class="docs-sidebar home-drawer" id="docs-sidebar" aria-label="Documentation navigation">
  <div class="sidebar-mobile-hdr">
    <span class="brand-badge">Aside</span>
    <button type="button" class="icon-btn" id="mobile-menu-close" aria-label="Close navigation">
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18"/></svg>
    </button>
  </div>
  <nav class="sidebar-nav">
    {{range .Nav.Sections}}
    <div class="sidebar-group">
      <div class="sidebar-group-title">{{.Title}}</div>
      <ul class="sidebar-list">
        {{range .Items}}
        <li>
          <a class="sidebar-link{{if eqStr $.Page.Slug .Slug}} active{{end}}"{{if eqStr $.Page.Slug .Slug}} aria-current="page"{{end}} href="{{pageHref $.Page.RootPrefix .Slug}}">{{.Title}}</a>
        </li>
        {{end}}
      </ul>
    </div>
    {{end}}
  </nav>
</aside>

<main class="landing-main">
  <section class="hero">
    <div class="hero-top">
      <div class="hero-copy">
        <h1 class="hero-title">A shared review surface for you and your <span>agent</span>.</h1>
        <p class="hero-lead">{{.Page.Description}}</p>
      </div>

      <div class="hero-cta-col">
        <div class="hero-actions">
          <a class="btn-primary" href="{{pageHref .Page.RootPrefix "getting-started"}}">Get Started →</a>
          <button type="button" class="cmd-pill" data-copy-text="go install github.com/darrenburns/aside/cmd/aside@latest" title="Copy install command">
            <span class="cmd-dollar">$</span>
            <span class="cmd-text">go install github.com/darrenburns/aside/cmd/aside@latest</span>
            <span class="cmd-copy-tag">Copy</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Real Paired-Pane Terminal Recording (Claude Code | Aside) -->
    <div class="hero-stage-wrap">
      <div class="hero-stage" id="hero-demo">
        <div class="stage-chrome">
          <div class="stage-dots" aria-hidden="true">
            <span class="dot-r"></span><span class="dot-y"></span><span class="dot-g"></span>
          </div>
          <div class="stage-win-title">
            <span>relay</span>
            <span class="stage-win-sep">—</span>
            <span>claude <span class="stage-pane-pipe">|</span> aside</span>
          </div>
          <div class="stage-chrome-right">
            <span class="stage-live-pill"><span class="stage-live-dot"></span>Real terminal session</span>
            {{if .Page.HeroImage}}
            <button type="button" class="stage-shot-btn" data-lightbox-src="{{.Page.HeroImage.Src}}" data-lightbox-alt="{{.Page.HeroImage.Alt}}">Full screenshot ↗</button>
            {{end}}
          </div>
        </div>

        <div class="stage-video-wrap">
          <video
            id="hero-video"
            class="hero-video"
            autoplay
            muted
            loop
            playsinline
            preload="auto"
            poster="{{assetHref .Page.RootPrefix "hero-demo-poster.png"}}"
            width="1860"
            height="940"
            aria-label="Real terminal recording of Aside paired with Claude Code showing a moved hunk, inline commenting, submitting feedback, and receiving Claude's live reply"
          >
            <source src="{{assetHref .Page.RootPrefix "hero-demo.webm"}}" type="video/webm" />
            <source src="{{assetHref .Page.RootPrefix "hero-demo.mp4"}}" type="video/mp4" />
          </video>
        </div>

        <!-- Interactive 5-Step Chapter Scrubber synced to real video timestamps -->
        <div class="stage-controls" role="tablist" aria-label="Workflow chapters">
          <div class="stage-steps">
            <button type="button" class="stage-step active" data-chapter-start="0" data-chapter-end="3.7" role="tab" aria-selected="true">
              <span class="step-num">1</span>
              <span>Moved hunk</span>
              <span class="step-progress"></span>
            </button>
            <button type="button" class="stage-step" data-chapter-start="3.7" data-chapter-end="9.5" role="tab" aria-selected="false">
              <span class="step-num">2</span>
              <span>Draft inline</span>
              <span class="step-progress"></span>
            </button>
            <button type="button" class="stage-step" data-chapter-start="9.5" data-chapter-end="11.0" role="tab" aria-selected="false">
              <span class="step-num">3</span>
              <span>Submit <kbd>f</kbd></span>
              <span class="step-progress"></span>
            </button>
            <button type="button" class="stage-step" data-chapter-start="11.0" data-chapter-end="16.1" role="tab" aria-selected="false">
              <span class="step-num">4</span>
              <span>Claude fixes</span>
              <span class="step-progress"></span>
            </button>
            <button type="button" class="stage-step" data-chapter-start="16.1" data-chapter-end="20.16" role="tab" aria-selected="false">
              <span class="step-num">5</span>
              <span>Reply arrives</span>
              <span class="step-progress"></span>
            </button>
          </div>
          <div class="stage-playback">
            <button type="button" class="stage-ctrl-btn" id="demo-toggle-play" aria-label="Pause video">Pause</button>
            <button type="button" class="stage-ctrl-btn" id="demo-replay" aria-label="Replay video">Replay</button>
          </div>
        </div>
      </div>
    </div>
  </section>

  <section class="overview-section" id="overview">
    <div class="landing-container">
      <article class="prose landing-prose">
        {{.Page.HTML}}
      </article>
    </div>
  </section>
</main>

{{template "footer.html" .}}`,

	"docs.html": `{{template "head.html" .}}
{{template "header.html" .}}

<div class="drawer-backdrop" id="drawer-backdrop" hidden></div>

<div class="docs-shell">
  <aside class="docs-sidebar" id="docs-sidebar" aria-label="Documentation navigation">
    <div class="sidebar-mobile-hdr">
      <span class="brand-badge">Aside</span>
      <button type="button" class="icon-btn" id="mobile-menu-close" aria-label="Close navigation">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18"/></svg>
      </button>
    </div>
    <nav class="sidebar-nav">
      {{range .Nav.Sections}}
      <div class="sidebar-group">
        <div class="sidebar-group-title">{{.Title}}</div>
        <ul class="sidebar-list">
          {{range .Items}}
          <li>
            <a class="sidebar-link{{if eqStr $.Page.Slug .Slug}} active{{end}}"{{if eqStr $.Page.Slug .Slug}} aria-current="page"{{end}} href="{{pageHref $.Page.RootPrefix .Slug}}">{{.Title}}</a>
          </li>
          {{end}}
        </ul>
      </div>
      {{end}}
    </nav>
  </aside>

  <main class="docs-content">
    <div class="docs-article-wrap">
      <div class="article-kicker">{{.Page.Section}}</div>
      <h1 class="article-title">{{.Page.Title}}</h1>
      {{if .Page.Description}}
      <p class="article-lead">{{.Page.Description}}</p>
      {{end}}

      {{if .Page.TOC}}
      <details class="mobile-toc">
        <summary>On this page</summary>
        <ul>
          {{range .Page.TOC}}
          <li class="toc-lvl-{{.Level}}"><a href="#{{.ID}}">{{.Text}}</a></li>
          {{end}}
        </ul>
      </details>
      {{end}}

      <article class="prose">
        {{.Page.HTML}}
      </article>

      <nav class="page-pager" aria-label="Pagination">
        {{if .Page.Prev}}
        <a class="pager-card pager-prev" href="{{pageHref .Page.RootPrefix .Page.Prev.Slug}}">
          <span class="pager-label">← Previous</span>
          <strong>{{.Page.Prev.Title}}</strong>
        </a>
        {{else}}
        <div></div>
        {{end}}
        {{if .Page.Next}}
        <a class="pager-card pager-next" href="{{pageHref .Page.RootPrefix .Page.Next.Slug}}">
          <span class="pager-label">Next →</span>
          <strong>{{.Page.Next.Title}}</strong>
        </a>
        {{end}}
      </nav>
    </div>
  </main>

  <aside class="docs-toc" aria-label="On this page">
    {{if .Page.TOC}}
    <div class="toc-sticky">
      <div class="toc-title">On this page</div>
      <ul class="toc-list" id="toc-list">
        {{range .Page.TOC}}
        <li class="toc-lvl-{{.Level}}">
          <a class="toc-link" href="#{{.ID}}" data-toc-id="{{.ID}}">{{.Text}}</a>
        </li>
        {{end}}
      </ul>
    </div>
    {{end}}
  </aside>
</div>

{{template "footer.html" .}}`,

	"notfound.html": `{{template "head.html" .}}
{{template "header.html" .}}
<main class="notfound-main">
  <div class="notfound-card">
    <div class="section-kicker">404 · Not Found</div>
    <h1>Page not found</h1>
    <p>That documentation page does not exist or may have moved.</p>
    <div class="hero-actions" style="justify-content:center;">
      <a class="btn-primary" href="{{pageHref .Page.RootPrefix "index"}}">Back to Overview</a>
      <a class="btn-subtle" href="{{pageHref .Page.RootPrefix "getting-started"}}">Getting Started</a>
    </div>
  </div>
</main>
{{template "footer.html" .}}`,
}
