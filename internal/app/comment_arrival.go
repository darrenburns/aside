package app

import (
	"time"

	"github.com/darrenburns/aside/motion"
	t "github.com/darrenburns/terma"
)

const (
	// commentArrivalDuration is the full duration of the Prism Horizon Ripple
	// arrival highlight on sidebar list items and comment box borders.
	commentArrivalDuration = 1800 * time.Millisecond
	// commentCardFadeDuration is how long newly arrived comment box content
	// takes to fade in from Surface to full foreground contrast.
	commentCardFadeDuration = 360 * time.Millisecond
	// commentCardCascade adds a subtle top-to-bottom stagger across rows of the
	// fading comment box so author, prose, and actions settle smoothly.
	commentCardCascade = 90 * time.Millisecond
	// commentNavFadeDuration is how long a newly arrived sidebar item's text
	// takes to emerge out of its Prism Horizon Ripple background.
	commentNavFadeDuration = 260 * time.Millisecond
)

// threadArrival tracks the active arrival animation for one newly arrived
// thread or reply. Animations are owned by the workspace and driven by Terma's
// AnimationController; widgets read the animation signal during paint only.
type threadArrival struct {
	anim            *t.Animation[float64]
	firstNewMessage int  // 0 for a new thread; previous message count for a reply
	fadeDone        bool // true once content fade-in completes and the veil can unmount
}

// progress subscribes the painting widget to the animation's progress signal
// and returns the current progress in [0, 1]. Returns 1 once complete.
func (ta *threadArrival) progress() float64 {
	if ta == nil || ta.anim == nil || ta.anim.IsComplete() {
		return 1
	}
	return ta.anim.Value().Get()
}

// recordArrivingThreads compares prev and next revisions of the open review and
// starts Prism Horizon Ripple arrival animations for any newly arrived
// submitted threads or newly added messages on existing threads.
func (a *Aside) recordArrivingThreads(prev, next *Review) {
	if prev == nil || next == nil || prev.ID != next.ID {
		return
	}
	prevCounts := make(map[string]int, len(prev.Threads))
	for _, thread := range prev.Threads {
		prevCounts[thread.ID] = len(thread.Messages)
	}
	for _, thread := range next.Threads {
		if !thread.Submitted || len(thread.Messages) == 0 {
			continue
		}
		prevCount, existed := prevCounts[thread.ID]
		if !existed {
			a.startThreadArrival(thread.ID, 0)
		} else if len(thread.Messages) > prevCount {
			a.startThreadArrival(thread.ID, prevCount)
		}
	}
}

func (a *Aside) startThreadArrival(threadID string, firstNewMessage int) {
	w := a.workspace
	if a.reducedMotion || w == nil || threadID == "" {
		return
	}
	if w.arrivals == nil {
		w.arrivals = map[string]*threadArrival{}
	}
	if prev := w.arrivals[threadID]; prev != nil && prev.anim != nil {
		prev.anim.Stop()
	}

	fadeCompleteAt := float64(commentCardFadeDuration+commentCardCascade) / float64(commentArrivalDuration)
	arrival := &threadArrival{firstNewMessage: firstNewMessage}
	arrival.anim = t.NewAnimation(t.AnimationConfig[float64]{
		From:     0,
		To:       1,
		Duration: commentArrivalDuration,
		Easing:   t.EaseLinear,
		OnUpdate: func(p float64) {
			if arrival.fadeDone || p < fadeCompleteAt {
				return
			}
			if w.arrivals[threadID] != arrival {
				return
			}
			arrival.fadeDone = true
			if a.workspace == w {
				a.bump()
			}
		},
		OnComplete: func() {
			if w.arrivals[threadID] != arrival {
				return
			}
			delete(w.arrivals, threadID)
			if a.workspace == w {
				a.bump()
			}
		},
	})
	w.arrivals[threadID] = arrival
	arrival.anim.Start()
}

func (a *Aside) arrivalFor(threadID string) *threadArrival {
	if a.workspace == nil || len(a.arrivals) == 0 || threadID == "" {
		return nil
	}
	arrival := a.arrivals[threadID]
	if arrival == nil || arrival.anim == nil || arrival.anim.IsComplete() {
		return nil
	}
	return arrival
}

func arrivalBorderColor(theme t.ThemeData, resting t.Color, arrival *threadArrival) t.ColorProvider {
	if arrival == nil {
		return resting
	}
	return motion.Prism(arrival.anim, resting, theme)
}

// --- Zero-flicker content fade-in veil ---

// arrivalFadeVeil paints a fading backdrop over newly arrived content so it
// emerges smoothly from alpha=0 on frame 0 without a first-frame flash.
// Subscribes to the animation signal during Render (repaint-only).
type arrivalFadeVeil struct {
	arrival *threadArrival
	color   t.ColorProvider
	fadeDur float64
	cascade float64
	click   func(t.MouseEvent)
}

func (v arrivalFadeVeil) Build(t.BuildContext) t.Widget { return v }
func (v arrivalFadeVeil) GetStyle() t.Style {
	return t.Style{Width: t.Flex(1), Height: t.Flex(1)}
}
func (v arrivalFadeVeil) OnClick(event t.MouseEvent) {
	if v.click != nil {
		v.click(event)
	}
}

func (v arrivalFadeVeil) Render(ctx *t.RenderContext) {
	if v.arrival == nil || v.color == nil || ctx.Width <= 0 || ctx.Height <= 0 {
		return
	}
	prog := v.arrival.progress()
	if prog < 0 || prog >= 1 {
		return
	}
	elapsed := prog * commentArrivalDuration.Seconds()
	if elapsed >= v.fadeDur+v.cascade {
		return
	}
	ctx.DrawBackdrop(0, 0, ctx.Width, ctx.Height, fadeBackdropProvider{
		base:    v.color,
		elapsed: elapsed,
		fadeDur: v.fadeDur,
		cascade: v.cascade,
	})
}

type fadeBackdropProvider struct {
	base    t.ColorProvider
	elapsed float64
	fadeDur float64
	cascade float64
}

func (f fadeBackdropProvider) IsSet() bool { return f.base != nil && f.base.IsSet() }

func (f fadeBackdropProvider) ColorAt(width, height, x, y int) t.Color {
	rowFrac := 0.0
	if f.cascade > 0 && height > 1 {
		rowFrac = float64(y) / float64(height-1)
	}
	remaining := 1 - min(1, max(0, (f.elapsed-rowFrac*f.cascade)/f.fadeDur))
	veilAlpha := remaining * remaining * remaining
	if veilAlpha <= 0 {
		return t.Color{}
	}
	return f.base.ColorAt(width, height, x, y).WithAlpha(veilAlpha)
}

// wrapArrivalCardContent wraps newly arrived comment box content in a Stack
// with a fading Surface veil until the fade-in completes.
func wrapArrivalCardContent(children []t.Widget, arrival *threadArrival, surface t.Color, click func(t.MouseEvent)) []t.Widget {
	if arrival == nil || arrival.fadeDone || len(children) == 0 {
		return children
	}
	return []t.Widget{
		t.Stack{
			Style: t.Style{Width: t.Flex(1), Height: t.Auto},
			Children: []t.Widget{
				t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Children: children},
				t.PositionedFill(arrivalFadeVeil{
					arrival: arrival,
					color:   surface,
					fadeDur: commentCardFadeDuration.Seconds(),
					cascade: commentCardCascade.Seconds(),
					click:   click,
				}),
			},
		},
	}
}

// buildArrivalEntryColumn builds the sidebar navigator entry Column, applying
// the Prism Horizon Ripple background gradient and text fade-in when the thread
// has just arrived and is not currently the focused cursor selection.
func buildArrivalEntryColumn(id string, padding t.EdgeInsets, rows []t.Widget, theme t.ThemeData, restingBg t.Color, selected bool, arrival *threadArrival, click func(t.MouseEvent)) t.Column {
	if arrival == nil || selected {
		return t.Column{
			ID:       id,
			Click:    click,
			Style:    t.Style{Width: t.Flex(1), Padding: padding, BackgroundColor: restingBg},
			Children: rows,
		}
	}
	base := theme.Background
	if restingBg.IsSet() {
		base = restingBg.BlendOver(theme.Background)
	}
	bgProvider := motion.PrismWash(arrival.anim, base, theme)
	if arrival.fadeDone {
		return t.Column{
			ID:       id,
			Click:    click,
			Style:    t.Style{Width: t.Flex(1), Padding: padding, BackgroundColor: bgProvider},
			Children: rows,
		}
	}
	// Keep Padding on the inner Column so the Stack's veil shares the exact
	// (width, height, x, y) coordinate space as bgProvider on the outer Column.
	return t.Column{
		ID:    id,
		Click: click,
		Style: t.Style{Width: t.Flex(1), BackgroundColor: bgProvider},
		Children: []t.Widget{
			t.Stack{
				Style: t.Style{Width: t.Flex(1), Height: t.Auto},
				Children: []t.Widget{
					t.Column{Click: click, Style: t.Style{Width: t.Flex(1), Height: t.Auto, Padding: padding}, Children: rows},
					t.PositionedFill(arrivalFadeVeil{
						arrival: arrival,
						color:   bgProvider,
						fadeDur: commentNavFadeDuration.Seconds(),
						click:   click,
					}),
				},
			},
		},
	}
}
