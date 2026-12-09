package app

import (
	"fmt"
	"time"

	t "github.com/darrenburns/terma"
)

const switcherID = "aside-switcher"

// The worktree switcher follows editors' Open Recent (Ctrl+R): an empty query
// lists what needs you first, newest message first, then other worktrees by
// recency, so Ctrl+R Enter goes straight to the next worktree with agent
// activity. Your branches without a worktree follow, newest started first.
func (a *Aside) openSwitcher() {
	if a.palette.Visible.Peek() {
		return
	}
	a.deactivateJump()
	if a.switcher.Visible.Peek() {
		a.switcher.Close()
		return
	}
	if len(a.worktrees) == 0 {
		a.status.Set("No saved reviews or known repos yet — run aside in a repo or with --pr <url>")
		return
	}
	a.switcher.SetItems(a.switcherItems())
	a.switcher.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	a.switcher.Open()
}
func (a *Aside) switcherItems() []t.CommandPaletteItem {
	items := make([]t.CommandPaletteItem, 0, len(a.worktrees))
	for _, e := range a.worktrees {
		label := e.Project
		if !e.Main {
			label += " / " + e.Name()
		}
		filter := label + " " + e.Branch
		if e.IsPR() && e.PRTitle != "" {
			filter += " " + e.PRTitle
		}
		items = append(items, t.CommandPaletteItem{Label: singleLine(label), FilterText: singleLine(filter), Data: e, Action: func() {
			a.switcher.SetNextFocusIDOnClose(viewerScrollID)
			a.switcher.Close()
			a.switchWorktree(e)
		}})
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
		e, _ := item.Data.(worktreeEntry)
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
		case e.PRClosed():
			state := "closed"
			if e.PR != nil && e.PR.State == "MERGED" {
				state = "merged"
			}
			status = append(status, t.ColorSpan(state, muted))
		case e.ReviewID == a.review.ID:
			status = append(status, t.ColorSpan("current", muted))
		case e.Unread > 0:
			status = append(status, t.ColorSpan(fmt.Sprintf("%d new", e.Unread), accent))
		case e.Unviewed:
			status = append(status, t.ColorSpan("new", accent))
		case a.stale(e):
			status = append(status, t.ColorSpan("changed", warn))
		case e.IsPR():
			tag := "PR"
			if e.PR != nil && e.PR.Draft {
				tag = "draft PR"
			} else if e.PR != nil && e.PR.State != "" && e.PR.State != "OPEN" {
				tag = e.PR.State
			}
			status = append(status, t.ColorSpan(tag, muted))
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
