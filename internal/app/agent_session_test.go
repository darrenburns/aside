package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

// The test runner itself is often an agent with a real session ID.
func TestMain(m *testing.M) {
	for _, key := range []string{"ASIDE_SESSION", "ASIDE_INSTANCE", "CODEX_THREAD_ID", "CLAUDE_CODE_SESSION_ID"} {
		os.Unsetenv(key)
	}
	os.Exit(m.Run())
}

func sessionUI(t *testing.T, store ReviewStore, id, session string, r *Review) *Aside {
	t.Helper()
	a := NewAside(store, r, DefaultAsideInitialState())
	a.host = noneHost{}
	a.instanceID = id
	a.session = session
	a.WatchControl(t.Context())
	require.NotNil(t, a.control, a.status.Peek())
	t.Cleanup(func() { a.control.Close(); _ = terma.RenderToPlainString(a, 100, 20) })
	return a
}

func TestSessionIdentityAndStrictTarget(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r := seedTestPRReview(t, store, "", 42, "OPEN")
	ui := sessionUI(t, store, "real", "", nil)
	t.Setenv("CODEX_THREAD_ID", "thread")
	id, err := agentSessionID("")
	require.NoError(t, err)
	require.Equal(t, "thread", id)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "claude")
	id, err = agentSessionID("")
	require.NoError(t, err)
	require.Equal(t, "claude", id)
	t.Setenv("ASIDE_SESSION", "preferred")
	id, err = agentSessionID("")
	require.NoError(t, err)
	require.Equal(t, "preferred", id)
	host := &fakeTerminalHost{self: "caller", siblings: []string{"caller", "real"}}
	t.Setenv("ASIDE_INSTANCE", "missing")
	for _, opts := range []ShowOptions{{Host: host}, {Host: host, Instance: "missing", Takeover: true}, {Host: host, Instance: "missing", NewPane: true}, {Host: host, Instance: "real", Session: "../bad"}} {
		out := showReviewInUI(t.Context(), store, r, opts)
		require.Equal(t, "unavailable", out.Action)
		require.NotEmpty(t, out.Error)
	}
	require.Empty(t, host.spawned)
	require.Empty(t, store.LoadBindings().Reviews)
	require.True(t, ui.standby())
	require.Empty(t, ui.session)
	var data bytes.Buffer
	require.NoError(t, runShowCLI(store, []string{"--id", r.ID, "--no-config", "--instance", "real", "--session", "explicit"}, &data, io.Discard))
	var out ShowResult
	require.NoError(t, json.Unmarshal(data.Bytes(), &out))
	require.Equal(t, "explicit", out.Session)
	require.Equal(t, "real", out.InstanceID)
	require.Equal(t, "wait", out.FeedbackMode)
	require.Equal(t, "aside review wait --session explicit", out.WaitCommand)
	require.Equal(t, out.Session, ui.session)
}

func TestPlainSessionsKeepStacksAndQueueIndependently(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r1 := seedTestPRReview(t, store, "", 11, "OPEN")
	r2 := seedTestPRReview(t, store, "", 22, "OPEN")
	r3 := seedTestPRReview(t, store, "", 33, "OPEN")
	r4 := seedTestPRReview(t, store, "", 44, "OPEN")
	a := sessionUI(t, store, "first", "", nil)
	show := func(agent string, r *Review, set ...string) ShowResult {
		return showReviewInUI(t.Context(), store, r, ShowOptions{Host: noneHost{}, Session: agent, ReviewSet: set})
	}
	require.Equal(t, "switched", show("alice", r1, r1.ID, r2.ID).Action)
	a.selectFile("a.go")
	a.beginFileComment()
	a.editor.SetText("Unsent draft")
	out := show("bob", r3, r3.ID, r4.ID)
	require.Equal(t, "pending", out.Action)
	require.Equal(t, "aside --session bob", out.OpenCommand)
	require.Equal(t, "alice", a.session)
	require.Len(t, a.reviewSet, 2)
	require.Empty(t, a.incoming)
	// Bob opens a second pane. Alice's next review must find the original
	// even if Bob now has the same PR on screen.
	b := sessionUI(t, store, "second", "bob", r3)
	saved, err := store.loadSession("bob")
	require.NoError(t, err)
	require.False(t, saved.Pending)
	b.openReviewInPlace(r2)
	out = show("alice", r2)
	require.Equal(t, "first", out.InstanceID)
	require.Equal(t, "queued", out.Action)
	require.Equal(t, r1.ID, a.review.ID)
	require.Equal(t, "Unsent draft", a.editor.GetText())
	require.Len(t, a.incoming, 1)
	require.Empty(t, b.incoming)
	require.Equal(t, "Review set · alice", a.switcherItems()[0].Divider)
	out = showReviewInUI(t.Context(), store, r4, ShowOptions{Session: "bob", Instance: "first", Host: noneHost{}, Force: true})
	require.Equal(t, "unavailable", out.Action)
	require.Equal(t, "alice", a.session)
	// Even a stale, unclaimed registry record cannot authorize a competing show.
	resp := a.handleControlRequest(controlRequest{Op: "show", Session: "charlie", ReviewID: r4.ID, Force: true})
	require.True(t, resp.SessionConflict)
	require.Equal(t, "Unsent draft", a.editor.GetText())
	require.Len(t, a.reviewSet, 2)
	a.control.Close()
	out = show("alice", r4)
	require.Equal(t, "pending", out.Action)
	saved, err = store.loadSession("alice")
	require.NoError(t, err)
	require.Equal(t, []string{r1.ID, r2.ID, r4.ID}, saved.ReviewSet)
	require.Equal(t, r4.ID, saved.ReviewID)
	require.True(t, saved.Pending)
	require.Equal(t, "bob", b.session)
	require.NoError(t, b.restoreSession(t.Context(), "second", "alice", ""))
	require.Equal(t, "alice", b.session)
	require.Equal(t, r4.ID, b.review.ID)
	require.Equal(t, 2, b.memberIndex(r4.ID))
	require.Equal(t, "already_open", show("alice", r4, r4.ID, r1.ID).Action)
	saved, err = store.loadSession("alice")
	require.NoError(t, err)
	require.False(t, saved.Pending)
	require.Equal(t, []string{r4.ID, r1.ID}, saved.ReviewSet)
}

func TestPlainSessionAmbiguityAndDuplicateNames(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r := seedTestPRReview(t, store, "", 11, "OPEN")
	first := sessionUI(t, store, "first", "", nil)
	second := sessionUI(t, store, "second", "", nil)
	out := showReviewInUI(t.Context(), store, r, ShowOptions{Host: noneHost{}, Session: "one"})
	require.Equal(t, "pending", out.Action)
	pending := store.pendingSessions(t.TempDir())
	require.Len(t, pending, 1)
	require.Equal(t, "one", pending[0].ID)
	out = showReviewInUI(t.Context(), store, r, ShowOptions{Host: noneHost{}, Session: "two"})
	require.Equal(t, "pending", out.Action)
	require.Len(t, store.pendingSessions(t.TempDir()), 2)
	require.True(t, first.standby())
	require.True(t, second.standby())
	other, err := startControlServer(t.Context(), store, instanceInfo{InstanceID: "first"}, nil)
	require.Error(t, err)
	require.Nil(t, other)
	require.NoError(t, first.restoreSession(t.Context(), "first", "one", ""))
	require.ErrorContains(t, second.restoreSession(t.Context(), "second", "one", ""), "already open")
	require.Equal(t, "one", first.session)
	require.True(t, second.standby())
	for _, inst := range listControlInstances(store) {
		removeStaleInstance(inst, context.DeadlineExceeded)
		require.FileExists(t, inst.infoPath)
	}
}

func TestSessionPreservesHerdrRouting(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r := seedTestPRReview(t, store, "", 11, "OPEN")
	second := seedTestPRReview(t, store, "", 22, "OPEN")
	ui := NewAside(store, r, DefaultAsideInitialState())
	ui.instanceID = "visible"
	ui.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "ui"}
	ui.WatchControl(t.Context())
	require.NotNil(t, ui.control)
	defer ui.control.Close()
	defer func() { _ = terma.RenderToPlainString(ui, 100, 20) }()
	host := &fakeTerminalHost{self: "agent", siblings: []string{"agent", "ui"}}
	opts := ShowOptions{Host: host, Session: "caller"}
	out := showReviewInUI(t.Context(), store, r, opts)
	require.Equal(t, "already_open", out.Action)
	require.Equal(t, "host", out.FeedbackMode)
	require.Empty(t, out.WaitCommand)
	require.Equal(t, "caller", ui.session)
	require.Equal(t, "agent", ui.owner.Endpoint)
	// Same terminal after /clear can start a new set.
	opts.Session = "new-chat"
	out = showReviewInUI(t.Context(), store, second, opts)
	require.Equal(t, "queued", out.Action)
	require.Equal(t, "new-chat", ui.session)
	require.Len(t, ui.reviewSet, 1)
	require.Equal(t, second.ID, ui.reviewSet[0].ReviewID)
	// A matching session never overrides verified tab boundaries.
	host.siblings = []string{"agent"}
	out = showReviewInUI(t.Context(), store, second, opts)
	require.Equal(t, "spawned", out.Action)
	require.Contains(t, strings.Join(host.spawned[0].argv, " "), "--session new-chat --owner agent --owner-host hc")
	// The same machine can also have a plain Ghostty agent.
	out = showReviewInUI(t.Context(), store, r, ShowOptions{Host: noneHost{}, Session: "plain"})
	require.Equal(t, "pending", out.Action)
	require.Equal(t, "new-chat", ui.session)
}

func TestSessionPrefersAgentWorktreeAndSurvivesSwitching(t *testing.T) {
	project, linked := worktreeFixture(t)
	store := ReviewStore{Dir: t.TempDir()}
	local, err := openReview(store, linked, "", "", "")
	require.NoError(t, err)
	base, err := openReview(store, project, "", "", "")
	require.NoError(t, err)
	r := seedTestPRReview(t, store, project, 42, "OPEN")
	opts := ShowOptions{Session: "login", Host: noneHost{}, checkout: linked}
	res := showReviewInUI(t.Context(), store, r, opts)
	require.Equal(t, "pending", res.Action)
	require.Len(t, store.pendingSessions(linked), 1)
	require.Empty(t, store.pendingSessions(fixtureRepo(t)))
	branchUI := sessionUI(t, store, "linked", "", local)
	mainUI := sessionUI(t, store, "default", "", base)
	res = showReviewInUI(t.Context(), store, r, opts)
	require.Equal(t, "linked", res.InstanceID)
	require.Equal(t, "login", branchUI.session)
	require.Empty(t, mainUI.session)
	branchUI.openReviewInPlace(base)
	res = showReviewInUI(t.Context(), store, r, opts)
	require.Equal(t, "linked", res.InstanceID)
	require.Equal(t, "switched", res.Action)
	require.Empty(t, store.pendingSessions(linked))
}

func TestSessionConcurrentShowsDoNotLoseMembers(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	const count = 8
	var wg sync.WaitGroup
	results := make(chan ShowResult, count)
	var ids []string
	for i := range count {
		r := seedTestPRReview(t, store, "", 10+i, "OPEN")
		ids = append(ids, r.ID)
		wg.Go(func() {
			results <- showReviewInUI(t.Context(), store, r, ShowOptions{Session: "same", Host: noneHost{}})
		})
	}
	wg.Wait()
	close(results)
	for res := range results {
		require.Equal(t, "pending", res.Action, res.Error)
	}
	saved, err := store.loadSession("same")
	require.NoError(t, err)
	require.ElementsMatch(t, ids, saved.ReviewSet)
}

func TestSessionSameProcessWaitersAreIndependent(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	key := waiterID(digest("review"), "shared")
	stop1 := store.registerWaiter(key)
	stop2 := store.registerWaiter(key)
	stop1()
	require.True(t, store.HasActiveWaiter(key))
	stop2()
	require.False(t, store.HasActiveWaiter(key))
}

func TestSessionPickerPreservesDraftAndReadingPosition(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	r1 := seedTestPRReview(t, store, "", 41, "OPEN")
	r2 := seedTestPRReview(t, store, "", 42, "OPEN")
	r3 := seedTestPRReview(t, store, "", 57, "OPEN")
	ui := sessionUI(t, store, "main", "", nil)
	res := showReviewInUI(t.Context(), store, r1, ShowOptions{Host: noneHost{}, Session: "catalog", ReviewSet: []string{r1.ID, r2.ID}})
	require.Equal(t, "switched", res.Action)
	p := terma.NewPilot(t, ui, 96, 36)
	p.Press("N", "enter", "C")
	p.Type("Still drafting")
	// An agent cannot force a switch out of the editor.
	res = showReviewInUI(t.Context(), store, r1, ShowOptions{Host: noneHost{}, Session: "catalog", Force: true})
	require.Equal(t, "queued", res.Action)
	require.Equal(t, r2.ID, ui.review.ID)
	res = showReviewInUI(t.Context(), store, r3, ShowOptions{Host: noneHost{}, Session: "telemetry"})
	require.Equal(t, "pending", res.Action)
	p.Press("ctrl+t")
	p.Type("telemetry")
	p.Press("enter")
	require.Equal(t, "telemetry", ui.session)
	require.Equal(t, r3.ID, ui.review.ID)
	p.Press("ctrl+t")
	p.Type("catalog")
	p.Press("enter")
	require.Equal(t, r2.ID, ui.review.ID)
	require.True(t, ui.editing.Peek())
	require.Equal(t, editorID, p.FocusedID())
	p.Type(" more")
	require.Equal(t, "Still drafting more", ui.editor.GetText())
}
