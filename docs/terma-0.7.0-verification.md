# Terma v0.7.0 verification

Verified 28 September 2026 on `stack/5-terma-0.7.0` (stacked on `stack/4-markdown-comments`).

Aside now requires the published `github.com/darrenburns/terma v0.7.0` and no longer uses `replace … => ../terma`. CI no longer checks out Terma at a pinned commit and symlinks it beside the repository, and the README/AGENTS instructions install `terma-browser` with `go install github.com/darrenburns/terma/cmd/terma-browser@v0.7.0` instead of building it from a sibling checkout.

| Check | Result |
| --- | --- |
| Published module vs local checkout | Every Go source file identical (`diff -rq`); only untracked local files (logs, editor folders, profiles) differ |
| `GOWORK=off go build ./cmd/aside` | Builds with no workspace or local checkout |
| `GOWORK=off go test -json ./...` | 276 passing test cases, 0 failures ([log](../snapshot-output/evidence/terma-0.7.0/tests.jsonl)); every snapshot golden unchanged |
| `GOWORK=off go test -race ./...`, `go vet ./...` | Passed |
| Browser smoke test | `aside` and `terma-browser` both built from published modules; draft edit, Markdown rendering, `aside review wait`, snapshot comparison and whole-file view all passed ([steps](../snapshot-output/evidence/terma-0.7.0/browser-steps.json)) |

![Snapshot comparison on Terma v0.7.0](../snapshot-output/evidence/terma-0.7.0/03-compare.jpg)
