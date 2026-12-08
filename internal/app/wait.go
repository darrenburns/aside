package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
	threads := []ReviewThread{}
	for _, thread := range r.Threads {
		if thread.Submitted && thread.Status != "resolved" && thread.Revision > since && thread.lastActor() == localUser {
			threads = append(threads, thread)
		}
	}
	return threads
}

// waitForFeedback blocks until userFeedback is non-empty or ctx ends. Writers
// replace the review file atomically, so polling its identity is enough to
// notice every committed change without reading partial data.
func waitForFeedback(ctx context.Context, store ReviewStore, repo, id string, since int, poll time.Duration) (FeedbackResult, error) {
	if since < 0 {
		return FeedbackResult{}, errors.New("since must be nonnegative")
	}
	path, err := store.path(id)
	if err != nil {
		return FeedbackResult{}, err
	}
	var seen os.FileInfo
	for {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return FeedbackResult{}, fmt.Errorf("review not found: %s", id)
		}
		if err != nil {
			return FeedbackResult{}, err
		}
		if reviewFileChanged(seen, info) {
			seen = info
			r, err := store.Read(id)
			if errors.Is(err, os.ErrNotExist) {
				return FeedbackResult{}, fmt.Errorf("review not found: %s", id)
			}
			if err != nil {
				return FeedbackResult{}, err
			}
			if !reviewAccessibleFrom(r, repo) {
				return FeedbackResult{}, errors.New("review belongs to a different repository")
			}
			if threads := userFeedback(r, since); len(threads) > 0 {
				return FeedbackResult{ID: r.ID, Revision: r.Revision, Threads: threads, Markdown: feedbackMarkdownFor(r, threads)}, nil
			}
		}
		select {
		case <-ctx.Done():
			return FeedbackResult{}, ctx.Err()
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
	result, err := waitForFeedback(ctx, store, repo, req.ID, req.Since, 250*time.Millisecond)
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
