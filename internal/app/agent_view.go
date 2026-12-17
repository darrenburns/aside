package app

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Agents read reviews through MCP and the CLI, where a whole response has to
// fit in one tool result. A captured diff can run to many megabytes when a
// change touches generated files, and every earlier round keeps its own copy,
// so agent views carry one snapshot's diff and name the file diffs they leave
// out instead of sending them. The budget leaves room for JSON escaping, which
// can grow markup several times over, within a client's 16 MB message limit.
const (
	agentFileDiffLimit = 256 << 10
	agentDiffBudget    = 2 << 20
	// minifiedLineLength marks generated output such as minified JSON or
	// markup, which goes before handwritten code when the budget runs short.
	minifiedLineLength = 400
)

// OmittedDiff names a file whose diff an agent response left out for size.
type OmittedDiff struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
	Bytes int    `json:"bytes"`
}

// ReviewSummary is one entry in an agent-facing review list.
type ReviewSummary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Source    string    `json:"source"`
	PR        *PRMeta   `json:"pr,omitempty"`
	Current   string    `json:"current"`
	Snapshots int       `json:"snapshots"`
	Revision  int       `json:"revision"`
	Updated   time.Time `json:"updated,omitzero"`
	// Threads counts submitted threads; Feedback counts those still waiting
	// on an agent after the user's latest change.
	Threads  int `json:"threads"`
	Feedback int `json:"feedback"`
}

// summarizeReviews lists reviews newest first without their snapshots.
func summarizeReviews(reviews []*Review) []ReviewSummary {
	summaries := make([]ReviewSummary, 0, len(reviews))
	for _, r := range reviews {
		summaries = append(summaries, summarizeReview(r))
	}
	sort.SliceStable(summaries, func(i, j int) bool { return summaries[i].Updated.After(summaries[j].Updated) })
	return summaries
}

func summarizeReview(r *Review) ReviewSummary {
	submitted := 0
	for _, thread := range r.Threads {
		if thread.Submitted {
			submitted++
		}
	}
	pr := r.PR
	if pr != nil {
		// Keep potentially long descriptions out of list and set responses.
		meta := *pr
		meta.Details = nil
		pr = &meta
	}
	return ReviewSummary{ID: r.ID, Title: r.Title, Source: r.Source, PR: pr, Current: r.Current, Snapshots: len(r.Snapshots), Revision: r.Revision, Updated: r.Updated, Threads: submitted, Feedback: len(userFeedback(r, 0))}
}

// agentReview is what agents see of a review: submitted threads, and the diff
// of one snapshot (the current one unless named) when withDiff is set. Other
// snapshots keep their identity so outdated anchors still resolve. The
// tree listing and blob references serve the UI; agents have the checkout.
func agentReview(store ReviewStore, r *Review, snapshot string, withDiff bool) (*Review, error) {
	if snapshot == "" {
		snapshot = r.Current
	}
	if _, ok := r.Snapshots[snapshot]; !ok {
		return nil, fmt.Errorf("snapshot not found: %s", snapshot)
	}
	view := submittedReview(r)
	view.Snapshots = make(map[string]ReviewSnapshot, len(r.Snapshots))
	for id, snap := range r.Snapshots {
		snap.Files, snap.Contents = nil, nil
		if withDiff && id == snapshot {
			diff, err := store.snapshotDiff(snap)
			if err != nil {
				return nil, err
			}
			snap.Diff, snap.Omitted = boundDiff(diff)
		} else {
			snap.Diff = ""
		}
		snap.DiffBlob, snap.FilesBlob = "", ""
		view.Snapshots[id] = snap
	}
	return view, nil
}

// boundDiff leaves out every file diff over the per-file limit, then the
// largest remaining ones, minified-looking files first, until the rest fits
// the budget. Kept files are unchanged, so their hunk coordinates still anchor
// comments.
func boundDiff(diff string) (string, []OmittedDiff) {
	if len(diff) <= agentFileDiffLimit {
		return diff, nil
	}
	sections := splitDiffFiles(diff)
	keep := make([]bool, len(sections))
	total := 0
	for i, section := range sections {
		keep[i] = section.path == "" || len(section.text) <= agentFileDiffLimit
		if keep[i] {
			total += len(section.text)
		}
	}
	order := make([]int, len(sections))
	for i := range order {
		order[i] = i
	}
	minified := func(i int) bool {
		return len(sections[i].text) > minifiedLineLength*(strings.Count(sections[i].text, "\n")+1)
	}
	sort.SliceStable(order, func(a, b int) bool {
		if minified(order[a]) != minified(order[b]) {
			return minified(order[a])
		}
		return len(sections[order[a]].text) > len(sections[order[b]].text)
	})
	for _, i := range order {
		if total <= agentDiffBudget {
			break
		}
		if keep[i] && sections[i].path != "" {
			keep[i] = false
			total -= len(sections[i].text)
		}
	}
	var kept strings.Builder
	var omitted []OmittedDiff
	for i, section := range sections {
		if keep[i] {
			kept.WriteString(section.text)
			continue
		}
		omitted = append(omitted, OmittedDiff{Path: section.path, Lines: strings.Count(section.text, "\n"), Bytes: len(section.text)})
	}
	return kept.String(), omitted
}

type diffSection struct {
	path string // Empty for text before the first file header.
	text string
}

// splitDiffFiles cuts a unified diff at each "diff --git" header.
func splitDiffFiles(diff string) []diffSection {
	var sections []diffSection
	start := 0
	for offset := 0; offset < len(diff); {
		end := strings.IndexByte(diff[offset:], '\n')
		next := len(diff)
		if end >= 0 {
			next = offset + end + 1
		}
		if strings.HasPrefix(diff[offset:], "diff --git ") && offset > start {
			sections = append(sections, newDiffSection(diff[start:offset]))
			start = offset
		}
		offset = next
	}
	if start < len(diff) {
		sections = append(sections, newDiffSection(diff[start:]))
	}
	return sections
}

func newDiffSection(text string) diffSection {
	if !strings.HasPrefix(text, "diff --git ") {
		return diffSection{text: text}
	}
	header, _, _ := strings.Cut(text, "\n")
	oldPath, newPath := parseDiffGitPaths(header)
	return diffSection{path: chooseDisplayPath(&DiffFile{OldPath: oldPath, NewPath: newPath}), text: text}
}

// resolveReviewID returns id, or when it is empty, the review an agent most
// likely means: the checkout's review whose pending feedback the user touched
// most recently, else its most recently updated review.
func resolveReviewID(store ReviewStore, repo, id string) (string, error) {
	if id != "" {
		return id, nil
	}
	reviews, err := store.List(repo)
	if err != nil {
		return "", err
	}
	return newestReviewID(reviews, "")
}

func newestReviewID(reviews []*Review, session string) (string, error) {
	var best *Review
	var bestAt time.Time
	bestPending := false
	for _, r := range reviews {
		at, pending := r.Updated, false
		for _, thread := range userFeedbackFor(r, 0, session) {
			updated := thread.Updated
			if updated.IsZero() {
				updated = r.Updated
			}
			if !pending || updated.After(at) {
				at, pending = updated, true
			}
		}
		if best == nil || (pending && !bestPending) || (pending == bestPending && at.After(bestAt)) {
			best, bestAt, bestPending = r, at, pending
		}
	}
	if best == nil {
		return "", errors.New("no Aside reviews for this repository; open one with aside_open (or aside review open)")
	}
	return best.ID, nil
}
