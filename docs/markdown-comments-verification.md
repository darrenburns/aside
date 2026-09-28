# Markdown comments verification

Verified 28 September 2026 on `stack/4-markdown-comments` (stacked on `stack/3-snapshot-contents`).

Comment cards now render message bodies as Markdown: paragraphs, headings, **bold**, *italic*, ~~strikethrough~~, inline code, ordered and bullet lists, GitHub task lists, block quotes, tables, thematic breaks, links (with their target shown) and fenced code blocks highlighted with the same Chroma lexers and theme colours as the diff. The review navigator’s preview strips Markdown syntax.

## Product decisions

- **Parser:** goldmark with the GFM extension (a dependency-free, CommonMark-compliant parser) rather than a hand-written subset.
- **Source stays source:** editors, draft editing, clipboard export, `aside review feedback` Markdown and the agent APIs keep the exact text; only the card display is rendered.
- **Inert by design:** nothing is fetched or executed. Images become `[image: alt] (url)`, raw HTML is shown verbatim, and control characters (including terminal escape sequences) are neutralised as before. Link targets are always printed next to the link text so a label cannot disguise a URL.
- **Terminal-friendly layout:** long code lines wrap inside the card instead of scrolling; unknown or missing languages render as plain code; an unterminated fence runs to the end of the comment, as in CommonMark.
- **Preview:** the navigator shows the first line of the first text block, without syntax, and never a URL.
- The agent skill now suggests fenced code blocks with a language for suggested code.

## Also in this branch

`Report a review deleted during a wait as not found` fixes a rare race in `aside review wait` (from `stack/2-review-wait`), found when the full suite ran here: a review file removed between the waiter’s stat and read produced a raw “no such file” error instead of “review not found”. The test was run 30 times after the fix.

## Automated results

| Check | Result |
| --- | --- |
| `go test -json ./...` | 276 passing test cases, 0 failures ([log](../snapshot-output/evidence/markdown/tests.jsonl)) |
| `go test -race ./...` | Passed |
| `go vet ./...`, `gofmt -l`, `git diff --check` | Passed |
| New golden | A Markdown agent finding in its card — rendered and inspected |

Tests check the rendered text of every block type, that Markdown syntax never appears, bold/italic/strikethrough cell attributes, syntax colours in code blocks, inert HTML/images/escape sequences, unchanged plain text, soft and hard line breaks, unterminated fences, and navigator previews.

## Browser checks

Every step: [browser-steps.json](../snapshot-output/evidence/markdown/browser-steps.json).

| Action | Observed result |
| --- | --- |
| Agent finding with bold, code, list, Go block, quote, tasks, link | Rendered; no raw syntax; link target shown; preview stripped |
| Reply with `**tabs**` and inline code | Editor shows the source; the saved reply renders it |
| Draft with `## Nit`, then `e` | Card renders the heading; the edit editor shows `## Nit` |
| Submit with `f`; agent `read` | Clipboard and agent body keep the Markdown source |
| `<script>`, an image, `\x1b[31m`, unknown language, unterminated fence | All shown as inert text; no colour change; plain code blocks |
| 64 columns, very long code line | Wraps inside the card |
| Split view, Catppuccin Latte | Same rendering with light-theme colours |

![An agent's Markdown finding](../snapshot-output/evidence/markdown/01-agent-finding.jpg)

![Untrusted content stays inert](../snapshot-output/evidence/markdown/05-inert-content.jpg)

![Light theme in split view](../snapshot-output/evidence/markdown/07-split-light.jpg)

## Limits

Tables are rendered as rows with `│` separators rather than aligned columns. Links are not clickable (the target is printed instead). Nested block quotes and lists render with cumulative indentation but no distinct styling per level. The light-theme screenshot shows thin seams between cells; these come from xterm.js drawing backgrounds at a 1.5× device scale in the headless browser, not from Aside.
