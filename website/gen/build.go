package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/darrenburns/aside/internal/app"
	"gopkg.in/yaml.v3"
)

//go:embed assets/*
var embeddedAssets embed.FS

// NavConfig mirrors website/docs/_nav.yaml.
type NavConfig struct {
	Sections []NavSection `yaml:"sections"`
}

// NavSection groups pages under a sidebar section heading.
type NavSection struct {
	Title string    `yaml:"title"`
	Items []NavItem `yaml:"items"`
}

// NavItem links one sidebar item to its Markdown source file.
type NavItem struct {
	Slug  string `yaml:"slug"`
	Title string `yaml:"title"`
	File  string `yaml:"file"`
}

// Page holds a fully parsed documentation page ready for HTML rendering.
type Page struct {
	Slug        string
	File        string
	Title       string
	Description string
	Section     string
	IsHome      bool
	RootPrefix  string
	HTML        template.HTML
	TOC         []TOCItem
	HeadingIDs  map[string]bool
	Links       []LinkRef
	HeroImage   *HeroImage
	Prev        *NavItem
	Next        *NavItem
	PlainText   string
	Sections    []SearchSection
}

// TopNavItem represents one top-bar shortcut linking to the first page of a section.
type TopNavItem struct {
	Title   string
	Slug    string
	Section string
}

// SearchDoc is serialized into search-index.json for client-side search.
type SearchDoc struct {
	Slug        string          `json:"slug"`
	Title       string          `json:"title"`
	Section     string          `json:"section"`
	Description string          `json:"description"`
	Sections    []SearchSection `json:"sections"`
}

// BuildOptions configures optional site-wide output metadata.
type BuildOptions struct {
	BaseURL string
}

// BuildReport summarizes a completed site build.
type BuildReport struct {
	Pages  int
	Assets int
	Themes int
}

// BuildSite parses all Markdown documents from inDir and writes the complete
// Lantern Studio static site into outDir.
func BuildSite(inDir, outDir string) (*BuildReport, error) {
	return BuildSiteWithOptions(inDir, outDir, BuildOptions{})
}

// BuildSiteWithOptions parses all Markdown documents from inDir and writes the
// static site into outDir using optional base URL metadata.
func BuildSiteWithOptions(inDir, outDir string, opts BuildOptions) (*BuildReport, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	notFoundRootPrefix := "."
	if baseURL != "" {
		parsed, err := url.Parse(baseURL)
		if err != nil {
			return nil, fmt.Errorf("parse --base-url %q: %w", opts.BaseURL, err)
		}
		basePath := strings.TrimRight(parsed.Path, "/")
		if basePath == "" {
			notFoundRootPrefix = "/"
		} else {
			notFoundRootPrefix = basePath
		}
	}

	navPath := filepath.Join(inDir, "_nav.yaml")
	navBytes, err := os.ReadFile(navPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", navPath, err)
	}
	var nav NavConfig
	if err := yaml.Unmarshal(navBytes, &nav); err != nil {
		return nil, fmt.Errorf("parse %s: %w", navPath, err)
	}
	if len(nav.Sections) == 0 {
		return nil, fmt.Errorf("%s: no sections defined", navPath)
	}

	themes, themeMap := loadThemes()
	featuredThemes := make([]ThemeSpec, 0, 6)
	for _, th := range themes {
		if th.Featured {
			featuredThemes = append(featuredThemes, th)
		}
	}

	// Flatten nav sequence to assign prev/next links and check duplicates.
	var flatItems []NavItem
	itemSection := make(map[string]string)
	seenSlugs := make(map[string]bool)
	var topNav []TopNavItem
	for _, sec := range nav.Sections {
		if len(sec.Items) > 0 {
			topNav = append(topNav, TopNavItem{
				Title:   sec.Title,
				Slug:    sec.Items[0].Slug,
				Section: sec.Title,
			})
		}
		for _, item := range sec.Items {
			if item.Slug == "" || item.File == "" {
				return nil, fmt.Errorf("%s: nav item missing slug or file", navPath)
			}
			if seenSlugs[item.Slug] {
				return nil, fmt.Errorf("%s: duplicate slug %q", navPath, item.Slug)
			}
			seenSlugs[item.Slug] = true
			itemSection[item.Slug] = sec.Title
			flatItems = append(flatItems, item)
		}
	}

	// Parse and render all Markdown pages into memory first.
	pages := make([]*Page, 0, len(flatItems))
	pageBySlug := make(map[string]*Page, len(flatItems))
	for i, item := range flatItems {
		srcPath := filepath.Join(inDir, item.File)
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", srcPath, err)
		}
		isHome := item.Slug == "index"
		rootPrefix := ".."
		if isHome {
			rootPrefix = "."
		}
		rendered, err := renderMarkdown(item.File, item.Slug, isHome, rootPrefix, raw, themeMap)
		if err != nil {
			return nil, err
		}

		title := rendered.Frontmatter.Title
		if title == "" {
			title = item.Title
		}
		section := rendered.Frontmatter.Section
		if section == "" {
			section = itemSection[item.Slug]
		}

		p := &Page{
			Slug:        item.Slug,
			File:        item.File,
			Title:       title,
			Description: rendered.Frontmatter.Description,
			Section:     section,
			IsHome:      isHome,
			RootPrefix:  rootPrefix,
			HTML:        template.HTML(rendered.HTML),
			TOC:         rendered.TOC,
			HeadingIDs:  rendered.HeadingIDs,
			Links:       rendered.Links,
			HeroImage:   rendered.HeroImage,
			PlainText:   rendered.PlainText,
			Sections:    rendered.Sections,
		}
		if i > 0 {
			prev := flatItems[i-1]
			p.Prev = &prev
		}
		if i+1 < len(flatItems) {
			next := flatItems[i+1]
			p.Next = &next
		}
		pages = append(pages, p)
		pageBySlug[p.Slug] = p
	}

	// Validate all internal links and asset references before writing output.
	for _, p := range pages {
		for _, ref := range p.Links {
			if ref.AssetPath != "" {
				assetDisk := filepath.Join(inDir, filepath.FromSlash(ref.AssetPath))
				if _, err := os.Stat(assetDisk); err != nil {
					return nil, fmt.Errorf("%s: broken asset link %q (%s not found)", ref.SourceFile, ref.Raw, ref.AssetPath)
				}
				continue
			}
			if ref.TargetSlug != "" {
				target, ok := pageBySlug[ref.TargetSlug]
				if !ok {
					return nil, fmt.Errorf("%s: broken page link %q (slug %q not in _nav.yaml)", ref.SourceFile, ref.Raw, ref.TargetSlug)
				}
				if ref.Anchor != "" && !target.HeadingIDs[ref.Anchor] {
					return nil, fmt.Errorf("%s: broken anchor link %q (heading #%s not found in %s)", ref.SourceFile, ref.Raw, ref.Anchor, target.File)
				}
				continue
			}
			if ref.Anchor != "" && !p.HeadingIDs[ref.Anchor] {
				return nil, fmt.Errorf("%s: broken same-page anchor %q (heading #%s not found)", ref.SourceFile, ref.Raw, ref.Anchor)
			}
		}
	}

	// Render every HTML document in memory so template errors never leave partial output.
	tmpl, err := parseTemplates()
	if err != nil {
		return nil, err
	}

	themeNames := make([]string, 0, len(themes))
	for _, th := range themes {
		themeNames = append(themeNames, th.Name)
	}
	themeNamesJSON, err := json.Marshal(themeNames)
	if err != nil {
		return nil, err
	}

	var ogImageURL string
	if baseURL != "" {
		if _, statErr := os.Stat(filepath.Join(inDir, "assets", "hero-demo-poster.png")); statErr == nil {
			ogImageURL = baseURL + "/assets/hero-demo-poster.png"
		} else if _, statErr := os.Stat(filepath.Join(inDir, "assets", "aside.png")); statErr == nil {
			ogImageURL = baseURL + "/assets/aside.png"
		}
	}

	renderedFiles := make(map[string][]byte, len(pages)+4)
	for _, p := range pages {
		var canonicalURL string
		if baseURL != "" {
			if p.IsHome {
				canonicalURL = baseURL + "/"
			} else {
				canonicalURL = baseURL + "/" + p.Slug + "/"
			}
		}
		data := pageTemplateData{
			SiteTitle:      "Aside",
			DefaultTheme:   app.DefaultThemeName(),
			ThemeNamesJSON: template.JS(themeNamesJSON),
			CanonicalURL:   canonicalURL,
			OGImageURL:     ogImageURL,
			Page:           p,
			Nav:            nav,
			TopNav:         topNav,
			FeaturedThemes: featuredThemes,
			AllThemes:      themes,
		}
		tmplName := "docs.html"
		outRel := filepath.Join(p.Slug, "index.html")
		if p.IsHome {
			tmplName = "home.html"
			outRel = "index.html"
		}
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, tmplName, data); err != nil {
			return nil, fmt.Errorf("render %s: %w", p.File, err)
		}
		renderedFiles[outRel] = buf.Bytes()
	}

	// Render 404.html
	{
		notFoundPage := &Page{
			Slug:        "404",
			Title:       "Page Not Found",
			Description: "The documentation page you requested does not exist.",
			Section:     "Aside",
			RootPrefix:  notFoundRootPrefix,
		}
		data := pageTemplateData{
			SiteTitle:      "Aside",
			DefaultTheme:   app.DefaultThemeName(),
			ThemeNamesJSON: template.JS(themeNamesJSON),
			OGImageURL:     ogImageURL,
			Page:           notFoundPage,
			Nav:            nav,
			TopNav:         topNav,
			FeaturedThemes: featuredThemes,
			AllThemes:      themes,
		}
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, "notfound.html", data); err != nil {
			return nil, fmt.Errorf("render 404.html: %w", err)
		}
		renderedFiles["404.html"] = buf.Bytes()
	}

	// Build search-index.json
	searchDocs := make([]SearchDoc, 0, len(pages))
	for _, p := range pages {
		secs := make([]SearchSection, 0, len(p.Sections))
		for _, s := range p.Sections {
			txt := s.Text
			if len(txt) > 360 {
				txt = txt[:360] + "…"
			}
			secs = append(secs, SearchSection{
				Heading: s.Heading,
				Anchor:  s.Anchor,
				Text:    txt,
			})
		}
		searchDocs = append(searchDocs, SearchDoc{
			Slug:        p.Slug,
			Title:       p.Title,
			Section:     p.Section,
			Description: p.Description,
			Sections:    secs,
		})
	}
	searchJSON, err := json.Marshal(searchDocs)
	if err != nil {
		return nil, fmt.Errorf("marshal search index: %w", err)
	}
	renderedFiles["search-index.json"] = searchJSON
	renderedFiles[filepath.Join("assets", "themes.css")] = []byte(renderThemesCSS(themes))

	// Write output cleanly.
	if err := os.RemoveAll(outDir); err != nil {
		return nil, fmt.Errorf("clean %s: %w", outDir, err)
	}
	if err := os.MkdirAll(filepath.Join(outDir, "assets"), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", outDir, err)
	}

	for rel, content := range renderedFiles {
		dest := filepath.Join(outDir, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir %s: %w", filepath.Dir(dest), err)
		}
		if err := os.WriteFile(dest, content, 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", dest, err)
		}
	}

	// Write embedded assets (style.css, site.js, favicon.svg).
	assetCount := 1 // themes.css
	err = fs.WalkDir(embeddedAssets, "assets", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		data, err := embeddedAssets.ReadFile(p)
		if err != nil {
			return err
		}
		dest := filepath.Join(outDir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return err
		}
		assetCount++
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("write embedded assets: %w", err)
	}

	// Copy user docs assets (website/docs/assets/* -> out/assets/*).
	docsAssetsDir := filepath.Join(inDir, "assets")
	if info, statErr := os.Stat(docsAssetsDir); statErr == nil && info.IsDir() {
		err = filepath.WalkDir(docsAssetsDir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			rel, err := filepath.Rel(docsAssetsDir, p)
			if err != nil {
				return err
			}
			dest := filepath.Join(outDir, "assets", rel)
			if err := copyFile(p, dest); err != nil {
				return err
			}
			assetCount++
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("copy docs assets: %w", err)
		}
	}

	return &BuildReport{
		Pages:  len(pages),
		Assets: assetCount,
		Themes: len(themes),
	}, nil
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func pageURL(rootPrefix, slug string) string {
	if slug == "index" {
		if rootPrefix == "." {
			return "./"
		}
		return strings.TrimSuffix(rootPrefix, "/") + "/"
	}
	if rootPrefix == "." {
		return slug + "/"
	}
	return strings.TrimSuffix(rootPrefix, "/") + "/" + slug + "/"
}
