# Aside performance checks

[Animated report](../../../docs/performance.html) · [Animation preview](overview.gif) · [245 benchmark samples](samples.csv) · [Terma patch](../../../docs/terma-keybindings.patch)

## Measurements

Each number below is a median of seven runs. Times are milliseconds per operation. Ranges show the fastest and slowest samples, including outliers. Memory is total bytes allocated per operation, in decimal MB.

| Workload | Before, ms (range) | After, ms (range) | Allocated MB, before → after |
| --- | ---: | ---: | ---: |
| Move one line, 24 threads | 1.995 (1.761–8.609) | 0.374 (0.345–0.543) | 2.295 → 0.131 |
| Resize, 1,000 files | 46.933 (37.593–57.736) | 16.847 (15.710–21.929) | 52.94 → 26.32 |
| Save 32 local annotations | 35.711 (27.897–40.380) | 5.800 (5.459–7.480) | 65.03 → 2.02 |
| Search for 1,200 matches | 2.016 (1.944–2.317) | 0.234 (0.232–0.247) | 5.262 → 0.154 |
| Prepare 500 line pairs, warm | 5.446 (4.687–6.008) | 1.002 (0.956–1.095) | 3.736 → 1.673 |
| Prepare 500 line pairs, cold | 46.959 (41.640–58.342) | 39.992 (39.664–41.132) | 19.18 → 17.12 |
| Scroll a row, 24 threads | 0.347 (0.329–0.418) | 0.342 (0.313–0.372) | 0.136 → 0.120 |

The machine was shared. In a separate three-run check of the combined checkout during builds and tests, median cursor, resize and save times were 0.375, 26.62 and 6.72 ms. The paired comparisons above isolate the performance changes. The small difference in scrolling time falls within the observed variation. Terminal I/O, Git reads and process startup are outside these timings.

### What the profiles showed

- **Cursor.** An ordinary cursor step invalidated the entire UI. In four consecutive moves from row 47 to 51, Terma reported 461 widget builds and 1,771 layouts per move. Reusing row metadata and letting the code and footer react to selection cut those counts to 3 and 11. Incoming content still replaces the index. A move before the first layout still requests layout. Per-theme drawing styles avoid converting colours for every token.
- **Tree.** Eager span construction and nested layouts ran for offscreen labels. Single-row widgets now defer name fitting and change counts to painting. Terma still lays out the row structure, so resize work still grows with file count.
- **Local store.** Each annotation used to parse its own copy of the same diff. The writer now retains one parsed document, discarding it on a snapshot change. Line quotes track the requested range, including empty lines and missing context. The store still checks every input under the writer lock and atomically replaces the file.
- **Diff preparation and search.** Repeated Chroma filename matching dominated small cached diffs. A bounded cache stores only the raw basename result. Language hints still depend on the current contents. Adjacent replacements reuse scratch buffers. Printable ASCII matches use direct offsets while Unicode matches retain grapheme and terminal column mapping. Initial tokenisation still accounts for much of the cold path.
- **Terma.** A separate exploratory 1,500-line wheel profile attributed 73% of sampled allocated bytes cumulatively to `FocusManager.ActiveKeybinds`. Rechecking every pair of bindings split the same shortcuts repeatedly. The optional patch builds a prefix index per binding list. In the 1,200-line benchmark, stock optimised Aside took 0.424 ms (0.415–0.475) against 0.321 ms (0.308–0.342) with the patch. Allocations per event fell from 7,142 to 921. Aside still depends on unmodified Terma v0.29.0.

### How to reproduce

Go 1.25.5 on an Apple M4 Pro, macOS arm64, with four Go processors. The starting point was the local working tree at `4f44775` including existing edits. The comparison used two isolated copies, with identical benchmark files in both. The optimised copy contained just the performance changes on top of that baseline. Other changes continued in the original checkout. The CSV records the build, round, iteration count and results. In even rounds the optimised binary ran first. The optional patch ran after each pair for the wheel benchmark only.

Run from the Aside project root. For a comparison, run the same command in each copy with the same four `*_perf_test.go` files.

```sh
GOMAXPROCS=4 go test -run '^$' -benchmem -benchtime=350ms -count=7 \
  -bench '^Benchmark(ReviewFrame|ReviewPublish|ReviewLineAnchor|Render(Cached|Cold)Diff|DiffSearch|FileTreeResize|TermaWheel)$' ./internal/app
```

The cursor benchmark renders a 1,200-line file at 132 × 38, reversing direction every 100 moves. Frame timing excludes input delivery. Resize alternates between 151 and 152 columns at 45 rows. Wheel and resize include event handling through Terma Pilot. Search measures finding matches for `RETRY` before repaint. Diff preparation builds both layouts with file text in memory. The store benchmark includes 800 hunks across eight files and uses 16 new-side and 16 two-sided anchors. It resets the empty review outside the timer and includes the actual write and sync.

The following commands build an optional patched copy without changing the checkout’s module files or the module cache.

```sh
root="$PWD"
scratch=$(mktemp -d)
cp -R "$(go env GOMODCACHE)/github.com/darrenburns/terma@v0.29.0" "$scratch/terma"
chmod -R u+w "$scratch/terma"
(
  cd "$scratch/terma" || exit 1
  git apply --check "$root/docs/terma-keybindings.patch" &&
    git apply "$root/docs/terma-keybindings.patch" &&
    go test . &&
    go test -race -run 'Keybind|KeyBind|Chord|Focus' .
)
cp go.mod "$scratch/comparison.mod"
cp go.sum "$scratch/comparison.sum"
go mod edit -modfile="$scratch/comparison.mod" -replace=github.com/darrenburns/terma="$scratch/terma"
GOMAXPROCS=4 go test -modfile="$scratch/comparison.mod" -run '^$' -bench '^BenchmarkTermaWheel$' -benchmem -benchtime=350ms -count=7 ./internal/app
go build -modfile="$scratch/comparison.mod" -o "$scratch/aside" ./cmd/aside
```

## Workflow checks

A disposable repository contained `queue.go`, 80 extra files and an existing thread on lines 12–13. The built Aside process ran with `--no-config` and an isolated review store. The launcher built from Terma v0.7.0 could not bind to localhost. Keyboard and mouse sequences went directly to the real PTY. The browser replay used the launcher's xterm.js and its accessibility text. These PNGs render the recorded terminal cells. The live browser-to-PTY transport remains unverified.

| Action | Expected and observed |
| --- | --- |
| Click new line 12 at 126 × 34, press Shift+Down twice | [Selection](cross.png) covered three source lines through line 14 across a separate thread. |
| Press C, type a comment and save with Ctrl+S | [Composer](editor.png) received focus beneath line 14 and the draft stayed local. |
| Switch to split view, press Ctrl+F, type `delivery`, press Enter | [Search](match.png) advanced to match 2 of 75 with both threads present. |
| Exit search, scroll the diff and tree, click the visible retry file | [Tree](tree.png) opened `tests/retry_08.txt` at position 9 of 81. |
| Relaunch the same store at 70 × 29 and press ] twice | [Narrow view](draft.png) showed the original thread and the saved draft on new lines 12–14. |

The same workflow also passed on the combined build. The fixture’s Git status was unchanged. Temporary browser windows and test processes were closed.

## Automated checks

- `go build ./cmd/aside` and `go vet ./...` passed. The full combined `go test -count=1 ./...` run passed 482 top-level tests, including all snapshot cases in the suite, and failed the same three socket tests as the starting tree.
- Local socket binding returned “operation not permitted”. The affected tests were `TestControlRoutingTabIsolationPairingHandoverAndQueueing`, `TestShowCLILongSocketPathAndConfigPreservation` and `TestCrossTabBindingNeverHijacksOtherTabAndMissingHCTerminalIDUsesVisibleTab`. The isolated and combined race suites passed with only these three excluded.
- Running just `^TestSnapshot` produced the same five differences on both builds (Unified, Moonstone, TwoSidedExplanation/Unified, ReviewNavigator and GapHeaders). Regenerating in two temporary copies with `UPDATE_SNAPSHOTS=1` yielded 104 byte-identical files. No goldens were changed for this work.
- The separate patch applied cleanly to a fresh Terma v0.29.0 copy. Core tests and focused race tests passed. The only failure in Terma’s full suite was `TestBrowserSessionInputAndResize`, which also requires a local listener. The combined Aside suite passed with the patch and the same three socket tests excluded.
