# Background Git checks in large repositories

Five panes displaying the same PR used to launch 45 `git status` commands across three known checkouts in about 27 seconds. They launched **zero** with this change. A local review still ran one `git status` to capture the initial diff.

## Git command counts

| Open panes | Known checkouts | Status before | Status after | All Git commands before | All Git commands after |
| --- | ---: | ---: | ---: | ---: | ---: |
| One PR | 1 | 3 | 0 | 27 | 11 |
| One PR | 3 | 9 | 0 | 65 | 25 |
| Five PR panes | 3 | 45 | 0 | 325 | 125 |
| One local diff | 1 | 5 | 1 | 37 | 17 |
| One local diff with a two-second delay per status call | 1 | 6 | 1 | 32 | 17 |

I compared `c59c92d` with the updated binary on macOS. Each Chromium tab ran a separate Aside process through Terma Browser v0.7.0. Each scenario used a fresh review store shared by its panes. The main disposable Git repository had 10,002 tracked files. Two smaller repositories supplied the extra checkouts. A local `gh` fixture supplied PR #42.

A wrapper logged each Git invocation before calling the real Git binary. Counts include startup and commands launched through approximately 27 seconds after opening the tabs. They exclude fixture setup. The delayed case includes the last command started at the end of the window. These figures measure process launches. The effect on CPU and battery life in a particular monorepo remains unmeasured.

## Slow checks across two panes

In a longer run, I opened two local panes simultaneously on the same checkout with a two-second delay on every status command. Their initial captures overlapped, so one retried to protect the newer snapshot. That accounts for the three startup calls at 0, 0 and 2 seconds.

The first shared background check started at 37 seconds, took 2.07 seconds and made both panes offer refresh. The next check started at 83 seconds, **46 seconds between starts**. A PR pane running alongside them launched zero status commands, and a separate pane with polling disabled ran just its opening capture.

## Browser checks

I checked the terminal text and screenshots during each workflow, then closed the tabs and launchers.

| Action | Expected and observed result |
| --- | --- |
| Open a local diff, press Enter, then edit the file on disk. | The first background check ran 32 seconds after the initial capture. The [refresh hint](default-stale.png) appeared and the original snapshot stayed visible. |
| Set `git-status-interval: 0` in YAML and open a 64 × 20 pane. Edit the file, wait past 30 seconds, then press Ctrl+R. | Only the opening capture ran while idle. [Manual refresh](manual-refreshed.png) ran one more status and showed the changed expression. |
| Override that YAML setting with `--git-status-interval=6s` in two panes using the same store and checkout. | After one capture per pane, a single background call made the refresh hint appear in both panes. Ctrl+R ran one additional status. |
| Open a PR, create a branch in the fixture, click the PR title, press Esc and reopen with Ctrl+T. | The [switcher](switcher.png) showed the new branch. No status command ran. |
| With `--git-status-interval=0`, click a changed line and start a comment with `c`. Publish a finding from an agent while typing, save the draft with Ctrl+S, then reopen the review. | The editor kept focus. The [draft and new finding](delivered.png) both survived the restart. The draft was absent from `aside review read`. Only the two explicit opens ran status. |

Branch and PR ref lookups can still launch Git commands. Inactive checkouts use their last known activity until opened. A slow background status check delays the next check by at least 20 times its runtime, measured from completion. A failed check keeps the previous result and waits at least a minute.

## Automated checks

The full Go suite, race detector, vet and whitespace checks passed. Focused tests covered cache contention, invalid cache recovery, cross-pane retries, explicit capture with polling disabled, configuration precedence and ref refresh. The four relevant snapshots passed unchanged. The CLI also cross-compiled for Windows and Linux on amd64. Runtime checks used macOS on arm64.

```sh
go test ./...
go test -race ./...
go vet ./...
git diff --check
go test ./internal/app -run '^TestSnapshotAside(WorktreeSwitcher|WorktreeHeaderAlerts|PRSet|ReviewOverview)$' -count=1
```
