# One-shot color effects for Terma

Use a single linear clock to coordinate any number of borders, text labels and backgrounds. Pass a solid color or a gradient as the resting color. Each effect returns that exact color at both ends of the animation.

```go
// Setup
clock := t.NewSignal[*t.Animation[float64]](nil)

// In the save handler, once the write succeeds
clock.Set(motion.Play(640 * time.Millisecond))

// In Build
glow := motion.Bloom(clock.Get(), theme.Surface, theme.Warning).WithStrength(.17)
return t.Column{Style: t.Style{BackgroundColor: glow}, Children: children}
```

The signal changes once per event. Terma reads the animation value inside the color provider during paint. For repeated actions, stop the previous clock before replacing it, as shown in [the Prism example](example_test.go). Use the UI goroutine for animation calls. If an event already rebuilds the widget, a plain field can hold the clock.

| Provider | Suggested use | Starting point |
| --- | --- | --- |
| `Trace(clock, base, tint)` | Two staggered strokes along a border | 560 ms, strength .82 |
| `Bloom(clock, base, tint)` | A glow diffusing from the upper right | 640 ms, .17 on a surface |
| `Gather(clock, base, tint)` | Highlights converge on a row | 520 ms, .22, width .65 |
| `Tide(clock, base, tint)` | A soft sweep over a gradient | 720 ms, .24 |
| `Prism(clock, base, theme)` | A multicolor wave across a border | 1800 ms, 1 |
| `PrismWash(clock, base, theme)` | Coordinated, softer background for text | Share the Prism clock |

`WithStrength(0…1)` scales the blend. `WithWidth(scale)` changes highlight width relative to its default of 1. Both return copies. Choose a tint from the current theme, or copy the theme and change its Primary, Secondary and Accent colors for Prism. A nil clock or a nonpositive duration disables the effect.

For a custom lifecycle, pass an ordinary Terma `*Animation[float64]` running from 0 to 1. This lets the application attach its own callbacks. Keep event routing, content reveal and focus in the caller. Use Terma’s existing `Shimmer` for repeating indicators.
