package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	terma "github.com/darrenburns/terma"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

// The fixture replaces old line 4 with new lines 4–5 inside a single hunk.
func bothAnnotation(r *Review, key string) AnnotationInput {
	return AnnotationInput{Key: key, Snapshot: r.Current, Path: "main.go", Old: &LineRange{4, 4}, New: &LineRange{4, 5}, Kind: "explanation", Body: "The bare greeting becomes a Unicode one with a comment."}
}

func TestTwoSidedAnchorPublishAndRead(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "agent", []AnnotationInput{bothAnnotation(r, "change")}, true)
	require.NoError(t, err)
	anchor := r.Threads[0].Anchor
	require.Equal(t, "both", anchor.Side)
	require.Zero(t, anchor.Start)
	require.Equal(t, LineRange{4, 4}, anchor.Old)
	require.Equal(t, LineRange{4, 5}, anchor.New)
	require.Equal(t, "OLD 4 → NEW 4–5", anchor.Label())
	require.Equal(t, "-    return \"Hello\"\n+    // Welcome everyone.\n+    return \"Hello, 世界\"", anchor.Quote)
	require.True(t, anchor.Covers("old", 4))
	require.True(t, anchor.Covers("new", 5))
	require.False(t, anchor.Covers("new", 6))

	reread, err := store.Read(r.ID)
	require.NoError(t, err)
	require.Equal(t, anchor, reread.Threads[0].Anchor)

	exported := feedbackMarkdown(reread, 0)
	require.Contains(t, exported, "old lines 4–4 → new lines 4–5 (the change across both sides)")
	require.Contains(t, exported, "    -    return \"Hello\"")
	require.Contains(t, exported, "    +    return \"Hello, 世界\"")

	// Retrying the same key and content is idempotent.
	again, err := store.Publish(r.ID, "agent", []AnnotationInput{bothAnnotation(r, "change")}, true)
	require.NoError(t, err)
	require.Len(t, again.Threads, 1)
}

func TestTwoSidedAnchorIncludesSurroundingContext(t *testing.T) {
	store, r := newTestReview(t)
	input := bothAnnotation(r, "with-context")
	input.Old, input.New = &LineRange{3, 5}, &LineRange{3, 6}
	r, err := store.Publish(r.ID, "agent", []AnnotationInput{input}, true)
	require.NoError(t, err)
	require.Equal(t, strings.Join([]string{
		" func greeting() string {",
		"-    return \"Hello\"",
		"+    // Welcome everyone.",
		"+    return \"Hello, 世界\"",
		" }",
	}, "\n"), r.Threads[0].Anchor.Quote)
}

func TestTwoSidedAnchorValidation(t *testing.T) {
	store, r := newTestReview(t)
	cases := map[string]AnnotationInput{
		"mixed forms":    {Side: "new", Start: 4, End: 4, Old: &LineRange{4, 4}, New: &LineRange{4, 5}},
		"outside diff":   {Old: &LineRange{40, 40}, New: &LineRange{40, 41}},
		"partly outside": {Old: &LineRange{4, 9}, New: &LineRange{4, 5}},
		"reversed range": {Old: &LineRange{5, 4}, New: &LineRange{4, 5}},
		"too long":       {Old: &LineRange{1, 600}, New: &LineRange{1, 5}},
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			input.Key, input.Snapshot, input.Path, input.Kind, input.Body = name, r.Current, "main.go", "finding", "Body"
			_, err := store.Publish(r.ID, "agent", []AnnotationInput{input}, true)
			require.Error(t, err)
		})
	}
	after, err := store.Read(r.ID)
	require.NoError(t, err)
	require.Empty(t, after.Threads, "a rejected batch writes nothing")
}

func TestOneSidedRangeInputKeepsLegacyForm(t *testing.T) {
	store, r := newTestReview(t)
	input := AnnotationInput{Key: "old-only", Snapshot: r.Current, Path: "main.go", Old: &LineRange{4, 4}, Kind: "finding", Body: "The old greeting had no comma."}
	r, err := store.Publish(r.ID, "agent", []AnnotationInput{input}, true)
	require.NoError(t, err)
	anchor := r.Threads[0].Anchor
	require.Equal(t, "old", anchor.Side)
	require.Equal(t, 4, anchor.Start)
	require.Equal(t, 4, anchor.End)

	// One-sided anchors serialise exactly as before, so earlier builds can read them.
	data, err := os.ReadFile(filepath.Join(store.Dir, r.ID+".json"))
	require.NoError(t, err)
	var raw struct {
		Threads []struct {
			Anchor map[string]any `json:"anchor"`
		} `json:"threads"`
	}
	require.NoError(t, json.Unmarshal(data, &raw))
	require.NotContains(t, raw.Threads[0].Anchor, "old")
	require.NotContains(t, raw.Threads[0].Anchor, "new")
	require.Equal(t, "old", raw.Threads[0].Anchor["side"])
}

func TestReadRejectsMalformedTwoSidedAnchor(t *testing.T) {
	store, r := newTestReview(t)
	r, err := store.Publish(r.ID, "agent", []AnnotationInput{bothAnnotation(r, "change")}, true)
	require.NoError(t, err)
	path := filepath.Join(store.Dir, r.ID+".json")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	doc["threads"].([]any)[0].(map[string]any)["anchor"].(map[string]any)["start"] = 4
	data, err = json.Marshal(doc)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = store.Read(r.ID)
	require.ErrorContains(t, err, "invalid review thread data")
}

func TestMCPPublishesTwoSidedAnchor(t *testing.T) {
	store, r := newTestReview(t)
	ctx := context.Background()
	server := newMCPServer(store, mcpScope{repo: r.Repo, bound: true})
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	s, c := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, s, nil)
	require.NoError(t, err)
	defer ss.Close()
	cs, err := client.Connect(ctx, c, nil)
	require.NoError(t, err)
	defer cs.Close()
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "aside_publish", Arguments: map[string]any{
		"id": r.ID, "author": "test-agent",
		"annotations": []map[string]any{{
			"key": "explain-change", "snapshot": r.Current, "path": "main.go",
			"old": map[string]int{"start": 4, "end": 4}, "new": map[string]int{"start": 4, "end": 5},
			"kind": "explanation", "body": "Explains the whole replacement.",
		}},
	}})
	require.NoError(t, err)
	require.False(t, result.IsError, result.Content)
	r, err = store.Read(r.ID)
	require.NoError(t, err)
	require.Equal(t, "both", r.Threads[0].Anchor.Side)
	require.Equal(t, LineRange{4, 5}, r.Threads[0].Anchor.New)
}

func TestSnapshotAsideTwoSidedExplanation(tt *testing.T) {
	for _, mode := range []DiffLayoutMode{DiffLayoutUnified, DiffLayoutSideBySide} {
		name := map[DiffLayoutMode]string{DiffLayoutUnified: "Unified", DiffLayoutSideBySide: "Split"}[mode]
		tt.Run(name, func(tt *testing.T) {
			terma.SetTheme(terma.ThemeNameObsidianTide)
			tt.Cleanup(func() { terma.RequestFocus("") })
			a := appFixture(tt)
			r, err := a.store.Publish(a.review.ID, "agent", []AnnotationInput{bothAnnotation(a.review, "change")}, true)
			require.NoError(tt, err)
			a.apply(r)
			a.mode.Set(mode)
			a.renderActive(false)
			a.focusComment(r.Threads[0].ID)
			terma.RequestFocus(viewerScrollID)
			terma.AssertSnapshot(tt, a, 110, 26, "An explanation anchored to the whole change: removed line 4 and added lines 4–5")
		})
	}
}
