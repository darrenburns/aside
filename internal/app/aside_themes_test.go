package app

import (
	"strings"
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestAsideThemesReadability(tt *testing.T) {
	for _, definition := range asideThemes {
		tt.Run(definition.Name, func(tt *testing.T) {
			theme, ok := t.GetTheme(definition.Name)
			require.True(tt, ok)
			name, err := parseThemeName(strings.ToUpper(definition.Name))
			require.NoError(tt, err)
			require.Equal(tt, definition.Name, name)
			if theme.IsLight {
				require.Contains(tt, t.LightThemeNames(), name)
			} else {
				require.Contains(tt, t.DarkThemeNames(), name)
			}
			for _, background := range []t.Color{theme.Background, theme.Surface, theme.SurfaceHover} {
				require.GreaterOrEqual(tt, theme.Text.ContrastRatio(background), 4.5, "body text")
				require.GreaterOrEqual(tt, theme.TextMuted.ContrastRatio(background), 4.5, "comment previews and secondary text")
			}
			require.GreaterOrEqual(tt, theme.SelectionText.ContrastRatio(theme.ActiveCursor), 4.5, "focused navigator row")
			palette := NewThemePalette(theme)
			for role := firstSyntaxRole; role <= lastSyntaxRole; role++ {
				style, exists := palette.StyleForRole(role)
				require.True(tt, exists)
				for _, background := range []t.Color{theme.Background, theme.Background.Blend(theme.Success, .14), theme.Background.Blend(theme.Error, .14)} {
					require.GreaterOrEqualf(tt, style.Foreground.ContrastRatio(background), 3.0, "syntax role %d on context/add/remove backgrounds", role)
				}
			}
		})
	}
}

func snapshotAsideTheme(tt *testing.T, name string) {
	tt.Helper()
	previous := t.CurrentThemeName()
	tt.Cleanup(func() {
		t.SetTheme(previous)
		t.RequestFocus("")
	})
	t.SetTheme(name)
	a := navigatorFixture(tt, 2)
	r, err := a.store.Update(a.review.ID, nil, func(r *Review) error {
		r.Threads[0].Messages[0].Body = "Handle empty names before formatting the greeting."
		r.Threads[1].Kind = "explanation"
		r.Threads[1].Messages[0].Body = "Keep the greeting consistent for existing callers."
		return nil
	})
	require.NoError(tt, err)
	a.apply(r)
	a.mode.Set(DiffLayoutSideBySide)
	a.renderActive(false)
	a.focusComment(r.Threads[0].ID)
	a.reviewSplit.SetPosition(.4)
	t.RequestFocus(filesTreeID)
	t.AssertSnapshot(tt, a, 120, 36, name+": split diff, selection gutter, comment cards and review navigator")
}

func TestSnapshotAsideMoonstone(tt *testing.T) { snapshotAsideTheme(tt, themeMoonstone) }
func TestSnapshotAsideBonsai(tt *testing.T)    { snapshotAsideTheme(tt, themeBonsai) }
func TestSnapshotAsideGarnet(tt *testing.T)    { snapshotAsideTheme(tt, themeGarnet) }
func TestSnapshotAsideKintsugi(tt *testing.T)  { snapshotAsideTheme(tt, themeKintsugi) }
func TestSnapshotAsideAmethyst(tt *testing.T)  { snapshotAsideTheme(tt, themeAmethyst) }
func TestSnapshotAsideLantern(tt *testing.T)   { snapshotAsideTheme(tt, themeLantern) }
func TestSnapshotAsidePatina(tt *testing.T)    { snapshotAsideTheme(tt, themePatina) }
func TestSnapshotAsideWashi(tt *testing.T)     { snapshotAsideTheme(tt, themeWashi) }
func TestSnapshotAsideAlpenglow(tt *testing.T) { snapshotAsideTheme(tt, themeAlpenglow) }
func TestSnapshotAsideDotonbori(tt *testing.T) { snapshotAsideTheme(tt, themeDotonbori) }
func TestSnapshotAsideNightCity(tt *testing.T) { snapshotAsideTheme(tt, themeNightCity) }
func TestSnapshotAsideSkyline(tt *testing.T)   { snapshotAsideTheme(tt, themeSkyline) }

func TestScrollbarThumbColorsStayChromeAndDifferentiateFocus(tt *testing.T) {
	names := append(append([]string{}, t.DarkThemeNames()...), t.LightThemeNames()...)
	for _, name := range names {
		theme, ok := t.GetTheme(name)
		require.True(tt, ok)
		inactive := scrollbarThumbColor(theme, false)
		active := scrollbarThumbColor(theme, true)
		require.NotEqual(tt, theme.Primary, active, "%s: focused scrollbar must stay part of chrome, not Primary", name)
		require.NotEqual(tt, inactive, active, "%s: focused and unfocused scrollbars must differ", name)
		require.NotEqual(tt, theme.ScrollbarTrack, active, "%s: focused scrollbar must differ from track", name)
		require.NotEqual(tt, theme.ScrollbarTrack, inactive, "%s: unfocused scrollbar must differ from track", name)
	}

	require.True(tt, viewerReceivesScrollKeys(viewerScrollID))
	require.True(tt, viewerReceivesScrollKeys(viewerScrollViewID))
	require.True(tt, viewerReceivesScrollKeys(editorID))
	require.True(tt, viewerReceivesScrollKeys("reply-abc"))
	require.True(tt, viewerReceivesScrollKeys("resolve-abc"))
	require.True(tt, viewerReceivesScrollKeys("collapsed-abc"))
	require.True(tt, viewerReceivesScrollKeys(overviewFocusPrefix+"start-review"))
	require.False(tt, viewerReceivesScrollKeys(""))
	require.False(tt, viewerReceivesScrollKeys(filesTreeID))
	require.False(tt, viewerReceivesScrollKeys(reviewListID))
	require.False(tt, viewerReceivesScrollKeys(filterID))
	require.False(tt, viewerReceivesScrollKeys(diffSearchID))
}
