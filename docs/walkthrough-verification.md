# Guided walkthroughs & tabbed review navigator verification

Verified 9 December 2026 on `main`.

Aside now supports ordered, snapshot-scoped walkthroughs (`Review.Walkthroughs`) published atomically via `aside_publish` / `aside review publish` (`walkthrough: {key, title, summary}` + ordered `annotations` with optional per-step `title`). Walkthroughs may combine `explanation` and `finding` steps, present a tabbed bottom pane (`Walkthrough`/`Guide` | `Comments`) in the sidebar, never auto-mark visited steps done, hide untouched `explanation` inline cards when hidden or superseded, and preserve human-replied steps and findings across rounds.

## Automated checks

- `go vet ./...`
- `go test -race ./...` (full Go test and snapshot suite, including `TestWalkthrough*`)
- `git diff --check`

Behavior tests in `internal/app/walkthrough_test.go` cover atomic publish validation & idempotency, MCP & CLI round-trips, `aside_feedback` / `feedbackMarkdown` exclusion of untouched explanations (while keeping findings and replied steps), narrative `[` / `]` ordering, explicit `x` mark-done without autovisit, persistence across restarts, reply promotion, hiding untouched inline cards and gutter rails, multi-round auto-folding/superseding, multiple walkthroughs switching, Overview card rendering, and narrow-width tab compaction.

## Browser verification

The compiled Aside binary (`/tmp/aside`) ran through `terma-browser` over a PTY against a disposable 3-file Git repository (`cache.go`, `handler.go`, `model.go`) and isolated `ASIDE_DATA_DIR`, with a 4-stop non-alphabetical walkthrough (`model.go` → `cache.go` → `handler.go` [finding] → `cache.go`).

| Action | Observed result |
| --- | --- |
| Open at `124×36` | Landed directly on Step 1/4 (`model.go`, `Entry expiration field`), status bar `GUIDE 1/4`, tabbed bottom pane `Guide 0/4 ●` / `Comments ●1` |
| Press `]` twice (`1 → 2 → 3`) | Stepped cleanly across files `model.go → cache.go → handler.go` (`Finding` badge on Step 3); progress stayed `0/4` (no autovisit) |
| Press `[` twice, then `x` on Step 1 | Step 1 marked `✓ 1` (`1/4`), collapsed inline to `▸ Step 1/4 · Entry expiration field · NEW 5–13  DONE` |
| Press `]` to Step 2, `e`, reply, `Ctrl+S` | Pending reply saved inline; Step 2 showed `pending` in both Walkthrough sidebar and Overview; `Comments` tab count rose to `2` |
| Press `T`, click `Guide` tab, click `Hide` | `Comments` tab showed only Step 2 (replied) and Step 3 (`finding`); clicking `Hide` removed Step 4 inline in `cache.go` while keeping Step 2 visible; `T` restored Step 4 |
| `Ctrl+P` → `Show review overview` → `Enter` | Displayed Walkthrough heading, Markdown summary, 4 numbered stops, and `Continue walkthrough` primary CTA |
| Reload at narrow `72×26` + click `C 2` | Persisted `1/4` done and pending reply survived restart; both compact tabs (`G 1/4`, `C 2`) rendered cleanly and mouse click switched to Comments |

Browser testing surfaced three visual polish issues that were fixed and re-verified before completion:
1. Draft replies on walkthrough stops now show `pending` (warning color) in both the Walkthrough sidebar and Review Overview instead of `replied`/`open`.
2. Sidebar step locations use concise line ranges (`L18–26`, `L3–10`) so two-sided anchors never squeeze filenames like `cache.go` or `handler.go` down to a single character.
3. Ultra-narrow sidebars (`< 17` columns, e.g. `72×26`) compact tab labels to `G 1/4` and `C 2` so both tabs stay visible and clickable.

## Evidence screenshots

- [Initial walkthrough load (Step 1/4)](../snapshot-output/evidence/walkthrough/step1-initial.png)
- [Review overview with walkthrough section](../snapshot-output/evidence/walkthrough/overview-walkthrough.png)
- [Step 1 checked off + Step 2 pending reply](../snapshot-output/evidence/walkthrough/step2-done-and-reply.png)
- [Walkthrough hidden — Comments tab & Step 4 hidden inline](../snapshot-output/evidence/walkthrough/hidden-comments-tab.png)
- [Narrow 72×26 layout with persisted progress & compact tabs](../snapshot-output/evidence/walkthrough/narrow-persisted.png)
- [Chrome scrollbar — viewer/comment focused](../snapshot-output/evidence/walkthrough/scrollbar-viewer-focused.png)
- [Chrome scrollbar — reply composer focused](../snapshot-output/evidence/walkthrough/scrollbar-composer-focused.png)
- [Chrome scrollbar — sidebar focused (diff unfocused)](../snapshot-output/evidence/walkthrough/scrollbar-sidebar-focused.png)

## Remaining uncertainty

- Browser verification used `TERMA_DISABLE_PIXEL_MOUSE=1` over xterm.js PTY; native terminal emulators (e.g. Ghostty / Kitty pixel mouse mode) were not separately exercised.
- Multi-round auto-folding and multiple-walkthrough switching were verified thoroughly in Go tests (`TestWalkthroughMultiRoundAndMultipleWalkthroughs`) rather than via a live GitHub PR push loop in `terma-browser`.
