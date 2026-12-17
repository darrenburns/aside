package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDiscoveryCachePrivateAndRebuildable(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r := seedTestPRReview(t, store, "", 17, "OPEN")
	r, err := store.Update(r.ID, nil, func(r *Review) error {
		r.PR.Details = &PRDetails{Body: strings.Repeat("private description", discoveryThreshold/15), Decision: "APPROVED"}
		r.Title = "before"
		anchor := ReviewAnchor{ID: digest("anchor"), Snapshot: r.Current, Path: "a.go", Side: "file", Quote: "private quote"}
		r.Threads = []ReviewThread{
			{ID: digest("draft"), Anchor: anchor, Revision: r.Revision + 1, Messages: []ReviewMessage{{Author: localUser, Body: "private draft"}}},
			{ID: digest("agent"), Anchor: anchor, Revision: r.Revision + 1, Submitted: true, Messages: []ReviewMessage{{Author: "agent", Body: "private message"}}},
		}
		return nil
	})
	require.NoError(t, err)
	s := newWorktreeScanner(store, nil)
	s.indexReviews()
	path := filepath.Join(store.Dir, "ui", "index", r.ID+".json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Less(t, len(data), 1024)
	require.NotContains(t, string(data), "private")
	require.NotContains(t, string(data), r.Threads[0].ID)
	for _, scanner := range []*worktreeScanner{s, newWorktreeScanner(store, nil)} {
		id, _, _, pr, n, ok := scanner.newestUnread()
		require.True(t, ok && pr)
		require.Equal(t, r.ID, id)
		require.Equal(t, 1, n)
		entry := scanner.reviews[id]
		require.Equal(t, "APPROVED", entry.review.PR.Details.Decision)
		require.Equal(t, r.LastCapture, entry.review.LastCapture)
		for _, seen := range []int{0, r.Revision - 1, r.Revision} {
			want, at := unreadThreads(r, seen)
			got, latest := entry.review.unread(seen)
			require.Equal(t, want, got)
			require.True(t, at.Equal(latest))
		}
	}
	opened, _, _ := s.openNewestUnread()
	require.Equal(t, r.PR.Details.Body, opened.PR.Details.Body)
	require.Len(t, opened.Threads, 2)
	require.NoError(t, store.MarkSeen(r.ID, r.Revision))
	_, _, _, _, _, ok := s.newestUnread()
	require.False(t, ok)
	require.NoError(t, os.WriteFile(path, []byte("{"), 0600))
	next := newWorktreeScanner(store, nil)
	next.indexReviews()
	require.Equal(t, "before", next.reviews[r.ID].review.Title)
	repaired, err := os.ReadFile(path)
	require.NoError(t, err)
	require.JSONEq(t, string(data), string(repaired))

	// Even a same-size atomic replacement with a preserved timestamp has
	// a different update stamp and must not inherit the cached summary.
	file, _ := store.path(r.ID)
	info, err := os.Stat(file)
	require.NoError(t, err)
	original, err := os.ReadFile(file)
	require.NoError(t, err)
	replacement := bytes.Replace(original, []byte("before"), []byte("after!"), 1)
	replacement = bytes.ReplaceAll(replacement, []byte(r.Updated.Format(time.RFC3339Nano)), []byte(r.Updated.Add(-time.Second).Format(time.RFC3339Nano)))
	require.Equal(t, len(original), len(replacement))
	require.NoError(t, atomicWriteFile(file, replacement, ".review-*"))
	require.NoError(t, os.Chtimes(file, info.ModTime(), info.ModTime()))
	s.requested = time.Now().Add(time.Second)
	for _, scanner := range []*worktreeScanner{s, newWorktreeScanner(store, nil)} {
		scanner.indexReviews()
		require.Equal(t, "after!", scanner.reviews[r.ID].review.Title)
	}
}

func TestDiscoveryReconcilesInPlaceChangesAndDeletion(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r := seedTestPRReview(t, store, "", 22, "OPEN")
	s := newWorktreeScanner(store, nil)
	now := time.Now()
	s.now = func() time.Time { return now }
	s.indexReviews()
	path, _ := store.path(r.ID)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(bytes.Replace(data, []byte("OPEN"), []byte("MERGED"), 1), ' '), 0600))
	now = now.Add(4 * time.Second)
	s.indexReviews()
	require.Equal(t, "OPEN", s.reviews[r.ID].review.PR.State)
	now = now.Add(time.Minute)
	s.indexReviews()
	require.Equal(t, "MERGED", s.reviews[r.ID].review.PR.State)
	require.NoError(t, os.Remove(path))
	now = now.Add(time.Second)
	s.requested = now
	s.indexReviews()
	require.Empty(t, s.reviews)
}
