package app

import (
	"time"

	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
)

const (
	// commentArrivalDuration is the full duration of the Prism Horizon Ripple
	// arrival highlight on sidebar list items and comment box borders.
	commentArrivalDuration = fx.DefaultPrismDuration
	// commentCardFadeDuration is how long newly arrived comment box content
	// takes to emerge from Surface to full foreground contrast.
	commentCardFadeDuration = 360 * time.Millisecond
	// commentCardCascade adds a subtle top-to-bottom stagger across rows of the
	// fading comment box so author, prose, and actions settle smoothly.
	commentCardCascade = 90 * time.Millisecond
	// commentNavFadeDuration is how long a newly arrived sidebar item's text
	// takes to emerge out of its Prism Horizon Ripple background.
	commentNavFadeDuration = 260 * time.Millisecond

	commentCardFadeWindow  = float64(commentCardFadeDuration+commentCardCascade) / float64(commentArrivalDuration)
	commentCardCascadeFrac = float64(commentCardCascade) / float64(commentCardFadeDuration+commentCardCascade)
	commentNavFadeWindow   = float64(commentNavFadeDuration) / float64(commentArrivalDuration)
)

// threadArrival tracks the active Prism Horizon Ripple animation for one newly
// arrived thread or reply. Animations are owned by the workspace and driven by
// Terma's fx.Cue; widgets read cue progress during paint only.
type threadArrival struct {
	cue             *fx.Cue
	firstNewMessage int // 0 for a new thread; previous message count for a reply
}

func (ta *threadArrival) fadeDone() bool {
	if ta == nil || ta.cue == nil || !ta.cue.IsRunning() {
		return true
	}
	return ta.cue.PeekProgress() >= commentCardFadeWindow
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
	if prev := w.arrivals[threadID]; prev != nil && prev.cue != nil {
		prev.cue.Stop()
	}

	arrival := &threadArrival{firstNewMessage: firstNewMessage}
	arrival.cue = fx.NewCue(commentArrivalDuration).
		WithReducedMotion(a.reducedMotion).
		OnComplete(func() {
			if w.arrivals[threadID] != arrival {
				return
			}
			delete(w.arrivals, threadID)
			if a.workspace == w {
				a.bump()
			}
		})
	w.arrivals[threadID] = arrival
	arrival.cue.Play()
}

func (a *Aside) arrivalFor(threadID string) *threadArrival {
	if a.workspace == nil || len(a.arrivals) == 0 || threadID == "" {
		return nil
	}
	arrival := a.arrivals[threadID]
	if arrival == nil || arrival.cue == nil || !arrival.cue.IsRunning() {
		return nil
	}
	return arrival
}

func arrivalBorderColor(theme t.ThemeData, resting t.Color, arrival *threadArrival) t.ColorProvider {
	if arrival == nil {
		return resting
	}
	return fx.Prism(arrival.cue, resting, theme)
}

// wrapArrivalCardContent wraps newly arrived comment box content in Terma's
// zero-flicker fx.Unveil curtain until the fade-in window finishes.
func wrapArrivalCardContent(children []t.Widget, arrival *threadArrival, surface t.Color, click func(t.MouseEvent)) []t.Widget {
	if arrival == nil || arrival.fadeDone() || len(children) == 0 {
		return children
	}
	return []t.Widget{
		fx.Unveil{
			Cue:       arrival.cue,
			Surface:   surface,
			Direction: fx.RevealTopDown,
			Window:    commentCardFadeWindow,
			Cascade:   commentCardCascadeFrac,
			Child:     t.Column{Style: t.Style{Width: t.Flex(1), Height: t.Auto}, Click: click, Children: children},
		},
	}
}

// buildArrivalEntryColumn builds the sidebar navigator entry Column, applying
// the Prism Horizon Ripple background wash and zero-flicker text unveil when
// the thread has just arrived and is not currently the focused cursor selection.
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
	bgProvider := fx.PrismWash(arrival.cue, base, theme)
	if arrival.cue.PeekProgress() >= commentNavFadeWindow {
		return t.Column{
			ID:       id,
			Click:    click,
			Style:    t.Style{Width: t.Flex(1), Padding: padding, BackgroundColor: bgProvider},
			Children: rows,
		}
	}
	// Keep Padding on the inner Column so fx.Unveil shares the exact
	// (width, height, x, y) coordinate space as bgProvider on the outer Column.
	return t.Column{
		ID:    id,
		Click: click,
		Style: t.Style{Width: t.Flex(1), BackgroundColor: bgProvider},
		Children: []t.Widget{
			fx.Unveil{
				Cue:       arrival.cue,
				Surface:   bgProvider,
				Direction: fx.RevealTopDown,
				Window:    commentNavFadeWindow,
				Cascade:   0.01,
				Child:     t.Column{Click: click, Style: t.Style{Width: t.Flex(1), Height: t.Auto, Padding: padding}, Children: rows},
			},
		},
	}
}
