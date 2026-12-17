---
title: Comments and Threads
description: Start inline threads on lines, hunks, or whole files, keep drafts private until you submit, and trade replies with your agent across rounds.
section: Using Aside
order: 5
---

# Comments and Threads

Comments sit inline beneath the code they refer to, and selecting or copying source lines skips comment cards cleanly. Both you and your agent read and write on these same threads—you can leave new feedback on a change, or reply directly to a finding or walkthrough note your agent published.

## Where you can anchor a comment

Every comment attaches to exact source coordinates on a snapshot:

- **One side (`old` or `new`)**: Select lines on one side of a diff, in expanded context, or in an unchanged file and press `c` (up to 501 lines).
- **Both sides of a hunk**: Select across removed and added lines inside one hunk and press `c`. Aside anchors both ranges together so your agent sees what was removed alongside what replaced it.
- **Whole file**: Press `C` to attach a comment to the top of the file—useful for design notes, file-level questions, or remarks on binary and deleted files.

You can also click a line number in the gutter—or drag down the gutter—to select lines and open a comment box in one motion.

While [comparing rounds](#recapturing-and-comparing-rounds), new comments attach to the current round's `new` side.

## Formatting and editor keys

Comments render GitHub Flavored Markdown, including lists, tables, blockquotes, inline code, and syntax-highlighted code blocks.

| Key | Action |
| --- | --- |
| `Ctrl+S` | Save as a private draft |
| `Ctrl+Enter` | Save and submit all pending feedback right away |
| `Ctrl+U` / `Ctrl+D` | Scroll the diff up or down without leaving the editor |
| `PgUp` / `PgDn` | Scroll the diff up or down without leaving the editor |
| `Esc` | Close the editor (any previously saved draft stays intact) |

If you click outside an open editor, press `Esc` to jump focus back into it or `Ctrl+S` to save it in place.

## Private drafts

New comments, replies, and reopened threads stay private until you press `f`. Agents calling Aside over MCP or the CLI never see unsubmitted drafts.

- **Automatic saving**: If you switch files or reviews mid-thought, Aside stashes your text as a pending draft or pending reply so nothing is lost.
- **Resuming a draft**: Focus a thread with `[` / `]` (or click it) and press `e` to keep editing.
- **Discarding a draft**: Press `x` twice to discard a draft (`Esc` cancels). On a submitted thread with an unsent reply, discarding removes only that unsent reply.

Once submitted, a message is permanent because your agent may already have acted on it—press `e` to add a follow-up reply instead.

## Submitting feedback (`f`)

Press `f` to send every pending comment, reply, and reopen in one batch. (Close or save any open editor first, or press `Ctrl+Enter` inside the editor to save and send together.)

Replying to a resolved thread reopens it when submitted.

When you press `f`, Aside:

1. Publishes your pending batch to the local review store.
2. Copies clean Markdown—including file paths, line ranges, and quoted code—to your clipboard (including over SSH via OSC 52).
3. Wakes your agent:
   - If an agent is waiting in `aside review wait` (or MCP `aside_wait`), the store update wakes it directly with your new threads.
   - Otherwise, if Aside is paired with an agent terminal pane, Aside sends a prompt telling the agent which review and revision to read.

## Replying and resolving

- `[` / `]`: Jump to the previous or next thread across all files in the review.
- `o`: Focus the thread list in the bottom half of the sidebar (`j`/`k` move, `Enter` jumps to the thread).
- `e`: Reply to the focused thread, or edit its unsent draft.
- `x`: Resolve an open or addressed thread, or stage reopening a resolved thread.
- `H`: Hide or show resolved threads in the sidebar list and `[` / `]` navigation.
- `Enter` or `Space`: Expand a collapsed resolved thread inline.

Your agent marks a thread `addressed` once it believes it has handled your comment, along with a reply explaining what changed. Only you can mark a thread `resolved`.

## Outdated comments

When later edits change the lines a thread pointed to, Aside keeps the thread's original snapshot coordinates and quoted code intact, placing the card beside the surviving or replacement lines. Focus an outdated comment and press `O` to toggle showing the original quoted code inline.

## Recapturing and comparing rounds

After your agent updates files or pushes new commits to a PR:

1. Press `Ctrl+R` to capture a fresh snapshot.
2. Press `s` to view the round diff—showing only what changed since the snapshot you last commented on (or the immediately preceding snapshot).
3. Press `s` again to return to the full review diff.

When an update arrives from an agent, Aside shows a round banner with the changed file count and new replies. Click the banner or press `s` to inspect just that turn's edits, or choose **Compare with an earlier snapshot…** in `Ctrl+P` to diff against any earlier point in the review.
