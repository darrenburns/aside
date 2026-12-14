package app

import (
	"testing"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func requireSectionsMatchDisplayMode(tt *testing.T, a *Aside) {
	tt.Helper()
	code := 0
	for _, section := range a.sections {
		if section.Code == nil {
			continue
		}
		code++
		if a.displayMode() == DiffLayoutSideBySide {
			require.NotNil(tt, section.Code.SideBySide.Peek(), "split view needs split rows")
		} else {
			require.NotEmpty(tt, section.Code.Rendered.Peek().Lines, "unified view needs unified lines")
		}
	}
	require.NotZero(tt, code)
}

func TestSplitToggleWithSidebarDoesNotShowFalseUnifiedToast(tt *testing.T) {
	cases := []struct {
		name         string
		width        int
		sidebarRatio float64
	}{
		{name: "default sidebar at 104 cols", width: 104, sidebarRatio: 0.25},
		{name: "default sidebar at 105 cols", width: 105, sidebarRatio: 0.25},
		{name: "default sidebar at 106 cols", width: 106, sidebarRatio: 0.25},
		{name: "wide sidebar at 110 cols", width: 110, sidebarRatio: 0.40},
	}

	for _, tc := range cases {
		tt.Run(tc.name, func(tt *testing.T) {
			a := navigatorFixture(tt, 2)
			a.split.DividerPosition.Set(tc.sidebarRatio)
			p := t.NewPilot(tt, a, tc.width, 36)

			p.Press("v")
			require.Equal(tt, DiffLayoutSideBySide, a.mode.Peek())
			require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
			require.Equal(tt, 0, a.toasts.Len(), "no fallback toast when split view is active")
			require.NotContains(tt, p.ScreenText(), "showing unified")
			requireSectionsMatchDisplayMode(tt, a)
		})
	}
}

func TestSplitFallbackToastAppearsOnlyWhileUnifiedAndDismissesOnRecovery(tt *testing.T) {
	a := navigatorFixture(tt, 2)
	a.split.DividerPosition.Set(0.40)
	p := t.NewPilot(tt, a, 110, 36)

	p.Press("v")
	require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
	require.Equal(tt, 0, a.toasts.Len())
	requireSectionsMatchDisplayMode(tt, a)

	// Narrowing below 80 cols falls back to unified and shows the toast.
	a.pendingAnchorScroll = &sourceScrollTarget{Side: "new", Line: 1}
	p.Resize(70, 36)
	require.Equal(tt, DiffLayoutUnified, a.displayMode())
	require.Equal(tt, 1, a.toasts.Len())
	require.Contains(tt, p.ScreenText(), "Split view needs 80+ cols")
	requireSectionsMatchDisplayMode(tt, a)

	// Widening back above 80 cols restores split view and dismisses the stale toast.
	a.pendingAnchorScroll = &sourceScrollTarget{Side: "new", Line: 1}
	p.Resize(110, 36)
	require.Equal(tt, DiffLayoutSideBySide, a.displayMode())
	require.Equal(tt, 0, a.toasts.Len(), "fallback toast must dismiss once split view is shown")
	require.NotContains(tt, p.ScreenText(), "showing unified")
	requireSectionsMatchDisplayMode(tt, a)

	// Narrowing again shows a single toast; toggling explicitly to unified dismisses it.
	p.Resize(70, 36)
	require.Equal(tt, DiffLayoutUnified, a.displayMode())
	require.Equal(tt, 1, a.toasts.Len())

	p.Press("v")
	require.Equal(tt, DiffLayoutUnified, a.mode.Peek())
	require.Equal(tt, DiffLayoutUnified, a.displayMode())
	require.Equal(tt, 0, a.toasts.Len(), "leaving split mode dismisses fallback toast")
	require.NotContains(tt, p.ScreenText(), "showing unified")
}
