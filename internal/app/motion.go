package app

import (
	"time"

	"github.com/darrenburns/aside/motion"
	t "github.com/darrenburns/terma"
)

type cueKind int

const (
	composerCue cueKind = iota
	draftCue
	resolveCue
	seenCue
)

// Each workspace plays at most one local cue. Incoming messages have their
// own clocks so a quick sequence of actions can't interrupt a new message.
type localCue struct {
	kind   cueKind
	target string
	clock  *t.Animation[float64]
}

func (a *Aside) playCue(kind cueKind, target string) {
	if a.reducedMotion {
		return
	}
	if prev := a.cue.clock; prev != nil && prev.IsRunning() {
		prev.Stop()
	}
	duration := [...]time.Duration{
		composerCue: 560 * time.Millisecond,
		draftCue:    640 * time.Millisecond,
		resolveCue:  520 * time.Millisecond,
		seenCue:     720 * time.Millisecond,
	}
	a.cue = localCue{kind, target, motion.Play(duration[kind])}
}

func (c localCue) active(kind cueKind, target string) bool {
	return c.kind == kind && c.target == target && c.clock != nil && c.clock.IsRunning()
}

func (c localCue) composerBorder(theme t.ThemeData, base t.Color) t.ColorProvider {
	if !c.active(composerCue, "") {
		return base
	}
	return motion.Trace(c.clock, base, theme.Secondary.Blend(theme.Text, .35)).WithStrength(.82)
}

func (c localCue) seenBackground(theme t.ThemeData, base t.ColorProvider, path string) t.ColorProvider {
	if !c.active(seenCue, path) {
		return base
	}
	return motion.Tide(c.clock, base, theme.Success).WithStrength(.24)
}
