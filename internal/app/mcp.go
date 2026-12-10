package app

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpScope decides which checkout each call acts on. A server started with
// --repo is bound to that repository's worktree family; one started without it
// serves any checkout an agent names, so a single registration covers every
// project and worktree.
type mcpScope struct {
	repo  string // Default checkout root; empty when started outside a repository.
	bound bool
}

func (s mcpScope) resolve(dir string) (string, error) {
	if dir == "" {
		if s.repo == "" {
			return "", errors.New("pass repo: the absolute path of your working directory")
		}
		return s.repo, nil
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("repo must be an absolute path")
	}
	root, err := repoRoot(dir)
	if err != nil {
		return "", err
	}
	if s.bound && root != s.repo {
		family, err := gitCommonDir(root)
		bound, boundErr := gitCommonDir(s.repo)
		if err != nil || boundErr != nil || family != bound {
			return "", errors.New("repo is outside the repository this Aside server is bound to")
		}
	}
	return root, nil
}

func newMCPServer(store ReviewStore, scope mcpScope) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "aside", Version: "0.1.0"}, nil)
	operations := map[string]string{
		"open":     "Open a local review. With no base or PR it captures your checkout's work: working changes in a main checkout, or everything since the default branch in a linked worktree (the same review Aside shows for that worktree). Captures an immutable diff snapshot; does not change the checkout. Pass show: true to pull the review up in Aside's UI (reuses a paired pane or spawns one to the right).",
		"list":     "List this checkout's saved reviews, newest first, with how many submitted threads await an agent (feedback).",
		"read":     "Read a review's inline threads and the diff of one snapshot (current unless snapshot is given); other snapshots list only their identity. File diffs too large to send are named under omitted: read those files directly. Use exact snapshot ID, path, old/new side, and line numbers from this data when publishing. Without id, reads this checkout's review with the newest pending feedback.",
		"publish":  "Publish 1–100 findings or explanations atomically. Each annotation needs a stable key for safe retries, an exact snapshot and path, and an anchor: side (\"old\" or \"new\") with start/end for one side, old and new ranges ({start,end}) in one hunk to anchor a change across both sides, or side \"file\" (with no line coordinates) for a whole-file comment. Pass walkthrough ({key, title, summary}) to present the annotations as an ordered reading guide in the exact array order given (with optional short title per annotation); walkthroughs may include explanations, findings, and whole-file stops. Keep walkthroughs concise, high-level, and ordered by data/control flow — explain why and how pieces fit together rather than commenting on every hunk or restating obvious code. Only writes local review data.",
		"feedback": "Read submitted user feedback and agent threads since a revision cursor. Drafts are excluded. Without id, reads this checkout's review with the newest pending feedback; the result names the review ID.",
		"wait":     "Block until the Aside user submits, replies to, or reopens feedback after the since revision, then return those threads. Without id, waits on this checkout's review with the newest pending feedback. Your own replies and status changes never end a wait. timeout is in seconds (default 300, maximum 3600); on timeout the result has timed_out true and you may wait again.",
		"reply":    "Reply to a review thread; preserve its original code anchor.",
		"status":   "Mark a thread open or addressed. Reserve resolved for the user after verification.",
	}
	for operation, description := range operations {
		mcp.AddTool(server, &mcp.Tool{Name: "aside_" + operation, Description: description}, func(ctx context.Context, request *mcp.CallToolRequest, input ReviewRequest) (*mcp.CallToolResult, any, error) {
			if operation == "status" && input.Status == "resolved" {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Agents may mark addressed; users resolve threads in Aside."}}}, nil, nil
			}
			repo, err := scope.resolve(input.Repo)
			if err != nil {
				// Allow repo-less PR URLs when the server is unbound and no repo was named.
				if !scope.bound && input.Repo == "" && operation == "open" && isPRURL(input.PR) {
					repo, err = "", nil
				}
			}
			if err != nil {
				return nil, nil, err
			}
			var result any
			if operation == "wait" {
				result, err = mcpWait(ctx, store, repo, input)
			} else {
				result, err = reviewOperation(store, repo, operation, input)
			}
			if err != nil {
				return nil, nil, err
			}
			data, err := json.Marshal(result)
			if err != nil {
				return nil, nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
		})
	}
	return server
}

// mcpWait bounds a blocking tool call; a timeout is a normal result so the
// agent can decide whether to keep waiting.
func mcpWait(ctx context.Context, store ReviewStore, repo string, input ReviewRequest) (FeedbackResult, error) {
	id, err := resolveReviewID(store, repo, input.ID)
	if err != nil {
		return FeedbackResult{}, err
	}
	input.ID = id
	timeout := 300 * time.Second
	if input.Timeout > 0 {
		timeout = time.Duration(min(input.Timeout, 3600)) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := waitForFeedback(ctx, store, repo, input.ID, input.Since, 250*time.Millisecond)
	if errors.Is(err, context.DeadlineExceeded) {
		r, readErr := store.Read(input.ID)
		if readErr != nil {
			return FeedbackResult{}, readErr
		}
		return FeedbackResult{ID: r.ID, Revision: r.Revision, Threads: []ReviewThread{}, TimedOut: true}, nil
	}
	return result, err
}
func serveMCP(ctx context.Context, store ReviewStore, scope mcpScope) error {
	return newMCPServer(store, scope).Run(ctx, &mcp.StdioTransport{})
}
