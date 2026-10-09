package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	t "github.com/darrenburns/terma"
)

// worktreeEntry is one checkout, or one of your branches without a checkout,
// that Aside can switch to across every known project. A checkout's review ID
// matches what the CLI and MCP open for it.
type worktreeEntry struct {
	Worktree
	Project     string // Worktree family, named by its main checkout.
	Source      string
	ReviewID    string
	Unread      int
	Waiting     time.Time // When the newest unread agent activity arrived.
	Activity    time.Time
	Fingerprint string
	Removed     bool
	Created     time.Time // When you started a branch row's branch.
}

// BranchOnly reports a branch no worktree has checked out. Path is then the
// family checkout Aside reads its commits from.
func (e worktreeEntry) BranchOnly() bool { return strings.HasPrefix(e.Source, "ref:") }

func (e worktreeEntry) Name() string {
	if e.BranchOnly() {
		return e.Branch
	}
	if e.Main {
		return e.Project
	}
	return filepath.Base(e.Path)
}

// sortWorktrees puts entries with unread agent activity first, newest message
// first, then other checkouts by recency. The current entry follows them so the
// first entry is always somewhere else worth going. Branches without a checkout
// come next, newest started first; removed worktrees come last.
func sortWorktrees(entries []worktreeEntry, current string) {
	rank := func(e worktreeEntry) int {
		switch {
		case e.Removed:
			return 4
		case e.ReviewID == current:
			return 2
		case e.Unread > 0:
			return 0
		case e.BranchOnly():
			return 3
		}
		return 1
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		// File edits don't reorder agents waiting on you.
		if rank(a) == 0 && !a.Waiting.Equal(b.Waiting) {
			return a.Waiting.After(b.Waiting)
		}
		if rank(a) == 3 && !a.Created.Equal(b.Created) {
			return a.Created.After(b.Created)
		}
		if !a.Activity.Equal(b.Activity) {
			return a.Activity.After(b.Activity)
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Branch < b.Branch
	})
}

type indexedReview struct {
	modified time.Time
	review   *Review // Threads only; snapshots are dropped to bound memory.
}
type polledWorktree struct {
	at          time.Time
	fingerprint string
	latest      time.Time
}
type ownBranch struct {
	branchTip
	created     time.Time
	fingerprint string
}
type polledBranches struct {
	at       time.Time
	branches []ownBranch
}

// branchFact caches what one branch tip says about ownership and creation.
type branchFact struct {
	key    string // Tip, base, and author it was read for.
	own    bool
	branch ownBranch
}

// worktreeScanner discovers projects from the review store and from the
// repositories Aside was started with, then lists each family's worktrees. It
// runs off the UI thread and only reads Git and the store.
type worktreeScanner struct {
	store    ReviewStore
	seeds    []string
	families map[string]string // Repository path → Git common directory ("" if gone).
	reviews  map[string]indexedReview
	polled   map[string]polledWorktree
	bases    map[string]string // Common directory → default base ref.
	branches map[string]polledBranches
	facts    map[string]map[string]branchFact // Common directory → branch → fact.
	previous map[string]worktreeEntry         // Review ID → entry.
	now      func() time.Time
}

func newWorktreeScanner(store ReviewStore, seeds []string) *worktreeScanner {
	return &worktreeScanner{store: store, seeds: seeds, families: map[string]string{}, reviews: map[string]indexedReview{}, polled: map[string]polledWorktree{}, bases: map[string]string{}, branches: map[string]polledBranches{}, facts: map[string]map[string]branchFact{}, previous: map[string]worktreeEntry{}, now: time.Now}
}

func (s *worktreeScanner) indexReviews() {
	entries, _ := os.ReadDir(s.store.Dir)
	present := map[string]bool{}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !reviewIDPattern.MatchString(id) {
			continue
		}
		present[id] = true
		info, err := entry.Info()
		if err != nil || info.ModTime().Equal(s.reviews[id].modified) {
			continue
		}
		r, err := s.store.Read(id)
		if err != nil {
			continue
		}
		r.Snapshots = nil
		s.reviews[id] = indexedReview{modified: info.ModTime(), review: r}
	}
	for id := range s.reviews {
		if !present[id] {
			delete(s.reviews, id)
		}
	}
}

func (s *worktreeScanner) family(repo string) string {
	if dir, ok := s.families[repo]; ok {
		return dir
	}
	dir := ""
	if info, err := os.Stat(repo); err == nil && info.IsDir() {
		dir, _ = gitCommonDir(repo)
	}
	s.families[repo] = dir
	return dir
}

// ownBranches lists the family's unmerged branches with your commits, at most
// every 10 seconds. Each branch tip is read once.
func (s *worktreeScanner) ownBranches(dir, member, base string, now time.Time) []ownBranch {
	if poll, ok := s.branches[dir]; ok && now.Sub(poll.at) < 10*time.Second {
		return poll.branches
	}
	poll := polledBranches{at: now}
	email := authorEmail(member)
	baseOID, tips, err := unmergedBranches(member, base)
	facts := map[string]branchFact{}
	if email != "" && err == nil {
		for _, tip := range tips {
			key := tip.Tip + "\x00" + baseOID + "\x00" + email
			fact, ok := s.facts[dir][tip.Name]
			if !ok || fact.key != key {
				fact = branchFact{key: key, branch: ownBranch{branchTip: tip}}
				fact.branch.created, fact.own = branchOrigin(member, baseOID, tip, email)
				if fact.own {
					fact.branch.fingerprint = refFingerprint(member, baseOID, tip.Tip)
				}
			}
			facts[tip.Name] = fact
			if fact.own {
				poll.branches = append(poll.branches, fact.branch)
			}
		}
	}
	s.facts[dir], s.branches[dir] = facts, poll
	return poll.branches
}

// scan returns every known worktree, sorted for the switcher. Busy or current
// worktrees are fingerprinted every few seconds; idle ones less often.
func (s *worktreeScanner) scan(current string) []worktreeEntry {
	s.indexReviews()
	seen := s.store.SeenRevisions()
	members := map[string]string{} // Common directory → an existing member.
	repos := append([]string{}, s.seeds...)
	for _, indexed := range s.reviews {
		repos = append(repos, indexed.review.Repo)
	}
	for _, repo := range repos {
		if dir := s.family(repo); dir != "" && members[dir] == "" {
			if _, err := os.Stat(repo); err == nil {
				members[dir] = repo
			}
		}
	}
	now := s.now()
	var entries []worktreeEntry
	found := map[string]bool{} // Review IDs.
	withReview := func(e *worktreeEntry) {
		if indexed, ok := s.reviews[e.ReviewID]; ok {
			e.Unread, e.Waiting = unreadThreads(indexed.review, seen[e.ReviewID])
			e.Activity = indexed.review.Updated
		}
	}
	for dir, member := range members {
		worktrees, err := listWorktrees(member)
		if err != nil {
			continue
		}
		base, ok := s.bases[dir]
		if !ok {
			base = defaultBaseRef(member)
			s.bases[dir] = base
		}
		project := strings.TrimSuffix(filepath.Base(dir), ".git")
		if filepath.Base(dir) == ".git" {
			project = filepath.Base(filepath.Dir(dir))
		}
		for _, w := range worktrees {
			if w.Main {
				project = filepath.Base(w.Path)
			}
		}
		for _, w := range worktrees {
			source := "worktree"
			if !w.Main && base != "" {
				source = "branch:" + base
			}
			e := worktreeEntry{Worktree: w, Project: project, Source: source, ReviewID: liveReviewID(w.Path, source), Removed: w.Prunable}
			withReview(&e)
			if !e.Removed {
				poll := s.polled[w.Path]
				interval := 30 * time.Second
				if e.ReviewID == current || now.Sub(poll.latest) < 10*time.Minute {
					interval = 3 * time.Second
				}
				if now.Sub(poll.at) >= interval {
					if fingerprint, latest, err := worktreeActivity(w.Path); err == nil {
						poll = polledWorktree{at: now, fingerprint: fingerprint, latest: latest}
						s.polled[w.Path] = poll
					}
				}
				e.Fingerprint = poll.fingerprint

				if poll.latest.After(e.Activity) {
					e.Activity = poll.latest
				}
			}
			found[e.ReviewID] = true
			entries = append(entries, e)
		}
		// A checked-out branch is already its worktree's row. The others are
		// read through the main checkout, else the first one Git lists, so
		// their review IDs stay put.
		checkedOut, home := map[string]bool{}, ""
		for _, w := range worktrees {
			if !w.Prunable {
				checkedOut[w.Branch] = true
				if home == "" {
					home = w.Path
				}
			}
		}
		if home == "" || base == "" {
			continue
		}
		for _, b := range s.ownBranches(dir, member, base, now) {
			if checkedOut[b.Name] {
				continue
			}
			source := refSource(b.Name, base)
			e := worktreeEntry{Worktree: Worktree{Path: home, Head: b.Tip, Branch: b.Name}, Project: project, Source: source, ReviewID: liveReviewID(home, source), Created: b.created, Fingerprint: b.fingerprint}
			withReview(&e)
			found[e.ReviewID] = true
			entries = append(entries, e)
		}
	}
	// Keep worktrees removed during this session reachable; their reviews
	// still hold the captured snapshot and any conversation. A branch row
	// just goes: it was deleted, merged, or now has a worktree.
	for id, old := range s.previous {
		if !found[id] && !old.BranchOnly() {
			old.Removed = true
			entries = append(entries, old)
		}
	}
	s.previous = map[string]worktreeEntry{}
	for _, e := range entries {
		s.previous[e.ReviewID] = e
	}
	sortWorktrees(entries, current)
	return entries
}

// newestUnread finds the worktree whose agent most recently wrote something you
// haven't seen, so Aside can open there instead of where it was started.
func (s *worktreeScanner) newestUnread() (repo, source string, unread int, ok bool) {
	s.indexReviews()
	seen := s.store.SeenRevisions()
	var newest time.Time
	for id, indexed := range s.reviews {
		r := indexed.review
		if id != liveReviewID(r.Repo, r.Source) {
			continue // PR, range, and saved reviews aren't worktrees.
		}
		n, at := unreadThreads(r, seen[id])
		if n == 0 || !at.After(newest) {
			continue
		}
		if info, err := os.Stat(r.Repo); err != nil || !info.IsDir() {
			continue
		}
		repo, source, unread, newest, ok = r.Repo, r.Source, n, at, true
	}
	return
}

// openNewestUnread captures the worktree with the newest unread agent activity.
// It returns nil when nothing is waiting or the worktree can't be captured.
func openNewestUnread(store ReviewStore) (r *Review, fingerprint, status string) {
	repo, source, unread, ok := newWorktreeScanner(store, nil).newestUnread()
	if !ok {
		return nil, "", ""
	}
	fingerprint = liveFingerprint(repo, source)
	r, err := openLiveReview(store, repo, source)
	if err != nil {
		return nil, "", ""
	}
	// The status bar already offers Ctrl+R while other worktrees have news.
	return r, fingerprint, fmt.Sprintf("Opened %s: %d new", filepath.Base(repo), unread)
}

// WatchWorktrees rescans in the background and hands results to the UI loop.
func (a *Aside) WatchWorktrees(ctx context.Context, seeds []string) {
	scanner := newWorktreeScanner(a.store, seeds)
	go func() {
		for {
			entries := scanner.scan(*a.watchedID.Load())
			t.Dispatch(func() { a.setWorktrees(entries) })
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
}

func (a *Aside) setWorktrees(entries []worktreeEntry) {
	for i, e := range entries {
		// Activity in the worktree you are looking at is already read.
		if e.ReviewID == a.review.ID {
			entries[i].Unread = 0
		}
		if a.meta.Path == "" && e.ReviewID == a.review.ID {
			a.meta = e
		}
	}
	if !reflect.DeepEqual(entries, a.worktrees) {
		a.worktrees = entries
		a.bump()
	}
}

// currentWorktree is the discovery entry for the active workspace, if any.
func (a *Aside) currentWorktree() (worktreeEntry, bool) {
	for _, e := range a.worktrees {
		if e.ReviewID == a.review.ID {
			return e, true
		}
	}
	return a.meta, a.meta.Path != ""
}

// stale reports that the active worktree changed since its snapshot.
func (a *Aside) stale(e worktreeEntry) bool {
	w := a.workspaces[e.ReviewID]

	return w != nil && w.captured != "" && e.Fingerprint != "" && w.captured != e.Fingerprint
}

// activeStale reports that the worktree on screen changed since its snapshot.
func (a *Aside) activeStale() bool {
	e, ok := a.currentWorktree()
	return ok && e.ReviewID == a.review.ID && a.stale(e)
}

// unreadElsewhere totals unread activity outside the active worktree.
func (a *Aside) unreadElsewhere() (threads, worktrees int) {
	for _, e := range a.worktrees {
		if e.ReviewID != a.review.ID && e.Unread > 0 {
			threads += e.Unread
			worktrees++
		}
	}
	return
}

func (a *Aside) markRead() {
	if a.review != nil {
		_ = a.store.MarkSeen(a.review.ID, a.review.Revision)
	}
}

// switchWorktree shows the entry's workspace, keeping any other workspace's
// cursor, scroll, filter, and half-written comment for when you return.
func (a *Aside) switchWorktree(e worktreeEntry) {
	if e.ReviewID == a.review.ID {
		return
	}
	if w := a.workspaces[e.ReviewID]; w != nil {
		a.show(w)
		return
	}
	if e.Removed {
		r, err := a.store.Read(e.ReviewID)
		if err != nil {
			a.status.Set(e.Name() + " was removed before Aside captured it")
			return
		}
		w := a.newWorkspace(r)
		w.meta = e
		a.show(w)
		return
	}
	a.loading = e.ReviewID
	a.status.Set("Capturing " + e.Project + " / " + e.Name() + "…")
	store := a.store
	go func() {
		fingerprint := liveFingerprint(e.Path, e.Source)
		r, err := openLiveReview(store, e.Path, e.Source)
		t.Dispatch(func() { a.finishSwitch(e, fingerprint, r, err) })
	}()
}
func (a *Aside) finishSwitch(e worktreeEntry, fingerprint string, r *Review, err error) {
	if a.loading != e.ReviewID {
		return // A later switch superseded this one.
	}
	a.loading = ""
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	w := a.newWorkspace(r)
	w.meta, w.captured = e, fingerprint
	a.status.Set("")
	a.show(w)
}

// show activates w and, unless you left a draft or filter there, opens the
// newest comment that arrived since you last looked.
func (a *Aside) show(w *workspace) {
	a.rememberPosition()
	a.loading = ""
	seen := a.store.SeenRevisions()[w.review.ID]
	a.activate(w)
	if w.files == nil {
		a.rebuildFiles()
	}
	if r, err := a.store.Read(w.review.ID); err == nil && r.Revision > w.review.Revision && !w.editing.Peek() {
		a.apply(r)
	}
	if !w.editing.Peek() && !w.filtering.Peek() {
		a.revealUnread(seen)
	}
	a.markRead()
	for i := range a.worktrees {
		if a.worktrees[i].ReviewID == w.review.ID {
			a.worktrees[i].Unread = 0
		}
	}
	a.bump()
	switch {
	case w.editing.Peek():
		t.RequestFocus(editorID)
	case w.filtering.Peek():
		t.RequestFocus(filterID)
	default:
		t.RequestFocus(viewerScrollID)
	}
}
