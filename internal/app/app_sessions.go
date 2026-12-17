package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	t "github.com/darrenburns/terma"
)

const sessionsTitle = "Agent sessions"

func (a *Aside) loadRecentSessions() {
	store := a.store
	a.enqueue(&a.helpers, func() {
		entries, err := store.sessions()
		if err != nil {
			return
		}
		a.dispatch(func() {
			a.recentSessions = entries
			if a.switcher.Visible.Peek() {
				a.switcher.SetItems(a.switcherItems())
			}
		})
	})
}

func sessionItem(entry agentSession, action func()) t.CommandPaletteItem {
	return t.CommandPaletteItem{Label: entry.Label, FilterText: entry.Label + " " + entry.ID, Data: entry, Action: action}
}

func (a *Aside) sessionRow(theme t.ThemeData, entry agentSession, item t.CommandPaletteItem, active bool, match t.MatchResult) t.Widget {
	text, muted, accent := theme.Text, theme.TextMuted, theme.Accent
	row := t.Style{Width: t.Flex(1), Padding: t.EdgeInsetsXY(1, 0)}
	if active {
		row.BackgroundColor = theme.ActiveCursor
		text, muted, accent = theme.SelectionText, theme.SelectionText, theme.SelectionText
	}
	mark, status := " ", ""
	if entry.ID == a.session {
		mark, status = "▸", "current"
	} else if entry.Pending {
		mark, status = "●", "waiting"
	}
	spans := t.HighlightSpans(item.Label, match.Ranges, t.MatchHighlightStyle(theme))
	for i := range spans {
		if !spans[i].Style.Foreground.IsSet() {
			spans[i].Style.Foreground = text
		}
	}
	children := []t.Widget{
		t.Text{Content: mark, Style: t.Style{ForegroundColor: accent}},
		ellipsisText{Text: t.Text{Spans: spans, Style: t.Style{Width: t.Flex(1)}}},
	}
	width := a.termWidth.Get()
	if n := len(entry.ReviewSet); n > 1 && width >= 46 {
		children = append(children, t.Text{Content: fmt.Sprintf("%d PRs", n), Style: t.Style{ForegroundColor: muted}})
	}
	if status != "" && width >= 68 {
		children = append(children, t.Text{Content: status, Style: t.Style{ForegroundColor: accent}})
	}
	children = append(children, t.Text{Content: shortSessionID(entry.ID), Style: t.Style{ForegroundColor: muted, Bold: true}})
	return t.Row{Style: row, Spacing: 1, Children: children}
}

// Session discovery is on demand. Opening a palette never blocks on the
// filesystem and browsing reviews never polls inactive sessions.
func (a *Aside) openAgentSessions() {
	a.showSessionChoices(nil)
}

func (a *Aside) showSessionChoices(choices []agentSession) {
	a.palette.PushLevel(sessionsTitle, []t.CommandPaletteItem{{Label: "Finding sessions…", Disabled: true}})
	a.paletteNested.Set(true)
	level := a.palette.CurrentLevel()
	level.FilterState.Mode.Set(t.FilterFuzzy)
	t.RequestFocus(paletteID + "-input")
	store := a.store
	a.enqueue(&a.helpers, func() {
		entries := choices
		var err error
		if entries == nil {
			entries, err = store.sessions()
		}
		a.dispatch(func() {
			if a.palette.CurrentLevel() != level || !a.palette.Visible.Peek() {
				return
			}
			if err != nil {
				a.palette.Close()
				a.notifyError(err.Error())
				return
			}
			var items []t.CommandPaletteItem
			for _, entry := range entries {
				items = append(items, sessionItem(entry, a.paletteAction(func() {
					a.palette.SetNextFocusIDOnClose(a.focusForReview(entry.focus(a.sessionPositions[entry.ID])))
					a.attachSession(entry.ID)
				})))
			}
			if len(items) == 0 {
				items = append(items, t.CommandPaletteItem{Label: "No sessions yet — ask an agent to show a review", Disabled: true})
			}
			a.palette.SetItems(items)
		})
	})
}

func (a *Aside) attachSession(id string) {
	if id == a.session && (a.review.ID == a.sessionReviewID || a.memberIndex(a.review.ID) >= 0) {
		return
	}
	instance, position := a.instanceID, a.sessionPositions[id]
	ctx := a.lifetime
	if ctx == nil {
		ctx = context.Background()
	}
	a.enqueue(&a.helpers, func() {
		if err := a.restoreSession(ctx, instance, id, position); err != nil {
			a.dispatch(func() { a.notifyError(err.Error()) })
		}
	})
}

func (entry agentSession) focus(position string) string {
	if !entry.Pending && slices.Contains(entry.ReviewSet, position) {
		return position
	}
	return entry.ReviewID
}

// Re-read under the same lock as show so an older picker row can never
// roll back an agent's more recent stack. Like a manual worktree switch,
// this may leave a draft in its workspace for the user to return to.
func (a *Aside) restoreSession(ctx context.Context, instance, id, position string) error {
	return a.store.updateSession(ctx, id, func(entry *agentSession) error {
		if pane := sessionPane(ctx, id, instance, listControlInstances(a.store)); pane != "" {
			return fmt.Errorf("session is already open in Aside instance %q", pane)
		}
		focus := entry.focus(position)
		out := a.dispatchControl(ctx, controlRequest{
			Op: "show", Session: id, ReviewID: focus, SessionSet: entry.ReviewSet,
			Takeover: true, Force: true, fromPicker: true,
		})
		if !out.OK {
			return errors.New(out.Error)
		}
		entry.Pending = false
		return nil
	})
}
