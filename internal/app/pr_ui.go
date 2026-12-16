package app

import (
	"fmt"
	"strings"

	t "github.com/darrenburns/terma"
)

func prState(pr *PRMeta, theme t.ThemeData) (string, t.Color) {
	switch {
	case pr.State == "MERGED":
		return "merged", theme.Accent
	case pr.State == "CLOSED":
		return "closed", theme.Error
	case pr.Draft:
		return "draft", theme.TextMuted
	case pr.State == "OPEN":
		return "open", theme.Success
	default:
		return "PR", theme.TextMuted
	}
}

func (s *checkSummary) label(theme t.ThemeData) (string, t.Color) {
	switch {
	case s == nil:
		return "CI ?", theme.TextMuted
	case s.Failed > 0:
		return fmt.Sprintf("✗ %d", s.Failed), theme.Error
	case s.Partial:
		return "CI 100+", theme.Warning
	case s.Pending > 0:
		return fmt.Sprintf("◷ %d", s.Pending), theme.Warning
	case s.Unknown > 0:
		return "CI ?", theme.TextMuted
	case s.Passed > 0:
		return fmt.Sprintf("✓ %d", s.Passed), theme.Success
	default:
		return "", theme.TextMuted
	}
}

func (s *checkSummary) description() string {
	if s == nil {
		return "Checks unavailable"
	}
	var parts []string
	for _, pair := range []struct {
		n     int
		label string
	}{{s.Failed, "failed"}, {s.Pending, "pending"}, {s.Passed, "passed"}, {s.Skipped, "skipped or neutral"}, {s.Unknown, "unknown"}} {
		if pair.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", pair.n, pair.label))
		}
	}
	if len(parts) == 0 {
		return "No checks reported"
	}
	if s.Partial {
		parts = append(parts, "partial results")
	}
	return "Checks · " + strings.Join(parts, ", ")
}

func (a *Aside) prSpans(id string, pr *PRMeta, theme t.ThemeData, compact bool) []t.Span {
	state, color := prState(pr, theme)
	spans := []t.Span{t.ColorSpan(state, color)}
	if state == "closed" || state == "merged" {
		return spans
	}
	live := a.livePRs[id]
	if live.unavailable && (pr.Details == nil || live.checked.After(pr.Details.CheckedAt)) {
		return append(spans, t.ColorSpan("  CI ?", theme.Warning))
	}
	if pr.Details != nil {
		label, fg := pr.Details.Checks.label(theme)
		if pr.Details.Mergeable == "CONFLICTING" {
			label, fg = "conflict", theme.Error
		}
		if label != "" && (!compact || !strings.HasPrefix(label, "✓")) {
			spans = append(spans, t.ColorSpan("  "+label, fg))
		}
	}
	return spans
}

func (a *Aside) prHeader(theme t.ThemeData, width int) []t.Widget {
	var widgets []t.Widget
	if pr := a.prStatus(a.review.ID, a.review.PR); pr != nil {
		status := t.Text{ID: "aside-pr-status", Spans: a.prSpans(a.review.ID, pr, theme, width < 60), Style: t.Style{Padding: t.EdgeInsetsXY(1, 0), Bold: true, BackgroundColor: theme.Surface3, Pointer: t.PointerPointer}, Click: func(t.MouseEvent) { a.showOverview() }}
		if a.prHeadChanged(a.review.ID, a.review.PR, a.review.Snapshots[a.review.Current].Head) {
			status.Spans = append(status.Spans, t.ColorSpan("  newer", theme.Warning))
		}
		widgets = append(widgets, status)
	}
	if n := len(a.reviewSet); n > 1 {
		arrow := func(label string, delta int) t.Text {
			return t.Text{Content: label, Style: t.Style{Padding: t.EdgeInsetsXY(1, 0), Bold: true, ForegroundColor: theme.Primary, Pointer: t.PointerPointer}, Click: func(t.MouseEvent) { a.stepPR(delta) }}
		}
		label := fmt.Sprintf("%d PRs", n)
		if i := a.memberIndex(a.review.ID); i >= 0 {
			label = fmt.Sprintf("%d/%d", i+1, n)
		}
		widgets = append(widgets, arrow("‹", -1), t.Text{Content: label, Style: t.Style{ForegroundColor: theme.Text, Pointer: t.PointerPointer}, Click: func(t.MouseEvent) { a.openSwitcher() }}, arrow("›", 1))
	}
	return widgets
}

func (a *Aside) prOverview(theme t.ThemeData) []t.Widget {
	pr := a.prStatus(a.review.ID, a.review.PR)
	if pr == nil {
		return nil
	}
	var rows []t.Widget
	text := func(content string, color t.Color, bold bool) {
		rows = append(rows, t.Text{Content: singleLine(content), Wrap: t.WrapSoft, Style: t.Style{ForegroundColor: color, Bold: bold, Width: t.Flex(1)}})
	}
	d := pr.Details
	title := "GitHub"
	if d != nil && d.Author != "" {
		title += "  ·  @" + d.Author
	}
	text(title, theme.Primary, true)
	if a.prHeadChanged(a.review.ID, a.review.PR, a.review.Snapshots[a.review.Current].Head) {
		text("Newer commit on GitHub · Ctrl+R to refresh the diff", theme.Warning, false)
	}
	if d != nil {
		_, fg := d.Checks.label(theme)
		text(d.Checks.description(), fg, false)
		var facts []string
		if decision := map[string]string{"APPROVED": "Approved", "CHANGES_REQUESTED": "Changes requested", "REVIEW_REQUIRED": "Review required"}[d.Decision]; decision != "" {
			facts = append(facts, decision)
		}
		if pr.State == "OPEN" {
			if d.Mergeable == "CONFLICTING" {
				facts = append(facts, "Merge conflicts")
			} else if d.MergeState == "CLEAN" && !pr.Draft && d.Mergeable == "MERGEABLE" {
				facts = append(facts, "Ready to merge")
			} else if s := map[string]string{"BLOCKED": "Merge blocked", "BEHIND": "Behind base", "UNSTABLE": "Checks unstable"}[d.MergeState]; s != "" {
				facts = append(facts, s)
			}
			if d.AutoMerge {
				facts = append(facts, "Auto-merge on")
			}
		}
		if len(facts) > 0 {
			text(strings.Join(facts, " · "), theme.Text, false)
		}
		if len(d.Labels) > 0 {
			text(strings.Join(d.Labels, " · "), theme.TextMuted, false)
		}
		if !d.CheckedAt.IsZero() {
			text("Checked "+d.CheckedAt.Local().Format("2 Jan 15:04 MST"), theme.TextMuted, false)
		}
	}
	live := a.livePRs[a.review.ID]
	if live.unavailable && (d == nil || live.checked.After(d.CheckedAt)) {
		text("GitHub unavailable · showing saved status", theme.Warning, false)
	} else if d == nil {
		text("Checks unavailable", theme.TextMuted, false)
	}
	if d != nil && strings.TrimSpace(d.Body) != "" {
		rows = append(rows, messageDivider{theme: theme})
		text("Description", theme.Primary, true)
		rows = append(rows, markdownBody(d.Body, theme))
	}
	return rows
}
