package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// FeedbackResult is what agents receive from feedback reads and waits.
type FeedbackResult struct {
	ID       string         `json:"id"`
	Revision int            `json:"revision"`
	Threads  []ReviewThread `json:"threads"`
	Markdown string         `json:"markdown"`
	TimedOut bool           `json:"timed_out,omitempty"`
}

// localUser is the author of everything written through the Aside UI.
const localUser = "you"

// lastActor names whoever made a thread's most recent change. Reviews written
// before updated_by existed fall back to the latest message author.
func (thread ReviewThread) lastActor() string {
	if thread.UpdatedBy != "" {
		return thread.UpdatedBy
	}
	return thread.Messages[len(thread.Messages)-1].Author
}

// userFeedback is the submitted, unresolved work the Aside user has handed to
// agents since a revision: new threads, replies, and reopened threads. Changes
// made by agents themselves are never feedback, so an agent cannot wake itself.
func userFeedback(r *Review, since int) []ReviewThread {
	return userFeedbackFor(r, since, "")
}

func sessionRecipient(session string) string {
	if session == "" {
		return ""
	}
	return digest("session:" + session)
}

func (thread ReviewThread) forRecipient(recipient string) bool {
	return recipient == "" || thread.FeedbackSession == "" || thread.FeedbackSession == recipient
}

func userFeedbackFor(r *Review, since int, session string) []ReviewThread {
	recipient := sessionRecipient(session)
	threads := []ReviewThread{}
	for _, thread := range r.Threads {
		if !thread.Submitted || !thread.forRecipient(recipient) {
			continue
		}
		visible := submittedThread(thread)
		if visible.Status != "resolved" && visible.Revision > since && visible.lastActor() == localUser {
			threads = append(threads, visible)
		}
	}
	return threads
}

func (s ReviewStore) waitersDir() string { return filepath.Join(s.Dir, "ui", "waiters") }

func waiterID(id, session string) string {
	if session == "" {
		return id
	}
	return digest("wait:" + id + ":" + session)
}

func (s ReviewStore) registerWaiter(id string) func() {
	if s.Dir == "" || !reviewIDPattern.MatchString(id) {
		return func() {}
	}
	dir := s.waitersDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return func() {}
	}
	// Concurrent MCP waits can share both a process and a review.
	f, err := os.CreateTemp(dir, id+"-*")
	if err != nil {
		return func() {}
	}
	name := f.Name() + ".pid"
	_, err = f.WriteString(strconv.Itoa(os.Getpid()))
	if closeErr := f.Close(); err != nil || closeErr != nil || os.Rename(f.Name(), name) != nil {
		_ = os.Remove(f.Name())
		return func() {}
	}
	return func() { _ = os.Remove(name) }
}

// HasActiveWaiter reports whether a live `aside review wait` or MCP `aside_wait`
// process is currently blocked on reviewID, reaping any stale PID files.
func (s ReviewStore) HasActiveWaiter(reviewID string) bool {
	if s.Dir == "" || !reviewIDPattern.MatchString(reviewID) {
		return false
	}
	entries, err := os.ReadDir(s.waitersDir())
	if err != nil {
		return false
	}
	prefix := reviewID + "-"
	active := false
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".pid") {
			continue
		}
		path := filepath.Join(s.waitersDir(), name)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil || pid <= 0 {
			_ = os.Remove(path)
			continue
		}
		if !waiterAlive(pid) {
			_ = os.Remove(path)
			continue
		}
		active = true
	}
	return active
}

// A session watch follows changes to the saved set. Check file identities
// between writes. Neither polling nor an unchanged session runs Git.
type feedbackWatch struct {
	seen       os.FileInfo
	unregister func()
}

func (w *feedbackWatch) close() {
	if w.unregister != nil {
		w.unregister()
		w.unregister = nil
	}
}

// Revalidate the checkout on every replacement. A mixed-repository set
// can have members this particular CLI or MCP request cannot access.
func (w *feedbackWatch) check(store ReviewStore, repo, id string, req ReviewRequest) (FeedbackResult, error) {
	path, err := store.path(id)
	if err != nil {
		return FeedbackResult{}, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return FeedbackResult{}, fmt.Errorf("review not found: %s", id)
	}
	if err != nil || !reviewFileChanged(w.seen, info) {
		return FeedbackResult{}, err
	}
	w.seen = info
	r, err := store.Read(id)
	if errors.Is(err, os.ErrNotExist) {
		// The review can disappear after Stat but before Read.
		return FeedbackResult{}, fmt.Errorf("review not found: %s", id)
	}
	if err != nil {
		return FeedbackResult{}, err
	}
	if !reviewAccessibleFrom(r, repo) {
		w.close()
		if req.ID != "" {
			return FeedbackResult{}, errors.New("review belongs to a different repository")
		}
		return FeedbackResult{}, nil
	}
	if w.unregister == nil {
		w.unregister = store.registerWaiter(waiterID(id, req.Session))
	}
	result := FeedbackResult{ID: r.ID, Revision: r.Revision, Threads: userFeedbackFor(r, req.Since, req.Session)}
	if len(result.Threads) > 0 {
		result.Markdown = feedbackMarkdownFor(r, result.Threads)
	}
	return result, nil
}

func waitForFeedback(ctx context.Context, store ReviewStore, repo, id string, since int, poll time.Duration) (FeedbackResult, error) {
	return waitForRequest(ctx, store, repo, ReviewRequest{ID: id, Since: since}, poll)
}

func waitForRequest(ctx context.Context, store ReviewStore, repo string, req ReviewRequest, poll time.Duration) (FeedbackResult, error) {
	if req.Since < 0 {
		return FeedbackResult{}, errors.New("since must be nonnegative")
	}
	if err := req.useSession(store); err != nil {
		return FeedbackResult{}, err
	}
	if req.ID == "" && req.Session == "" {
		id, err := resolveReviewID(store, repo, "")
		if err != nil {
			return FeedbackResult{}, err
		}
		req.ID = id
	}
	if req.ID == "" && req.Since != 0 {
		return FeedbackResult{}, errors.New("pass id with since: each review has its own revision cursor")
	}
	ids := []string{req.ID}
	watches := map[string]*feedbackWatch{}
	defer func() {
		for _, w := range watches {
			w.close()
		}
	}()
	var last FeedbackResult
	var sessionInfo os.FileInfo
	var stopped error
	for {
		if req.ID == "" {
			info, err := os.Stat(store.sessionPath(req.Session))
			if errors.Is(err, os.ErrNotExist) {
				return FeedbackResult{}, errors.New("unknown agent session: show a review first")
			}
			if err != nil {
				return FeedbackResult{}, err
			}
			if reviewFileChanged(sessionInfo, info) {
				entry, err := store.loadSession(req.Session)
				if err != nil {
					return FeedbackResult{}, err
				}
				sessionInfo, ids = info, entry.reviewIDs()
				for id, w := range watches {
					if !slices.Contains(ids, id) {
						w.close()
						delete(watches, id)
					}
				}
			}
		}
		accessible := false
		for _, id := range ids {
			w := watches[id]
			if w == nil {
				w = &feedbackWatch{}
				watches[id] = w
			}
			result, err := w.check(store, repo, id, req)
			if err != nil || len(result.Threads) > 0 {
				return result, err
			}
			if req.ID != "" && result.ID != "" {
				last = result
			}
			accessible = accessible || w.unregister != nil
		}
		if !accessible {
			return FeedbackResult{}, errors.New("this session has no reviews in this repository")
		}
		if stopped != nil {
			if req.ID == "" {
				last = FeedbackResult{Threads: []ReviewThread{}}
			}
			return last, stopped
		}
		select {
		case <-ctx.Done():
			// Check once more for a submission between the last poll and the deadline.
			stopped = ctx.Err()
		case <-time.After(poll):
		}
	}
}

// reviewFileChanged reports whether the review file was replaced since seen.
// Writers rename a complete new file into place, so its identity, size or
// modification time differs after every committed change.
func reviewFileChanged(seen, info os.FileInfo) bool {
	return seen == nil || !os.SameFile(seen, info) || !seen.ModTime().Equal(info.ModTime()) || seen.Size() != info.Size()
}

// runWaitCLI exits 0 with feedback, 2 on timeout, and 130 when interrupted, so
// a background shell can tell "the user answered" from "nothing happened".
func runWaitCLI(store ReviewStore, repo string, req ReviewRequest, timeout time.Duration, format string, out io.Writer) error {
	if format != "json" && format != "markdown" {
		return errors.New("format must be json or markdown")
	}
	if timeout < 0 {
		return errors.New("timeout must be nonnegative")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	result, err := waitForRequest(ctx, store, repo, req, 250*time.Millisecond)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return exitError{2, fmt.Errorf("no new feedback within %s; run the command again to keep waiting", timeout)}
	case errors.Is(err, context.Canceled):
		return exitError{130, errors.New("interrupted while waiting for feedback")}
	case err != nil:
		return err
	}
	if format == "markdown" {
		_, err = fmt.Fprint(out, result.Markdown)
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}
