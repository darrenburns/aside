---
title: Opening Reviews
description: Open local changes, worktrees, branches, GitHub pull requests, and stacked PR sets—or let your agent open them beside you.
section: Using Aside
order: 3
---

# Opening Reviews

Open local changes, a branch range, or a GitHub pull request. Aside captures a snapshot of the diff and keeps all human and agent threads attached to that review on disk.

## Local changes and worktrees

Run `aside` in a repository with no flags:

```sh
aside
```

- **Main checkout**: Shows uncommitted work against `HEAD`—staged changes, unstaged edits, and untracked files.
- **Linked worktree**: Shows everything the branch changed since the default branch, including committed work, uncommitted edits, and untracked files.
- **Unread agent replies first**: By default (`open-unread: true`), running plain `aside` opens the review with the newest unread agent activity first. Pass `--open-unread=false` (or set `open-unread: false` in [configuration](./configuration.md)) to always open the current directory.
- **Another path**: Pass `--repo /path/to/project` to open a repository without `cd`ing into it.
- **Outside a repository**: Running `aside` outside a Git checkout opens the review switcher (`Ctrl+T`) so you can pick from saved PRs and local repositories.

## Branch diffs

Compare a branch or commit against the merge-base of another ref:

```sh
aside --base main --head feature
```

`--head` defaults to `HEAD`, so `aside --base main` shows everything on your current branch since it diverged from `main`.

## GitHub pull requests

Open any pull request by number (inside that repository) or by URL (from anywhere) through an authenticated `gh` CLI:

```sh
aside --pr 123
aside --pr https://github.com/owner/repo/pull/123
```

Aside reads PR metadata and diffs via `gh` without fetching or checking out the branch locally. Because PR reviews are keyed by URL, every checkout and worktree of that project shares the same inline threads. Cached PRs open immediately while Aside checks for updates in the background.

Do not combine `--pr` with `--review`, `--base`, or a custom `--head`.

### PR status and checks

For pull requests, the header displays the GitHub state (`open`, `draft`, `merged`, `closed`) and CI check summary:

| Badge | Meaning |
| --- | --- |
| `✓ N` | All `N` reported checks passed |
| `◷ N` | `N` checks pending or running |
| `✗ N` | `N` checks failed, cancelled, or timed out |
| `CI 100+` | More than 100 checks (first page shown) |
| `CI ?` | Check status unavailable |
| `conflict` | Merge conflicts on GitHub |
| `newer` | Newer commits pushed since this snapshot |

Click the status badge in the header (or choose **Show review overview** in `Ctrl+P`) to read the PR description, branch names, review decision, merge state, and individual checks.

Aside checks the active open PR roughly once a minute (and other open PRs in a set every 3 minutes), skipping closed and merged PRs. When a newer head commit lands on GitHub, Aside shows `newer` without yanking the diff out from under you—press `Ctrl+R` when you are ready to recapture.

Press `G` to open the PR in your browser, or choose **Copy PR link** in `Ctrl+P`.

## Stacked PRs and review sets

Pass `--pr` multiple times in review order to load a stack into one pane:

```sh
aside --pr 123 --pr 124 --pr 125
```

Your agent can also load or refresh a stack directly in your Aside pane:

```sh
aside review open --pr 123 --pr 124 --pr 125 --show
aside show --pr 123 --pr 124 --pr 125
```

Full URLs work when a set spans repositories.

- **Stepping through the stack**: Press `P` and `N` (or click `‹` and `›` in the header) to move across the set, including merged PRs. Click the `1/3` counter or press `Ctrl+T` to jump straight to one PR.
- **Separate reading state**: Each PR remembers its own file, scroll position, file filter, and open comment editor.
- **Updating the set**: Passing a list of PRs replaces the pane's current list; sending a single PR appends it (or refreshes it in place if already present). Closing Aside ends the set for that pane while keeping every snapshot, draft, and thread saved on disk.
- **Non-disruptive queuing**: If you are reading an open PR, selecting lines, or typing a comment when an agent sends a new review via `aside show`, Aside queues a header badge (`▸ PR #124 ready`) instead of interrupting you. Click the badge (or press `Ctrl+O` then `4`) when you want to switch, or pass `--force` / `--takeover` to switch immediately.

## Saved reviews

Reopen any saved review directly by ID:

```sh
aside --review REVIEW_ID
```

To reopen a saved PR review alongside an ordered set of saved PR review IDs:

```sh
aside --review REVIEW_ID --review-set REVIEW_ID,SECOND_ID,THIRD_ID
```

The first ID in `--review-set` must match `--review`, and every member must be a PR review.

## Switching reviews (`Ctrl+T`)

Press `Ctrl+T` or click the review title in the header to search across saved PRs, worktrees, and unmerged branches from projects you have opened in Aside:

- When a review set is active, items group into **Review set**, **Recent PRs**, and **Branches and worktrees**.
- Otherwise, reviews with unread agent replies (`●`) appear first, followed by active checkouts, unmerged branches (`no worktree`), closed or merged PRs, and removed worktrees.
- A hollow dot (`◌` / `changed`) marks a worktree whose files changed since its last snapshot.
- Switching reviews never loses unsaved drafts, filters, or scroll positions.

To hide an older PR review from the switcher, open it and run **Archive review** from `Ctrl+P`.
