package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func main() {
	inDir := flag.String("in", "website/docs", "Markdown documentation input directory")
	outDir := flag.String("out", "website/dist", "Static site output directory")
	baseURL := flag.String("base-url", "", "Public site base URL for canonical/Open Graph tags and 404 asset links (e.g. https://darrenburns.github.io/aside)")
	serveAddr := flag.String("serve", "", "Build and serve locally on this address (e.g. 127.0.0.1:8080)")
	checkOnly := flag.Bool("check", false, "Validate Markdown and links in a temporary directory without writing to --out")
	flag.Parse()

	opts := BuildOptions{BaseURL: *baseURL}

	if *checkOnly {
		tmp, err := os.MkdirTemp("", "aside-docs-check-*")
		if err != nil {
			log.Fatalf("create temp dir: %v", err)
		}
		defer os.RemoveAll(tmp)
		start := time.Now()
		rep, err := BuildSiteWithOptions(*inDir, tmp, opts)
		if err != nil {
			log.Fatalf("docs check failed: %v", err)
		}
		fmt.Printf("Aside docs check passed: %d pages, %d assets, %d themes (%s)\n",
			rep.Pages, rep.Assets, rep.Themes, time.Since(start).Round(time.Millisecond))
		return
	}

	start := time.Now()
	rep, err := BuildSiteWithOptions(*inDir, *outDir, opts)
	if err != nil {
		log.Fatalf("build failed: %v", err)
	}
	fmt.Printf("Built Aside docs into %s: %d pages, %d assets, %d themes (%s)\n",
		*outDir, rep.Pages, rep.Assets, rep.Themes, time.Since(start).Round(time.Millisecond))

	if *serveAddr == "" {
		return
	}

	if err := serveWithRebuild(*inDir, *outDir, *serveAddr, opts); err != nil {
		log.Fatalf("serve failed: %v", err)
	}
}

func serveWithRebuild(inDir, outDir, addr string, opts BuildOptions) error {
	var mu sync.Mutex
	lastStamp := latestModTime(inDir)
	fsHandler := http.FileServer(http.Dir(outDir))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		stamp := latestModTime(inDir)
		if stamp.After(lastStamp) {
			if _, err := BuildSiteWithOptions(inDir, outDir, opts); err != nil {
				log.Printf("rebuild error: %v", err)
			} else {
				lastStamp = stamp
				log.Printf("rebuilt docs from %s", inDir)
			}
		}
		mu.Unlock()
		fsHandler.ServeHTTP(w, r)
	})

	fmt.Printf("Serving Aside docs at http://%s (auto-rebuilds when %s changes)\n", addr, inDir)
	return http.ListenAndServe(addr, handler)
}

func latestModTime(dir string) time.Time {
	var latest time.Time
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		return nil
	})
	return latest
}
