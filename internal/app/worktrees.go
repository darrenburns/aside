package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	t "github.com/darrenburns/terma"
)

// worktreeEntry is one checkout, PR review, or unmerged branch without a
// checkout that Aside can switch to across every known project.
type worktreeEntry struct {
	Worktree
	commonDir   string // Obtained by background discovery, shared with the pane registry.
	Project     string // Worktree family, named by its main checkout (or PR repo).
	Source      string
	ReviewID    string
	PR          *PRMeta
	PRTitle     string
	Unread      int
	Unviewed    bool      // PR review or its latest snapshot has not been opened yet.
	Waiting     time.Time // When the newest unread agent activity arrived.
	Activity    time.Time
	Fingerprint string
	Removed     bool
	Created     time.Time // When you started a branch row's branch.
}

// BranchOnly reports a branch no worktree has checked out. Path is then the
// family checkout Aside reads its commits from.
func (e worktreeEntry) BranchOnly() bool { return strings.HasPrefix(e.Source, "ref:") }

// IsPR reports a saved GitHub pull request review.
func (e worktreeEntry) IsPR() bool { return e.PR != nil || isPRSource(e.Source) }

// PRClosed reports a merged or closed PR review that should sink below active work.
func (e worktreeEntry) PRClosed() bool {
	return e.IsPR() && e.PR != nil && (e.PR.State == "MERGED" || e.PR.State == "CLOSED")
}

func (e worktreeEntry) Name() string {
	if e.IsPR() {
		if e.PR != nil && e.PR.Number > 0 {
			return fmt.Sprintf("#%d", e.PR.Number)
		}
		if e.PRTitle != "" {
			return e.PRTitle
		}
		return "PR"
	}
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
			return 5
		case e.PRClosed() && e.ReviewID != current:
			return 4
		case e.ReviewID == current:
			return 2
		case e.Unread > 0 || e.Unviewed:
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
		if a.Branch != b.Branch {
			return a.Branch < b.Branch
		}
		return a.ReviewID < b.ReviewID
	})
}

type indexedReview struct {
	info          os.FileInfo
	review        *discoverySummary
	remoteChecked time.Time
	remoteHead    string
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
type cachedWorktreeList struct {
	at        time.Time
	sig       string
	worktrees []Worktree
}

// branchFact caches what one branch tip says about ownership and creation.
type branchFact struct {
	key    string // Tip, base, and author it was read for.
	own    bool
	branch ownBranch
}

// worktreeScanner discovers projects from the review store and from the
// repositories Aside was started with, then lists each family's worktrees. It
// runs off the UI thread. Only background status hints are written to the UI cache.
type worktreeScanner struct {
	store          ReviewStore
	seeds          []string
	families       map[string]string // Repository path → Git common directory ("" if gone).
	lists          map[string]cachedWorktreeList
	reviews        map[string]indexedReview
	indexDir       os.FileInfo
	indexedAt      time.Time
	seen           scanCache[map[string]int]
	states         scanCache[map[string]reviewUIState]
	polled         map[string]polledWorktree // Live review ID → last background status.
	statusInterval time.Duration
	bases          map[string]string // Common directory → default base ref.
	branches       map[string]polledBranches
	facts          map[string]map[string]branchFact // Common directory → branch → fact.
	previous       map[string]worktreeEntry         // Review ID → entry.
	now            func() time.Time
	requested      time.Time // Last time the user opened the switcher.
}

func newWorktreeScanner(store ReviewStore, seeds []string) *worktreeScanner {
	return &worktreeScanner{
		store: store, seeds: seeds, now: time.Now, statusInterval: defaultGitStatusInterval,
		families: map[string]string{}, lists: map[string]cachedWorktreeList{},
		reviews: map[string]indexedReview{}, polled: map[string]polledWorktree{},
		bases: map[string]string{}, branches: map[string]polledBranches{},
		facts: map[string]map[string]branchFact{}, previous: map[string]worktreeEntry{},
	}
}

func worktreeListSig(dir string, prev []Worktree) string {
	var b strings.Builder
	statInto := func(p string) {
		info, err := os.Stat(p)
		if err != nil {
			b.WriteString("-\n")
			return
		}
		b.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(info.Size(), 10))
		b.WriteByte('\n')
	}
	statInto(filepath.Join(dir, "HEAD"))
	wtDir := filepath.Join(dir, "worktrees")
	statInto(wtDir)
	if entries, err := os.ReadDir(wtDir); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			b.WriteString(name)
			b.WriteByte('\t')
			statInto(filepath.Join(wtDir, name, "HEAD"))
			statInto(filepath.Join(wtDir, name, "gitdir"))
		}
	}
	for _, w := range prev {
		if w.Prunable {
			continue
		}
		b.WriteString(w.Path)
		if info, err := os.Stat(w.Path); err == nil && info.IsDir() {
			b.WriteString("=1\n")
		} else {
			b.WriteString("=0\n")
		}
	}
	return b.String()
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

// Keep Git ref lookups independent of the more frequent store and unread scans.
// A switcher request stays pending until even a recently refreshed list can run.
func (s *worktreeScanner) refsDue(now, checked time.Time, active bool) bool {
	age := now.Sub(checked)
	return checked.IsZero() || age >= time.Minute || age >= 10*time.Second && (active || s.requested.After(checked))
}

// ownBranchesFor lists the family's unmerged branches with your commits.
func ownBranchesFor(member, base string, now time.Time, prevFacts map[string]branchFact) (polledBranches, map[string]branchFact) {
	poll := polledBranches{at: now}
	email := authorEmail(member)
	baseOID, tips, err := unmergedBranches(member, base)
	facts := map[string]branchFact{}
	if email != "" && err == nil {
		for _, tip := range tips {
			key := tip.Tip + "\x00" + baseOID + "\x00" + email
			fact, ok := prevFacts[tip.Name]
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
	return poll, facts
}

type familyScanInput struct {
	dir        string
	member     string
	cachedList cachedWorktreeList
	hasList    bool
	base       string
	hasBase    bool
	branchPoll polledBranches
	readRefs   bool
	facts      map[string]branchFact
}

type familyScanResult struct {
	dir        string
	ok         bool
	list       cachedWorktreeList
	base       string
	branchPoll polledBranches
	facts      map[string]branchFact
	entries    []worktreeEntry
}

func scanFamily(in familyScanInput, now time.Time) familyScanResult {
	res := familyScanResult{dir: in.dir}
	var worktrees []Worktree
	if in.hasList && now.Sub(in.cachedList.at) < 60*time.Second && worktreeListSig(in.dir, in.cachedList.worktrees) == in.cachedList.sig {
		worktrees = in.cachedList.worktrees
		res.list = in.cachedList
	} else {
		var err error
		worktrees, err = listWorktrees(in.member)
		if err != nil {
			return res
		}
		res.list = cachedWorktreeList{at: now, sig: worktreeListSig(in.dir, worktrees), worktrees: worktrees}
	}
	res.ok = true
	base := in.base
	if !in.hasBase {
		base = defaultBaseRef(in.member)
	}
	res.base = base

	project := strings.TrimSuffix(filepath.Base(in.dir), ".git")
	if filepath.Base(in.dir) == ".git" {
		project = filepath.Base(filepath.Dir(in.dir))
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
		res.entries = append(res.entries, e)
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
	res.branchPoll, res.facts = in.branchPoll, in.facts
	if home == "" || base == "" {
		return res
	}
	if in.readRefs {
		res.branchPoll, res.facts = ownBranchesFor(in.member, base, now, in.facts)
	}
	for _, b := range res.branchPoll.branches {
		if checkedOut[b.Name] {
			continue
		}
		source := refSource(b.Name, base)
		e := worktreeEntry{Worktree: Worktree{Path: home, Head: b.Tip, Branch: b.Name}, Project: project, Source: source, ReviewID: liveReviewID(home, source), Created: b.created, Fingerprint: b.fingerprint}
		res.entries = append(res.entries, e)
	}
	return res
}

// Resolve due tracking refs in batches per checkout, including misses for
// branches from forks. Only the current PR needs the shorter refresh interval.
func (s *worktreeScanner) checkPRHeads(now time.Time, current string, states map[string]reviewUIState) {
	byRepo := make(map[string][]string)
	for id, entry := range s.reviews {
		r := entry.review
		if r.Repo == "" || r.PR == nil || r.PR.HeadRef == "" || r.PR.State == "CLOSED" || r.PR.State == "MERGED" {
			continue
		}
		if id != current && states[id].Archived || !s.refsDue(now, entry.remoteChecked, id == current) {
			continue
		}
		byRepo[r.Repo] = append(byRepo[r.Repo], id)
	}
	for repo, ids := range byRepo {
		branches := make([]string, len(ids))
		for i, id := range ids {
			branches[i] = s.reviews[id].review.PR.HeadRef
		}
		heads := remoteBranchHeads(repo, branches)
		for i, id := range ids {
			entry := s.reviews[id]
			entry.remoteHead, entry.remoteChecked = heads[branches[i]], now
			s.reviews[id] = entry
		}
	}
}

// scan discovers checkouts without reading their working trees. Only the
// current live checkout needs a background status check.
func (s *worktreeScanner) scan(current string) []worktreeEntry {
	s.indexReviews()
	seen := s.seen.get(s.store.seenPath(), s.store.SeenRevisions)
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
	var activeBranchFamily string
	if r := s.reviews[current].review; r != nil && strings.HasPrefix(r.Source, "ref:") {
		activeBranchFamily = s.family(r.Repo)
	}
	inputs := make([]familyScanInput, 0, len(members))
	for dir, member := range members {
		list, hasList := s.lists[dir]
		base, hasBase := s.bases[dir]
		bp := s.branches[dir]
		inputs = append(inputs, familyScanInput{
			dir:        dir,
			member:     member,
			cachedList: list,
			hasList:    hasList,
			base:       base,
			hasBase:    hasBase,
			branchPoll: bp,
			readRefs:   s.refsDue(now, bp.at, dir == activeBranchFamily),
			facts:      s.facts[dir],
		})
	}
	results := make([]familyScanResult, len(inputs))
	if len(inputs) <= 1 {
		for i, in := range inputs {
			results[i] = scanFamily(in, now)
		}
	} else {
		workers := min(len(inputs), 4)
		jobs := make(chan int, len(inputs))
		for i := range inputs {
			jobs <- i
		}
		close(jobs)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					results[idx] = scanFamily(inputs[idx], now)
				}
			}()
		}
		wg.Wait()
	}

	var entries []worktreeEntry
	found := map[string]bool{} // Review IDs.
	withReview := func(e *worktreeEntry) {
		if indexed, ok := s.reviews[e.ReviewID]; ok {
			e.Unread, e.Waiting = indexed.review.unread(seen[e.ReviewID])
			if indexed.review.Updated.After(e.Activity) {
				e.Activity = indexed.review.Updated
			}
		}
	}
	for _, res := range results {
		if !res.ok {
			continue
		}
		s.lists[res.dir] = res.list
		s.bases[res.dir] = res.base
		if res.facts != nil {
			s.facts[res.dir] = res.facts
			s.branches[res.dir] = res.branchPoll
		}
		for _, e := range res.entries {
			e.commonDir = res.dir
			if !e.Removed && !e.BranchOnly() {
				s.checkoutActivity(&e, current)
			}
			withReview(&e)
			found[e.ReviewID] = true
			entries = append(entries, e)
		}
	}
	// Saved PR reviews appear alongside worktrees in the switcher.
	uiStates := s.states.get(s.store.reviewStatePath(), s.store.LoadAllReviewUIStates)
	s.checkPRHeads(now, current, uiStates)
	for id, indexed := range s.reviews {
		r := indexed.review
		if found[id] || !r.IsPR() {
			continue
		}
		st := uiStates[id]
		if st.Archived && id != current {
			continue
		}
		e := r.prEntry()
		e.commonDir = s.families[r.Repo]
		if indexed.remoteHead != "" {
			e.Fingerprint = indexed.remoteHead
		}
		unviewed := false
		if id != current && (r.PR == nil || (r.PR.State != "MERGED" && r.PR.State != "CLOSED")) {
			if seen[id] == 0 && st.LastSeenSnapshot == "" {
				unviewed = true
			} else if st.LastSeenSnapshot != "" && st.LastSeenSnapshot != r.Current {
				unviewed = true
			}
		}
		e.Unviewed = unviewed
		withReview(&e)
		if e.Unviewed && e.Waiting.IsZero() {
			e.Waiting = r.Updated
		}
		found[id] = true
		entries = append(entries, e)
	}
	// Keep worktrees removed during this session reachable; their reviews
	// still hold the captured snapshot and any conversation. Branch and PR
	// rows drop out once gone.
	for id, old := range s.previous {
		if !found[id] && !old.BranchOnly() && !old.IsPR() {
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

// newestUnread finds the worktree or PR review whose agent most recently wrote
// something you haven't seen, so Aside can open there instead of where it was started.
func (s *worktreeScanner) newestUnread() (id, repo, source string, isPR bool, unread int, ok bool) {
	s.indexReviews()
	seen := s.seen.get(s.store.seenPath(), s.store.SeenRevisions)
	var newest time.Time
	for reviewID, indexed := range s.reviews {
		r := indexed.review
		pr := r.IsPR()
		if !pr && (!isLiveSource(r.Source) || reviewID != liveReviewID(r.Repo, r.Source)) {
			continue // Arbitrary range and saved reviews aren't auto-opened.
		}
		n, at := indexed.review.unread(seen[reviewID])
		if n == 0 || !at.After(newest) {
			continue
		}
		if !pr {
			if info, err := os.Stat(r.Repo); err != nil || !info.IsDir() {
				continue
			}
		}
		id, repo, source, isPR, unread, newest, ok = reviewID, r.Repo, r.Source, pr, n, at, true
	}
	return
}

// openNewestUnread opens the worktree or PR review with the newest unread agent
// activity. It returns nil when nothing is waiting or it can't be captured.
func openNewestUnread(store ReviewStore) (r *Review, fingerprint, status string) {
	return newWorktreeScanner(store, nil).openNewestUnread()
}

func (s *worktreeScanner) openNewestUnread() (r *Review, fingerprint, status string) {
	store := s.store
	id, repo, source, isPR, unread, ok := s.newestUnread()
	if !ok {
		return nil, "", ""
	}
	r, err := store.Read(id)
	if err != nil || r.Repo != repo || r.Source != source || r.IsPR() != isPR {
		return nil, "", ""
	}
	if isPR {
		return r, r.Snapshots[r.Current].Head, fmt.Sprintf("Opened %s: %d new", prDisplayTitle(r), unread)
	}
	r, fingerprint, err = openLiveReviewWithFingerprint(store, repo, source)
	if err != nil {
		return nil, "", ""
	}
	// The status bar already offers Ctrl+R while other worktrees have news.
	return r, fingerprint, fmt.Sprintf("Opened %s: %d new", filepath.Base(repo), unread)
}

// WatchWorktrees rescans in the background and hands results to the UI loop.
func (a *Aside) WatchWorktrees(ctx context.Context, scanner *worktreeScanner, statusInterval time.Duration) {
	scanner.statusInterval = statusInterval
	a.scanRequests = make(chan struct{}, 1)
	go func() {
		// Publish saved PRs before any Git commands, including family discovery.
		scanner.indexReviews()
		var saved []worktreeEntry
		states := scanner.states.get(a.store.reviewStatePath(), a.store.LoadAllReviewUIStates)
		current := *a.watchedID.Load()
		for id, idx := range scanner.reviews {
			if idx.review.IsPR() && (!states[id].Archived || id == current) {
				saved = append(saved, idx.review.prEntry())
			}
		}
		if len(saved) > 0 {
			sortWorktrees(saved, current)
			a.dispatch(func() { a.setWorktrees(saved) })
		}
		var lastEntries []worktreeEntry
		var lastCurrent string
		dispatched := false
		for {
			current := *a.watchedID.Load()
			entries := scanner.scan(current)
			if !dispatched || current != lastCurrent || !reflect.DeepEqual(entries, lastEntries) {
				dispatched = true
				lastCurrent = current
				lastEntries = append([]worktreeEntry(nil), entries...)
				a.dispatch(func() { a.setWorktrees(entries) })
			}
			select {
			case <-ctx.Done():
				return
			case <-a.scanRequests:
				scanner.requested = scanner.now()
			case <-time.After(4 * time.Second):
			}
		}
	}()
}

type worktreeChromeSummary struct {
	stale           bool
	unreadThreads   int
	unreadWorktrees int
	hasMultiple     bool
	currentOK       bool
	currentID       string
	currentProject  string
	currentMain     bool
	currentName     string
	currentBranch   string
}

func (a *Aside) worktreeChromeSummary() worktreeChromeSummary {
	threads, worktrees := a.unreadElsewhere()
	cur, ok := a.currentWorktree()
	return worktreeChromeSummary{
		stale:           a.activeStale(),
		unreadThreads:   threads,
		unreadWorktrees: worktrees,
		hasMultiple:     len(a.worktrees) > 1,
		currentOK:       ok,
		currentID:       cur.ReviewID,
		currentProject:  cur.Project,
		currentMain:     cur.Main,
		currentName:     cur.Name(),
		currentBranch:   cur.Branch,
	}
}

func (a *Aside) setWorktrees(entries []worktreeEntry) {
	firstScan := !a.worktreesLoaded
	a.worktreesLoaded = true
	prevSummary := a.worktreeChromeSummary()
	for i, e := range entries {
		// Activity in the worktree you are looking at is already read.
		if e.ReviewID == a.review.ID {
			entries[i].Unread = 0
		}
		if a.meta.ReviewID == "" && a.meta.Path == "" && e.ReviewID == a.review.ID {
			a.meta = e
		}
	}
	changed := !reflect.DeepEqual(entries, a.worktrees)
	if changed {
		a.worktrees = entries
		a.syncControlInfo()
		a.syncOverviewLists()
	}
	if (changed || firstScan) && a.switcher.Visible.Peek() {
		a.switcher.SetItems(a.switcherItems())
	}
	if a.openSwitcherOnReady && firstScan {
		a.openSwitcherOnReady = false
		if len(a.worktrees) > 0 && a.standby() && !a.palette.Visible.Peek() {
			a.openSwitcher()
			return
		}
		a.bump()
		return
	}
	if changed && (a.switcher.Visible.Peek() || a.palette.Visible.Peek() || a.standby() || a.worktreeChromeSummary() != prevSummary) {
		a.bump()
	} else if firstScan && a.standby() {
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
	return a.meta, a.meta.Path != "" || a.meta.ReviewID != ""
}

// stale reports that the active worktree changed since its snapshot.
func (a *Aside) stale(e worktreeEntry) bool {
	w := a.workspaces[e.ReviewID]
	if e.PR != nil && a.prHeadChanged(e.ReviewID, e.PR, e.Head) {
		return true
	}
	return w != nil && w.captured != "" && e.Fingerprint != "" && w.captured != e.Fingerprint
}

func (a *Aside) prHeadChanged(id string, pr *PRMeta, head string) bool {
	live := a.livePRs[id]
	return live.head != "" && live.head != head && (pr.Details == nil || live.checked.After(pr.Details.CheckedAt))
}

// activeStale reports that the worktree or PR on screen changed since its snapshot.
func (a *Aside) activeStale() bool {
	if r := a.review; r != nil && r.PR != nil && a.prHeadChanged(r.ID, r.PR, r.Snapshots[r.Current].Head) {
		return true
	}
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
	if a.review == nil || a.review.ID == "" {
		return
	}
	store, id, rev, snapshot := a.store, a.review.ID, a.review.Revision, a.review.Current
	a.enqueue(&a.preferences, func() {
		if store.SeenRevisions()[id] < rev {
			_ = store.MarkSeen(id, rev)
		}
		if store.LoadReviewUIState(id).LastSeenSnapshot == snapshot {
			return
		}
		_ = store.UpdateReviewUIState(id, func(st *reviewUIState) { st.LastSeenSnapshot = snapshot })
	})
}

func (a *Aside) archiveCurrentReview() {
	if a.review == nil {
		return
	}
	id := a.review.ID
	if i := a.memberIndex(id); i >= 0 {
		a.reviewSet = slices.Delete(a.reviewSet, i, i+1)
	}
	a.updateUIState(id, func(st *reviewUIState) {
		st.Archived = true
	})
	kept := a.worktrees[:0]
	var next *worktreeEntry
	for i := range a.worktrees {
		if a.worktrees[i].ReviewID == id {
			continue
		}
		kept = append(kept, a.worktrees[i])
		if next == nil && !a.worktrees[i].PRClosed() && !a.worktrees[i].Removed {
			e := a.worktrees[i]
			next = &e
		}
	}
	a.worktrees = kept
	if next != nil {
		a.switchWorktree(*next)
		a.notifyInfo("Review archived")
		return
	}
	a.notifyInfo("Review archived · hidden from ^t switcher")
	a.bump()
}

// switchWorktree shows the entry's workspace, keeping any other workspace's
// cursor, scroll, filter, and half-written comment for when you return.
func (a *Aside) switchWorktree(e worktreeEntry) {
	a.switchSeq++
	a.loading = ""
	if e.ReviewID == a.review.ID {
		return
	}
	if w := a.workspaces[e.ReviewID]; w != nil {
		// A cached workspace was marked read on departure. Avoid decoding its
		// history again when discovery reports no activity. Watch still checks
		// for newer revisions, including writes racing this switch.
		if w.editing.Peek() || w.writing != nil || (a.async && e.Unread == 0 && !e.Activity.After(w.review.Updated)) {
			a.show(w, w.review, w.review.Revision)
			return
		}
		a.switchSaved(e)
		return
	}
	if e.IsPR() || e.Removed {
		a.switchSaved(e)
		return
	}
	a.loading = e.ReviewID
	store, seq := a.store, a.switchSeq
	go func() {
		r, fingerprint, err := openLiveReviewWithFingerprint(store, e.Path, e.Source)
		pane := store.preparePane(r)
		if err == nil {
			pane.doc, err = store.snapshotDocument(r.Snapshots[r.Current])
		}
		a.dispatch(func() {
			if a.switchSeq != seq || a.loading != e.ReviewID {
				return
			}
			a.loading = ""
			if err != nil {
				a.notifyError(err.Error())
				return
			}
			w := a.newWorkspace(pane)
			w.meta, w.captured = e, fingerprint
			a.status.Set("")
			a.show(w, r, pane.seen)
		})
	}()
}

// show activates w and, unless you left a draft or filter there, opens the
// newest comment that arrived since you last looked.
func (a *Aside) show(w *workspace, latest *Review, seen int) {
	wasStandby := a.standby()
	a.openSwitcherOnReady = false
	a.rememberPosition()
	a.loading = ""
	a.activate(w)
	if p := w.writing; p != nil && p.finish != nil {
		p.finish()
	}
	if wasStandby {
		a.status.Set("")
	}
	if w.files == nil {
		a.rebuildFiles()
	} else if w.waitingForText && !w.readingText {
		a.renderActive(true)
	} else if w.fileUnified != nil && w.sectionMode != a.displayMode() {
		// Layout is shared, but each cached section only has rows for the
		// layout in which it was built. Reuse both rendered files on return.
		a.resectionActive(true)
	}
	if latest.Revision > w.review.Revision && w.writing == nil && !w.editing.Peek() && !a.hasCharSelection() && !a.selectionDragging() {
		if latest.IsPR() {
			w.captured = latest.Snapshots[latest.Current].Head
		}
		a.apply(latest)
	}
	if w.writing == nil && !w.editing.Peek() && !w.filtering.Peek() && !a.hasAnySelection() {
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
