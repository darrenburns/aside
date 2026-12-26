package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	t "github.com/darrenburns/terma"
)

const (
	paletteID             = "aside-palette"
	sidebarGradientsTitle = "Sidebar gradient"
)

func (a *Aside) openPalette() {
	if a.editing.Peek() {
		return
	}
	a.deactivateJump()
	if a.palette.Visible.Peek() {
		a.dismissPalette()
		a.palette.Close()
		return
	}
	a.palette.SetItems(a.paletteItems())
	a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
	a.paletteNested.Set(false)
	a.palette.Open()
}
func (a *Aside) openThemes() {
	if a.editing.Peek() {
		return
	}
	a.deactivateJump()
	if !a.palette.Visible.Peek() {
		a.openPalette()
	}
	a.beginThemePreview()
	a.palette.PushLevel("Themes", a.themeItems())
	a.paletteNested.Set(a.palette.IsNested())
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
	add("Comment on whole file", "C", a.beginFileComment)
	add("Submit review", "f", a.exportFeedback)
	add("Copy code or file path", "y", a.copySelectionOrPath)
	if len(a.review.Threads) > 0 {
		add("Focus review navigator", "o", func() {
			a.palette.SetNextFocusIDOnClose(reviewListID)
			a.focusReviewNavigator()
		})
	}
	if a.hasWalkthroughs() {
		if a.walkthroughVisible() {
			add("Start walkthrough", "", a.startWalkthrough)
			if a.navTab == navTabWalkthrough {
				add("Switch to Comments tab", "T", a.toggleNavTab)
			} else {
				add("Switch to Walkthrough tab", "T", a.toggleNavTab)
			}
			add("Hide walkthrough", "", a.hideWalkthrough)
		} else {
			add("Show walkthrough", "T", a.showWalkthrough)
		}
		if len(a.review.Walkthroughs) > 1 {
			items = append(items, t.CommandPaletteItem{Label: "Switch walkthrough…", Action: func() {
				a.palette.PushLevel("Walkthroughs", a.walkthroughItems())
				a.paletteNested.Set(a.palette.IsNested())
				a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
			}})
		}
	}
	add("Next comment", "]", func() { a.nextThread(1) })
	add("Previous comment", "[", func() { a.nextThread(-1) })
	if a.hideResolved.Peek() {
		add("Show resolved comments", "H", a.toggleHideResolved)
	} else {
		add("Hide resolved comments", "H", a.toggleHideResolved)
	}
	if thread, ok := a.activeThreadData(); ok {
		if thread.hasDraft() {
			add("Edit pending "+thread.draftLabel(), "e", a.beginEditDraft)
			add("Discard pending "+thread.draftLabel(), "x", a.discardDraft)
		}
		if thread.Anchor.Snapshot != a.review.Current && !thread.Anchor.IsFile() && thread.Anchor.Quote != "" {
			if a.shownOutdated[thread.ID] {
				add("Hide original code", "O", a.toggleOutdatedCode)
			} else {
				add("Show original code", "O", a.toggleOutdatedCode)
			}
		}
	}
	add("Refresh review", "Ctrl+R", a.refresh)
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
			a.paletteNested.Set(a.palette.IsNested())
			a.palette.CurrentLevel().FilterState.Mode.Set(t.FilterFuzzy)
		}})
	}
	if len(a.incoming) == 1 {
		add("Open queued "+a.incoming[0].Label, "", a.openQueuedIncoming)
	} else if len(a.incoming) > 1 {
		add("Open queued PRs…", "Ctrl+T", a.openSwitcher)
	}
	if len(a.worktrees) > 0 || len(a.reviewSet) > 0 {
		add("Switch review", "Ctrl+T", a.openSwitcher)
	}
	if len(a.reviewSet) > 1 {
		add("Previous PR in review set", "P", func() { a.stepPR(-1) })
		add("Next PR in review set", "N", func() { a.stepPR(1) })
	}
	if a.host != nil && a.host.Name() == "none" {
		items = append(items, t.CommandPaletteItem{Label: "Agent sessions…", FilterText: "Agent sessions pair with agent switch", Action: a.openAgentSessions})
		if a.session != "" {
			add("Disconnect agent session "+shortSessionID(a.session), "", func() {
				a.setAgentSession("")
				a.bump()
				a.notifyInfo("Ready for another agent")
			})
		}
	} else if a.host != nil {
		items = append(items, t.CommandPaletteItem{Label: "Pair with agent…", Action: a.openPairPicker})
	}
	if a.review.IsPR() {
		add("Open PR in GitHub", "G", a.openPRInGitHub)
		if a.review.PR != nil && a.review.PR.URL != "" {
			items = append(items, t.CommandPaletteItem{
				Label:      "Copy PR link",
				FilterText: "Copy PR link URL GitHub",
				Action:     a.paletteAction(a.copyPRLink),
			})
		}
		add("Archive review", "", a.archiveCurrentReview)
	}
	items = append(items, t.CommandPaletteItem{Divider: "Browse"})
	if a.active != "" || a.activeDir != "" {
		add("Show review overview", "", a.showOverview)
	}
	add("Jump mode", "Ctrl+O", a.activateJumpMode)
	add("Find in file", "Ctrl+F", func() {
		a.palette.SetNextFocusIDOnClose(diffSearchID)
		a.openDiffSearch()
	})
	add("Go to line", "Ctrl+G", func() {
		a.palette.SetNextFocusIDOnClose(jumpLineID)
		a.openJumpToLine()
	})
	add("Filter files", "/", func() {
		a.palette.SetNextFocusIDOnClose(filterID)
		a.keepFilterOnBlur = true
		a.openFilter()
	})
	add("Next file", "n", func() { a.nextFile(1) })
	add("Previous file", "p", func() { a.nextFile(-1) })
	add("Next unseen file", "u", a.nextUnseenFile)
	inDiff := func(action func()) func() {
		return func() { a.palette.SetNextFocusIDOnClose(viewerScrollID); action() }
	}
	add("Next hunk", "j", inDiff(func() { a.moveCursor(1, false) }))
	add("Previous hunk", "k", inDiff(func() { a.moveCursor(-1, false) }))
	if a.fileUnified != nil && a.fileUnified.hasMoves {
		add("Jump to matching move", "%", inDiff(a.followMove))
	}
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
	if len(a.review.Threads) > 0 {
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
	if t.NerdFontsEnabled() {
		add("Disable Nerd Font icons", "", func() {
			t.SetNerdFontsEnabled(false)
			a.notifyInfo("Nerd Font icons disabled")
			a.bump()
		})
	} else {
		add("Enable Nerd Font icons", "", func() {
			t.SetNerdFontsEnabled(true)
			a.notifyInfo("Nerd Font icons enabled")
			a.bump()
		})
	}
	add("Cycle intraline style", "i", a.cycleIntraline)
	items = append(items,
		t.CommandPaletteItem{Label: "Theme", Hint: "t", Action: a.openThemes},
		t.CommandPaletteItem{
			Label:         "Sidebar gradient…",
			FilterText:    "Sidebar gradient off theme",
			ChildrenTitle: sidebarGradientsTitle,
			Children:      a.sidebarGradientItems,
		},
	)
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
func (a *Aside) sidebarGradientItems() []t.CommandPaletteItem {
	current := a.sidebarGradient.Peek()
	selectGradient := func(name string) {
		a.sidebarGradient.Set(name)
		a.sidebarGradientPreview.Set("")
		a.palette.Close()
	}
	items := []t.CommandPaletteItem{
		{
			Label:       "Follow app theme",
			Description: "Use the current theme's colours",
			Current:     current == sidebarGradientTheme,
			Data:        sidebarGradientTheme,
			Action:      func() { selectGradient(sidebarGradientTheme) },
		},
		{
			Label:       "Sidebar gradient off",
			Description: "Use the plain app background",
			Current:     current == sidebarGradientOff,
			Data:        sidebarGradientOff,
			Action:      func() { selectGradient(sidebarGradientOff) },
		},
	}
	group := func(label string, names []string) {
		items = append(items, t.CommandPaletteItem{Divider: label})
		for _, name := range names {
			themeName := name
			items = append(items, t.CommandPaletteItem{
				Label:      themeDisplayName(themeName),
				FilterText: themeName + " " + themeDisplayName(themeName),
				Current:    themeName == current,
				Data:       themeName,
				Action:     func() { selectGradient(themeName) },
			})
		}
	}
	group("Dark themes", t.DarkThemeNames())
	group("Light themes", t.LightThemeNames())
	return items
}
func (a *Aside) previewTheme(item t.CommandPaletteItem) {
	a.paletteNested.Set(a.palette.IsNested())
	level := a.palette.CurrentLevel()
	if level == nil {
		a.dismissPalette()
		return
	}
	switch level.Title {
	case "Themes":
		a.sidebarGradientPreview.Set("")
		if name, ok := item.Data.(string); ok {
			a.beginThemePreview()
			t.SetTheme(name)
		}
	case sidebarGradientsTitle:
		if a.themeBeforePreview != "" {
			t.SetTheme(a.themeBeforePreview)
			a.themeBeforePreview = ""
		}
		if name, ok := item.Data.(string); ok {
			a.sidebarGradientPreview.Set(name)
		}
	default:
		a.dismissPalette()
	}
}
func (a *Aside) dismissPalette() {
	a.paletteNested.Set(false)
	a.sidebarGradientPreview.Set("")
	if a.themeBeforePreview != "" {
		t.SetTheme(a.themeBeforePreview)
		a.themeBeforePreview = ""
	}
}

func (a *Aside) openPairPicker() {
	if a.host == nil {
		a.palette.Close()
		a.notifyError(`Cannot pair: active host is "none" — run inside Herder or set launcher: hc/custom in ~/.config/aside/config.yaml`)
		return
	}
	hostName := a.host.Name()
	self := a.selfEndpoint.Endpoint
	if self == "" {
		switch hostName {
		case "none":
			a.palette.Close()
			a.notifyError(`Cannot pair: active host is "none" — run inside Herder or set launcher: hc/custom in ~/.config/aside/config.yaml`)
			return
		case "hc":
			a.palette.Close()
			a.notifyError(`Cannot pair (host: hc): HC_TERMINAL_ID is not set in this pane`)
			return
		case "custom":
			a.palette.Close()
			a.notifyError(`Cannot pair (host: custom): ASIDE_ENDPOINT is not set (also configure siblings-command in ~/.config/aside/config.yaml)`)
			return
		default:
			a.palette.Close()
			a.notifyError(fmt.Sprintf("Cannot pair (host: %s): no current terminal endpoint detected", hostName))
			return
		}
	}
	a.palette.PushLevel("Pair with agent", []t.CommandPaletteItem{{Label: "Finding terminals…", Disabled: true}})
	a.paletteNested.Set(a.palette.IsNested())
	level, w, host := a.palette.CurrentLevel(), a.workspace, a.host
	level.FilterState.Mode.Set(t.FilterFuzzy)
	t.RequestFocus(paletteID + "-input")
	load := func() {
		options, err := pairOptions(host, self)
		a.dispatch(func() {
			if a.workspace != w || a.palette.CurrentLevel() != level || (a.async() && !a.palette.Visible.Peek()) {
				return
			}
			if err != nil {
				a.palette.Close()
				a.notifyError(fmt.Sprintf("Cannot list sibling terminals (host: %s): %v", hostName, err))
				return
			}
			a.installPairOptions(hostName, self, options)
		})
	}
	if a.async() {
		go load()
	} else {
		load()
	}
}

func pairOptions(host TerminalHost, self string) ([]siblingOption, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if dh, ok := host.(detailedSiblingsHost); ok {
		return dh.DetailedSiblings(ctx, self)
	}
	siblings, err := host.Siblings(ctx, self)
	if err != nil {
		return nil, err
	}
	var options []siblingOption
	for _, ep := range siblings {
		options = append(options, siblingOption{Endpoint: ep})
	}
	return options, nil
}

func (a *Aside) installPairOptions(hostName, self string, options []siblingOption) {
	var items []t.CommandPaletteItem
	for _, opt := range options {
		if opt.Endpoint == self {
			continue
		}
		target := opt.Endpoint
		var hintParts []string
		if opt.Description != "" {
			hintParts = append(hintParts, opt.Description)
		}
		if a.owner.Host == hostName && a.owner.Endpoint == target {
			hintParts = append(hintParts, "paired")
		}
		items = append(items, t.CommandPaletteItem{
			Label: fmt.Sprintf("%s:%s", hostName, target),
			Hint:  strings.Join(hintParts, " · "),
			Action: a.paletteAction(func() {
				a.setOwner(HostEndpoint{Host: hostName, Endpoint: target})
				store, id, instance := a.store, a.review.ID, a.instanceID
				a.bump()
				a.enqueue(&a.writes, func() {
					err := store.SavePaneBinding(hostName, target, instance, self)
					if err == nil && id != "" {
						err = store.SaveReviewOwner(id, hostName, target)
					}
					a.dispatch(func() {
						if a.owner.Host != hostName || a.owner.Endpoint != target {
							return
						}
						if err != nil {
							a.notifyError("Could not save pairing: " + err.Error())
							return
						}
						a.notifySuccess(fmt.Sprintf("Paired with %s:%s", hostName, target))
					})
				})
			}),
		})
	}
	if len(items) == 0 {
		a.palette.Close()
		a.notifyInfo(fmt.Sprintf("No other terminals in this tab (host: %s, only %s found)", hostName, self))
		return
	}
	a.palette.SetItems(items)
}
