package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

const (
	defaultGitStatusInterval = 30 * time.Second
	statusCostMultiplier     = 20
)

// A background check is only a hint for the refresh indicator. Share its
// fingerprint and timing, never file contents or a new review revision.
type polledWorktree struct {
	Started     time.Time `json:"started"`
	Finished    time.Time `json:"finished"`
	Fingerprint string    `json:"fingerprint"`
	Latest      time.Time `json:"latest"`
	Failed      bool      `json:"failed,omitempty"`
}

func (p polledWorktree) due(now time.Time, interval time.Duration) bool {
	if interval <= 0 {
		return false
	}
	// Keep the cost of repeated status checks below 5% of elapsed time,
	// even when a check on a large checkout takes several seconds.
	delay := max(interval, statusCostMultiplier*p.Finished.Sub(p.Started))
	if p.Failed {
		delay = max(delay, time.Minute)
	}
	return now.Sub(p.Finished) >= delay
}

func (s *worktreeScanner) checkoutActivity(e *worktreeEntry, current string) {
	poll := s.polled[e.ReviewID]
	review := s.reviews[e.ReviewID].review
	if review != nil && review.LastCapture.After(poll.Started) {
		// Capturing the diff already ran status. Discard any older observation,
		// including a check that was still running when the capture finished.
		poll = polledWorktree{Started: review.LastCapture, Finished: review.LastCapture}
	}
	if e.ReviewID == current && poll.due(s.now(), s.statusInterval) {
		poll = s.pollCheckout(e, poll)
		s.polled[e.ReviewID] = poll
	}
	e.Fingerprint, e.Activity = poll.Fingerprint, poll.Latest
	if e.Activity.IsZero() && review == nil {
		// A newly created checkout can still sort by recency before its first review.
		if info, err := os.Stat(e.Path); err == nil {
			e.Activity = info.ModTime()
		}
	}
}

// Panes sharing a review store should pay for at most one check per interval.
// Never wait behind another pane's Git process or lock a review file.
func (s *worktreeScanner) pollCheckout(e *worktreeEntry, prev polledWorktree) polledWorktree {
	path := filepath.Join(s.store.Dir, "ui", "status", e.ReviewID+".json")
	if s.store.Dir == "" || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return s.readActivity(e.Path, prev)
	}
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLock()
	if err != nil {
		return s.readActivity(e.Path, prev)
	}
	if !ok {
		return prev
	}
	defer lock.Unlock()

	var cached polledWorktree
	now := s.now()
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &cached) == nil &&
		!cached.Started.Before(prev.Started) && !cached.Finished.Before(cached.Started) && !cached.Finished.After(now) {
		if !cached.due(now, s.statusInterval) {
			return cached
		}
		prev = cached
	}
	poll := s.readActivity(e.Path, prev)
	if data, err := json.Marshal(poll); err == nil {
		_ = atomicWriteFile(path, data, ".status-*")
	}
	return poll
}

func (s *worktreeScanner) readActivity(repo string, prev polledWorktree) polledWorktree {
	poll := polledWorktree{Started: s.now()}
	fp, latest, err := worktreeActivity(repo)
	poll.Finished = s.now()
	if err != nil {
		poll.Failed = true
		poll.Fingerprint, poll.Latest = prev.Fingerprint, prev.Latest
	} else {
		poll.Fingerprint, poll.Latest = fp, latest
	}
	return poll
}
