package app

import (
	"context"
	"fmt"
	"time"

	t "github.com/darrenburns/terma"
)

const paletteID = "aside-palette"

func (a *Aside) openPalette() {
	if a.editing.Peek() {
		return
	}
	if a.palette.Visible.Peek() {
		a.dismissPalette()
		a.palette.Close()
		return
	}
	a.palette.SetItems(a.paletteItems())
	a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	a.palette.Open()
}
func (a *Aside) openThemes() {
	if a.editing.Peek() {
		return
	}
	if !a.palette.Visible.Peek() {
		a.openPalette()
	}
	a.beginThemePreview()
	a.palette.PushLevel("Themes", a.themeItems())
	a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	for i, item := range a.palette.CurrentLevel().Items {
		if name, ok := item.Data.(string); ok && name == t.CurrentThemeName() {
			a.palette.CurrentLevel().ListState.SelectIndex(i)
			a.palette.CurrentLevel().ScrollState.Offset.Set(i)
			break
		}
	}
	t.RequestFocus(paletteID + "-input")
}
func (a *Aside) paletteAction(action func()) func() {
	return func() {
		a.dismissPalette()
		a.palette.Close()
		action()
		// Closing restores the palette's previous focus after this handler, so an
		// editor or confirmation opened by the action must claim it explicitly.
		if a.editing.Peek() {
			a.palette.SetNextFocusIDOnClose(editorID)
		} else if a.discarding != "" {
			a.palette.SetNextFocusIDOnClose("discard-confirm-" + a.discarding)
		}
	}
}
func (a *Aside) paletteItems() []t.CommandPaletteItem {
	items := []t.CommandPaletteItem{}
	add := func(label, key string, action func()) {
		items = append(items, t.CommandPaletteItem{Label: label, Hint: key, Action: a.paletteAction(action)})
	}
	add("Comment on selected code", "c", a.beginComment)
	add("Submit review", "f", a.exportFeedback)
	add("Copy code or file path", "y", a.copySelectionOrPath)
	if a.reviewList.ItemCount() > 0 {
		add("Focus review navigator", "o", func() {
			a.palette.SetNextFocusIDOnClose(reviewListID)
			a.focusReviewNavigator()
		})
	}
	add("Next comment", "]", func() { a.nextThread(1) })
	add("Previous comment", "[", func() { a.nextThread(-1) })
	if a.hideResolved.Peek() {
		add("Show resolved comments", "H", a.toggleHideResolved)
	} else {
		add("Hide resolved comments", "H", a.toggleHideResolved)
	}
	if thread, ok := a.activeThreadData(); ok {
		if !thread.Submitted {
			add("Edit pending comment", "e", a.beginEditDraft)
			add("Discard pending comment", "x", a.discardDraft)
		}
		if thread.Anchor.Snapshot != a.review.Current {
			if a.shownOutdated[thread.ID] {
				add("Hide original code", "O", a.toggleOutdatedCode)
			} else {
				add("Show original code", "O", a.toggleOutdatedCode)
			}
		}
	}
	add("Refresh review", "r", a.refresh)
	items = append(items, t.CommandPaletteItem{Divider: "Context and snapshots"})
	if a.wholeFile[a.active] {
		add("Show only the changes", "z", a.toggleWholeFile)
	} else {
		add("Show the whole file", "z", a.toggleWholeFile)
	}
	if a.compareFrom != "" {
		add("Stop comparing snapshots", "s", a.toggleCompare)
	} else if len(a.review.Snapshots) > 1 {
		add("Compare with last snapshot", "s", a.toggleCompare)
	}
	if snapshots := a.snapshotItems(); len(snapshots) > 0 {
		items = append(items, t.CommandPaletteItem{Label: "Compare with an earlier snapshot…", Action: func() {
			a.palette.PushLevel("Snapshots", a.snapshotItems())
			a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
		}})
	}
	if len(a.incoming) == 1 {
		add("Open queued "+a.incoming[0].Label, "", a.openQueuedIncoming)
	} else if len(a.incoming) > 1 {
		add("Open queued PRs…", "Ctrl+R", a.openSwitcher)
	}
	if len(a.worktrees) > 0 {
		add("Switch review", "Ctrl+R", a.openSwitcher)
	}
	if a.host != nil && a.selfEndpoint.Endpoint != "" {
		items = append(items, t.CommandPaletteItem{Label: "Pair with agent…", Action: a.openPairPicker})
	}
	if a.review.IsPR() {
		add("Open PR in GitHub", "G", a.openPRInGitHub)
		add("Archive review", "", a.archiveCurrentReview)
	}
	items = append(items, t.CommandPaletteItem{Divider: "Browse"})
	add("Find in file", "Ctrl+F", func() {
		a.palette.SetNextFocusIDOnClose(diffSearchID)
		a.openDiffSearch()
	})
	add("Go to line", "Ctrl+G", func() {
		a.palette.SetNextFocusIDOnClose(jumpLineID)
		a.openJumpToLine()
	})
	add("Filter files", "/", a.openFilter)
	add("Next file", "n", func() { a.nextFile(1) })
	add("Previous file", "p", func() { a.nextFile(-1) })
	add("Next unseen file", "u", a.nextUnseenFile)
	inDiff := func(action func()) func() {
		return func() { a.palette.SetNextFocusIDOnClose(viewerScrollID); action() }
	}
	add("Next hunk", "j", inDiff(func() { a.moveCursor(1, false) }))
	add("Previous hunk", "k", inDiff(func() { a.moveCursor(-1, false) }))
	if a.largeDiffHidden(a.files[a.active]) {
		add("Show large diff", "Enter", inDiff(func() { a.revealLargeDiff() }))
	} else {
		add("Toggle hunk / line cursor", "Enter", inDiff(a.toggleCursorMode))
	}
	add("Toggle all / changed files", "a", a.toggleAllFiles)
	add("Toggle file seen", "m", a.markSeen)
	add("Clear all seen marks", "M", a.clearSeen)
	items = append(items, t.CommandPaletteItem{Divider: "Layout and appearance"})
	add("Toggle sidebar", "b", a.toggleSidebar)
	add("Resize sidebar", "d", func() {
		a.sidebarVisible.Set(true)
		a.dividerActive.Set(true)
		a.palette.SetNextFocusIDOnClose("aside-split")
		t.RequestFocus("aside-split")
	})
	if a.reviewList.ItemCount() > 0 {
		add("Resize review navigator", "", a.resizeReviewNavigator)
	}
	add("Toggle split / unified", "v", a.toggleLayout)
	add("Reset pane split", "50:50", func() { a.diffRatio.Set(.5) })
	add("Toggle line wrap", "w", a.toggleWrap)
	if a.ignoreWhitespace.Peek() {
		add("Show whitespace changes", "W", a.toggleIgnoreWhitespace)
	} else {
		add("Ignore whitespace changes (-w)", "W", a.toggleIgnoreWhitespace)
	}
	add("Toggle +/- symbols", "", func() { a.hideSigns.Update(func(v bool) bool { return !v }) })
	add("Cycle intraline style", "i", a.cycleIntraline)
	items = append(items, t.CommandPaletteItem{Label: "Theme", Hint: "t", Action: a.openThemes})
	add("Save view settings as defaults", "", a.saveCurrentDefaults)
	return items
}
func (a *Aside) toggleAllFiles() {
	a.allFiles.Update(func(v bool) bool { return !v })
	a.rebuildFiles()
	a.bump()
}
func (a *Aside) beginThemePreview() {
	if a.themeBeforePreview == "" {
		a.themeBeforePreview = t.CurrentThemeName()
	}
}
func (a *Aside) themeItems() []t.CommandPaletteItem {
	items := []t.CommandPaletteItem{}
	group := func(label string, names []string) {
		items = append(items, t.CommandPaletteItem{Divider: label})
		for _, name := range names {
			hint := ""
			if name == a.themeBeforePreview {
				hint = "current"
			}
			items = append(items, t.CommandPaletteItem{Label: themeDisplayName(name), FilterText: name + " " + themeDisplayName(name), Hint: hint, Data: name, Action: func() { t.SetTheme(name); a.themeBeforePreview = ""; a.palette.Close() }})
		}
	}
	group("Dark themes", t.DarkThemeNames())
	group("Light themes", t.LightThemeNames())
	return items
}
func (a *Aside) previewTheme(item t.CommandPaletteItem) {
	if a.palette.CurrentLevel().Title != "Themes" {
		a.dismissPalette()
		return
	}
	if name, ok := item.Data.(string); ok {
		a.beginThemePreview()
		t.SetTheme(name)
	}
}
func (a *Aside) dismissPalette() {
	if a.themeBeforePreview != "" {
		t.SetTheme(a.themeBeforePreview)
		a.themeBeforePreview = ""
	}
}

func (a *Aside) openPairPicker() {
	if a.host == nil || a.selfEndpoint.Endpoint == "" {
		a.palette.Close()
		a.status.Set("No terminal host available for pairing")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	siblings, err := a.host.Siblings(ctx, a.selfEndpoint.Endpoint)
	if err != nil {
		a.palette.Close()
		a.status.Set(fmt.Sprintf("Could not list tab terminals: %v", err))
		return
	}
	var items []t.CommandPaletteItem
	for _, ep := range siblings {
		if ep == a.selfEndpoint.Endpoint {
			continue
		}
		target := ep
		hint := ""
		if a.owner.Host == a.host.Name() && a.owner.Endpoint == target {
			hint = "paired"
		}
		items = append(items, t.CommandPaletteItem{
			Label: fmt.Sprintf("%s:%s", a.host.Name(), target),
			Hint:  hint,
			Action: a.paletteAction(func() {
				a.owner = HostEndpoint{Host: a.host.Name(), Endpoint: target}
				_ = a.store.SavePaneBinding(a.host.Name(), target, a.instanceID, a.selfEndpoint.Endpoint)
				if a.review != nil {
					_ = a.store.SaveReviewOwner(a.review.ID, a.host.Name(), target)
				}
				a.syncControlInfo()
				a.status.Set(fmt.Sprintf("Paired with %s:%s", a.host.Name(), target))
			}),
		})
	}
	if len(items) == 0 {
		a.palette.Close()
		a.status.Set("No sibling terminals found in this tab")
		return
	}
	a.palette.PushLevel("Pair with agent", items)
	a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	t.RequestFocus(paletteID + "-input")
}
