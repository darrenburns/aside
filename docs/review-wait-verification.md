# `aside review wait` verification

Verified 28 September 2026 on `stack/2-review-wait` (stacked on `stack/1-draft-editing`).

`aside review wait --id REVIEW_ID [--since REVISION] [--timeout 30m] [--format json|markdown]` blocks until the Aside user hands work back to agents, then prints those threads and exits 0. It exits 2 on timeout, 130 when interrupted, and 1 for errors. MCP clients get the same behaviour through `aside_wait`, bounded by a `timeout` in seconds and returning `timed_out: true` instead of failing.

## Product decisions

- **What wakes a waiter:** a submitted, unresolved thread changed after `--since` whose latest change was made in the Aside UI — a newly submitted comment, a reply, or reopening a thread. Every thread now records `updated_by`; the agent’s own replies and `addressed` changes never end its wait, which removes the self-wake race a revision cursor alone would have. Drafts and resolved threads never wake it.
- **Default cursor:** without `--since`, the wait returns immediately when submitted feedback is still unanswered, so an agent never sleeps on work already waiting for it. Once the agent replies, the thread stops counting.
- **Timeout:** 30 minutes by default so abandoned background processes end on their own; `--timeout 0` waits indefinitely. MCP defaults to 300 seconds and caps at 3600, because a blocking tool call holds up the agent’s turn.
- **Mechanism:** polling every 250 ms, re-reading only when the review file’s identity, size or modification time changes. Writers replace the file atomically, so a waiter never sees partial data. No daemon or file watcher is required.
- **Older reviews** without `updated_by` fall back to the latest message author.
- The skill tells Claude Code to run the command as a background task, which re-invokes the agent when it exits.

## Automated results

| Check | Result |
| --- | --- |
| `go test -json ./...` | 256 passing test cases, 0 failures ([log](../snapshot-output/evidence/wait/tests.jsonl)) |
| `go test -race ./...` | Passed |
| `go vet ./...`, `git diff --check` | Passed |

New tests cover waking on a user reply but not on agent replies or status changes, ignoring drafts, draft edits and resolved threads, waking when a thread is reopened, immediate return for unanswered feedback, errors (malformed and unknown IDs, other repositories, negative cursors, a review deleted mid-wait), legacy threads without `updated_by`, `updated_by` recorded by every writer, the CLI’s exit codes and formats, and the MCP tool’s timeout and wake paths.

## Browser checks

Aside and a separate agent terminal both ran through `terma-browser` in headless Chrome. Full step log: [browser-steps.json](../snapshot-output/evidence/wait/browser-steps.json).

| Action | Observed result |
| --- | --- |
| Agent publishes a finding and runs `wait --since R --format markdown` | Terminal stays silent |
| Reply to the finding in Aside, Ctrl+S | Wait exits 0 about 0.6 s later, printing the reply and new revision |
| Agent starts `wait --since R`, then replies and marks addressed via CLI | Still waiting |
| `wait` with no cursor after the agent has answered everything | Times out, exit 2 |
| Resolve the thread in Aside; write and save a draft | Still waiting |
| Press `f` to submit the draft | Exit 0 about 0.4 s later; JSON contains only the new thread |
| `wait` again without `--since` | Returns at once with the unanswered thread |
| `wait --since <new revision> --timeout 2s` | Exit 2 with “no new feedback within 2s” |
| Unknown ID, malformed ID, `--since -1`, `--timeout soon`, another repository | Exit 1 with a specific message each |
| Ctrl+C while waiting | “interrupted while waiting for feedback”, exit 130 |

![Agent terminal before the user responds](../snapshot-output/evidence/wait/01-agent-waiting.jpg)

![The agent is woken by the reply](../snapshot-output/evidence/wait/03-agent-woken.jpg)

![Timeouts, errors and interrupt](../snapshot-output/evidence/wait/07-errors-and-interrupt.jpg)

## Limits

The waiter polls rather than using file notifications, so wake-up latency is up to ~250 ms plus process start-up. A live Claude Code background task was not exercised here; the command’s exit behaviour is what Claude Code relies on. The UI author is always `you`; an agent that publishes as `you` would wake its own waits.
