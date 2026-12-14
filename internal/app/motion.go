package app

import (
	"time"

	t "github.com/darrenburns/terma"
	"github.com/darrenburns/terma/fx"
)

type cueKind int

const (
	cueNone cueKind = iota
	composerCue
	draftCue
	resolveCue
	seenCue
	roundBannerCue
	largeDiffCue
)

// localCue tracks a single exclusive workspace feedback cue (composer unfold,
// draft save confirmation, completion glint, or editorial unveil). Incoming
// Prism arrivals, review submission Ascents, and spatial landing Beacons keep
// independent cues so overlapping flows never cancel each other awkwardly.
type localCue struct {
	kind   cueKind
	target string
	cue    *fx.Cue
}

// landingBeacon highlights the file rows landed on after a spatial jump
// (go-to-line, search match step, or comment/walkthrough navigation).
type landingBeacon struct {
	path     string
	startRow int
	endRow   int
	originX  float64
	cue      *fx.Cue
}

// diffBeacon is the section-local landing halo passed to DiffView.Render.
type diffBeacon struct {
	cue      *fx.Cue
	startRow int
	endRow   int
	originX  float64
}

func (a *Aside) playCue(kind cueKind, target string) {
	if a.reducedMotion || a.workspace == nil {
		return
	}
	if prev := a.cue.cue; prev != nil && prev.IsRunning() {
		prev.Stop()
	}
	durations := [...]time.Duration{
		composerCue:    480 * time.Millisecond,
		draftCue:       520 * time.Millisecond,
		resolveCue:     fx.DefaultGlintDuration,
		seenCue:        fx.DefaultGlintDuration,
		roundBannerCue: fx.DefaultUnveilDuration,
		largeDiffCue:   fx.DefaultUnveilDuration,
	}
	d := durations[kind]
	if d <= 0 {
		return
	}
	cue := fx.NewCue(d).WithReducedMotion(a.reducedMotion)
	a.cue = localCue{kind: kind, target: target, cue: cue}
	cue.Play()
}

func (c localCue) active(kind cueKind, target string) bool {
	return c.kind == kind && c.target == target && c.cue != nil && c.cue.IsRunning()
}

// composerBorder renders a symmetric unfolding HorizonEdge on an opening
// comment, reply, or edit composer border while keeping text immediately crisp.
func (c localCue) composerBorder(theme t.ThemeData, base t.Color) t.ColorProvider {
	if !c.active(composerCue, "") {
		return base
	}
	return fx.HorizonEdge(c.cue, base, theme.Secondary, theme)
}

// draftBorder renders a subtle amber HorizonEdge when a private draft is saved.
func (c localCue) draftBorder(theme t.ThemeData, base t.Color, threadID string) t.ColorProvider {
	if !c.active(draftCue, threadID) {
		return base
	}
	return fx.HorizonEdge(c.cue, base, theme.Warning, theme).WithStrength(0.72)
}

// seenColors renders a diagonal Glint sheen over the seen file/directory header
// (including its SuccessBg -> Background gradient) and a synchronized checkmark glint.
func (c localCue) seenColors(theme t.ThemeData, baseBg t.ColorProvider, path string) (bg t.ColorProvider, checkFg t.ColorProvider) {
	if !c.active(seenCue, path) {
		return baseBg, theme.Success
	}
	return fx.Glint(c.cue, baseBg, theme.Success, theme),
		fx.GlintText(c.cue, theme.Success, theme.Text)
}

// resolvedColors renders a diagonal Glint sheen over a collapsed RESOLVED/DONE
// bar synchronized with its badge text.
func (c localCue) resolvedColors(theme t.ThemeData, baseBg t.ColorProvider, threadID string) (bg t.ColorProvider, badgeFg t.ColorProvider) {
	if !c.active(resolveCue, threadID) {
		return baseBg, theme.Success
	}
	return fx.Glint(c.cue, baseBg, theme.Success, theme),
		fx.GlintText(c.cue, theme.Success, theme.Text)
}

// playDispatchAscent runs dual Warning -> Info perimeter arcs and subtle rising
// surface mist on every thread submitted to the agent in one turn.
func (a *Aside) playDispatchAscent(threadIDs []string) {
	w := a.workspace
	if a.reducedMotion || w == nil || len(threadIDs) == 0 {
		return
	}
	if w.dispatches == nil {
		w.dispatches = fx.NewCues(fx.DefaultAscentDuration)
	}
	w.dispatches.SetReducedMotion(a.reducedMotion)
	for _, id := range threadIDs {
		if id != "" {
			w.dispatches.Play(id)
		}
	}
}

func (a *Aside) dispatchCue(threadID string) *fx.Cue {
	if a.workspace == nil || a.dispatches == nil || threadID == "" {
		return nil
	}
	return a.dispatches.Get(threadID)
}

// playBeacon illuminates file rows [startRow..endRow] after a spatial jump
// (go-to-line, search match step, or comment/walkthrough navigation).
func (a *Aside) playBeacon(path string, startRow, endRow int, originX float64) {
	w := a.workspace
	if a.reducedMotion || w == nil || path == "" || startRow < 0 || endRow < startRow {
		return
	}
	if prev := w.beacon.cue; prev != nil && prev.IsRunning() {
		prev.Stop()
	}
	cue := fx.NewCue(fx.DefaultBeaconDuration).WithReducedMotion(a.reducedMotion)
	w.beacon = landingBeacon{
		path:     path,
		startRow: startRow,
		endRow:   endRow,
		originX:  originX,
		cue:      cue,
	}
	cue.Play()
}

// playBeaconForAnchor illuminates the diff rows covered by anchor in the active file.
func (a *Aside) playBeaconForAnchor(anchor ReviewAnchor) {
	if a.reducedMotion || a.workspace == nil || anchor.IsFile() || anchor.Path != a.active {
		return
	}
	startRow, endRow, ok := a.fileRowsForAnchor(anchor)
	if !ok {
		return
	}
	a.playBeacon(a.active, startRow, endRow, 0.5)
}

func (a *Aside) fileRowsForAnchor(anchor ReviewAnchor) (startRow, endRow int, ok bool) {
	if anchor.IsFile() || anchor.Path != a.active {
		return 0, 0, false
	}
	placed, mapped := a.displayAnchor(anchor)
	if !mapped {
		return 0, 0, false
	}
	startRow, endRow = -1, -1
	if a.displayMode() == DiffLayoutSideBySide {
		if a.fileSplit == nil {
			return 0, 0, false
		}
		for i, row := range a.fileSplit.Rows {
			covered := (row.Left != nil && placed.Covers("old", row.Left.LineNumber)) ||
				(row.Right != nil && placed.Covers("new", row.Right.LineNumber))
			if covered {
				if startRow < 0 {
					startRow = i
				}
				endRow = i
			}
		}
	} else {
		if a.fileUnified == nil {
			return 0, 0, false
		}
		for i, line := range a.fileUnified.Lines {
			if placed.Covers("old", line.OldLine) || placed.Covers("new", line.NewLine) {
				if startRow < 0 {
					startRow = i
				}
				endRow = i
			}
		}
	}
	return startRow, endRow, startRow >= 0
}

// sectionBeacon returns the section-local landing Beacon overlay when the
// active beacon overlaps this code section.
func (a *Aside) sectionBeacon(section reviewSection) *diffBeacon {
	if a.workspace == nil || section.Code == nil {
		return nil
	}
	b := a.beacon
	if b.cue == nil || !b.cue.IsRunning() || b.path != a.active {
		return nil
	}
	count := a.sectionRowCount(section)
	if count <= 0 {
		return nil
	}
	secEnd := section.Start + count - 1
	if b.endRow < section.Start || b.startRow > secEnd {
		return nil
	}
	return &diffBeacon{
		cue:      b.cue,
		startRow: max(0, b.startRow-section.Start),
		endRow:   min(count-1, b.endRow-section.Start),
		originX:  b.originX,
	}
}
