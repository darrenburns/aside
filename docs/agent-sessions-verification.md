# Verifying agent sessions

These checks used the real Aside binary on macOS, Terma Browser v0.7.0, Chromium, disposable Git repositories and a separate review store per run. The plain-terminal tests set `TERM_PROGRAM=ghostty` and cleared the multiplexer environment. GitHub metadata, the clipboard and Herdr commands used local stand-ins. The terminal exercised the same PTY input and rendering path as an interactive session.

## Routing and switching

| Action | Expected and observed |
| --- | --- |
| Show #41, #42 and #43 before starting a UI, then run `aside` from the checkout | The CLI reported `pending`. The UI opened #41 with the stack in review order. Clicking the title, `N` and `P` navigated the same set. |
| Start with two waiting Claude conversation IDs | The [chooser](../snapshot-output/evidence/sessions/multiple.png) listed both stacks. Typing part of the PR title and pressing Enter opened the chosen session. A second launch picked up the remaining one. |
| Send #57 and #58 from a different conversation while reading #42 | #42 stayed on screen. Clicking the session name opened the [session picker](../snapshot-output/evidence/sessions/agents.png). Double-clicking the other stack opened #57. Returning via `Ctrl+T` restored #42. |
| Race two agent processes for one free UI and open a second UI in the same repo | One request switched, the other waited for a pane. Each subsequent show found its own instance. Requests for a missing name or a pane belonging to the other session returned `unavailable` and left both panes intact. |
| Drag across several diff lines and request another PR with `--force` | The [selection remained active](../snapshot-output/evidence/sessions/select-queue.png) and the incoming PR queued. |

## Feedback

I opened a line comment on #42, left the editor through `Ctrl+T`, searched for the other session, then switched back. I continued typing without clicking the editor. The [draft kept focus](../snapshot-output/evidence/sessions/queued.png) as the agent sent #43. After `Ctrl+S`, a CLI read excluded the draft and both waiters remained blocked.

I pressed `f` with two session waits covering #42. The [submission](../snapshot-output/evidence/sessions/sent.png) returned one thread and #42’s review ID to the selected agent. The second process kept waiting. After restarting with `--session catalog`, I reopened #42, checked the saved thread, scrolled with the mouse and opened the [69-column switcher](../snapshot-output/evidence/sessions/narrow.png).

## Integration checks

- A stdio MCP process inherited an older session ID. The explicit ID on `aside_open` won. A second capture failed on one PR and left the saved session byte-for-byte unchanged. A timed wait returned `timed_out` and a request outside the server’s bound checkout was rejected.
- During a three-PR CLI wait, a Git command trace stayed unchanged for two seconds after registration. Timeout returned exit status 2 and removed all three waiter registrations.
- The Herdr adapter reused an existing terminal in the caller’s tab, requested a right split with the complete set in another tab and restored focus to that caller. A plain-terminal agent with access to the same store left the Herdr pane alone. Submission invoked `hc send` once with the original agent terminal, review ID and revision.
- An independent agent followed the bundled skill against the CLI. It sent the three PRs together, recognized the pending result and started one bounded session wait.

## Automated checks

All 606 top-level tests passed both normally and under the Go race detector. The suite includes terminal snapshots. No existing golden files changed. After fixing keyboard focus on return to a draft, I repeated the full normal suite, the relevant race tests and the PTY scenarios with a race-enabled binary.

`go vet ./...` and the skill validator passed. I also cross-compiled the CLI for Linux arm64 and Windows amd64. Those builds were compile checks only.

The tests exercised the terminal protocol and adapter commands. They do not cover native Ghostty key mappings, a live Herdr installation, live GitHub data or the notification UI of a running Claude Code client.
