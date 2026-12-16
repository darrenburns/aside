package app

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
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

	// Numbered PRs share a checkout. For URLs, reuse the matched clone
	// within each GitHub project, including across forked worktrees.
	roots := map[string]string{}
	captured := map[string]bool{}
	var reviews []*Review
	for _, target := range targets {
		if captured[prReviewID(target.ref)] {
			continue
		}
		root, ok := roots[target.project]
		if !ok {
			var err error
			root, err = resolvePRRepo(store, repo, target.ref)
			if err != nil {
				return nil, err
			}
			roots[target.project] = root
		}
		r, err := capturePRReview(store, root, target.ref)
		if err != nil {
			return nil, fmt.Errorf("open PR %s: %w", target.ref, err)
		}
		if !captured[r.ID] {
			captured[r.ID] = true
			reviews = append(reviews, r)
		}
	}
	return reviews, nil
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
