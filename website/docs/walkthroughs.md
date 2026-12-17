---
title: Guided Walkthroughs
description: Have your agent explain a change or trace a bug directly on the diff, then step through in narrative order and reply inline.
section: Using Aside
order: 6
---

# Guided Walkthroughs

Instead of pasting a long explanation into chat, your agent can publish a guided walkthrough directly onto the diff. Each stop pins a short note to a file, line range, or hunk in the order you should read it—from entry point to consequence—so you build a mental model while looking at the real code.

Because walkthrough stops live on the same review surface as normal comments, you can press `e` on any stop to ask a question or request a change right on those lines.

## Stepping through a walkthrough

When a review includes a walkthrough, the bottom half of the sidebar shows two tabs: **Walkthrough** and **Comments**.

- `T`: Switch between **Walkthrough** and **Comments** (or press `h`/`l` while the list has focus).
- `[` / `]`: Step backward and forward. On **Walkthrough**, `[` and `]` follow the author's narrative sequence across files; on **Comments**, they follow file-and-line order.
- `e`: Reply to the current walkthrough stop. Replying turns that stop into an active conversation thread that your agent sees when you press `f`.
- `x`: Check off an explanatory stop as **done**. If you replied to the stop—or if the agent flagged it as a `finding`—`x` resolves or reopens the thread as usual.

### Keeping walkthroughs separate from action items

Explanatory walkthrough notes stay out of your way once read:

- Untouched `explanation` stops do not clutter the **Comments** tab, file comment badges, or `aside_feedback` payloads.
- Any stop marked `kind: "finding"`—or any stop you reply to—appears in **Comments** so it is tracked until resolved.
- When a new round arrives after you finish a walkthrough, Aside folds the previous round's walkthrough automatically and switches to **Comments**. Press `T` (or use **Switch walkthrough…** in `Ctrl+P`) anytime to revisit earlier walkthroughs.

## Asking an agent for a walkthrough

With `aside-review` installed, ask your agent in plain language:

- *"Walk me through the changes on this branch in Aside."*
- *"Walk me through PR 123 in Aside, focusing on state transitions and edge cases."*
- *"Trace why this cache invalidation bug happens using an Aside walkthrough."*

The bundled `aside-review` skill guides agents to write concise, high-signal walkthroughs:

- **Story order, not alphabetical order** — start at the entry point, data model, or core invariant and follow how data moves.
- **Why, not what** — skip obvious syntax, imports, and mechanical wiring; explain intent, contracts, and tradeoffs.
- **3–7 stops, 1–3 sentences each** — use whole-file notes (`"side": "file"`) for a file's role and line or two-sided hunk anchors for key turning points.
- **Unchanged files welcome** — pin a stop to an untouched caller or interface whenever it unlocks understanding.
- **Distinct findings** — use `kind: "explanation"` for guided context and `kind: "finding"` for real defects or risks.

## Publishing format

Agents publish a walkthrough in one atomic `aside_publish` (or `aside review publish`) call by pairing a `walkthrough` header with ordered `annotations`:

```json
{
  "id": "REVIEW_ID",
  "author": "review-agent",
  "walkthrough": {
    "key": "round-1-walkthrough",
    "title": "Greeting refactor walkthrough",
    "summary": "Formatting moved into `greeting.go`; `main.go` still misses whitespace-only input."
  },
  "annotations": [
    {
      "key": "greeting-overview",
      "title": "Shared formatting boundary",
      "snapshot": "SNAPSHOT_ID",
      "path": "greeting.go",
      "side": "file",
      "kind": "explanation",
      "body": "Centralizes greeting formatting so CLI and HTTP callers share one rule."
    },
    {
      "key": "blank-name-bug",
      "title": "Empty-name regression at caller",
      "snapshot": "SNAPSHOT_ID",
      "path": "main.go",
      "side": "new",
      "start": 10,
      "end": 12,
      "kind": "finding",
      "body": "Whitespace-only names pass the length check and turn into an empty greeting after trimming."
    }
  ]
}
```

All steps in a walkthrough target the same `snapshot` and appear in the exact array order given. See [CLI and MCP Reference](./cli-and-mcp.md) for full field rules and limits.
