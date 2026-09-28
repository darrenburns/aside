# Snapshot contents verification

Verified 28 September 2026 on `stack/3-snapshot-contents` (stacked on `stack/2-review-wait`).

Every snapshot now stores the full text of both sides of each changed file. That enables three things: expanding hidden context (`↕ Show N lines` headers and `z` for the whole file), commenting on any line of a captured file — including unchanged context and unchanged files — and comparing snapshots (`s`), which shows only what changed between review rounds.

## Product decisions

- **Storage:** text lives in a content-addressed `blobs/` directory next to the review JSON, so the review file the UI polls stays small and identical text is stored once. Blobs are verified by SHA-256 on every read; tampering is reported, not displayed.
- **Integrity over completeness:** captured text must agree line-for-line with the diff (including the unchanged runs between hunks). A file edited during capture, a binary file, a symlink, or a file over 2 MiB is marked unavailable with a reason, and that file stays diff-only.
- **Unchanged files** are read from the snapshot’s commit (HEAD at capture for working changes, the head commit for branches), which is immutable, rather than copied into every snapshot.
- **PRs** use local commits when present. Aside never fetches, so a clone without the PR commits keeps the diff-only view and says so.
- **Collapsed view is the captured diff.** Headers keep Git’s own text (including the enclosing-function context) unless expanded hunks merge. Clicking a header opens just that gap; `z` opens everything and pressing it again closes all opened gaps. A comment on a hidden line keeps two lines around it visible so its card still sits beside its code.
- **Comparison** (`s`, or Ctrl+P → Compare with an earlier snapshot…) diffs the earlier snapshot’s reviewed text against the current one with Git’s own algorithm, including files changed only by new commits. The earlier version is the old side, so its comments are drawn beside the code they were written about (labelled “earlier snapshot”). New comments attach to the current version; selecting the earlier side is refused with an explanation. A SINCE badge stays in the header while comparing.
- **Older reviews** remain valid and diff-only; `z` explains why. Pressing `r` on working changes fills in the missing text for the same snapshot.
- Agents can publish on any line of a captured file (the skill now says so), for example to point at a caller the change missed.

## Fixes found by browser testing

- Collapsing after viewing the whole file left a scroll offset past the end of the shorter document; the next comment jump was then overridden. Collapsing and entering/leaving a comparison now start at the top or the active comment.
- Terma’s command palette clips a label that shares its row with a hint (label and spacer are both flexible). The snapshot picker puts all detail in the label, and new command names are short. The clipping itself is a Terma issue.
- Raw Git errors (“git cat-file: …”) and an over-long status message were replaced with short explanations that fit the status bar.

## Automated results

| Check | Result |
| --- | --- |
| `go test -json ./...` | 271 passing test cases, 0 failures ([log](../snapshot-output/evidence/contents/tests.jsonl)) |
| `go test -race ./...` | Passed |
| `go vet ./...`, `gofmt -l`, `git diff --check` | Passed |
| New goldens | Gap headers, snapshot comparison (deterministic commit dates) — rendered and inspected |
| Updated goldens | Command palette (new section), outdated comment on a file outside the diff (readable reason) |

New tests cover capture of both sides (added, deleted, renamed via Git, binary, symlink, over 2 MiB), rejection of text that disagrees with the diff, blob tamper detection, branch and PR capture (with and without local commits), anchors in gaps, on the old side, in unchanged files, past the end of a file and on unknown files, older snapshots without text, the collapsed view matching the diff, opening individual gaps, the whole-file toggle, comments keeping context visible, unchanged files in all-files mode, snapshot history, comparison of working changes and of new commits, placement of earlier comments, refusal of old-side comments while comparing, and the snapshot picker.

## Browser checks

Aside ran through `terma-browser` in headless Chrome against disposable repositories. Every step: [browser-steps.json](../snapshot-output/evidence/contents/browser-steps.json).

| Action | Observed result |
| --- | --- |
| Open a file with two distant edits | Both sides stored; `↕ Show 23 lines`, `↕ Show 33 lines`, `↕ Show 6 lines to the end of the file` |
| Click the middle header | Only that gap opens |
| `z` | Whole file from line 1; no hidden headers |
| Comment on unchanged line 21, and on added line 28; `z`, `[` | Anchors NEW 21 / NEW 28 with exact quotes; collapsed view keeps lines 19–23 around the first card |
| Agent CLI publishes on total.go lines 6–8 (unchanged file) | Accepted; quote from the commit; file appears with full text and the card |
| Agent CLI publishes past the end of a file / on a missing file | Rejected with clear errors; nothing stored |
| `a`, open README.md | Text shown instead of “No text changes” |
| Agent edits again; `r`, `s` | Only the second round shown; SINCE badge; earlier comments beside the removed code |
| Select the earlier side, `c` / select the new line, comment | Refused with an explanation / saved on the current snapshot |
| Ctrl+P → Compare with an earlier snapshot… | Lists `snapshot <id> · <time> · 3 comments` |
| Split view, click a header | Opens in both panes |
| Review saved without text; `z`, then `r`, `z` | “snapshot predates stored text · r recaptures”; after `r` the whole file shows |
| Binary file, `z` | Explained as unavailable |
| Branch review at 72 columns | Headers wrap; clicking opens the gap |

![Collapsed view with gap headers](../snapshot-output/evidence/contents/01-collapsed.jpg)

![Comment on an unchanged line keeps its context](../snapshot-output/evidence/contents/04-comment-in-gap.jpg)

![Comparing snapshots after the agent’s next round](../snapshot-output/evidence/contents/08-compare.jpg)

![A comment on an unchanged file](../snapshot-output/evidence/contents/05-unchanged-file-comment.jpg)

## Limits

Blobs are never garbage-collected. Whole-file views of very large files are rendered in full (up to the 2 MiB capture limit). Comparison requires both snapshots’ commits to still exist when a base commit moved. Gap expansion and the whole-file choice last for the session. Seen marks, scroll memory and expansion are per session, as before.
