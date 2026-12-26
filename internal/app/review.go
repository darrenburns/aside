package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/adrg/xdg"
	"github.com/gofrs/flock"
)

// Snapshots and anchors are immutable. Line coordinates always name a side of
// an exact snapshot, never a rendered row or the current working file.
type ReviewSnapshot struct {
	ID        string         `json:"id"`
	Diff      string         `json:"diff,omitempty"`
	DiffBlob  string         `json:"diff_blob,omitempty"`
	Base      string         `json:"base"`
	MergeBase string         `json:"merge_base,omitempty"` // PR comparison base, distinct from the base branch tip.
	Head      string         `json:"head"`
	Files     []string       `json:"files,omitempty"`
	FilesBlob string         `json:"files_blob,omitempty"`
	Captured  string         `json:"captured,omitempty"`
	Contents  []SnapshotFile `json:"contents,omitempty"`
	// Omitted is set only in agent responses, for file diffs left out for size.
	Omitted []OmittedDiff `json:"omitted,omitempty"`
	// blobs holds captured text until Open writes it to the store.
	blobs map[string][]byte
	// started precedes the first repository read, including ref resolution.
	started time.Time
}

// LineRange is an inclusive range of source lines on one diff side. The zero
// value means the anchor has no lines on that side.
type LineRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func (r LineRange) valid() bool         { return r.Start >= 1 && r.End >= r.Start }
func (r LineRange) contains(n int) bool { return r.valid() && n >= r.Start && n <= r.End }
func (r LineRange) label(side string) string {
	if r.Start == r.End {
		return fmt.Sprintf("%s %d", side, r.Start)
	}
	return fmt.Sprintf("%s %d–%d", side, r.Start, r.End)
}

// A one-sided anchor keeps the original side/start/end form, so reviews that
// never use two-sided or file comments stay readable by earlier versions. A
// "both" anchor names one range on each side of a single hunk: the change
// itself. A "file" anchor names an entire file with no line coordinates.
type ReviewAnchor struct {
	ID       string    `json:"id"`
	Snapshot string    `json:"snapshot"`
	Path     string    `json:"path"`
	Side     string    `json:"side"`
	Start    int       `json:"start,omitempty"`
	End      int       `json:"end,omitempty"`
	Old      LineRange `json:"old,omitzero"`
	New      LineRange `json:"new,omitzero"`
	Quote    string    `json:"quote"`
}

// IsFile reports whether the anchor targets a whole file rather than specific lines.
func (a ReviewAnchor) IsFile() bool { return a.Side == "file" }

// Ranges returns the anchored lines on each side; a zero range is absent.
func (a ReviewAnchor) Ranges() (old, new LineRange) {
	switch a.Side {
	case "old":
		return LineRange{a.Start, a.End}, LineRange{}
	case "new":
		return LineRange{}, LineRange{a.Start, a.End}
	case "file":
		return LineRange{}, LineRange{}
	}
	return a.Old, a.New
}

// Covers reports whether a source line on one side belongs to the anchor.
func (a ReviewAnchor) Covers(side string, number int) bool {
	old, new := a.Ranges()
	if side == "old" {
		return old.contains(number)
	}
	return new.contains(number)
}

// Label names the anchored lines for people, e.g. "NEW 6–7", "OLD 4 → NEW 4–5", or "FILE".
func (a ReviewAnchor) Label() string {
	if a.IsFile() {
		return "FILE"
	}
	old, new := a.Ranges()
	switch {
	case old.valid() && new.valid():
		return old.label("OLD") + " → " + new.label("NEW")
	case old.valid():
		return old.label("OLD")
	}
	return new.label("NEW")
}

func (a ReviewAnchor) wellFormed() bool {
	switch a.Side {
	case "old", "new":
		return a.Start >= 1 && a.End >= a.Start && a.Old == (LineRange{}) && a.New == (LineRange{})
	case "both":
		return a.Start == 0 && a.End == 0 && a.Old.valid() && a.New.valid()
	case "file":
		return a.Start == 0 && a.End == 0 && a.Old == (LineRange{}) && a.New == (LineRange{})
	}
	return false
}

type ReviewMessage struct {
	Author string `json:"author"`
	Body   string `json:"body"`
	// Draft replies stay private to the Aside user until f submits the turn.
	Draft bool `json:"draft,omitempty"`
}
type ReviewThread struct {
	ID        string          `json:"id"`
	Anchor    ReviewAnchor    `json:"anchor"`
	Kind      string          `json:"kind"`
	Status    string          `json:"status"`
	Submitted bool            `json:"submitted"`
	Messages  []ReviewMessage `json:"messages"`
	Revision  int             `json:"revision"`
	// PendingReopen marks a thread reopened locally that has not yet been
	// submitted to agents via f.
	PendingReopen bool `json:"pending_reopen,omitempty"`
	// UpdatedBy names who made the latest change, so waiting agents can tell
	// the user's feedback from their own replies and status updates.
	UpdatedBy string `json:"updated_by,omitempty"`
	// FeedbackSession identifies the intended session for the last submitted
	// user turn. Only its digest is stored, and only locally.
	FeedbackSession string `json:"feedback_session,omitempty"`
	// Updated is when the thread last changed. Threads written by earlier
	// builds lack it; the review's own time stands in for them.
	Updated time.Time `json:"updated,omitzero"`
}
type Review struct {
	Version   int                       `json:"version"`
	ID        string                    `json:"id"`
	Repo      string                    `json:"repo"`
	Title     string                    `json:"title"`
	Source    string                    `json:"source"`
	PR        *PRMeta                   `json:"pr,omitempty"`
	Current   string                    `json:"current"`
	Snapshots    map[string]ReviewSnapshot `json:"snapshots"`
	Threads      []ReviewThread            `json:"threads"`
	Walkthroughs []ReviewWalkthrough       `json:"walkthroughs,omitempty"`
	Revision     int                       `json:"revision"`
	// History lists snapshot IDs in the order they became current.
	History []string  `json:"history,omitempty"`
	Updated time.Time `json:"updated,omitzero"`
	// LastCapture advances on every successful capture, even when revisiting
	// an old snapshot. Comment edits leave it untouched.
	LastCapture time.Time `json:"last_capture,omitzero"`
	// Show is set only in open responses when show pulled the review up in Aside's UI.
	Show *ShowResult `json:"show,omitempty"`
}
type ReviewStore struct{ Dir string }

func defaultReviewStore() ReviewStore {
	if dir := os.Getenv("ASIDE_DATA_DIR"); dir != "" {
		return ReviewStore{Dir: dir}
	}
	return ReviewStore{Dir: filepath.Join(xdg.DataHome, "aside", "reviews")}
}
func digest(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:])[:24] }

var reviewIDPattern = regexp.MustCompile(`^[a-f0-9]{24}$`)

func (s ReviewStore) path(id string) (string, error) {
	if !reviewIDPattern.MatchString(id) {
		return "", errors.New("invalid review ID")
	}
	return filepath.Join(s.Dir, id+".json"), nil
}
func (s ReviewStore) Read(id string) (*Review, error) {
	path, err := s.path(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseReview(id, data)
}

func parseReview(id string, data []byte) (*Review, error) {
	var r Review
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("read review: %w", err)
	}
	if r.Version != 1 || r.ID != id || r.Snapshots == nil {
		return nil, errors.New("invalid or unsupported review data")
	}
	if _, ok := r.Snapshots[r.Current]; !ok {
		return nil, errors.New("review snapshot is missing")
	}
	for key, snap := range r.Snapshots {
		if !reviewIDPattern.MatchString(key) || snap.ID != key {
			return nil, errors.New("invalid snapshot data")
		}
		if (snap.DiffBlob != "" && !blobIDPattern.MatchString(snap.DiffBlob)) || (snap.FilesBlob != "" && !blobIDPattern.MatchString(snap.FilesBlob)) {
			return nil, errors.New("invalid snapshot contents")
		}
		for _, file := range snap.Contents {
			for _, id := range []string{file.Old, file.New} {
				if id != "" && !blobIDPattern.MatchString(id) {
					return nil, errors.New("invalid snapshot contents")
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, thread := range r.Threads {
		a := thread.Anchor
		_, snapshotExists := r.Snapshots[a.Snapshot]
		if !reviewIDPattern.MatchString(thread.ID) || seen[thread.ID] || !snapshotExists || !reviewIDPattern.MatchString(a.ID) || a.Path == "" || !a.wellFormed() || len(thread.Messages) == 0 {
			return nil, errors.New("invalid review thread data")
		}
		seen[thread.ID] = true
	}
	if err := validateReviewWalkthroughs(&r, seen); err != nil {
		return nil, err
	}
	return &r, nil
}

// Update serializes writers across processes and atomically publishes a complete
// file. A failed validation leaves the previous review untouched.
func (s ReviewStore) Update(id string, create *Review, update func(*Review) error) (*Review, error) {
	path, err := s.path(id)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("review is busy; retry")
	}
	defer lock.Unlock()
	r, err := s.Read(id)
	if errors.Is(err, os.ErrNotExist) && create != nil {
		r = create
		err = nil
	}
	if err != nil {
		return nil, err
	}
	if err = update(r); err != nil {
		return nil, err
	}
	r.Revision++
	r.Updated = time.Now().UTC()
	for i := range r.Threads {
		if r.Threads[i].Revision == r.Revision {
			r.Threads[i].Updated = r.Updated
		}
	}
	for i := range r.Walkthroughs {
		if r.Walkthroughs[i].Revision == r.Revision {
			r.Walkthroughs[i].Updated = r.Updated
		}
	}
	// Never persist inline diff/files when content-addressed blobs are present.
	for id, snap := range r.Snapshots {
		changed := false
		if snap.DiffBlob != "" && snap.Diff != "" {
			snap.Diff = ""
			changed = true
		}
		if snap.FilesBlob != "" && len(snap.Files) > 0 {
			snap.Files = nil
			changed = true
		}
		if changed {
			r.Snapshots[id] = snap
		}
	}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(s.Dir, ".aside-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return nil, err
	}
	return r, nil
}
func (s ReviewStore) snapshotDiff(snap ReviewSnapshot) (string, error) {
	if snap.Diff != "" || snap.DiffBlob == "" {
		return snap.Diff, nil
	}
	data, err := s.getBlob(snap.DiffBlob)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (s ReviewStore) snapshotFiles(snap ReviewSnapshot) ([]string, error) {
	if len(snap.Files) > 0 || snap.FilesBlob == "" {
		return snap.Files, nil
	}
	data, err := s.getBlob(snap.FilesBlob)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	return strings.Split(string(data), "\x00"), nil
}

func (s ReviewStore) snapshotDocument(snap ReviewSnapshot) (*DiffDocument, error) {
	diff, err := s.snapshotDiff(snap)
	if err != nil {
		return nil, err
	}
	return parseUnifiedDiff(diff)
}

var errCaptureSuperseded = errors.New("another capture updated this review. Please retry")

// Read Git and GitHub outside the writer lock. If another capture published
// during the read, sample the source again, including its live fingerprint.
// Bound retries so a busy review can't keep an open request running forever.
func retryCapture(open func() (*Review, error)) (*Review, error) {
	r, err := open()
	if errors.Is(err, errCaptureSuperseded) {
		return open()
	}
	return r, err
}

func (s ReviewStore) Open(repo, title, source string, snapshot ReviewSnapshot) (*Review, error) {
	return s.openWithID(digest(repo+"\x00"+source), repo, title, source, nil, snapshot)
}

// OpenPR opens or updates a PR review keyed by its canonical GitHub URL so
// every worktree and checkout of the repository shares one review.
func (s ReviewStore) OpenPR(repo, title string, pr PRMeta, snapshot ReviewSnapshot) (*Review, error) {
	prCopy := pr
	return s.openWithID(prReviewID(pr.URL), repo, title, pr.URL, &prCopy, snapshot)
}

func (s ReviewStore) openWithID(id, repo, title, source string, pr *PRMeta, snapshot ReviewSnapshot) (*Review, error) {
	started := snapshot.started
	if started.IsZero() {
		started = time.Now().UTC()
	}
	snapshot.started = time.Time{}
	if _, err := snapshotDocument(snapshot); err != nil {
		return nil, err
	}
	origDiff := snapshot.Diff
	snapshot.ID = digest(snapshot.Base + "\x00" + snapshot.Head + "\x00" + origDiff)
	// Text and snapshot payloads are written before any review refers to them.
	for _, data := range snapshot.blobs {
		if _, err := s.putBlob(data); err != nil {
			return nil, err
		}
	}
	snapshot.blobs = nil
	if origDiff != "" {
		diffID, err := s.putBlob([]byte(origDiff))
		if err != nil {
			return nil, err
		}
		snapshot.DiffBlob = diffID
		snapshot.Diff = ""
	}
	if len(snapshot.Files) > 0 {
		filesID, err := s.putBlob([]byte(strings.Join(snapshot.Files, "\x00")))
		if err != nil {
			return nil, err
		}
		snapshot.FilesBlob = filesID
		snapshot.Files = nil
	}
	if snapshot.Captured == "" {
		snapshot.Captured = time.Now().UTC().Format(time.RFC3339)
	}
	r, err := s.Update(id, &Review{Version: 1, ID: id, Repo: repo, Title: title, Source: source, PR: pr, Snapshots: map[string]ReviewSnapshot{}, Threads: []ReviewThread{}}, func(r *Review) error {
		now := time.Now().UTC()
		// Compare under the cross-process lock. Retry if the clock rolled
		// back during this read, but don't let an old future date block opens.
		if now.Before(started) || (r.LastCapture.After(started) && !r.LastCapture.After(now)) {
			return errCaptureSuperseded
		}
		r.LastCapture = now
		r.Title = title
		if pr != nil {
			prCopy := *pr
			r.PR = &prCopy
			r.Source = pr.URL
			if repo != "" {
				if r.Repo == "" {
					r.Repo = repo
				} else if _, err := os.Stat(r.Repo); err != nil {
					r.Repo = repo
				}
			}
		}
		if existing, ok := r.Snapshots[snapshot.ID]; ok {
			// Same diff: keep the first capture time, fill in newly available text.
			snapshot.Captured = existing.Captured
			snapshot.Contents = mergeSnapshotContents(existing.Contents, snapshot.Contents)
			if snapshot.MergeBase == "" {
				snapshot.MergeBase = existing.MergeBase
			}
			if existing.FilesBlob != "" && snapshot.FilesBlob == "" {
				snapshot.FilesBlob = existing.FilesBlob
			}
		}
		if r.Current != snapshot.ID {
			if len(r.History) == 0 && r.Current != "" {
				r.History = append(r.History, r.Current)
			}
			r.History = append(r.History, snapshot.ID)
		}
		r.Current = snapshot.ID
		r.Snapshots[snapshot.ID] = snapshot
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Populate the current snapshot's diff on the returned in-memory review so
	// immediate callers avoid an extra blob read.
	if origDiff != "" {
		cur := r.Snapshots[snapshot.ID]
		cur.Diff = origDiff
		r.Snapshots[snapshot.ID] = cur
	}
	return r, nil
}

// A remote PR or a file changing mid-capture can make just part of the
// snapshot unavailable. Keep each successful capture for the same diff.
func mergeSnapshotContents(stored, fresh []SnapshotFile) []SnapshotFile {
	if len(stored) == 0 {
		return fresh
	}
	if len(fresh) == 0 {
		return stored
	}
	byPath := make(map[string]int, len(stored))
	for i, file := range stored {
		byPath[file.Path] = i
	}
	for _, file := range fresh {
		if i, ok := byPath[file.Path]; !ok {
			byPath[file.Path] = len(stored)
			stored = append(stored, file)
		} else if stored[i].Missing != "" {
			stored[i] = file
		}
	}
	return stored
}

func (s ReviewStore) List(repo string) ([]*Review, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []*Review{}, nil
	}
	if err != nil {
		return nil, err
	}
	// Attached PRs share access rules by checkout. Bound this cache to one
	// listing so a changed worktree cannot transfer access to a later request.
	attached := make(map[string]bool)
	accessible := func(r *Review) bool {
		if !r.IsPR() || r.Repo == "" {
			return reviewAccessibleFrom(r, repo)
		}
		ok, found := attached[r.Repo]
		if !found {
			ok = reviewAccessibleFrom(r, repo)
			attached[r.Repo] = ok
		}
		return ok
	}
	var reviews []*Review
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		// One damaged or stray file must not hide every other review. Reading
		// a review by its ID still reports the damage.
		path, err := s.path(id)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if repo != "" {
			var header struct {
				Repo   string  `json:"repo"`
				Source string  `json:"source"`
				PR     *PRMeta `json:"pr"`
			}
			if err := json.Unmarshal(data, &header); err != nil {
				continue
			}
			if !accessible(&Review{Repo: header.Repo, Source: header.Source, PR: header.PR}) {
				continue
			}
		}
		r, err := parseReview(id, data)
		if err != nil {
			continue
		}
		if repo == "" || accessible(r) {
			reviews = append(reviews, r)
		}
	}
	sort.Slice(reviews, func(i, j int) bool { return reviews[i].Title < reviews[j].Title })
	return reviews, nil
}

// Seen revisions are the local user's read markers, kept outside review files
// so agents never see or contend on them. The directory is not a review.
func (s ReviewStore) seenPath() string { return filepath.Join(s.Dir, "ui", "seen.json") }
func (s ReviewStore) SeenRevisions() map[string]int {
	seen := map[string]int{}
	if data, err := os.ReadFile(s.seenPath()); err == nil {
		_ = json.Unmarshal(data, &seen)
	}
	return seen
}

// MarkSeen records that the user has seen a review up to revision. Markers only
// move forward, so concurrent Aside windows cannot resurrect read activity.
func (s ReviewStore) MarkSeen(id string, revision int) error {
	if !reviewIDPattern.MatchString(id) {
		return errors.New("invalid review ID")
	}
	path := s.seenPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !ok {
		return errors.New("seen markers are busy; retry")
	}
	defer lock.Unlock()
	seen := s.SeenRevisions()
	if seen[id] >= revision {
		return nil
	}
	seen[id] = revision
	data, err := json.Marshal(seen)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".seen-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Close()
	} else {
		f.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// unreadThreads counts submitted threads whose latest change came from someone
// other than the local user after the given revision.
// unreadThreads counts agent activity after the seen revision and says when
// the newest of it arrived.
func unreadThreads(r *Review, seen int) (n int, latest time.Time) {
	for _, thread := range r.Threads {
		if at, ok := unreadAt(r, thread, seen); ok {
			n++
			if at.After(latest) {
				latest = at
			}
		}
	}
	return n, latest
}

func (thread ReviewThread) hasDraft() bool {
	if !thread.Submitted {
		return len(thread.Messages) > 0
	}
	for _, m := range thread.Messages {
		if m.Draft {
			return true
		}
	}
	return false
}

// Older stores can contain multiple unfinished replies, interleaved with
// newer agent messages. Edit the private text together as one reply.
func (thread ReviewThread) drafts() []ReviewMessage {
	if !thread.Submitted {
		return thread.Messages
	}
	var drafts []ReviewMessage
	for _, m := range thread.Messages {
		if m.Draft {
			drafts = append(drafts, m)
		}
	}
	return drafts
}

// unreadAt reports whether an agent changed thread after the seen revision,
// and when.
func unreadAt(r *Review, thread ReviewThread, seen int) (time.Time, bool) {
	if !thread.Submitted || thread.Revision <= seen || thread.Status == "resolved" || thread.PendingReopen || len(thread.Messages) == 0 || thread.hasDraft() {
		return time.Time{}, false
	}
	if thread.lastActor() == localUser {
		return time.Time{}, false
	}
	if thread.Updated.IsZero() {
		return r.Updated, true
	}
	return thread.Updated, true
}
func snapshotDocument(snapshot ReviewSnapshot) (*DiffDocument, error) {
	return parseUnifiedDiff(snapshot.Diff)
}

// anchorForFileDoc anchors a comment to a whole file in a snapshot (changed,
// unchanged, deleted, or binary) without line coordinates or quoted text.
func anchorForFileDoc(snapshotID string, doc *DiffDocument, path string, fileExists func() (bool, error)) (ReviewAnchor, error) {
	if strings.TrimSpace(path) == "" || strings.ContainsAny(path, "\r\n\x1b") {
		return ReviewAnchor{}, errors.New("invalid file path")
	}
	found := false
	for _, file := range doc.Files {
		if file.DisplayPath == path {
			found = true
			break
		}
	}
	if !found && fileExists != nil {
		var err error
		found, err = fileExists()
		if err != nil {
			return ReviewAnchor{}, err
		}
	}
	if !found {
		return ReviewAnchor{}, fmt.Errorf("%s is not in this snapshot", path)
	}
	a := ReviewAnchor{Snapshot: snapshotID, Path: path, Side: "file"}
	a.ID = digest(fmt.Sprintf("%s\x00%s\x00file", a.Snapshot, path))
	return a, nil
}

// anchorFor quotes source lines from the diff, or from the file's full text
// (fullText) for lines outside it, such as expanded context or unchanged files.
func anchorFor(snapshot ReviewSnapshot, path, side string, start, end int, fullText func() ([]string, error)) (ReviewAnchor, error) {
	if (side != "old" && side != "new") || start < 1 || end < start || end-start > 500 {
		return ReviewAnchor{}, errors.New("invalid side or line range (maximum 501 lines)")
	}
	doc, err := snapshotDocument(snapshot)
	if err != nil {
		return ReviewAnchor{}, err
	}
	return anchorForDoc(snapshot.ID, doc, path, side, start, end, fullText)
}

func anchorForDoc(snapshotID string, doc *DiffDocument, path, side string, start, end int, fullText func() ([]string, error)) (ReviewAnchor, error) {
	if (side != "old" && side != "new") || start < 1 || end < start || end-start > 500 {
		return ReviewAnchor{}, errors.New("invalid side or line range (maximum 501 lines)")
	}
	// The status bar asks for this on every selection. Only track requested
	// lines, keeping blank lines distinct from uncovered gaps in the diff.
	quote := make([]string, end-start+1)
	found := make([]bool, len(quote))
	for _, file := range doc.Files {
		if file.DisplayPath != path {
			continue
		}
		if file.IsBinary {
			return ReviewAnchor{}, errors.New("binary files cannot have line comments")
		}
		for _, hunk := range file.Hunks {
			first := hunk.NewStart
			if side == "old" {
				first = hunk.OldStart
			}
			// Each row advances this side by at most one. Opposite-side
			// edits can only push the requested line farther into the hunk.
			offset := 0
			if first > 0 {
				offset = max(0, start-first)
			}
			for i := offset; i < len(hunk.Lines); i++ {
				line := hunk.Lines[i]
				number := line.NewLine
				if side == "old" {
					number = line.OldLine
				}
				if number >= start && number <= end {
					quote[number-start], found[number-start] = line.Content, true
				}
				if number >= end {
					break
				}
			}
		}
	}
	var all []string
	for i, ok := range found {
		if ok {
			continue
		}
		n := start + i
		if fullText != nil {
			if all == nil {
				text, err := fullText()
				if err != nil {
					return ReviewAnchor{}, fmt.Errorf("%s line %d is outside the diff and %w", side, n, err)
				}
				all = text
			}
			if n <= len(all) {
				quote[i] = all[n-1]
				continue
			}
		}
		return ReviewAnchor{}, fmt.Errorf("%s line %d is outside this diff snapshot", side, n)
	}
	a := ReviewAnchor{Snapshot: snapshotID, Path: path, Side: side, Start: start, End: end, Quote: strings.Join(quote, "\n")}
	a.ID = digest(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d", a.Snapshot, path, side, start, end))
	return a, nil
}

// fileText reads one side's full text, for one-sided anchors on lines outside
// the diff such as expanded context.
type fileText func(side string) ([]string, error)

func (f fileText) side(side string) func() ([]string, error) {
	if f == nil {
		return nil
	}
	return func() ([]string, error) { return f(side) }
}

// anchorForRangesDoc anchors any lines of a diff. A range on only one side is an
// ordinary one-sided anchor; ranges on both sides must lie in one hunk, and the
// quote is that stretch of the hunk with its " ", "-" and "+" markers.
func anchorForRangesDoc(snapshotID string, doc *DiffDocument, path string, old, new LineRange, text fileText) (ReviewAnchor, error) {
	switch {
	case old.valid() && new == (LineRange{}):
		return anchorForDoc(snapshotID, doc, path, "old", old.Start, old.End, text.side("old"))
	case new.valid() && old == (LineRange{}):
		return anchorForDoc(snapshotID, doc, path, "new", new.Start, new.End, text.side("new"))
	case !old.valid() || !new.valid():
		return ReviewAnchor{}, errors.New("invalid line range")
	case old.End-old.Start > 500 || new.End-new.Start > 500:
		return ReviewAnchor{}, errors.New("invalid line range (maximum 501 lines per side)")
	}
	// The first hunk touching either range must contain both in full.
	oldSeen := make([]bool, old.End-old.Start+1)
	newSeen := make([]bool, new.End-new.Start+1)
	for _, file := range doc.Files {
		if file.DisplayPath != path {
			continue
		}
		if file.IsBinary {
			return ReviewAnchor{}, errors.New("binary files cannot have line comments")
		}
		for _, hunk := range file.Hunks {
			first, last := -1, -1
			for i, line := range hunk.Lines {
				inOld, inNew := old.contains(line.OldLine), new.contains(line.NewLine)
				if inOld {
					oldSeen[line.OldLine-old.Start] = true
				}
				if inNew {
					newSeen[line.NewLine-new.Start] = true
				}
				if inOld || inNew {
					if first < 0 {
						first = i
					}
					last = i
				}
			}
			if first < 0 {
				continue
			}
			for i, seen := range oldSeen {
				if !seen {
					return ReviewAnchor{}, fmt.Errorf("old line %d is not in the same hunk as the rest of the range", old.Start+i)
				}
			}
			for i, seen := range newSeen {
				if !seen {
					return ReviewAnchor{}, fmt.Errorf("new line %d is not in the same hunk as the rest of the range", new.Start+i)
				}
			}
			var quote strings.Builder
			for i, line := range hunk.Lines[first : last+1] {
				if i > 0 {
					quote.WriteByte('\n')
				}
				quote.WriteString(diffLineMarker(line.Kind))
				quote.WriteString(line.Content)
			}
			a := ReviewAnchor{Snapshot: snapshotID, Path: path, Side: "both", Old: old, New: new, Quote: quote.String()}
			a.ID = digest(fmt.Sprintf("%s\x00%s\x00both\x00%d\x00%d\x00%d\x00%d", a.Snapshot, path, old.Start, old.End, new.Start, new.End))
			return a, nil
		}
	}
	return ReviewAnchor{}, fmt.Errorf("old lines %d–%d and new lines %d–%d are outside this diff snapshot", old.Start, old.End, new.Start, new.End)
}

func diffLineMarker(kind DiffLineKind) string {
	switch kind {
	case DiffLineAdd:
		return "+"
	case DiffLineRemove:
		return "-"
	}
	return " "
}
func validMessage(author, body string) error {
	if strings.TrimSpace(author) == "" || len(author) > 100 || strings.ContainsAny(author, "\r\n\x1b") {
		return errors.New("author must be 1–100 characters on one line")
	}
	if strings.TrimSpace(body) == "" || len(body) > 16000 {
		return errors.New("comment must contain 1–16000 bytes")
	}
	return nil
}

type AnnotationInput struct {
	// Key makes an agent's retry idempotent within this review.
	Key      string `json:"key"`
	Snapshot string `json:"snapshot"`
	Path     string `json:"path"`
	// Either side/start/end for one side, old and/or new ranges to anchor a
	// change across both sides of one hunk, or side "file" (with no line
	// coordinates) to comment on a whole file.
	Side  string     `json:"side,omitempty" jsonschema:"\"old\", \"new\", or \"file\" (whole-file comment with no start/end/old/new)"`
	Start int        `json:"start,omitempty"`
	End   int        `json:"end,omitempty"`
	Old   *LineRange `json:"old,omitempty"`
	New   *LineRange `json:"new,omitempty"`
	Kind  string     `json:"kind"`
	// Title is an optional short heading for a walkthrough step.
	Title string `json:"title,omitempty" jsonschema:"optional short one-line step title shown in Aside's Walkthrough tab"`
	Body  string `json:"body"`
}

func (in AnnotationInput) anchor(doc *DiffDocument, text fileText, fileExists func() (bool, error)) (ReviewAnchor, error) {
	if in.Side == "file" {
		if in.Start != 0 || in.End != 0 || in.Old != nil || in.New != nil {
			return ReviewAnchor{}, errors.New("file comments cannot include line ranges")
		}
		return anchorForFileDoc(in.Snapshot, doc, in.Path, fileExists)
	}
	if in.Old == nil && in.New == nil {
		return anchorForDoc(in.Snapshot, doc, in.Path, in.Side, in.Start, in.End, text.side(in.Side))
	}
	if in.Start != 0 || in.End != 0 || (in.Side != "" && in.Side != "both") {
		return ReviewAnchor{}, errors.New("give either side/start/end or old/new ranges, not both")
	}
	var old, new LineRange
	if in.Old != nil {
		old = *in.Old
	}
	if in.New != nil {
		new = *in.New
	}
	return anchorForRangesDoc(in.Snapshot, doc, in.Path, old, new, text)
}

// annotationFor describes an existing anchor in the input form that recreates it.
func annotationFor(anchor ReviewAnchor) AnnotationInput {
	in := AnnotationInput{Snapshot: anchor.Snapshot, Path: anchor.Path}
	if anchor.IsFile() {
		in.Side = "file"
		return in
	}
	if anchor.Side == "both" {
		old, new := anchor.Old, anchor.New
		in.Old, in.New = &old, &new
		return in
	}
	in.Side, in.Start, in.End = anchor.Side, anchor.Start, anchor.End
	return in
}

func (s ReviewStore) Publish(id, author string, annotations []AnnotationInput, submitted bool) (*Review, error) {
	return s.PublishWalkthrough(id, author, nil, annotations, submitted)
}

func (s ReviewStore) PublishWalkthrough(id, author string, wt *WalkthroughInput, annotations []AnnotationInput, submitted bool) (*Review, error) {
	if len(annotations) == 0 || len(annotations) > 100 {
		return nil, errors.New("provide 1–100 annotations")
	}
	if err := validateWalkthroughInput(wt); err != nil {
		return nil, err
	}
	if wt != nil && !submitted {
		return nil, errors.New("walkthroughs must be submitted")
	}
	return s.Update(id, nil, func(r *Review) error {
		var steps []WalkthroughStep
		var wtSnapshot string
		seenBatch := map[string]bool{}
		// Reuse the immutable diff for consecutive annotations. Retain only
		// one parsed snapshot even if a batch spans a long review history.
		var doc *DiffDocument
		var docSnapshot string
		for _, input := range annotations {
			if err := validMessage(author, input.Body); err != nil {
				return err
			}
			if err := validateStepTitle(input.Title); err != nil {
				return err
			}
			if input.Key == "" || len(input.Key) > 200 {
				return errors.New("each annotation needs a stable key of at most 200 bytes")
			}
			kind := input.Kind
			if kind == "" && wt != nil {
				kind = "explanation"
			}
			if kind != "feedback" && kind != "finding" && kind != "explanation" {
				return errors.New("kind must be feedback, finding, or explanation")
			}
			snap, ok := r.Snapshots[input.Snapshot]
			if !ok {
				return errors.New("unknown snapshot; read the review before commenting")
			}
			if wt != nil {
				if wtSnapshot == "" {
					wtSnapshot = input.Snapshot
				} else if input.Snapshot != wtSnapshot {
					return errors.New("walkthrough annotations must all target the same snapshot")
				}
			}
			if doc == nil || snap.ID != docSnapshot {
				parsed, err := s.snapshotDocument(snap)
				if err != nil {
					return err
				}
				doc, docSnapshot = parsed, snap.ID
			}
			anchor, err := input.anchor(doc, func(side string) ([]string, error) {
				return s.fileLinesWithDoc(r, snap.ID, input.Path, side, doc)
			}, func() (bool, error) {
				return s.FileExists(r, snap.ID, input.Path)
			})
			if err != nil {
				return err
			}
			thread := ReviewThread{ID: digest(author + "\x00" + input.Key), Anchor: anchor, Kind: kind, Status: "open", Submitted: submitted, Messages: []ReviewMessage{{Author: author, Body: strings.TrimSpace(input.Body)}}, Revision: r.Revision + 1, UpdatedBy: author}
			if wt != nil {
				if seenBatch[thread.ID] {
					return errors.New("walkthrough annotations must have distinct keys")
				}
				seenBatch[thread.ID] = true
				steps = append(steps, WalkthroughStep{ThreadID: thread.ID, Title: strings.TrimSpace(input.Title)})
			}
			exists := false
			for _, old := range r.Threads {
				if old.ID != thread.ID {
					continue
				}
				exists = true
				if old.Anchor != anchor || old.Kind != thread.Kind || old.Messages[0] != thread.Messages[0] {
					return errors.New("annotation key already used for different content")
				}
				break
			}
			if !exists {
				r.Threads = append(r.Threads, thread)
			}
		}
		if wt != nil {
			walkthrough := ReviewWalkthrough{
				ID:       digest("walkthrough\x00" + author + "\x00" + wt.Key),
				Key:      wt.Key,
				Snapshot: wtSnapshot,
				Author:   author,
				Title:    strings.TrimSpace(wt.Title),
				Summary:  strings.TrimSpace(wt.Summary),
				Steps:    steps,
				Revision: r.Revision + 1,
			}
			exists := false
			for _, old := range r.Walkthroughs {
				if old.ID != walkthrough.ID {
					continue
				}
				exists = true
				if !walkthroughEqual(old, walkthrough) {
					return errors.New("walkthrough key already used for different content")
				}
				break
			}
			if !exists {
				r.Walkthroughs = append(r.Walkthroughs, walkthrough)
			}
		}
		return nil
	})
}
func (s ReviewStore) Reply(id, threadID, author, body string) (*Review, error) {
	if err := validMessage(author, body); err != nil {
		return nil, err
	}
	return s.Update(id, nil, func(r *Review) error {
		for i := range r.Threads {
			if r.Threads[i].ID == threadID {
				r.Threads[i].Messages = append(r.Threads[i].Messages, ReviewMessage{Author: author, Body: strings.TrimSpace(body)})
				r.Threads[i].Revision = r.Revision + 1
				r.Threads[i].UpdatedBy = author
				return nil
			}
		}
		return errors.New("thread not found")
	})
}
func (s ReviewStore) SetStatus(id, threadID, status, actor string) (*Review, error) {
	if status != "open" && status != "addressed" && status != "resolved" {
		return nil, errors.New("invalid thread status")
	}
	return s.Update(id, nil, func(r *Review) error {
		for i := range r.Threads {
			if r.Threads[i].ID == threadID {
				// The user may resolve a thread while an agent is still working on it.
				if actor != localUser && r.Threads[i].Status == "resolved" {
					return errors.New("the user already resolved this thread; its status was not changed")
				}
				r.Threads[i].Status = status
				r.Threads[i].Revision = r.Revision + 1
				r.Threads[i].UpdatedBy = actor
				return nil
			}
		}
		return errors.New("thread not found")
	})
}

// DraftReply starts a local draft reply without advancing the thread's
// agent-visible revision until Submit runs.
func (s ReviewStore) DraftReply(id, threadID, author, body string) (*Review, error) {
	if err := validMessage(author, body); err != nil {
		return nil, err
	}
	return s.Update(id, nil, func(r *Review) error {
		for i := range r.Threads {
			if r.Threads[i].ID == threadID {
				if r.Threads[i].hasDraft() {
					return errors.New("a draft already exists on this thread; edit it instead")
				}
				r.Threads[i].Messages = append(r.Threads[i].Messages, ReviewMessage{
					Author: author,
					Body:   strings.TrimSpace(body),
					Draft:  true,
				})
				return nil
			}
		}
		return errors.New("thread not found")
	})
}

// DraftReopen reopens a resolved thread locally without waking agents until Submit.
func (s ReviewStore) DraftReopen(id, threadID string) (*Review, error) {
	return s.Update(id, nil, func(r *Review) error {
		for i := range r.Threads {
			if r.Threads[i].ID == threadID {
				r.Threads[i].Status = "open"
				r.Threads[i].PendingReopen = true
				return nil
			}
		}
		return errors.New("thread not found")
	})
}

// UndoDraftReopen restores a pending reopen back to resolved before submission.
func (s ReviewStore) UndoDraftReopen(id, threadID string) (*Review, error) {
	return s.Update(id, nil, func(r *Review) error {
		for i := range r.Threads {
			if r.Threads[i].ID == threadID {
				r.Threads[i].Status = "resolved"
				r.Threads[i].PendingReopen = false
				return nil
			}
		}
		return errors.New("thread not found")
	})
}

// submittedThread returns the agent-visible projection of a thread: draft
// replies are omitted and unsubmitted reopens remain resolved.
func submittedThread(thread ReviewThread) ReviewThread {
	out := thread
	out.FeedbackSession = ""
	if len(thread.Messages) > 0 {
		msgs := make([]ReviewMessage, 0, len(thread.Messages))
		for _, m := range thread.Messages {
			if !m.Draft {
				msgs = append(msgs, m)
			}
		}
		out.Messages = msgs
	}
	if out.PendingReopen {
		out.Status = "resolved"
		out.PendingReopen = false
	}
	return out
}

// pendingSubmitCount counts unsubmitted draft threads, draft replies, and
// pending reopens waiting for f to release them as one batch.
func pendingSubmitCount(r *Review) int {
	if r == nil {
		return 0
	}
	n := 0
	for _, thread := range r.Threads {
		if !thread.Submitted {
			n++
			continue
		}
		if thread.PendingReopen {
			n++
		}
		for _, m := range thread.Messages {
			if m.Draft {
				n++
			}
		}
	}
	return n
}

func (s ReviewStore) Submit(id string) (*Review, error) {
	return s.submitToSession(id, "")
}

func (s ReviewStore) submitToSession(id, session string) (*Review, error) {
	return s.Update(id, nil, func(r *Review) error {
		nextRev := r.Revision + 1
		for i := range r.Threads {
			thread := &r.Threads[i]
			if thread.Submitted && !thread.PendingReopen && !thread.hasDraft() {
				continue
			}
			if thread.Submitted {
				drafts := thread.drafts()
				if len(drafts) > 1 {
					return fmt.Errorf("multiple pending replies on %s · press e to review and save them together", singleLine(thread.Anchor.Path))
				}
				// Publish after any agent messages received while composing.
				if len(drafts) == 1 {
					drafts[0].Draft = false
					thread.Messages = append(submittedThread(*thread).Messages, drafts[0])
				}
				if thread.Status == "resolved" || thread.PendingReopen {
					thread.Status = "open"
				}
			}
			thread.Submitted = true
			thread.PendingReopen = false
			thread.FeedbackSession = sessionRecipient(session)
			thread.Revision = nextRev
			thread.UpdatedBy = localUser
		}
		return nil
	})
}

// Drafts are private to the Aside user until submission, so they can be
// rewritten or removed. Submitted messages are immutable: an agent may have read them.
func (s ReviewStore) EditDraft(id, threadID, body string) (*Review, error) {
	return s.updateDraft(id, threadID, nil, &body)
}

func (s ReviewStore) DiscardDraft(id, threadID string) (*Review, error) {
	return s.updateDraft(id, threadID, nil, nil)
}

// updateDraft checks the text that was shown to the user under the store
// lock. A nil replacement discards just that draft. A new agent message may
// change the thread revision without invalidating the edit.
func (s ReviewStore) updateDraft(id, threadID string, original []ReviewMessage, replacement *string) (*Review, error) {
	if replacement != nil {
		if err := validMessage(localUser, *replacement); err != nil {
			return nil, err
		}
	}
	return s.Update(id, nil, func(r *Review) error {
		for i := range r.Threads {
			thread := &r.Threads[i]
			if thread.ID != threadID {
				continue
			}
			drafts := thread.drafts()
			if len(drafts) == 0 {
				return errors.New("this comment was already submitted; reply to it instead")
			}
			if original != nil && !slices.Equal(original, drafts) {
				return errors.New("draft changed elsewhere; refresh before editing or discarding")
			}
			if thread.Submitted {
				thread.Messages = submittedThread(*thread).Messages
				if replacement != nil {
					reply := drafts[0]
					reply.Body = strings.TrimSpace(*replacement)
					thread.Messages = append(thread.Messages, reply)
				}
			} else if replacement == nil {
				r.Threads = append(r.Threads[:i], r.Threads[i+1:]...)
			} else {
				thread.Messages[0].Body = strings.TrimSpace(*replacement)
				thread.Revision = r.Revision + 1
				thread.UpdatedBy = localUser
			}
			return nil
		}
		return errors.New("draft not found; it may have been discarded elsewhere")
	})
}

func feedbackThreads(r *Review, after int) []ReviewThread {
	return sessionFeedback(r, after, "")
}

func sessionFeedback(r *Review, after int, session string) []ReviewThread {
	recipient := sessionRecipient(session)
	threads := []ReviewThread{}
	for _, thread := range r.Threads {
		if !thread.Submitted || !thread.forRecipient(recipient) {
			continue
		}
		visible := submittedThread(thread)
		if isUntouchedGuideThread(r, visible) {
			continue
		}
		if visible.Revision > after && visible.Status != "resolved" {
			threads = append(threads, visible)
		}
	}
	return threads
}

func feedbackMarkdown(r *Review, after int) string {
	return feedbackMarkdownFor(r, feedbackThreads(r, after))
}
func feedbackMarkdownFor(r *Review, threads []ReviewThread) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Aside feedback: %s\n\nReview: %s\n", r.Title, r.ID)
	if r.PR != nil && r.PR.URL != "" {
		fmt.Fprintf(&b, "PR: %s\n", r.PR.URL)
	}
	if r.Repo != "" {
		fmt.Fprintf(&b, "Repository: %s\n", r.Repo)
	}
	fmt.Fprintf(&b, "Current snapshot: %s\nRevision: %d\n", r.Current, r.Revision)
	for _, thread := range threads {
		a := thread.Anchor
		outdated := ""
		if a.Snapshot != r.Current {
			outdated = " — OUTDATED; inspect original snapshot"
		}
		lines := fmt.Sprintf("%s lines %d–%d", a.Side, a.Start, a.End)
		switch a.Side {
		case "both":
			lines = fmt.Sprintf("old lines %d–%d → new lines %d–%d (the change across both sides)", a.Old.Start, a.Old.End, a.New.Start, a.New.End)
		case "file":
			lines = "whole file"
		}
		fmt.Fprintf(&b, "\n## %s — %s [%s]%s\n\nThread: %s\nSnapshot: %s\n", a.Path, lines, thread.Status, outdated, thread.ID, a.Snapshot)
		if a.Quote != "" {
			fmt.Fprint(&b, "\n")
			for _, line := range strings.Split(a.Quote, "\n") {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
		for _, message := range thread.Messages {
			fmt.Fprintf(&b, "\n%s: %s\n", message.Author, message.Body)
		}
	}
	return b.String()
}
