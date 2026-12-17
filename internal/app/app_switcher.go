package app

import (
	"fmt"
	"time"

	t "github.com/darrenburns/terma"
)

const switcherID = "aside-switcher"

func (a *Aside) hasMultipleReviews() bool {
	return len(a.reviewSet) > 1 || len(a.worktrees) > 1
}

// The current set keeps its review order above saved PRs and checkouts.
// Without a set the scanner's unread-first order remains the default.
func (a *Aside) openSwitcher() {
	if a.palette.Visible.Peek() {
		return
	}
	a.deactivateJump()
	a.openSwitcherOnReady = false
	if a.switcher.Visible.Peek() {
		a.switcher.Close()
		return
	}
	select {
	case a.scanRequests <- struct{}{}:
	default:
	}
	plain := a.host != nil && a.host.Name() == "none"
	if !plain && a.worktreesLoaded && len(a.worktrees) == 0 && len(a.reviewSet) == 0 {
		a.notifyInfo("No saved reviews or known repos yet — run aside in a repo or with --pr <url>")
		return
	}
	a.switcher.SetItems(a.switcherItems())
	a.switcher.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	a.switcher.Open()
	if plain {
		a.loadRecentSessions()
	}
}

// A closing palette restores focus after the action. Give it the same
// destination as show, including an editor or filter in a cached workspace.
func (a *Aside) focusForReview(id string) string {
	if w := a.workspaces[id]; w != nil {
		if w.editing.Peek() {
			return editorID
		}
		if w.filtering.Peek() {
			return filterID
		}
	}
	return viewerScrollID
}

func (a *Aside) switcherItems() []t.CommandPaletteItem {
	items := make([]t.CommandPaletteItem, 0, len(a.worktrees))
	add := func(e worktreeEntry) {
		label := e.Project
		if !e.Main {
			label += " / " + e.Name()
		}
		filter := label + " " + e.Branch
		if e.IsPR() && e.PRTitle != "" {
			filter += " " + e.PRTitle
		}
		items = append(items, t.CommandPaletteItem{
			Current: len(a.reviewSet) > 1 && e.ReviewID == a.review.ID,
			Label:   singleLine(label), FilterText: singleLine(filter), Data: e,
			Action: func() {
				a.switcher.SetNextFocusIDOnClose(a.focusForReview(e.ReviewID))
				a.switcher.Close()
				a.switchWorktree(e)
			},
		})
	}
	grouped := len(a.reviewSet) > 1 || (a.session != "" && len(a.reviewSet) > 0)
	addSessions := func() {
		count := 0
		for _, entry := range a.recentSessions {
			if entry.ID == a.session {
				continue
			}
			if count == 0 {
				items = append(items, t.CommandPaletteItem{Divider: sessionsTitle})
			}
			items = append(items, sessionItem(entry, func() {
				a.switcher.SetNextFocusIDOnClose(a.focusForReview(entry.focus(a.sessionPositions[entry.ID])))
				a.switcher.Close()
				a.attachSession(entry.ID)
			}))
			count++
			if count == 3 {
				break
			}
		}
	}
	if grouped {
		label := "Review set"
		if a.session != "" {
			label += " · " + shortSessionID(a.session)
		}
		items = append(items, t.CommandPaletteItem{Divider: label})
		for _, e := range a.setEntries() {
			add(e)
		}
		addSessions()
		for _, pr := range []bool{true, false} {
			started := false
			for _, e := range a.worktrees {
				if e.IsPR() != pr || a.memberIndex(e.ReviewID) >= 0 {
					continue
				}
				if !started {
					label := "Branches and worktrees"
					if pr {
						label = "Recent PRs"
					}
					items = append(items, t.CommandPaletteItem{Divider: label})
					started = true
				}
				add(e)
			}
		}
	} else {
		found := false
		for _, e := range a.worktrees {
			add(e)
			if a.memberIndex(e.ReviewID) >= 0 {
				found = true
			}
		}
		if !found && len(a.reviewSet) == 1 {
			add(a.reviewSet[0])
		}
		addSessions()
	}
	if len(items) == 0 {
		label := "Discovering reviews…"
		if a.worktreesLoaded {
			label = "No saved reviews or known repositories"
		}
		items = append(items, t.CommandPaletteItem{Label: label, Disabled: true})
	}
	return items
}

func relativeAge(then, now time.Time) string {
	if then.IsZero() {
		return ""
	}
	switch d := now.Sub(then); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func (a *Aside) renderSwitcherItem(theme t.ThemeData) func(t.CommandPaletteItem, bool, t.MatchResult) t.Widget {
	now := time.Now()
	return func(item t.CommandPaletteItem, active bool, match t.MatchResult) t.Widget {
		if item.IsDivider() {
			return t.Text{Content: " " + item.Divider, Style: t.Style{Bold: true, ForegroundColor: theme.Primary}}
		}
		if item.Disabled {
			return t.Text{Content: " " + item.Label, Style: t.Style{ForegroundColor: theme.TextMuted}}
		}
		if session, ok := item.Data.(agentSession); ok {
			return a.sessionRow(theme, session, item, active, match)
		}
		e, _ := item.Data.(worktreeEntry)
		e.PR = a.prStatus(e.ReviewID, e.PR)
		text, muted, accent, warn := theme.Text, theme.TextMuted, theme.Accent, theme.Warning
		row := t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}
		if active {
			row.BackgroundColor = theme.ActiveCursor
			text, muted, accent, warn = theme.SelectionText, theme.SelectionText, theme.SelectionText, theme.SelectionText
		}
		if e.Removed || e.PRClosed() {
			text = muted
		}
		mark, markColor := " ", muted
		switch {
		case e.Unread > 0 || e.Unviewed:
			mark, markColor = "●", accent
		case a.stale(e):
			mark, markColor = "◌", warn
		}
		spans := t.HighlightSpans(item.Label, match.Ranges, t.MatchHighlightStyle(theme))
		if !e.Main {
			// The worktree carries the row; its project is context.
			spans = styleLeading(spans, len(item.Label)-len(singleLine(e.Name())), muted)
		}
		for i := range spans {
			if !spans[i].Style.Foreground.IsSet() {
				spans[i].Style.Foreground = text
			}
		}
		branch := e.Branch
		if e.IsPR() {
			branch = e.PRTitle
		} else {
			switch branch {
			case "":
				branch = "detached"
			case e.Name():
				branch = ""
			}
		}
		if branch != "" {
			spans = append(spans, t.ColorSpan("  "+singleLine(branch), muted))
		}
		label := ellipsisText{Text: t.Text{Spans: spans, Style: t.Style{Width: t.Flex(1)}}}
		status := []t.Span{}
		switch {
		case e.Removed:
			status = append(status, t.ColorSpan("removed", muted))
		case e.PR != nil:
			status = a.prSpans(e.ReviewID, e.PR, theme, a.termWidth.Get() < 58)
			if e.Unread > 0 && a.termWidth.Get() >= 72 {
				status = append(status, t.ColorSpan(fmt.Sprintf("  %d new", e.Unread), accent))
			}
			if e.PR.Draft && !e.PRClosed() {
				status[0].Text = "draft PR"
			}
			if active {
				status = cursorSpans(status, theme)
			}
			if e.ReviewID == a.review.ID {
				mark, markColor = "▸", accent
			}
		case e.ReviewID == a.review.ID:
			status = append(status, t.ColorSpan("current", muted))
		case e.Unread > 0:
			status = append(status, t.ColorSpan(fmt.Sprintf("%d new", e.Unread), accent))
		case e.Unviewed:
			status = append(status, t.ColorSpan("new", accent))
		case a.stale(e):
			status = append(status, t.ColorSpan("changed", warn))
		case e.IsPR():
			status = append(status, t.ColorSpan("PR", muted))
		case e.BranchOnly():
			status = append(status, t.ColorSpan("no worktree", muted))
		}
		age := e.Activity
		if e.BranchOnly() {
			age = e.Created
		}
		if e.Unread > 0 && !e.Waiting.IsZero() {
			age = e.Waiting // How long the agent has been waiting on you.
		}
		children := []t.Widget{
			t.Text{Content: mark, Style: t.Style{ForegroundColor: markColor}},
			label,
		}
		if len(status) > 0 {
			children = append(children, t.Text{Spans: status})
		}
		children = append(children, t.Text{Content: fmt.Sprintf("%3s", relativeAge(age, now)), Style: t.Style{ForegroundColor: muted}})
		return t.Row{Style: row, Spacing: 1, Children: children}
	}
}

// styleLeading colors unhighlighted text in the first n bytes of spans.
func styleLeading(spans []t.Span, n int, color t.Color) []t.Span {
	var out []t.Span
	for _, span := range spans {
		if n <= 0 {
			out = append(out, span)
			continue
		}
		head, tail := span, t.Span{}
		if len(span.Text) > n {
			head.Text, tail = span.Text[:n], span
			tail.Text = span.Text[n:]
		}
		n -= len(head.Text)
		if !head.Style.Foreground.IsSet() {
			head.Style.Foreground = color
		}
		out = append(out, head)
		if tail.Text != "" {
			out = append(out, tail)
		}
	}
	return out
}
