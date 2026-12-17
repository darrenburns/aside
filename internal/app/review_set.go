package app

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// A set is an ordered list of existing PR reviews. Membership belongs to
// the pane, never to the shared review or its immutable snapshots.
type reviewSetResult struct {
	Reviews []ReviewSummary `json:"reviews"`
	Show    *ShowResult     `json:"show,omitempty"`
}

func bindPRFlags(flags *flag.FlagSet, refs *[]string) {
	flags.Func("pr", "PR number or URL (repeat in review order for a set)", func(value string) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("missing PR number or URL")
		}
		*refs = append(*refs, strings.TrimSpace(value))
		return nil
	})
}

func allPRURLs(refs []string) bool {
	for _, ref := range refs {
		if !isPRURL(ref) {
			return false
		}
	}
	return len(refs) > 0
}

// Finish capturing the entire set before sending a single show request.
// Earlier successful captures remain available locally if a later one fails.
func captureSet(store ReviewStore, repo string, refs []string) ([]*Review, error) {
	if len(refs) == 0 {
		return nil, errors.New("expected at least one PR")
	}
	// Canonicalize before capture so duplicate arguments don't create
	// additional revisions, and invalid input cannot open a partial set.
	type target struct{ ref, project string }
	var targets []target
	seen := map[string]bool{}
	for _, ref := range refs {
		var project string
		if n, ok := parsePRNumber(ref); ok {
			ref = fmt.Sprint(n)
		} else if p, ok := parsePRURL(ref); ok {
			ref = p.URL
			project = strings.ToLower(p.Host + "/" + p.Owner + "/" + p.Repo)
		} else {
			return nil, fmt.Errorf("invalid PR number or URL %q", ref)
		}
		key := strings.ToLower(ref)
		if !seen[key] {
			targets = append(targets, target{ref, project})
			seen[key] = true
		}
	}

	// Keep only a few captured diffs in memory. Git and gh reads may
	// overlap, but publish strictly in order, stopping at the first failure.
	// Separate numbers from URLs so an already resolved number can suppress
	// a later URL before making another request.
	const parallel = 3
	roots := map[string]string{}
	captured := map[string]bool{}
	var reviews []*Review
	for len(targets) > 0 {
		var batch []*setCapture
		var wg sync.WaitGroup
		for len(targets) > 0 && len(batch) < parallel {
			next := targets[0]
			if len(batch) > 0 && (next.project == "") != (batch[0].rootByNumber) {
				break
			}
			targets = targets[1:]
			if captured[prReviewID(next.ref)] {
				continue
			}
			job := &setCapture{ref: next.ref, rootByNumber: next.project == ""}
			batch = append(batch, job)
			var ok bool
			job.repo, ok = roots[next.project]
			if !ok {
				job.repo, job.err = resolvePRRepo(store, repo, next.ref)
				if job.err != nil {
					break
				}
				roots[next.project] = job.repo
			}
			wg.Go(job.read)
		}
		wg.Wait()
		for _, job := range batch {
			if job.err != nil {
				return nil, fmt.Errorf("open PR %s: %w", job.ref, job.err)
			}
			if captured[prReviewID(job.meta.URL)] {
				continue
			}
			r, err := store.OpenPR(job.repo, job.title, job.meta, job.snapshot)
			if errors.Is(err, errCaptureSuperseded) {
				job.read()
				if job.err != nil {
					return nil, fmt.Errorf("open PR %s: %w", job.ref, job.err)
				}
				r, err = store.OpenPR(job.repo, job.title, job.meta, job.snapshot)
			}
			if err != nil {
				return nil, fmt.Errorf("open PR %s: %w", job.ref, err)
			}
			captured[r.ID] = true
			reviews = append(reviews, r)
		}
	}
	return reviews, nil
}

type setCapture struct {
	repo, ref, title string
	rootByNumber     bool
	snapshot         ReviewSnapshot
	meta             PRMeta
	err              error
}

func (c *setCapture) read() {
	c.snapshot, c.title, c.meta, c.err = capturePR(c.repo, c.ref)
}

func reviewIDs(reviews []*Review) []string {
	ids := make([]string, len(reviews))
	for i, r := range reviews {
		ids[i] = r.ID
	}
	return ids
}

func readSet(store ReviewStore, first *Review, ids []string) ([]*Review, error) {
	if first == nil || !first.IsPR() || len(ids) == 0 || first.ID != ids[0] {
		return nil, errors.New("review set must start with the requested PR")
	}
	seen := map[string]bool{first.ID: true}
	reviews := []*Review{first}
	for _, id := range ids[1:] {
		if seen[id] {
			continue
		}
		r, err := store.Read(id)
		if err != nil {
			return nil, err
		}
		if !r.IsPR() {
			return nil, errors.New("review sets require pull requests")
		}
		seen[id] = true
		reviews = append(reviews, r)
	}
	return reviews, nil
}

func prEntry(r *Review, head string) worktreeEntry {
	e := worktreeEntry{ReviewID: r.ID, PR: r.PR, PRTitle: r.Title, Source: r.Source, Activity: r.Updated, Worktree: Worktree{Path: r.Repo, Head: head}, Fingerprint: head}
	if r.PR != nil {
		e.Branch = r.PR.HeadRef
		e.Project = r.PR.Repo
	}
	if e.Project == "" {
		if r.Repo != "" {
			e.Project = filepath.Base(r.Repo)
		} else {
			e.Project = "PR"
		}
	}
	return e
}

func (a *Aside) inReviewSet() bool {
	return len(a.reviewSet) > 1 && a.review.PR != nil && a.memberIndex(a.review.ID) >= 0
}

func (a *Aside) memberIndex(id string) int {
	return slices.IndexFunc(a.reviewSet, func(e worktreeEntry) bool { return e.ReviewID == id })
}

func (a *Aside) addMember(r *Review) {
	if !r.IsPR() {
		return
	}
	e := prEntry(r, r.Snapshots[r.Current].Head)
	if i := a.memberIndex(r.ID); i >= 0 {
		a.reviewSet[i] = e
	} else {
		a.reviewSet = append(a.reviewSet, e)
	}
}

func (a *Aside) replaceSet(reviews []*Review) {
	a.reviewSet = nil
	for _, r := range reviews {
		a.addMember(r)
	}
}

func (a *Aside) stepPR(delta int) {
	if len(a.reviewSet) == 0 {
		return
	}
	i := a.memberIndex(a.review.ID)
	if pending := a.memberIndex(a.loading); pending >= 0 {
		i = pending
	}
	if i < 0 && delta < 0 {
		i = 0
	}
	a.switchWorktree(a.reviewSet[(i+delta+len(a.reviewSet))%len(a.reviewSet)])
}

// The pane knows what the agent sent even before discovery has finished.
// Merge scanner activity by ID without letting recency reorder the set.
func (a *Aside) setEntries() []worktreeEntry {
	entries := slices.Clone(a.reviewSet)
	for _, e := range a.worktrees {
		if i := a.memberIndex(e.ReviewID); i >= 0 {
			if !entries[i].Activity.After(e.Activity) {
				entries[i] = e
			} else {
				entries[i].Unread = e.Unread
			}
		}
	}
	return entries
}
