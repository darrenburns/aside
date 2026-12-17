package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// An agent session survives the terminal that displayed it. It refers to
// existing reviews, never to a second copy of the diff or conversation.
type agentSession struct {
	ID        string    `json:"id"`
	ReviewID  string    `json:"review_id"`
	ReviewSet []string  `json:"review_set,omitempty"`
	Repo      string    `json:"repo,omitempty"`
	Checkout  string    `json:"checkout,omitempty"`
	Label     string    `json:"label"`
	Updated   time.Time `json:"updated"`
	Pending   bool      `json:"pending,omitempty"`
}

var sessionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func agentSessionID(explicit string) (string, error) {
	for _, id := range []string{explicit, os.Getenv("ASIDE_SESSION"), os.Getenv("CLAUDE_CODE_SESSION_ID"), os.Getenv("CODEX_THREAD_ID")} {
		if id == "" {
			continue
		}
		if !sessionPattern.MatchString(id) {
			return "", errors.New("invalid agent session: use 1–128 letters, digits, dots, underscores or hyphens, starting with a letter or digit")
		}
		return id, nil
	}
	return "", nil
}

func shortSessionID(id string) string {
	if len(id) > 16 {
		return id[:8] + "…" + id[len(id)-4:]
	}
	return id
}

func (s ReviewStore) sessionsDir() string { return filepath.Join(s.Dir, "ui", "sessions") }

func (s ReviewStore) sessionPath(id string) string {
	return filepath.Join(s.sessionsDir(), digest(id)+".json")
}

func (s ReviewStore) loadSession(id string) (agentSession, error) {
	entry, err := readSessionFile(s.sessionPath(id))
	if err == nil && entry.ID != id {
		return agentSession{}, errors.New("agent session ID mismatch")
	}
	return entry, err
}

func readSessionFile(path string) (agentSession, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return agentSession{}, err
	}
	var entry agentSession
	if err := json.Unmarshal(b, &entry); err != nil {
		return agentSession{}, err
	}
	if !sessionPattern.MatchString(entry.ID) || !reviewIDPattern.MatchString(entry.ReviewID) {
		return agentSession{}, errors.New("invalid saved agent session")
	}
	for _, id := range entry.ReviewSet {
		if !reviewIDPattern.MatchString(id) {
			return agentSession{}, errors.New("invalid session review ID")
		}
	}
	return entry, nil
}

// Serialize the read, delivery and save for one agent. Parallel shows by
// different agents don't wait on each other's socket or launcher.
func (s ReviewStore) updateSession(ctx context.Context, id string, change func(*agentSession) error) error {
	if s.Dir == "" || !sessionPattern.MatchString(id) {
		return errors.New("invalid session or missing review store")
	}
	if err := os.MkdirAll(s.sessionsDir(), 0700); err != nil {
		return err
	}
	path := s.sessionPath(id)
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !ok {
		return errors.New("agent session is busy, retry")
	}
	defer lock.Unlock()
	entry, err := s.loadSession(id)
	if errors.Is(err, os.ErrNotExist) {
		entry = agentSession{ID: id}
	} else if err != nil {
		return err
	}
	if err := change(&entry); err != nil || entry.ReviewID == "" {
		return err
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, ".session-*")
}

func (s ReviewStore) sessions() ([]agentSession, error) {
	files, err := os.ReadDir(s.sessionsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sessions []agentSession
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		path := filepath.Join(s.sessionsDir(), file.Name())
		if entry, err := readSessionFile(path); err == nil && path == s.sessionPath(entry.ID) {
			sessions = append(sessions, entry)
		}
	}
	slices.SortStableFunc(sessions, func(a, b agentSession) int {
		if a.Pending != b.Pending {
			if a.Pending {
				return -1
			}
			return 1
		}
		return b.Updated.Compare(a.Updated)
	})
	return sessions, nil
}

func (entry *agentSession) show(r *Review, set []string) {
	entry.ReviewID, entry.Repo, entry.Label = r.ID, r.Repo, singleLine(r.Title)
	entry.Checkout = ""
	if r.PR != nil {
		entry.Label = fmt.Sprintf("%s #%d  %s", r.PR.Repo, r.PR.Number, entry.Label)
	}
	entry.Updated = time.Now().UTC()
	if len(set) > 0 {
		entry.ReviewSet = slices.Clone(set)
	} else if r.IsPR() && !slices.Contains(entry.ReviewSet, r.ID) {
		entry.ReviewSet = append(entry.ReviewSet, r.ID)
	}
}

func (entry agentSession) reviewIDs() []string {
	if slices.Contains(entry.ReviewSet, entry.ReviewID) {
		return entry.ReviewSet
	}
	return append([]string{entry.ReviewID}, entry.ReviewSet...)
}

// The focused review can be anywhere in the saved order, or a local diff
// displayed alongside the PR set.
func (s ReviewStore) sessionSet(current *Review, ids []string) ([]*Review, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	first := current
	if first.ID != ids[0] {
		var err error
		if first, err = s.Read(ids[0]); err != nil {
			return nil, err
		}
	}
	return readSet(s, first, ids)
}

// A bare aside can consume one waiting handoff without making a user
// transcribe an agent ID. Never guess between two matching conversations.
func (s ReviewStore) pendingSessions(dir string) []agentSession {
	sessions, _ := s.sessions()
	if len(sessions) == 0 || !sessions[0].Pending {
		return nil
	}
	root, _ := repoRoot(dir)
	var exact, shared []agentSession
	for _, entry := range sessions {
		if !entry.Pending {
			break
		}
		switch {
		case root == "" || entry.Checkout == root || (entry.Checkout == "" && entry.Repo == root):
			exact = append(exact, entry)
		case entry.Repo == root:
			shared = append(shared, entry)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return shared
}

func sessionPane(ctx context.Context, id, except string, instances []discoveredInstance) string {
	for _, inst := range instances {
		if inst.info.Session != id || inst.info.InstanceID == except {
			continue
		}
		if _, err := sendControlRequest(ctx, inst.info.Socket, controlRequest{Op: "ping"}); isStaleSocket(err) {
			removeStaleInstance(inst, err)
			continue
		}
		return inst.info.InstanceID
	}
	return ""
}

// Claim a pending handoff only after the socket is listening. A simultaneous
// show either records its set first or discovers the newly registered UI.
func (s ReviewStore) registerUI(ctx context.Context, info instanceInfo, handle func(controlRequest) controlResponse) (*controlServer, error) {
	if info.Session == "" || info.Endpoint != "" {
		return startControlServer(ctx, s, info, handle)
	}
	var srv *controlServer
	err := s.updateSession(ctx, info.Session, func(entry *agentSession) error {
		if pane := sessionPane(ctx, info.Session, "", listControlInstances(s)); pane != "" {
			return fmt.Errorf("session is already open in Aside instance %q", pane)
		}
		var err error
		srv, err = startControlServer(ctx, s, info, handle)
		if err == nil && entry.ReviewID == info.ActiveReviewID {
			entry.Pending = false
		}
		return err
	})
	if err != nil && srv != nil {
		srv.Close()
	}
	return srv, err
}

// Explicit review IDs retain their original meaning. For id-less reads, an
// agent that has shown a review stays within that session. Agents arriving
// to review an existing manual submission can still use the repo default.
func (req *ReviewRequest) useSession(store ReviewStore) error {
	if req.Session == "" && req.ID == "" {
		req.Session = os.Getenv("ASIDE_SESSION")
	}
	if req.Session != "" {
		if !sessionPattern.MatchString(req.Session) {
			return errors.New("invalid agent session ID")
		}
		return nil
	}
	if req.ID != "" {
		return nil
	}
	id, err := agentSessionID("")
	if err != nil || id == "" {
		return err
	}
	if _, err := os.Stat(store.sessionPath(id)); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	req.Session = id
	return nil
}

func (req *ReviewRequest) selectReview(store ReviewStore, repo string) error {
	if err := req.useSession(store); err != nil {
		return err
	}
	if req.ID != "" {
		return nil
	}
	if req.Session == "" {
		id, err := resolveReviewID(store, repo, "")
		req.ID = id
		return err
	}
	entry, err := store.loadSession(req.Session)
	if err != nil {
		return err
	}
	var reviews []*Review
	for _, id := range entry.reviewIDs() {
		r, err := store.Read(id)
		if err != nil {
			return err
		}
		if reviewAccessibleFrom(r, repo) {
			reviews = append(reviews, r)
		}
	}
	req.ID, err = newestReviewID(reviews, req.Session)
	return err
}
