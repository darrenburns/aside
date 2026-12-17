package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The switcher only needs identity, PR state and one timestamp per potentially
// unread thread. Never persist messages, anchors, walkthroughs or source text
// here. Open, CLI and MCP always read the authoritative, validated review.
type discoverySummary struct {
	ID, Repo, Title, Source, Current, Head string
	PR                                     *PRMeta
	Updated, LastCapture                   time.Time
	Activity                               []threadActivity
}

type threadActivity struct {
	Revision int
	At       time.Time
}

func summarizeForDiscovery(r *Review) discoverySummary {
	d := discoverySummary{
		ID: r.ID, Repo: r.Repo, Title: r.Title, Source: r.Source, Current: r.Current,
		Head: r.Snapshots[r.Current].Head, Updated: r.Updated, LastCapture: r.LastCapture, PR: prWithoutBody(r.PR),
	}
	for _, thread := range r.Threads {
		if at, ok := unreadAt(r, thread, 0); ok {
			d.Activity = append(d.Activity, threadActivity{thread.Revision, at})
		}
	}
	return d
}

func prWithoutBody(meta *PRMeta) *PRMeta {
	if meta == nil || meta.Details == nil || meta.Details.Body == "" {
		return meta
	}
	copy, details := *meta, *meta.Details
	details.Body = ""
	copy.Details = &details
	return &copy
}

func (d discoverySummary) unread(seen int) (n int, latest time.Time) {
	for _, change := range d.Activity {
		if change.Revision > seen {
			n++
			if change.At.After(latest) {
				latest = change.At
			}
		}
	}
	return
}

func (d *discoverySummary) IsPR() bool { return d != nil && (d.PR != nil || isPRSource(d.Source)) }
func (d *discoverySummary) prEntry() worktreeEntry {
	return prEntry(&Review{ID: d.ID, Repo: d.Repo, Title: d.Title, Source: d.Source, PR: d.PR, Updated: d.Updated}, d.Head)
}

func sameFileVersion(a, b os.FileInfo) bool {
	return b != nil && !reviewFileChanged(a, b)
}

// Small reviews are cheaper to read than to index. A stamp includes the end
// of the JSON (revision and update time) in case timestamps have coarse
// resolution or were preserved on replacement.
const discoveryThreshold = 256 << 10

func discoveryStamp(path string, info os.FileInfo) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var tail [512]byte
	if _, err = f.ReadAt(tail[:], info.Size()-int64(len(tail))); err != nil {
		return ""
	}
	return digest(string(tail[:]))
}

type savedDiscovery struct {
	Version        int
	Size, Modified int64
	Stamp          string
	Summary        discoverySummary
}

func (s ReviewStore) discover(id string, info os.FileInfo, cacheDir string) (indexedReview, error) {
	path, err := s.path(id)
	if err != nil {
		return indexedReview{}, err
	}
	cache := filepath.Join(cacheDir, id+".json")
	var stamp string
	if info.Size() >= discoveryThreshold {
		stamp = discoveryStamp(path, info)
		if data, err := os.ReadFile(cache); err == nil && stamp != "" {
			var record savedDiscovery
			if json.Unmarshal(data, &record) == nil && record.Version == 1 && record.Size == info.Size() &&
				record.Modified == info.ModTime().UnixNano() && record.Stamp == stamp &&
				record.Summary.ID == id && reviewIDPattern.MatchString(record.Summary.Current) {
				return indexedReview{info: info, review: &record.Summary}, nil
			}
		}
	}
	r, err := s.Read(id)
	if err != nil {
		return indexedReview{}, err
	}
	d := summarizeForDiscovery(r)
	// Concurrent panes may publish the same immutable summary. A stale one
	// can only cause a miss. Never hold a review lock to maintain this cache.
	if stamp != "" {
		if latest, err := os.Stat(path); err == nil && sameFileVersion(info, latest) {
			record := savedDiscovery{Version: 1, Size: info.Size(), Modified: info.ModTime().UnixNano(), Stamp: stamp, Summary: d}
			if data, err := json.Marshal(record); err == nil && os.MkdirAll(cacheDir, 0700) == nil {
				_ = atomicWriteFile(cache, data, ".index-*")
			}
		}
	}
	return indexedReview{info: info, review: &d}, nil
}

// ReviewStore.Update always publishes by rename. Check the directory first
// and reconcile periodically for in-place edits and coarse filesystem clocks.
func (s *worktreeScanner) indexReviews() {
	now := s.now()
	dir, err := os.Stat(s.store.Dir)
	if os.IsNotExist(err) {
		clear(s.reviews)
		s.indexDir = nil
		return
	}
	if err != nil {
		return
	}
	if sameFileVersion(dir, s.indexDir) && now.Sub(s.indexedAt) < time.Minute && !s.requested.After(s.indexedAt) {
		return
	}
	entries, err := os.ReadDir(s.store.Dir)
	if err != nil {
		return
	}
	s.indexDir, s.indexedAt = dir, now
	present := map[string]bool{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !reviewIDPattern.MatchString(id) {
			continue
		}
		present[id] = true
		info, err := entry.Info()
		if err != nil {
			s.indexDir = nil
			continue
		}
		if sameFileVersion(info, s.reviews[id].info) {
			continue
		}
		idx, err := s.store.discover(id, info, filepath.Join(s.store.Dir, "ui", "index"))
		if err != nil {
			delete(s.reviews, id)
			s.indexDir = nil
			continue
		}
		s.reviews[id] = idx
	}
	for id := range s.reviews {
		if !present[id] {
			delete(s.reviews, id)
		}
	}
}

// Read markers and layout state are also replaced atomically. Each scanner
// holds one immutable copy between changes.
type scanCache[T any] struct {
	info  os.FileInfo
	value T
}

func (c *scanCache[T]) get(path string, read func() T) T {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		*c = scanCache[T]{}
		return c.value
	}
	if !sameFileVersion(info, c.info) {
		c.info, c.value = info, read()
	}
	return c.value
}
