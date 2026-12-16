# Review sets and GitHub status

Tested with the real Aside process using Terma’s v0.7.0 browser launcher and headless Chromium. The fixture used a disposable Git repository, a separate ASIDE_DATA_DIR and a scripted gh executable. The browser checks used keyboard and pointer input, terminal row text and screenshots.

| Exercise | Expected | Observed |
| --- | --- | --- |
| [Click the PR title while discovery is delayed](early.png) | Saved PRs are usable before Git finishes scanning. | With an eight-second delay on Git worktree listing, the first click showed #175 and #181 while the local checkout was still absent. |
| [Load four PRs with repeated --pr and --show](switcher.png) | One ordered group appears over other saved PRs. | The existing pane showed #181 through #184 once each in review order. Merged #181 stayed first. #175 remained in Recent PRs. |
| [Click a state, a member and the arrows](overview.png) | Open the overview, inspect GitHub metadata and navigate the set. | The overview rendered Markdown, approval, checks, labels, branches and merge state. Clicking the #183 row selected it. The previous arrow returned to #182. |
| [Return to a composition](return.png) | Switching preserves scrolling, selected lines, text and keyboard focus. | Scrolled, extended a selection with Shift+Down and started a comment. Switched away and back with arrows, then Ctrl+T and search. The editor stayed on lines 17–18 with line 11 at the top. Continued typing without clicking, then saved with Ctrl+S. |
| [Send another PR](queued.png) | Preserve the current review and append the new PR. | #182 stayed selected at 2/5. Searching for 185 selected 5/5. N wrapped to #181. |
| [Review a failure at 52 columns](narrow.png) | Keep the PR number, dropdown, failed count and set position readable. | The title shortened and all four remained visible. Clicking the title opened the picker. |
| [Simulate a push and CI failure](live.png) | A status refresh leaves the captured diff and editor alone. | In a separate restarted session a saved draft was still present. While composing a new comment, the active check indicator changed from nine passing to one failing and showed “newer”. Typing continued at the cursor. |
| [Recapture manually](refreshed.png) | Only an explicit diff refresh should advance the snapshot during this status check. | After cancelling the second composition, Ctrl+R captured round 2, removed “newer” and kept the prior draft on its original snapshot. |

A separate browser run started Aside with three repeated `--pr` flags. Sending a reordered set with `aside show` kept the current open PR in place, removed the duplicate and updated the previous and next destinations. Refreshing one member preserved the order. Selecting #175 from global history and pressing P returned to the end of the set.

`go test ./...`, `go test -race ./...`, `go vet ./...` and `git diff --check` passed. The automated tests exercise the MCP transport, CLI, pane routing with fake terminal hosts, draft focus, selection preservation, check aggregation, missing permissions and legacy gh compatibility. The new snapshot was rendered and visually inspected. All temporary browser tabs and launchers were closed.

The test does not measure a production monorepo, a live GitHub token or a real multi-agent terminal host. A full page of 100 check results is treated as potentially partial. Review sets live in the pane session. The local store retains individual reviews and saved drafts.
