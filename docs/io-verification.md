# Verifying background I/O in Aside

Tested on macOS with Terma Browser v0.7.0, Chromium, separate Aside processes, disposable repositories and isolated review stores. The baseline was [the polling fix](https://github.com/darrenburns/aside/commit/9c6ed82fa1f8ec9523dbd275f29e99d6b6ed99c3). I disabled automatic working-tree status checks for the browser tests so the command trace would show any extra work triggered by browsing. GitHub, the clipboard and terminal pairing used local stand-ins.

## Large checkout

With 20,001 tracked paths, 200 new paths and 200 ignored paths, I pressed `a`, scrolled with the mouse and opened the review switcher while a Git wrapper delayed `ls-files` for 3.4 seconds. The switcher opened in 49 ms and 98 ms in two trials. Rows 11–34 stayed in view when the list arrived. Closing and reopening the list left the trace at one `git ls-files --cached --others --exclude-standard --sparse -z` and zero `git status` calls. Explicit local capture still needs status.

[While the list was loading](../snapshot-output/evidence/io/listing.png) · [After 20,201 paths appeared](../snapshot-output/evidence/io/listed.png)

## Input latency

The timer started at Ctrl+T and stopped when the switcher appeared in the terminal text. These are individual observations with injected delays. They measure when the reviewer can interact again. Git, disk and helper operations can still take seconds to finish.

| Operation in progress | Test condition | Baseline | Updated |
| --- | --- | ---: | ---: |
| Switch cached PRs | 1.25 s per common-directory lookup | 1,273 ms | 39 ms |
| Revisit a read PR | Another process holds the UI state lock | 976 ms | 99 ms |
| List files | 1.25 s per list or status call | 2,680 ms | 53 ms |
| Count changes in a new round | 1.25 s for the changed-path query | 1,319 ms | 87 ms |
| Read an unchanged file | Local partial-clone upload delayed 1.35 s | 1,444 ms | 25 ms |
| Save a draft | Review writer lock held for 1.1 s | 1,074 ms | 29 ms |
| Submit feedback | Clipboard helper delayed 1.2 s | 1,254 ms | 86 ms |

With the common-directory lookup delayed for 2.4 seconds, the baseline reported a busy UI after 2,003 ms and then switched anyway. The updated control socket confirmed the switch to PR #42 in 25 ms. Repeated N/P switches kept the same UI state file on disk.

## Work avoided

| Fixture | Baseline | Updated |
| --- | ---: | ---: |
| List from an unrelated checkout with 75 stored PRs from another repo | 150 Git family lookups | 2 |
| Check the 75 tracking refs on startup | 75 Git processes | 1 |
| Check those refs over 66 seconds, including startup | 154 Git processes | 6 |
| Five panes, three overdue PRs each, disconnected host for 33 seconds | 30 status attempts | 5 |

With a healthy simulated host, five panes sharing an account made five identity checks and three `gh pr view` calls in 33 seconds. A different viewer and an environment token each forced independent reads in the Go tests. Reconnecting and pressing Ctrl+R captured a new revision during automatic backoff. These counts describe CLI invocations. Actual API usage and speeds in a work monorepo will vary.

## Interaction and persistence

| Exercise | Expected and observed result |
| --- | --- |
| Send #41, #43, #42 and #41 to a running pane. Fail #43, then retry | The first attempt saved #41 locally and kept the original two-PR set. Retrying made three status reads. N and P navigated #41, [#43 in the middle](../snapshot-output/evidence/io/stack.png) and #42 in the requested order. |
| Click a line, type a comment while the file list loads and restart | [The editor kept focus](../snapshot-output/evidence/io/typed.png). The draft survived restart and stayed out of agent reads. |
| Hold a writer lock, save twice, switch to #42, release the lock and return | [The editor showed Saving…](../snapshot-output/evidence/io/saving.png). [Exactly one private draft remained on #41](../snapshot-output/evidence/io/saved.png). A second test quit while a save was pending and verified the saved text on disk. |
| Submit and change PRs before the helper returns | Only the original review contained the submitted feedback. Its confirmation never appeared on the other PR. |
| Open an untouched file in a blobless clone, press C and type through the fetch | [The editor opened while loading](../snapshot-output/evidence/io/fetch.png) and [accepted more text after the fetch](../snapshot-output/evidence/io/fetched.png). Missing Git objects fell from eight to seven. The draft had a file anchor. |
| Follow an older comment on a file now absent from the diff | [The comment followed the code to line 4](../snapshot-output/evidence/io/moved.png) and kept its original line 3 anchor. |
| Navigate rapidly, switch PRs during a delayed file list and toggle it off | Only the first and final selected files required reads. Late results stayed with the right PR. A later toggle [reused the list at 80 × 22](../snapshot-output/evidence/io/narrow.png). Failed list and file reads succeeded on retry. |
| Dismiss a banner, receive two quick updates, then refresh and cancel a comparison | The dismissed banner stayed closed. [The count reached the latest round](../snapshot-output/evidence/io/round.png). [The comparison refreshed](../snapshot-output/evidence/io/compared.png) and a cancelled request stayed cancelled. |
| Delay startup listing, binary inspection and host lookup | Ctrl+T worked during each delay. [The binary details](../snapshot-output/evidence/io/binary.png) showed 65 B → 75 B and the first difference at byte 1. Cancelling the pairing menu prevented a late overlay. [Retrying](../snapshot-output/evidence/io/pairing.png) saved the selected binding. |

## Automated checks

All 596 top-level Go tests passed, including a full run with the race detector. The suite covers snapshots, repository scoping, cache invalidation, status sharing, ordered set capture, partial failure and shutdown. No golden files changed. The focused concurrency tests passed 25 consecutive runs with the race detector. The browser checks also exercised a race-instrumented binary. `go vet ./...` and cross-builds for Linux arm64 and Windows amd64 passed.

One early headless test exposed a race because Terma runs dispatch callbacks inline outside a live event loop. The test harness now queues completions for the test thread and controls when each is delivered. The real app uses Terma's dispatcher.

The existing per-step Git timeout test also failed once under load and passed eight isolated repeats. Its shim now records both delayed commands. Each waits 600 ms with a one-second budget, so a single shared deadline would still fail. Production timeouts are unchanged.
