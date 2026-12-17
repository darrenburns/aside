package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestReviewSetBeforeDiscoveryAndAfterSwitching(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	one := seedTestPRReview(tt, store, "", 11, "OPEN")
	two := seedTestPRReview(tt, store, "", 22, "OPEN")
	three := seedTestPRReview(tt, store, "", 33, "MERGED")
	other := seedTestPRReview(tt, store, "", 44, "OPEN")
	a := NewAside(store, one, DefaultAsideInitialState())
	a.openSwitcher()
	require.True(tt, a.switcher.Visible.Peek())
	require.Len(tt, a.switcherItems(), 1)
	a.switcher.Close()
	for _, r := range []*Review{two, three, two} {
		resp := a.handleControlRequest(controlRequest{Op: "show", ReviewID: r.ID})
		require.Equal(tt, "queued", resp.Action)
	}
	require.Len(tt, a.incoming, 2)
	require.Len(tt, a.reviewSet, 3)
	require.False(tt, a.worktreesLoaded)
	require.Contains(tt, t.RenderToPlainString(a, 60, 22), "1/3")
	a.openSwitcher()
	items := a.switcherItems()
	require.Equal(tt, "Review set", items[0].Divider)
	require.Equal(tt, "acme/widget / #22", items[2].Label)
	items[2].Action()
	require.Equal(tt, two.ID, a.review.ID)
	a.selectFile("a.go")
	a.beginFileComment()
	require.True(tt, a.editing.Peek())
	a.editor.SetText("Unfinished")
	a.stepPR(1)
	require.Equal(tt, three.ID, a.review.ID)
	require.Empty(tt, a.incoming)
	a.stepPR(1)
	require.Equal(tt, one.ID, a.review.ID)
	a.stepPR(1)
	require.Equal(tt, "Unfinished", a.editor.GetText())
	require.True(tt, a.editing.Peek())
	require.NotContains(tt, keyNames(a.Keybinds()), "N")
	// Discovery order and unread activity must not shuffle the set.
	a.setWorktrees([]worktreeEntry{prEntry(other, "h"), prEntry(three, "h"), prEntry(two, "h"), prEntry(one, "h")})
	items = a.switcherItems()
	require.Len(tt, items, 6)
	require.Equal(tt, "Recent PRs", items[4].Divider)
	require.Equal(tt, "acme/widget / #44", items[5].Label)
	require.Equal(tt, "acme/widget / #11", items[1].Label)
	require.Equal(tt, "acme/widget / #33", items[3].Label)
	// An invalid replacement leaves both the set and owner untouched.
	req := controlRequest{Op: "show", ReviewID: other.ID, ReviewSet: []string{other.ID, "../bad"}, Takeover: true, CallerHost: "hc", CallerEndpoint: "x"}
	require.False(tt, a.handleControlRequest(req).OK)
	require.True(tt, a.owner.Empty())
	require.Len(tt, a.reviewSet, 3)
	req.ReviewSet = []string{other.ID, two.ID, other.ID}
	require.Equal(tt, "queued", a.handleControlRequest(req).Action)
	require.Len(tt, a.reviewSet, 2)
	require.Equal(tt, two.ID, a.review.ID)
	require.Equal(tt, "Unfinished", a.editor.GetText())
}

func TestReviewSetPaneIsolationAndSpawn(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	first := seedTestPRReview(tt, store, "", 11, "OPEN")
	second := seedTestPRReview(tt, store, "", 22, "OPEN")
	ids := []string{first.ID, second.ID}
	a := NewAside(store, first, DefaultAsideInitialState())
	a.instanceID = "existing"
	a.owner = HostEndpoint{Host: "hc", Endpoint: "agent-a"}
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "aside-a"}
	ctx, cancel := context.WithCancel(tt.Context())
	defer cancel()
	a.WatchControl(ctx)
	require.NotNil(tt, a.control)
	defer a.control.Close()
	host := &fakeTerminalHost{name: "hc", self: "agent-b", siblings: []string{"agent-a", "agent-b", "aside-a"}, spawnEndpoint: "aside-b"}
	opts := ShowOptions{Host: host, ReviewSet: ids}
	result := showReviewInUI(ctx, store, first, opts)
	require.Equal(tt, "spawned", result.Action)
	require.Len(tt, a.reviewSet, 1)
	require.Len(tt, host.spawned, 1)
	require.Contains(tt, strings.Join(host.spawned[0].argv, " "), "--review "+first.ID+" --review-set "+strings.Join(ids, ","))
	for _, id := range ids {
		owner, ok := store.OwnerForReview(id)
		require.True(tt, ok)
		require.Equal(tt, "agent-b", owner.Endpoint)
	}
	opts.Takeover = true
	result = showReviewInUI(ctx, store, first, opts)
	require.Equal(tt, "already_open", result.Action)
	require.Equal(tt, "agent-b", a.owner.Endpoint)
	require.Len(tt, a.reviewSet, 2)
}

func TestReviewSetCLIAndMCP(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	writeMockGH(tt, `#!/bin/sh
case "$2" in
view)
 n=${3##*/}
 if [ "$n" = 99 ]; then exit 1; fi
 printf '{"number":%s,"baseRefOid":"aaaa","headRefOid":"bbbb","url":"https://github.com/acme/widget/pull/%s","state":"OPEN","title":"Test %s","body":"Body for overview","statusCheckRollup":[{"state":"PENDING"}]}' "$n" "$n" "$n";;
diff) printf 'diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n+new\n';;
esac
`)
	refs := []string{"https://github.com/acme/widget/pull/22", "https://github.com/acme/widget/pull/11"}
	tt.Chdir(tt.TempDir())
	var out bytes.Buffer
	err := runReviewCLI(store, []string{"open", "--pr", refs[0], "--pr", refs[1], "--pr", refs[0]}, nil, &out, io.Discard)
	require.NoError(tt, err)
	var result reviewSetResult
	require.NoError(tt, json.Unmarshal(out.Bytes(), &result))
	require.Len(tt, result.Reviews, 2)
	require.Equal(tt, 22, result.Reviews[0].PR.Number)
	require.Equal(tt, 11, result.Reviews[1].PR.Number)
	require.NotContains(tt, out.String(), "Body for overview")
	first, err := store.Read(result.Reviews[0].ID)
	require.NoError(tt, err)
	require.Equal(tt, 1, first.PR.Details.Checks.Pending)
	require.Equal(tt, "Body for overview", first.PR.Details.Body)
	ctx, cancel := context.WithCancel(tt.Context())
	defer cancel()
	a := NewAside(store, nil, DefaultAsideInitialState())
	a.instanceID = "set-mcp"
	a.WatchControl(ctx)
	require.NotNil(tt, a.control)
	defer a.control.Close()
	server := newMCPServer(store, mcpScope{})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	s, c := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, s, nil)
	require.NoError(tt, err)
	defer ss.Close()
	cs, err := client.Connect(ctx, c, nil)
	require.NoError(tt, err)
	defer cs.Close()
	call := func(input map[string]any) *mcp.CallToolResult {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "aside_open", Arguments: input})
		require.NoError(tt, err)
		return res
	}
	// A long-running MCP server can retain the previous conversation's
	// environment after /clear. The explicit call must win.
	tt.Setenv("CLAUDE_CODE_SESSION_ID", "previous")
	res := call(map[string]any{"prs": refs, "show": true, "instance": a.instanceID, "session": "current"})
	require.False(tt, res.IsError, res.Content)
	require.NoError(tt, json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &result))
	require.Equal(tt, "switched", result.Show.Action)
	require.Equal(tt, "current", a.session)
	require.Equal(tt, "current", result.Show.Session)
	require.Equal(tt, "aside review wait --session current", result.Show.WaitCommand)
	require.Len(tt, a.reviewSet, 2)
	require.Equal(tt, first.ID, a.review.ID)
	require.True(tt, call(map[string]any{"prs": refs, "pr": refs[1]}).IsError)
	require.True(tt, call(map[string]any{"prs": []string{refs[1], "https://github.com/acme/widget/pull/99"}, "show": true, "instance": a.instanceID, "session": "current"}).IsError)
	require.Equal(tt, first.ID, a.reviewSet[0].ReviewID)
	saved, err := store.loadSession("current")
	require.NoError(tt, err)
	require.Equal(tt, []string{first.ID, result.Reviews[1].ID}, saved.ReviewSet)
}

func TestReviewSetKeyboardAndDraftFocus(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	first := seedTestPRReview(tt, store, "", 11, "OPEN")
	second := seedTestPRReview(tt, store, "", 22, "OPEN")
	a := NewAside(store, first, DefaultAsideInitialState())
	a.replaceSet([]*Review{first, second})
	a.bump()
	p := t.NewPilot(tt, a, 96, 36)
	require.Contains(tt, p.ScreenText(), "Review set")
	p.Press("N")
	require.Equal(tt, second.ID, a.review.ID)
	p.Press("enter", "C")
	p.Type("Draft")
	p.Press("ctrl+t")
	p.Type("11")
	p.Press("enter")
	require.Equal(tt, first.ID, a.review.ID)
	p.Press("ctrl+t")
	p.Type("22")
	p.Press("enter")
	require.Equal(tt, editorID, p.FocusedID())
	p.Type(" NP")
	require.Equal(tt, "Draft NP", a.editor.GetText())
	require.Equal(tt, second.ID, a.review.ID)
}

func TestReviewSetDoesNotReplaceActiveSelection(tt *testing.T) {
	a := appFixture(tt)
	selectNewLine(a)
	require.True(tt, a.hasAnySelection())
	before := a.review.ID
	first := seedTestPRReview(tt, a.store, "", 11, "OPEN")
	second := seedTestPRReview(tt, a.store, "", 22, "OPEN")
	result := a.handleControlRequest(controlRequest{Op: "show", ReviewID: first.ID, ReviewSet: []string{first.ID, second.ID}})
	require.Equal(tt, "queued", result.Action)
	require.Equal(tt, before, a.review.ID)
	require.True(tt, a.hasAnySelection())
	require.Len(tt, a.reviewSet, 2)
}

func TestSnapshotAsidePRSet(tt *testing.T) {
	t.SetTheme(t.ThemeNameObsidianTide)
	store := ReviewStore{Dir: tt.TempDir()}
	first := seedTestPRReview(tt, store, "", 11, "MERGED")
	second := seedTestPRReview(tt, store, "", 22, "OPEN")
	third := seedTestPRReview(tt, store, "", 33, "OPEN")
	first.Title = "Define the storage interface"
	second.Title = "Implement disk persistence"
	third.Title = "Migrate callers"
	second.PR.Details = &PRDetails{Author: "sam", Body: "Implements the **storage interface** from #11.", Checks: &checkSummary{Passed: 8}, Decision: "APPROVED"}
	third.PR.Draft = true
	third.PR.Details = &PRDetails{Checks: &checkSummary{Failed: 1}}
	a := NewAside(store, second, DefaultAsideInitialState())
	a.replaceSet([]*Review{first, second, third})
	a.bump()
	t.RequestFocus(viewerScrollID)
	t.AssertSnapshot(tt, a, 100, 34, "Ordered review set with lifecycle, checks and a Markdown PR description")
}

func TestEarlySwitcherStaysOpenWhenDiscoveryCompletes(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	a := NewAside(store, nil, DefaultAsideInitialState())
	a.openSwitcherOnReady = true
	a.openSwitcher()
	require.True(tt, a.switcher.Visible.Peek())
	require.Contains(tt, a.switcher.CurrentLevel().Items[0].Label, "Discovering")
	pr := seedTestPRReview(tt, store, "", 22, "OPEN")
	a.setWorktrees([]worktreeEntry{prEntry(pr, "h")})
	require.True(tt, a.switcher.Visible.Peek())
	require.Contains(tt, a.switcher.CurrentLevel().Items[0].Label, "#22")
}
