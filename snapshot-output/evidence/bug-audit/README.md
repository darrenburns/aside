# Bug audit: before and after

Actions: each fixture repository was opened through `terma-browser` with the binary built from `dc29ab2` (before) and from this branch (after), at the same terminal size, with an isolated data directory and `--no-config`. Every pair below shows the observed result; the "After" text is also the expected one.

Automated checks: `go vet ./...`, `go test ./...`, and `go test -race ./internal/app`. Regression tests are in `internal/app/audit_*_test.go`. Goldens changed on purpose: `DraftNarrow`, `BinaryNarrow`, `DirectoryOverviewNarrow`, `SplitAnchorReplyNarrow`, `ReviewNavigatorNarrow` (names kept over counts, inspected side by side) and `BinaryImageModified` (one-unit colour rounding).

The suite also passes on arm64 Linux. Snapshots must be generated with the Go version in `go.mod`; newer releases compress the PNG fixture differently.

Terma v0.30.2 positions each letter separately in SVG snapshots, so 58 goldens were regenerated. Their text, colours and shapes were compared by script and are identical; the rendered pixels differ by at most 0.6%.

Remaining uncertainty: not run on macOS.

## Changes that were missing from the review

### One stray escape code hid every file after it

A changed line containing a raw terminal escape, such as code that sets a window title, cut the diff off at that point.

Aside removed escape sequences from the whole diff before reading it, and an unfinished one swallowed the rest. Now only colour codes are removed, and any other escape shows as a visible symbol.

Before: The line stops at print(" and two changed files are gone.

![Before](escape-before.png)

After: All three files are listed and the line is complete.

![After](escape-after.png)

### Replacing a file with a link or folder lost half the change

Here config.yaml became a symbolic link, and the file rules became a folder with two new files.

Git reports a replaced file as a delete plus an add, and Aside kept only the second. It also never asked for the contents of a folder that took a file’s place. Both halves are now kept.

Before: The four deleted settings and both new files are not shown.

![Before](replacedfile-before.png)

After: The deleted lines and the new rules folder are there.

![After](replacedfile-after.png)

### Submodule updates disappeared with one Git setting

If you set diff.submodule to log in Git, a changed submodule never reached the review.

Aside now asks Git for the plain format whatever your settings say.

Before: lib moved to a new commit, but is not listed.

![Before](sub-before.png)

After: lib is listed with its change.

![After](sub-after.png)

### Permission changes said nothing had changed

deploy.sh was made executable. The new link latest.txt was also left out.

Changes to file permissions now get an M and a line saying what changed. Untracked links are listed as added files.

Before: “No changes in this snapshot”, no status letter, and no latest.txt.

![Before](modefile-before.png)

After: The change is named, and latest.txt appears.

![After](modefile-after.png)

## Files you could not open or read

### Opening some files froze Aside

Files such as .jsonata and .jungle hung the whole app until it was killed.

The highlighter for those languages can return empty results for ever. Aside now stops it and shows plain text instead.

Before: query.jsonata was clicked 2.5 seconds ago. Aside is stuck on a.txt.

![Before](freeze-before.png)

After: The file opens straight away.

![After](freeze-after.png)

### Clicking the first file did nothing

From the overview, the first row in the sidebar lit up but the file stayed closed.

Terma's Tree placed its cursor on the first row while drawing and did not report the first click there. Fixed in Terma v0.30.2, which Aside now uses.

Before: b.txt is highlighted, but the overview is still showing.

![Before](firstclick-before.png)

After: b.txt opens.

![After](firstclick-after.png)

### Find did not reach matches in long lines

When a long line wraps over many rows, Find counted the match but left you at the top of the line.

Aside scrolled to the line, not to the row holding the match.

Before: “1/1”, but NEEDLE is out of sight.

![Before](find-before.png)

After: The match is scrolled into view and highlighted.

![After](find-after.png)

### Wrapped Japanese, Chinese and Korean text lost characters

A double-width character that landed on the wrap edge was dropped.

Wrapping now counts how wide each character is drawn, for display, clicks and search alike.

Before: One character is missing at the end of each row that wraps. Row one skips the て in 計算してください.

![Before](wide-before.png)

After: Every character is there.

![After](wide-after.png)

### Aside could show the wrong code

A line with a stray carriage return split in two, so each later line showed the code of the line above it.

The highlighter treated the return as a new line. Aside now checks its output against the real source and falls back to plain text if they differ.

Before: Line 2 reads “note”, and d = 40 is missing.

![Before](cr-before.png)

After: Lines 1 to 4 match the file. This block loses its syntax colours.

![After](cr-after.png)

### Split view did not pair the last line

In files with no final newline, an edited last line was pushed onto a separate row.

The “No newline” note no longer sits between the old and new line, so they line up and the changed part is highlighted.

Before: port: 80 and port: 8080 are on different rows.

![Before](nonl-before.png)

After: They sit side by side.

![After](nonl-after.png)

## Labels and messages that misled

### Narrow sidebars dropped names to fit line counts

In a small terminal, line counts took the space that file names needed. With comments, the status letter could go too.

When space is short the counts now go first, then the comment badge.

Before: in…, le…, re…

![Before](narrow-before.png)

After: invoice…, ledger…, refund…

![After](narrow-after.png)

### A clean checkout claimed to hide changes

With “ignore whitespace” on and nothing changed, Aside said whitespace edits were being hidden.

It now checks whether anything really is hidden.

Before: Says whitespace changes are hidden. There are none.

![Before](clean-before.png)

After: Says the working tree is clean.

![After](clean-after.png)

### Split view said it was not available while it was showing

At around 80 to 105 columns, a warning appeared over a working split view.

The warning measured the diff pane. The layout measures the terminal. Both now use the terminal.

Before: “Split view needs 80+ cols · showing unified”.

![Before](split-before.png)

After: No false warning.

![After](split-after.png)

### Square brackets vanished from walkthrough titles

A step titled “Return rows[0], not the list” lost its brackets.

Aside’s escaping did not match the format its text renderer expects.

Before: Return rows\, not the list

![Before](steps-before.png)

After: Return rows[0], not the list

![After](steps-after.png)

## Smaller fixes, without screenshots

- An unreadable file no longer stops the whole review from opening.
- Empty repositories that use SHA-256 can be reviewed.
- Large new files are labelled added, not modified.
- Submodules and separate Git directories appear correctly in the review switcher.
- An agent can no longer change the status of a thread you resolved.
- One damaged file in the review store no longer stops the review list from loading.
- Pull request reviews without a local checkout work for agents using MCP.
- New replies are marked unread after a refresh.
- aside mcp -h prints help without an error.
- “Filter files” in the command palette puts the cursor in the filter.
- Turning off “ignore whitespace” applies to every open review.
- Deleting a comment removes the unchanged file that was listed only for it.
- “More comments” opens the Comments tab.
- Copied code keeps its tabs.
- The comment box grows correctly for wide characters.
- Saving settings keeps a symlinked config file as a link.
- Saving view settings no longer hides the sidebar for good.
- Raw control characters are drawn as symbols, not sent to your terminal.
- Markdown comments handle Windows line endings, HTML blocks and escaped symbols.
- Image previews no longer depend on how a processor rounds colours.

## Found but not fixed

- A follow-up you send while an agent is replying may not wake it again.
- “Seen” marks can be lost when you compare snapshots or ignore whitespace.
- A typo in the file filter can close the open file.
- The command palette has no Reply or Resolve.
- A very long step title pushes out its line number.
- Files that use Git clean or smudge filters always say they changed during capture.
