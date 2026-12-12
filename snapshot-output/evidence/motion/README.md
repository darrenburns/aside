# Aside motion studies

[Open the interactive gallery](Aside-motion.html) · [Watch the short reel](Motion.gif) · [Terma patch](terma-motion.patch)

**Recommendation** — Keep Prism as the most prominent signal. Reserve the full multicolor wave and staggered text reveal for a message from someone else. A local action gets one shorter cue in the part of the interface that changed. Of the four, Bloom communicates the most useful distinction, that saving a draft leaves it pending.

| Action | Visual response | Duration |
| --- | --- | ---: |
| Open a composer with c, C or e | [Trace](Trace.png) runs two staggered strokes out from the anchor. Typing works immediately. | 560 ms |
| Save with Ctrl+S or the button | [Bloom](Bloom.png) diffuses amber from the pending corner. Empty or failed saves skip the cue. | 640 ms |
| Resolve a submitted thread with x or Resolve | [Gather](Gather.png) draws two soft green highlights together in the collapsed row. | 520 ms |
| Mark a file or folder seen with m | [Tide](Tide.png) sweeps over the existing title gradient. Unmarking or revisiting is quiet. | 720 ms |
| Receive a message | Prism and PrismWash coordinate the card border and sidebar. The existing reveal stays in Aside. | 1800 ms |

Only one local cue runs per workspace. A new cue replaces its predecessor. Incoming Prism takes priority on its own card. All colors come from the active theme. Set `ASIDE_REDUCED_MOTION=1` at launch to skip these effects and the awaiting and refreshing shimmers. Scrolling behavior is unchanged.

## Shipping in Terma

The [motion package](../../../motion/README.md) depends only on the standard library and Terma. Ship it as `github.com/darrenburns/terma/motion`. Each effect implements Terma’s existing ColorProvider interface. Keep the controller and repeating Shimmer in Terma’s root package, and keep review events, focus and content visibility in Aside.

```go
// Handler
clock.Set(motion.Play(1800 * time.Millisecond))

// Build
edge := motion.Prism(clock.Get(), theme.Border, theme)
fill := motion.PrismWash(clock.Get(), theme.Surface, theme).WithStrength(.65)
```

The [complete example](../../../motion/example_test.go) includes setup, replay and widget attachment. The patch adds the package, tests and example to Terma. It passed a clean application check, source comparison and `go test -race ./motion` in a disposable copy of v0.29.0. No Terma release or external repository was changed.

## Verification

- Terma Pilot exercised keyboard selection and commenting, mouse save and resolve, focus, rapid replacement, failed saves, scrolling during a cue, switching files and resizing. At 110 and 65 columns, every effect changed visible cells by 180 ms, then returned to the exact first frame with stable focus and no application version changes.
- A disposable two-file Git fixture and isolated data directory exercised the compiled Aside process through a PTY. Input covered file selection, marking seen, opening and saving a comment, navigating threads, cancelling an edit and resolving a finding. The saved draft and seen marks survived restart. Browser inspection of xterm.js playback showed the pending draft, narrow action buttons and resolved row.
- The browser launcher built from cached v0.7.0 source, but the sandbox denied binding its loopback socket. Chrome displayed recorded PTY output, so the live browser-to-PTY connection remains unverified. Gallery frames come from the Terma cell buffer at 20 ms intervals. The reel and stills use the same cell colors and text with a separate typesetting pass. The reel loops for comparison. The app plays each cue once.
- The full Go run reported the same three control-server startup failures as the baseline. Motion, arrival, relevant composer and seen snapshots, focused race checks and Go vet passed. Running the snapshot group separately showed some sidebar color differences against existing goldens. All 52 SVGs and their cell buffers matched byte for byte across motion-on and motion-off runs in an isolated copy. No project goldens were updated for this work.
- For a separate baseline check, I applied the motion changes alone to a disposable copy of revision `4f44775`, adapting the draft predicate to that revision. The suite passed with only the three socket tests excluded. The shared checkout changed during verification. A later run there reported a walkthrough count failure, which passed on two immediate retests and again with motion disabled.
