package motion_test

import (
	"time"

	"github.com/darrenburns/aside/motion"
	t "github.com/darrenburns/terma"
)

type notification struct {
	clock t.Signal[*t.Animation[float64]]
}

func (n notification) replay() {
	if old := n.clock.Peek(); old != nil && old.IsRunning() {
		old.Stop()
	}
	n.clock.Set(motion.Play(1800 * time.Millisecond))
}

func (n notification) Build(ctx t.BuildContext) t.Widget {
	theme, clock := ctx.Theme(), n.clock.Get()
	return t.Column{
		Style: t.Style{
			Border:          t.RoundedBorder(motion.Prism(clock, theme.Border, theme)),
			BackgroundColor: motion.PrismWash(clock, theme.Surface, theme).WithStrength(.65),
		},
		Children: []t.Widget{
			t.Text{Content: "New message"},
			t.Button{Label: "Replay", OnPress: n.replay},
		},
	}
}

func ExamplePrism() {
	_ = t.Run(notification{clock: t.NewSignal[*t.Animation[float64]](nil)})
}
