package motion_test

import (
	"testing"
	"time"

	"github.com/darrenburns/aside/motion"
	t "github.com/darrenburns/terma"
)

func TestEffectsShareClockAndRestoreGradient(tt *testing.T) {
	theme := t.ThemeData{Primary: t.Hex("#ff9900"), Secondary: t.Hex("#8899ff"), Accent: t.Hex("#ff6677"), Text: t.White}
	base := t.NewGradient(t.Black, t.Hex("#303030"))
	clock := motion.Play(time.Second)
	effects := []motion.Effect{
		motion.Trace(clock, base, theme.Primary),
		motion.Bloom(clock, base, theme.Primary),
		motion.Gather(clock, base, theme.Primary),
		motion.Tide(clock, base, theme.Primary),
		motion.Prism(clock, base, theme),
		motion.PrismWash(clock, base, theme),
	}
	for _, dt := range []time.Duration{0, 300 * time.Millisecond, 700 * time.Millisecond} {
		clock.Advance(dt)
		for i, e := range effects {
			changed := false
			for x := 0; x < 64; x++ {
				rest := base.ColorAt(64, 1, x, 0)
				if e.WithStrength(0).ColorAt(64, 1, x, 0) != rest {
					tt.Fatal("zero strength changed the base")
				}
				if e.WithWidth(1.25).ColorAt(64, 1, x, 0) != rest {
					changed = true
				}
			}
			if changed != (dt == 300*time.Millisecond) {
				tt.Errorf("effect %d, progress %.2f, changed %t", i, clock.Get(), changed)
			}
		}
	}
}

func TestDisabledAndStopped(tt *testing.T) {
	if motion.Play(0) != nil || (motion.Effect{}).IsSet() {
		tt.Fatal("expected idle defaults")
	}
	clock := motion.Play(time.Second)
	e := motion.Tide(clock, t.Black, t.White)
	clock.Advance(time.Second / 3)
	clock.Stop()
	if e.ColorAt(1, 1, 0, 0) != t.Black || motion.Bloom(nil, t.Black, t.White).ColorAt(1, 1, 0, 0) != t.Black {
		tt.Fatal("idle effect changed the base")
	}
}
