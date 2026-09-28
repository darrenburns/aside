package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newMCPServer(store ReviewStore, repo string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "aside", Version: "0.1.0"}, nil)
	operations := map[string]string{
		"open":     "Open a local working-tree, branch, or PR review. Captures an immutable diff snapshot; does not change the checkout. Return its ID to the user to open with aside --review ID.",
		"list":     "List saved reviews for this repository.",
		"read":     "Read a review's diff snapshots and inline threads. Use exact snapshot ID, path, old/new side, and line numbers from this data when publishing.",
		"publish":  "Publish 1–100 inline findings or explanations atomically. Each annotation needs a stable key for safe retries, an exact snapshot and path, and lines: side/start/end for one side, or old and new ranges ({start,end}) in one hunk to anchor a change across both sides. Only writes local review data.",
		"feedback": "Read submitted user feedback and agent threads since a revision cursor. Drafts are excluded.",
		"wait":     "Block until the Aside user submits, replies to, or reopens feedback after the since revision, then return those threads. Your own replies and status changes never end a wait. timeout is in seconds (default 300, maximum 3600); on timeout the result has timed_out true and you may wait again.",
		"reply":    "Reply to a review thread; preserve its original code anchor.",
		"status":   "Mark a thread open or addressed. Reserve resolved for the user after verification.",
	}
	for operation, description := range operations {
		mcp.AddTool(server, &mcp.Tool{Name: "aside_" + operation, Description: description}, func(ctx context.Context, request *mcp.CallToolRequest, input ReviewRequest) (*mcp.CallToolResult, any, error) {
			if operation == "status" && input.Status == "resolved" {
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "Agents may mark addressed; users resolve threads in Aside."}}}, nil, nil
			}
			var result any
			var err error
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
func serveMCP(ctx context.Context, store ReviewStore, repo string) error {
	return newMCPServer(store, repo).Run(ctx, &mcp.StdioTransport{})
}
