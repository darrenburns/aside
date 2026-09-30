package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

// generatedDiff adds a new file of the given number of lines, like a snapshot
// golden or other generated output.
func generatedDiff(path string, lines int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, path, lines)
	for i := range lines {
		fmt.Fprintf(&b, "+generated line %06d, padded so that each one is long enough\n", i)
	}
	return b.String()
}

func TestBoundDiffLeavesOutOversizedFiles(t *testing.T) {
	diff := reviewFixture + generatedDiff("gallery.html", 50000)
	// Ten files of about 200 KiB, the later ones slightly larger, overrun the
	// budget together; so does one small minified file.
	for i := range 10 {
		diff += generatedDiff(fmt.Sprintf("source%d.go", i), 3300+i*10)
	}
	diff += "diff --git a/golden.buf.json b/golden.buf.json\n--- a/golden.buf.json\n+++ b/golden.buf.json\n@@ -1 +1 @@\n-" + strings.Repeat("x", 20000) + "\n+" + strings.Repeat("y", 20000) + "\n"
	diff += generatedDiff("small.txt", 3)
	kept, omitted := boundDiff(diff)
	require.LessOrEqual(t, len(kept), agentDiffBudget)
	var paths []string
	for _, file := range omitted {
		paths = append(paths, file.Path)
	}
	require.Equal(t, []string{"gallery.html", "source9.go", "golden.buf.json"}, paths, "files over the per-file limit, then minified files, then the largest")
	require.Equal(t, 50000+5, omitted[0].Lines)

	doc, err := parseUnifiedDiff(kept)
	require.NoError(t, err)
	paths = nil
	for _, file := range doc.Files {
		paths = append(paths, file.DisplayPath)
	}
	require.Equal(t, []string{"main.go", "source0.go", "source1.go", "source2.go", "source3.go", "source4.go", "source5.go", "source6.go", "source7.go", "source8.go", "small.txt"}, paths, "kept files stay whole and in order")
	require.True(t, strings.HasPrefix(kept, reviewFixture))

	small, none := boundDiff(reviewFixture)
	require.Equal(t, reviewFixture, small)
	require.Empty(t, none)
}

// A worktree that regenerates goldens captures diffs of many megabytes, and
// every round keeps one. Listing or reading such a review must still fit in a
// tool result: a 16 MB response disconnected Claude Code from the server.
func TestAgentResponsesStaySmallForHugeReviews(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	var r *Review
	var err error
	for round := range 3 {
		diff := reviewFixture + generatedDiff("testdata/gallery.html", 40000+round)
		r, err = store.Open("/fixture", "Gallery review", "worktree", ReviewSnapshot{Diff: diff, Base: "base", Head: "working-tree"})
		require.NoError(t, err)
	}
	first := r.History[0]
	ctx := context.Background()
	server := newMCPServer(store, mcpScope{repo: "/fixture"})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	s, c := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, s, nil)
	require.NoError(t, err)
	defer ss.Close()
	cs, err := client.Connect(ctx, c, nil)
	require.NoError(t, err)
	defer cs.Close()
	call := func(name string, input ReviewRequest) string {
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		require.NoError(t, err)
		require.False(t, result.IsError, result.Content)
		return result.Content[0].(*mcp.TextContent).Text
	}

	listed := call("aside_list", ReviewRequest{})
	require.Less(t, len(listed), 1024)
	var summaries []ReviewSummary
	require.NoError(t, json.Unmarshal([]byte(listed), &summaries))
	require.Len(t, summaries, 1)
	require.Equal(t, r.ID, summaries[0].ID)
	require.Equal(t, 3, summaries[0].Snapshots)

	read := call("aside_read", ReviewRequest{ID: r.ID})
	require.Less(t, len(read), 16*1024)
	var view Review
	require.NoError(t, json.Unmarshal([]byte(read), &view))
	require.Len(t, view.Snapshots, 3, "every snapshot keeps its identity for outdated anchors")
	current := view.Snapshots[r.Current]
	require.Equal(t, reviewFixture, current.Diff)
	require.Equal(t, []OmittedDiff{{Path: "testdata/gallery.html", Lines: 40002 + 5, Bytes: len(generatedDiff("testdata/gallery.html", 40002))}}, current.Omitted)
	require.Empty(t, view.Snapshots[first].Diff)

	older := call("aside_read", ReviewRequest{ID: r.ID, Snapshot: first})
	require.NoError(t, json.Unmarshal([]byte(older), &view))
	require.Equal(t, reviewFixture, view.Snapshots[first].Diff)
	require.Empty(t, view.Snapshots[r.Current].Diff)

	published := call("aside_publish", ReviewRequest{ID: r.ID, Annotations: []AnnotationInput{annotation(r, "finding")}})
	require.Less(t, len(published), 4096, "writes answer with threads, not the diff again")
	require.Contains(t, published, "Handle an empty name")
}

func TestReviewIDDefaultsToPendingFeedback(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	_, err := resolveReviewID(store, "/fixture", "")
	require.ErrorContains(t, err, "aside_open")

	asked, err := store.Open("/fixture", "Worktree", "worktree", ReviewSnapshot{Diff: reviewFixture, Base: "base", Head: "working-tree"})
	require.NoError(t, err)
	other, err := store.Open("/fixture", "PR 12", "pr:12", ReviewSnapshot{Diff: reviewFixture, Base: "base", Head: "pr"})
	require.NoError(t, err)
	id, err := resolveReviewID(store, "/fixture", "")
	require.NoError(t, err)
	require.Equal(t, other.ID, id, "with nothing pending, the most recently updated review")

	question := annotation(asked, "question")
	question.Kind = "feedback"
	_, err = store.Publish(asked.ID, localUser, []AnnotationInput{question}, true)
	require.NoError(t, err)
	_, err = store.Publish(other.ID, "agent", []AnnotationInput{annotation(other, "finding")}, true)
	require.NoError(t, err)
	id, err = resolveReviewID(store, "/fixture", "")
	require.NoError(t, err)
	require.Equal(t, asked.ID, id, "pending user feedback outranks newer agent activity")

	result, err := reviewOperation(store, "/fixture", "feedback", ReviewRequest{})
	require.NoError(t, err)
	require.Equal(t, asked.ID, result.(FeedbackResult).ID)
	require.Len(t, result.(FeedbackResult).Threads, 1)

	_, err = reviewOperation(store, "/fixture", "reply", ReviewRequest{Thread: "x", Body: "hi"})
	require.ErrorContains(t, err, "pass id", "writes never guess the review")
}

func TestReviewCLIHelpAndBodyFile(t *testing.T) {
	repo := fixtureRepo(t)
	store := ReviewStore{Dir: t.TempDir()}
	var out strings.Builder
	require.NoError(t, runReviewCLI(store, []string{"--help"}, strings.NewReader(""), &out, &out))
	require.Contains(t, out.String(), "usage: aside review <open|list|")
	err := runReviewCLI(store, []string{"lsit"}, strings.NewReader(""), &out, &out)
	require.ErrorContains(t, err, `unknown review operation "lsit"`)

	r, err := openReview(store, repo, "", "", "")
	require.NoError(t, err)
	input := AnnotationInput{Key: "q", Snapshot: r.Current, Path: "main.go", Side: "new", Start: 4, End: 4, Kind: "feedback", Body: "Why the comment?"}
	r, err = store.Publish(r.ID, localUser, []AnnotationInput{input}, true)
	require.NoError(t, err)
	body := "The `false` is the `animate` argument.\n\n```go\nreturn s.scrollDown(lines, false)\n```\n"
	path := filepath.Join(t.TempDir(), "reply.md")
	require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	out.Reset()
	require.ErrorContains(t, runReviewCLI(store, []string{"reply", "--repo", repo, "--thread", r.Threads[0].ID, "--body-file", path}, strings.NewReader(""), &out, &out), "pass id")
	require.NoError(t, runReviewCLI(store, []string{"reply", "--repo", repo, "--id", r.ID, "--thread", r.Threads[0].ID, "--body-file", path}, strings.NewReader(""), &out, &out))
	require.Error(t, runReviewCLI(store, []string{"reply", "--repo", repo, "--id", r.ID, "--thread", r.Threads[0].ID, "--body", "x", "--body-file", path}, strings.NewReader(""), &out, &out))
	out.Reset()
	require.NoError(t, runReviewCLI(store, []string{"reply", "--repo", repo, "--id", r.ID, "--thread", r.Threads[0].ID, "--body-file", "-"}, strings.NewReader(body), &out, &out))
	saved, err := store.Read(r.ID)
	require.NoError(t, err)
	require.Len(t, saved.Threads[0].Messages, 3)
	for _, message := range saved.Threads[0].Messages[1:] {
		require.Equal(t, strings.TrimSpace(body), message.Body, "Markdown arrives without shell escaping")
	}
}
