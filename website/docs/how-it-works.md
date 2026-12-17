---
title: How Aside Works
description: How Aside keeps a shared review surface reliable across live edits, multiple rounds, and concurrent human and agent access.
section: Reference
order: 11
---

# How Aside Works

When you and a coding agent work on the same codebase at the same time, files move underneath the conversation. Aside is designed so you can read diffs, draft comments, and exchange replies while the agent edits code—without repository lock contention, lost context, or half-finished thoughts leaking early.

## Strictly read-only on Git and GitHub

Aside never modifies your repository or your GitHub pull requests:

- It never stages, commits, pushes, switches branches, edits working files, or posts GitHub comments.
- Git reads run without taking optional index locks, so browsing in Aside never collides with `git` commands run by your editor or agent.
- GitHub PRs are read via `gh` without fetching or checking out branches in your local clone.
- Every write goes strictly to Aside's local review store on disk.

## Immutable snapshots

Each capture records an immutable snapshot of the diff and the full text of the files involved (up to 2 MiB per text file), stored as content-addressed blobs so unchanged files deduplicate automatically across rounds.

Keeping a history of snapshots is what makes multi-round conversations hold together:

- Pressing `s` diffs the latest snapshot against the snapshot from your previous round, isolating just the agent's newest edits.
- Agents and reviewers always know which exact version of the code a finding or question referred to, even after several rounds of fixes.

## Source-line anchors that survive edits

Threads never anchor to terminal screen rows or mutable working-tree files. Every anchor names an immutable snapshot, a file path, and either exact source line numbers (`old`, `new`, or both sides of a hunk) or the whole file (`side: "file"`), along with the original quoted lines.

When a newer snapshot arrives:

- Aside diffs the earlier snapshot's file against the current file to map each thread onto its surviving or replacement lines.
- If the anchored lines changed, Aside marks the thread outdated while keeping its original quoted code a single keypress away (`O`).
- Inline comment cards stay separate from the source text, so dragging across code to copy or select lines never sweeps comment prose into your clipboard.

## Drafts stay private until you submit

A shared surface only feels comfortable to think in if your unfinished notes stay yours until you are ready:

- New comments, unsent replies, and staged thread reopens are saved locally on disk as you work—so switching files or closing Aside never loses text—but they are stripped from every CLI and MCP response until you press `f`.
- Submitting with `f` publishes your whole pending batch at once and advances the review revision, giving your agent one coherent set of instructions rather than a trickle of partial edits.
- Agents can mark threads `addressed`, but only you can mark a thread `resolved`.

## Concurrent UI and agent access

The terminal UI, `aside review` CLI commands, and `aside mcp` all share the same review files safely:

- **Atomic writes**: Updates acquire a cross-process file lock, validate every anchor against its snapshot, flush to a temporary file, and atomically rename into place. Invalid agent requests fail cleanly without touching existing threads.
- **Idempotent retries**: Agent annotations and walkthroughs carry stable keys, so retrying the same publish call never creates duplicate threads.
- **Uninterrupted reading and typing**: When an agent publishes replies or pushes a new round while you are actively selecting lines or typing in an editor, the UI holds the incoming update until you finish so your cursor and composition never jump.
