# Aside bug review

11 December 2026 · Local working tree based on `4f44775` · Go 1.25.5 · macOS arm64

**Follow-up.** All 13 reproductions below now pass. The [fix report](critical-bug-fixes.html) includes paired recordings, test output and verification limits. The findings below describe the starting build.

**Fix selection and submission first.** Aside saved a comment on line 20 after the reviewer selected line 30. In separate tests it submitted an older draft and an unfinished reply. The local store retained the incorrect line and the unintended text, so an agent could act on either mistake. Switching back to a review after changing layouts also crashed the UI.

I reproduced 13 failures. The first five affect everyday review actions. The other eight need a particular repository, setting, thread state, or sequence of updates. Priority reflects the consequence and how easily the mistake could go unnoticed. I did not measure frequency in real projects.

**Until these are fixed**, recheck the line number after a live update. Save an active edit before submitting from any card, and switch back to the original layout before returning to a cached review.

## Five fixes to prioritize

### 1. An incoming comment moves the selected source line

**Reproduce.** Open a 40-line file with edits at lines 3 and 30 in unified view. Focus the code near line 3, then press `j j Enter j` to select new line 30. Have another client comment on folded line 18 of the same snapshot. Without moving the cursor, press `c`, type “Please revisit line 30” and save.

**Observed.** The added context moved the highlight to line 20. Reading back the review confirmed the draft had `start=20`, `end=20` and quote `line 20`. The snapshot ID had not changed.

| Before the update | After the update | Saved draft |
| --- | --- | --- |
| [![The footer says NEW L30](../snapshot-output/evidence/critical-bugs/line-30.png)](../snapshot-output/evidence/critical-bugs/line-30.png) | [![The footer now says NEW L20](../snapshot-output/evidence/critical-bugs/line-20.png)](../snapshot-output/evidence/critical-bugs/line-20.png) | [![The L20 card says Please revisit line 30](../snapshot-output/evidence/critical-bugs/saved-comment.png)](../snapshot-output/evidence/critical-bugs/saved-comment.png) |

**Fix.** [receiveReview](../internal/app/app.go#L2032) lets whole-line selections through. [applyCursor](../internal/app/diff_cursor.go#L217) reapplies the same rendered row numbers after [keptLines](../internal/app/context_view.go#L145) reveals extra rows. Preserve the source side and line numbers of both endpoints across the rebuild. Defer the update if they cannot be restored exactly. Check with `TestCriticalSelection`.

### 2. Returning to a review after switching layouts crashes Aside

**Reproduce.** In a wide window, save a pending inline comment in unified review A. Use `Ctrl+T` to switch to review B, open a file with `n`, then press `v` for split view. Switch back to A.

**Observed.** At 145 × 48 cells the final Enter triggered a nil pointer panic in [sectionEndsAt](../internal/app/review_anchors.go#L356), called by [buildReviewContent](../internal/app/review_widgets.go#L194). A saved draft was enough to trigger it on the first frame. The test did not show a loss of saved drafts.

**Fix.** [toggleLayout](../internal/app/app_browsing.go#L35) changes the global mode and rebuilds only B. [show](../internal/app/worktrees.go#L830) restores A's cached unified sections, which have no split rows. Rebuild sections on activation whenever their layout differs from the effective layout, including the narrow-window fallback. Check with `TestCriticalLayoutSwitch`.

### 3. Another card can submit the old version of a draft being edited

**Reproduce.** Save two pending comments in one file. Edit A and replace its entire text. While A's editor is still open, click **Submit review** on B.

**Observed.** The review store and copied feedback contained A's original text. A's replacement stayed on screen, but saving it now failed because the original had already been submitted. No second window was needed.

**Fix.** The [button on B](../internal/app/review_widgets.go#L1099) calls [exportFeedback](../internal/app/app.go#L1414) directly. Guard submission centrally while an editor is active and disable that button, or successfully save the active edit before submitting. Check with `TestCriticalActiveEdit`.

### 4. An unfinished reply can be submitted alongside its correction

**Reproduce.** Reply to a submitted thread, type a partial message, then click a different file. Return to the thread, press `e`, type a corrected reply and press `Ctrl+Enter`.

**Observed.** Navigation saved the partial reply privately. The next editor opened empty. The explicit submission then released both “Half-written, do not send” and “Corrected text” to agent feedback. The partial reply stayed private until that submission.

**Fix.** [stashComposer](../internal/app/app.go#L1332) saves the reply, but [replyOrEdit](../internal/app/app.go#L1588) and [draftIndex](../internal/app/review.go#L1149) decide editability at thread level. Let the user resume, replace or discard a pending reply independently of the submitted conversation. Check with `TestCriticalPendingReply`.

### 5. Submitting a reply marks an unseen round as reviewed

**Reproduce.** Begin a reply while viewing round 1. Capture round 2 in another client while the editor is open. Submit with `Ctrl+Enter`, then capture round 3 and compare with `s`.

**Observed.** The editor still showed round 1 at submission. Aside recorded round 2 as reviewed and showed no update banner. The next comparison started at round 2, skipping changes between rounds 1 and 2 that the reviewer had never seen.

**Fix.** [commitComposer](../internal/app/app.go#L1322) applies the latest store result, then [exportFeedback](../internal/app/app.go#L1428) saves its current snapshot as the [comparison baseline](../internal/app/context_actions.go#L122). Keep the snapshot the reviewer actually saw and process intervening updates before advancing any read markers. Check with `TestCriticalDeferredRound`.

## Eight other confirmed failures

Each test name below starts with `TestCritical`. The tables show the suffix.

### Snapshot and repository identity

| Test | Trigger and observed result | Where to fix it |
| --- | --- | --- |
| `OverlappingCapture` | Pause capture A after Git reads “version one”. Change the file to “version two”, complete capture B, then release A. Both succeed. The current diff reverts to “version one” even though the file still says “version two”. | [Capture](../internal/app/git.go#L401) runs before the [locked write](../internal/app/review.go#L419). Serialize captures per review or detect a superseded capture and retry it. |
| `GitSettings` | In a four-line file with blank line 2, change line 3 from `old` to `new`. Publishing on new line 3 quotes `old` with `diff.mnemonicPrefix=true` or line 4's `last` with `diff.suppressBlankEmpty=true`. | Pin Git's source and destination prefixes and blank context formatting in [worktree](../internal/app/git.go#L113), [range](../internal/app/git.go#L300) and [local PR](../internal/app/pr.go#L430) diffs. Check hunk counts in the [parser](../internal/app/parser.go#L180). |
| `PRBase` | Advance main independently of the PR. Both compared commits say `Hello`, but an old-side comment on an unchanged line quotes `main only`. Aside also accepts a whole-file comment on a file present only at the tip of main. | [PR capture](../internal/app/pr.go#L428) diffs from the merge base but records the base tip. Persist the actual comparison base for [old text](../internal/app/snapshot_contents.go#L503) and [file existence](../internal/app/snapshot_contents.go#L425). |
| `PRNumber` | In a checkout with fork and upstream remotes, cache upstream #42, then fork #42. A numeric lookup should select upstream in this fixture. The UI picks the newer fork entry and refreshes the fork URL again. | [findCachedPR](../internal/app/pr.go#L310) matches by number alone. Resolve the target repository first, or skip cache reuse when the identity is uncertain. [Refresh](../internal/app/app.go#L1799) must follow the requested PR. |
| `Rename` | Rename `helper.txt` to `new.txt` without changing its contents. Comparing rounds shows only an addition. Aside accepts a new-side comment on the removed name and quotes the previous commit's `beta`. | Track both names in [comparison](../internal/app/compare.go#L36) and check retired paths before [falling back to the base tree](../internal/app/snapshot_contents.go#L491). |

### Feedback delivery

| Test | Trigger and observed result | Where to fix it |
| --- | --- | --- |
| `ResolvedReply` | Select an agent finding, resolve with `x`, reply with `e` and submit. Aside reports success and stores a submitted reply. The thread stays resolved, so the clipboard, feedback and wait results all omit it. | [Submission](../internal/app/review.go#L1092) should reopen the thread when the user submits a follow-up, or [the editor](../internal/app/app.go#L1613) should require reopening first. |
| `AgentResolution` | Run `aside review status` as the default agent with `--status resolved` on a submitted user thread. It succeeds and the thread disappears from feedback. MCP rejects that same request. | Enforce the [user-only resolution rule](../internal/app/mcp.go#L60) at the [shared agent operation](../internal/app/run.go#L354) and update CLI help. Keep resolution available in the UI. |
| `WaitCursor` | Start a one-second MCP wait at revision 2 and submit revision 3 about 850 ms later. The timeout returns zero threads and revision 3. Retrying from 3 skips that submission. | The [timeout handler](../internal/app/mcp.go#L106) reads a newer revision after the [last poll](../internal/app/wait.go#L147). Check that read for feedback or retain the last fully examined cursor. |

## Verification and rerun

The working tree changed during the review. I ran the full suites on a copy taken at 20:47 UTC and repeated the 13 focused tests on a fresh copy at 20:48 UTC. All 13 failures were still present. Line references use the later copy. The app's existing source, test files and goldens were left untouched. Git operations ran against disposable repositories with isolated review stores. The PR probes used local Git objects and a simulated `gh` response. Clipboard checks captured text in memory.

- The build and `go vet ./...` passed.
- Both `go test -count=1 ./...` and `go test -race -count=1 ./...` passed 450 of 453 top-level tests, including all 50 `TestSnapshotAside` tests. The same three tests in [control_test.go](../internal/app/control_test.go) could not start a Unix socket server. The race detector reported no data races.
- The later copy included three more tests. With only the three socket tests excluded, all 453 remaining top-level tests passed.
- The environment denied Unix socket creation and the browser launcher's loopback bind. The UI evidence comes from Terma Pilot driving the widgets and rendering the terminal buffer. Live browser input, terminal pairing and live GitHub responses remain unverified.

The [13 focused tests](../snapshot-output/evidence/critical-bugs/_critical_bugs_test.go) each reproduced their failure on three consecutive runs. They assert the desired behavior, so the command below fails on the reviewed code. The [Go overlay](../snapshot-output/evidence/critical-bugs/overlay.json) keeps them out of normal test discovery. Run from the repository root on a POSIX system.

```sh
GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null \
  go test -count=1 -overlay snapshot-output/evidence/critical-bugs/overlay.json \
  -run '^TestCritical' -v ./internal/app
```

The overlapping capture test deliberately pauses one Git process. The timeout test depends on scheduling. To isolate one case, use its full name in the run filter, for example `-run '^TestCriticalSelection$'`.
