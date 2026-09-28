# Draft editing verification

Verified 28 September 2026 on `stack/1-draft-editing`.

Drafts can now be revised or deleted before they are submitted. A draft card offers **Edit e** and **Discard x** in place of Reply and Resolve, plus **Submit feedback f**. Edit replaces the draft text with a prefilled editor inside the same card; Ctrl+S saves and Escape keeps the original. Discard asks for confirmation inside the card: `x` again (or **Discard draft**) deletes it, Escape (or **Keep**) cancels. Both actions are in the command palette when a draft is selected.

## Product decisions

- Only drafts are editable. Submitted messages are immutable because an agent may already have read them; `e` on a submitted thread still opens a reply, and `x` still resolves it.
- Discarding is permanent, so it needs a second, deliberate keypress rather than an undo buffer. Moving to another comment, submitting, or an incoming update that submits the draft cancels a pending confirmation.
- Saving an empty edit is rejected with guidance (“Esc keeps the draft, x discards it”) instead of silently deleting the draft.
- If the draft is submitted from another Aside window while you edit it, saving fails with “already submitted; reply to it instead” and your unsaved text stays in the editor.
- Editing never changes the anchor. The store rewrites the last message of an unsubmitted thread under the existing lock and atomic replacement; agents still see nothing until submission.

## Fixes found by browser testing

- Status messages were hidden while an editor was open (the bar always showed the line range), so validation errors such as “comment must contain 1–16000 bytes” were invisible. The bar now shows the message, and opening an editor clears stale text.
- Palette actions that open an editor (Comment on selected code, Edit draft) or the discard confirmation lost keyboard focus when the palette restored its previous focus. The palette now hands focus to the editor or confirmation.

## Automated results

| Check | Result |
| --- | --- |
| `go test -json ./...` | 248 passing test cases, 0 failures |
| Snapshot suite | 25 passed; 3 new goldens, 2 updated (draft card buttons) |
| Visual inspection | New and changed goldens rendered to PNG and inspected |
| `go test -race ./...` | Passed |
| `go vet ./...`, `git diff --check` | Passed |

New tests cover store edit/discard of drafts only (submitted, missing and empty cases), draft privacy through `read`, `list` and `feedback`, in-place editing and cancellation, empty-edit rejection, confirmation arming and disarming, submitted threads keeping reply/resolve, palette entries, the concurrent-submission conflict, and the status bar showing editor errors.

## Browser checks

The native binary ran through `terma-browser` in headless Chrome, driven by real keyboard and mouse input against a disposable repository and data directory. The clipboard helper was replaced by a shim so `f` could be verified without touching the real clipboard. Every step and its observed result is in [browser-steps.json](../snapshot-output/evidence/drafts/browser-steps.json).

| Action | Observed result |
| --- | --- |
| Save a draft on new line 10 | Card shows Edit e · Discard x · Submit feedback f, no Reply/Resolve |
| `e` | Editor inside the card, prefilled; badge EDIT DRAFT |
| Append text, Ctrl+S | Store text rewritten, still a draft, same anchor; agent CLI output excludes it |
| Clear the text, Ctrl+S | Rejected with guidance; editor stays open; store unchanged |
| Type, then Escape | “Edit cancelled · draft unchanged”; original text shown |
| `x`, then Escape | Confirmation, then “Draft kept” |
| Click Discard, click Discard draft | Card removed, header 0 comments, store empty |
| Edit, then `f` | Clipboard and agent `read` contain the edited text; card now offers Reply/Resolve |
| `e` / `x` on a submitted thread | Opens a reply; resolves (no discard) |
| Ctrl+P → Comment on selected code / Edit draft / Discard draft | Editor or confirmation opens with keyboard focus |
| Split view, `e`, save | Works; store updated |
| 64 × 30 without sidebar | Buttons and wrapped confirmation fit |
| Two windows: A edits, B submits, A saves | A shows the conflict, keeps unsaved text; after Escape it shows Reply/Resolve |

![Draft actions](../snapshot-output/evidence/drafts/01-draft-actions.jpg)

![Editing in place](../snapshot-output/evidence/drafts/02-edit-prefilled.jpg)

![Discard confirmation](../snapshot-output/evidence/drafts/06-discard-confirm.jpg)

![Conflict with another window](../snapshot-output/evidence/drafts/15-conflict.jpg)

## Limits

Only the last message of a draft is editable (drafts created by earlier builds could contain replies). Discarded drafts cannot be recovered. A Terma tree that does not have focus takes the first click as focus, so selecting a sidebar file as the very first action can need two clicks; this predates the change.
