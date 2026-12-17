package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// Each pane runs at most one automatic status check at a time. The worker
// owns this identity cache. Explicit captures bypass both caches.
type prStatusPoller struct {
	viewers map[string]ghViewer
}

type ghViewer struct {
	checked time.Time
	config  os.FileInfo
	scope   string
}

func (s ReviewStore) multiplePanes() bool {
	if s.Dir == "" {
		return false
	}
	entries, _ := os.ReadDir(s.instancesDir())
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			n++
			if n > 1 {
				return true
			}
		}
	}
	return false
}

// Never read tokens. Only share for the regular gh login on GitHub or an
// explicitly selected enterprise host. An environment token can have
// different permissions even for the same account.
func ghAccountConfig(host string) string {
	if host != "github.com" && !strings.EqualFold(host, os.Getenv("GH_HOST")) {
		return ""
	}
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"} {
		if os.Getenv(key) != "" {
			return ""
		}
	}
	dir := os.Getenv("GH_CONFIG_DIR")
	if dir == "" {
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			if runtime.GOOS == "windows" {
				base = os.Getenv("AppData")
			} else if home, err := os.UserHomeDir(); err == nil {
				base = filepath.Join(home, ".config")
			}
		}
		dir = filepath.Join(base, "gh")
	}
	if !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "hosts.yml")
}

func (p *prStatusPoller) viewer(ctx context.Context, host, path string, now time.Time) (ghViewer, error) {
	info, err := os.Stat(path)
	if err != nil {
		return ghViewer{}, nil
	}
	key := host + "\x00" + path
	if v, ok := p.viewers[key]; ok && sameFileVersion(info, v.config) && now.Sub(v.checked) < 5*time.Minute {
		return v, nil
	}
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, err := runGH(lookup, "", "api", "--hostname", host, "user", "--jq", ".id")
	if ghConnectionFailed(err) || errors.Is(lookup.Err(), context.DeadlineExceeded) {
		return ghViewer{}, errors.New("GitHub unavailable")
	}
	v := ghViewer{checked: now, config: info}
	id, parseErr := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err == nil && parseErr == nil && id > 0 {
		v.scope = digest(key + "\x00" + strconv.FormatUint(id, 10))
	}
	// An unsupported identity query should not precede every pr view.
	if p.viewers == nil {
		p.viewers = map[string]ghViewer{}
	}
	p.viewers[key] = v
	return v, nil
}

type cachedPRStatus struct {
	Checked     time.Time
	Head, State string
	Draft       bool
	Details     *PRDetails
}

func (p *prStatusPoller) check(ctx context.Context, store ReviewStore, target parsedPRURL, meta PRMeta, now time.Time) livePRStatus {
	direct := func() livePRStatus { return fetchPRStatus(ctx, meta, now) }
	config := ghAccountConfig(target.Host)
	if config == "" || !store.multiplePanes() {
		return direct()
	}
	viewer, err := p.viewer(ctx, target.Host, config, now)
	if err != nil {
		return livePRStatus{meta: meta, checked: now, unavailable: true, offline: true}
	}
	if viewer.scope == "" {
		return direct()
	}
	dir := filepath.Join(store.Dir, "ui", "pr-status", viewer.scope)
	if os.MkdirAll(dir, 0700) != nil {
		return direct()
	}
	path := filepath.Join(dir, prReviewID(meta.URL)+".json")
	lock := flock.New(path + ".lock")
	wait, cancel := context.WithTimeout(ctx, 21*time.Second)
	defer cancel()
	ok, err := lock.TryLockContext(wait, 50*time.Millisecond)
	if err != nil || !ok {
		if wait.Err() != nil {
			return livePRStatus{meta: meta, checked: now, unavailable: true}
		}
		return direct()
	}
	defer lock.Unlock()
	unchanged := func() bool {
		info, err := os.Stat(config)
		return err == nil && sameFileVersion(info, viewer.config)
	}
	if !unchanged() {
		return direct()
	}
	var saved cachedPRStatus
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &saved) == nil &&
		saved.Head != "" && saved.State != "" && !saved.Checked.After(time.Now()) && now.Sub(saved.Checked) < time.Minute &&
		(meta.Details == nil || saved.Checked.After(meta.Details.CheckedAt)) {
		if saved.Details != nil && meta.Details != nil {
			saved.Details.Body = meta.Details.Body
		}
		meta.State, meta.Draft, meta.Details = saved.State, saved.Draft, saved.Details
		return livePRStatus{meta: meta, head: saved.Head, checked: saved.Checked}
	}
	live := direct()
	if !live.unavailable && unchanged() {
		saved = cachedPRStatus{Checked: live.checked, Head: live.head, State: live.meta.State, Draft: live.meta.Draft, Details: prWithoutBody(&live.meta).Details}
		if data, err := json.Marshal(saved); err == nil {
			_ = atomicWriteFile(path, data, ".status-*")
		}
	}
	return live
}
