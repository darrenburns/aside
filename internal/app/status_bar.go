package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	t "github.com/darrenburns/terma"
)

// A single, width-aware status strip. Review context has a stable position;
// short action messages share the remaining space instead of adding a row.
type asideStatusBar struct {
	t.Text
	app   *Aside
	theme t.ThemeData
	// composerBlurred is set while a composer is open but focus is elsewhere.
	composerBlurred bool
}

func (s asideStatusBar) Build(ctx t.BuildContext) t.Widget {
	s.theme = ctx.Theme()
	s.composerBlurred = s.app.editing.Get() && !composerHasFocus(ctx)
	s.Text = t.Text{Content: " ", Style: t.Style{Width: t.Flex(1), Height: t.Cells(1), BackgroundColor: s.theme.Surface}}
	return s
}
func anchorSummary(anchor ReviewAnchor) string {
	if anchor.Side == "both" {
		return anchor.Label()
	}
	if anchor.Start == anchor.End {
		return fmt.Sprintf("%s · line %d", strings.ToUpper(anchor.Side), anchor.Start)
	}
	return fmt.Sprintf("%s · lines %d–%d", strings.ToUpper(anchor.Side), anchor.Start, anchor.End)
}
func (s asideStatusBar) Render(ctx *t.RenderContext) {
	a, theme := s.app, s.theme
	badge, context := "BROWSE", a.status.Get()
	reviewing, draft, outdated := false, false, false
	inWalkthrough, untouchedGuide := false, false
	outdatedShown := false
	if a.activeThread != "" {
		if thread, ok := a.threadData(a.activeThread); ok {
			reviewing, draft = true, !thread.Submitted
			outdated = thread.Anchor.Snapshot != a.review.Current
			outdatedShown = outdated && a.shownOutdated[thread.ID]
			untouchedGuide = isUntouchedGuideThread(a.review, thread)
			if stepIdx, stepTotal, step, _, ok := a.activeWalkthroughStepInfo(thread.ID); ok && a.navTab == navTabWalkthrough {
				inWalkthrough = true
				badge = fmt.Sprintf("GUIDE %d/%d", stepIdx+1, stepTotal)
				if context == "" {
					if title := strings.TrimSpace(step.Title); title != "" {
						context = singleLine(title) + " · " + anchorSummary(thread.Anchor)
					} else {
						context = anchorSummary(thread.Anchor)
					}
				}
				if outdated && (context == anchorSummary(thread.Anchor) || strings.HasSuffix(context, " · "+anchorSummary(thread.Anchor))) {
					context = "Outdated · press O for original code"
				}
			} else {
				pos, total := 0, len(a.review.Threads)
				if nav := a.commentThreads(); len(nav) > 0 {
					for i, t := range nav {
						if t.ID == thread.ID {
							pos, total = i+1, len(nav)
							break
						}
					}
				}
				if pos == 0 {
					for i, t := range a.review.Threads {
						if t.ID == thread.ID {
							pos = i + 1
							break
						}
					}
				}
				badge = fmt.Sprintf("REVIEW %d/%d", pos, total)
				if context == "" {
					context = anchorSummary(thread.Anchor)
				}
				if outdated && context == anchorSummary(thread.Anchor) {
					context = "Outdated · press O for original code"
				}
			}
		}
	}
	if a.standby() {
		badge = "REVIEWS"
		if context == "" {
			switch {
			case !a.worktreesLoaded:
				context = "Scanning saved reviews and known repositories…"
			case len(a.worktrees) > 0:
				context = "Pick a PR, branch, or worktree"
			default:
				context = "Run aside inside a git repo or with --pr <url>"
			}
		}
	} else if a.searching.Get() {
		badge = "FIND"
		if len(a.searchMatches) > 0 {
			context = fmt.Sprintf("Match %d of %d · Enter next · Shift+Enter prev · Esc close", a.searchIndex+1, len(a.searchMatches))
		} else if a.diffSearch.GetText() != "" {
			context = "No matches in this file · Esc closes search"
		} else {
			context = "Type to search in the active file · Esc closes"
		}
	} else if a.jumping.Get() {
		badge = "GO TO LINE"
		context = "Enter a new line number or old:N · Esc cancels"
	} else if a.editing.Get() {
		switch a.compose {
		case composeReply:
			badge = "REPLY"
		case composeEdit:
			badge = "EDIT"
		default:
			badge = "COMMENT"
		}
		// Validation messages matter most while the editor is open.
		if context == "" {
			context = anchorSummary(a.pending) + " · Ctrl+U/D scrolls diff"
		}
		if s.composerBlurred && a.status.Get() == "" {
			context = "Comment still open · Esc returns to it · Ctrl+S saves it"
		}
	}
	if !a.standby() && !reviewing && !a.editing.Get() && !a.searching.Get() && !a.jumping.Get() && a.showingOverview() {
		if a.activeDir != "" {
			badge = "DIRECTORY"
			if context == "" {
				context = "Enter open first file · m toggle dir seen · y copy path"
			}
		} else {
			badge = "OVERVIEW"
			if context == "" {
				if len(a.paths) > 0 {
					context = "Enter start reviewing · / filter · Ctrl+R switch"
				} else {
					context = "Press a to browse all files, r to refresh, or Ctrl+R to switch"
				}
			}
		}
	}
	if context == "" {
		context = "j/k hunks · Enter lines · select, then c to comment"
	}
	jumpActive := a.jump != nil && a.jump.IsActive()
	if jumpActive {
		badge = "JUMP"
		if typed := a.jump.Typed(); typed != "" {
			context = fmt.Sprintf("Jump %q · Backspace undoes · Esc cancels", typed)
		} else {
			context = "Type a label to jump · Esc or Ctrl+O cancels"
		}
	}
	hints := []struct{ key, label string }{{"c", "comment"}, {"/", "filter"}, {"Ctrl+P", "commands"}}
	if a.standby() {
		if len(a.worktrees) > 0 {
			hints = []struct{ key, label string }{{"Ctrl+R", "reviews"}, {"Ctrl+P", "commands"}, {"q", "quit"}}
		} else {
			hints = []struct{ key, label string }{{"Ctrl+P", "commands"}, {"q", "quit"}}
		}
	} else if reviewing {
		if inWalkthrough {
			doneLabel := "resolve"
			if untouchedGuide {
				doneLabel = "done"
			}
			hints = []struct{ key, label string }{{"[/]", "steps"}, {"e", "reply"}, {"x", doneLabel}, {"Ctrl+P", "commands"}}
		} else {
			hints = []struct{ key, label string }{{"[/]", "comments"}, {"e", "reply"}, {"Ctrl+P", "commands"}}
		}
		if draft {
			hints = []struct{ key, label string }{{"[/]", "comments"}, {"e", "edit"}, {"x", "discard"}, {"Ctrl+P", "commands"}}
		}
		if outdated {
			lbl := "old code"
			if outdatedShown {
				lbl = "hide old"
			}
			hints = append(hints[:len(hints)-1], struct{ key, label string }{"O", lbl}, hints[len(hints)-1])
		}
	}
	if !a.standby() && !reviewing && a.showingOverview() {
		if a.activeDir != "" {
			hints = []struct{ key, label string }{{"Enter", "open"}, {"m", "seen"}, {"/", "filter"}, {"Ctrl+P", "commands"}}
		} else if len(a.paths) > 0 {
			hints = []struct{ key, label string }{{"Enter", "review"}, {"/", "filter"}, {"Ctrl+P", "commands"}}
		} else {
			hints = []struct{ key, label string }{{"a", "all files"}, {"r", "refresh"}, {"Ctrl+P", "commands"}}
		}
	}
	if !reviewing && a.reviewList.ItemCount() > 0 {
		hints = append(hints[:1], append([]struct{ key, label string }{{"o", "reviews"}}, hints[1:]...)...)
	}
	// The header flags these; the keys that act on them live here.
	if !a.standby() {
		if threads, _ := a.unreadElsewhere(); threads > 0 {
			hints = append(hints[:len(hints)-1], struct{ key, label string }{"Ctrl+R", "switch"}, hints[len(hints)-1])
		}
	}
	if a.activeStale() {
		hints = append([]struct{ key, label string }{{"r", "refresh"}}, hints...)
	}
	if pending := pendingSubmitCount(a.review); pending > 0 {
		hints = append([]struct{ key, label string }{{"f", fmt.Sprintf("submit (%d)", pending)}}, hints...)
	}
	if a.editing.Get() || a.searching.Get() || a.jumping.Get() || jumpActive {
		hints = nil
	} // Editing/prompt/jump shortcuts are already inside the controls.
	hintWidth := func() int {
		n := 0
		for _, hint := range hints {
			n += ansi.StringWidth(hint.key) + ansi.StringWidth(hint.label) + 3
		}
		return max(0, n-2)
	}
	badgeWidth := ansi.StringWidth(badge) + 2
	// The command palette reaches everything, so its hint goes last.
	for len(hints) > 0 && badgeWidth+hintWidth()+24 > ctx.Width {
		hints = append(hints[:max(0, len(hints)-2)], hints[len(hints)-1:]...)
		if len(hints) == 1 && badgeWidth+hintWidth()+24 > ctx.Width {
			hints = nil
		}
	}
	if ctx.Width < badgeWidth+6 {
		badge = ansi.Truncate(badge, max(0, ctx.Width-3), "")
		badgeWidth = ansi.StringWidth(badge) + 2
	}
	ctx.FillRect(0, 0, ctx.Width, 1, theme.Surface)
	ctx.DrawStyledText(0, 0, " "+badge+" ", t.Style{ForegroundColor: theme.PrimaryText, BackgroundColor: theme.PrimaryBg, Bold: true})
	hintX := ctx.Width - hintWidth() - 1
	available := max(0, hintX-badgeWidth-2)
	ctx.DrawStyledText(badgeWidth+1, 0, ansi.Truncate(singleLine(context), available, "…"), t.Style{ForegroundColor: theme.TextMuted})
	x := hintX
	for _, hint := range hints {
		ctx.DrawStyledText(x, 0, hint.key, t.Style{ForegroundColor: theme.Primary, Bold: true})
		x += ansi.StringWidth(hint.key)
		ctx.DrawStyledText(x, 0, " "+hint.label+"  ", t.Style{ForegroundColor: theme.TextMuted})
		x += ansi.StringWidth(hint.label) + 3
	}
}
