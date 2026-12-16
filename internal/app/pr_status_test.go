package app

import (
	"context"
	"strings"
	"testing"
	"time"

	t "github.com/darrenburns/terma"
	"github.com/stretchr/testify/require"
)

func TestPRChecksReportMixedAndPartialResults(tt *testing.T) {
	theme := t.ThemeData{}
	checks := summarizeChecks([]ghCheck{
		{Conclusion: "SUCCESS", Status: "COMPLETED"}, {State: "SUCCESS"},
		{State: "ERROR"}, {Conclusion: "CANCELLED"}, {State: "PENDING"},
		{Status: "IN_PROGRESS"}, {Conclusion: "SKIPPED"}, {Status: "COMPLETED"},
	})
	require.Equal(tt, &checkSummary{Passed: 2, Failed: 2, Pending: 2, Skipped: 1, Unknown: 1}, checks)
	require.Contains(tt, checks.description(), "2 failed, 2 pending, 2 passed")
	label, _ := checks.label(theme)
	require.Equal(tt, "✗ 2", label)
	require.Equal(tt, "Checks unavailable", summarizeChecks(nil).description())
	require.Equal(tt, "No checks reported", summarizeChecks([]ghCheck{}).description())
	page := make([]ghCheck, 100)
	for i := range page {
		page[i].State = "SUCCESS"
	}
	checks = summarizeChecks(page)
	label, _ = checks.label(theme)
	require.NotContains(tt, label, "✓")
	require.Contains(tt, checks.description(), "partial results")
}

func TestPRStatusLeavesDiffAndComposerAlone(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r := seedTestPRReview(tt, store, "", 42, "OPEN")
	a := NewAside(store, r, DefaultAsideInitialState())
	a.selectFile("a.go")
	a.beginFileComment()
	a.editor.SetText("Half written")
	writeMockGH(tt, `#!/bin/sh
[ "$2" = view ] || exit 1
echo '{"headRefOid":"different","url":"https://github.com/acme/widget/pull/42","state":"MERGED","author":{"login":"jane"},"body":"Review **this change**","reviewDecision":"APPROVED","statusCheckRollup":[{"conclusion":"SUCCESS"}]}'
`)
	now := time.Now()
	a.livePRs[r.ID] = fetchPRStatus(tt.Context(), *r.PR, now)
	require.True(tt, a.activeStale())
	require.False(tt, a.isReadingOpenPR())
	require.Contains(tt, strings.Split(t.RenderToPlainString(a, 96, 28), "\n")[0], "merged")
	require.True(tt, a.editing.Peek())
	require.Equal(tt, "Half written", a.editor.GetText())
	unchanged, err := store.Read(r.ID)
	require.NoError(tt, err)
	require.Equal(tt, r.Revision, unchanged.Revision)
	require.Equal(tt, r.Current, unchanged.Current)
	require.Equal(tt, "OPEN", r.PR.State)
	a.pollNextPR(tt.Context(), now.Add(time.Hour))
	require.False(tt, a.pollingPR, "a merged PR stops polling")
	// A later full refresh takes precedence over a slow status response.
	a.review.PR.Details = &PRDetails{CheckedAt: now.Add(time.Minute)}
	require.True(tt, a.isReadingOpenPR())
	require.False(tt, a.activeStale())
}

func TestPRCompatibilityWithoutCheckAccess(tt *testing.T) {
	writeMockGH(tt, `#!/bin/sh
case "$*" in
  api*) printf 'base\thead\n';;
  *baseRefOid*) echo 'Unknown JSON field: "baseRefOid"' >&2; exit 1;;
  *statusCheckRollup*) echo 'Resource not accessible' >&2;exit 1;;
  *) echo '{"headRefOid":"head","url":"https://github.com/acme/widget/pull/42","body":"description","state":"OPEN"}';;
esac
`)
	m, err := readGHPR(context.Background(), "", "42", true)
	require.NoError(tt, err)
	require.Equal(tt, "base", m.BaseRefOid)
	require.Equal(tt, "description", m.Body)
	require.Nil(tt, m.details(time.Now()).Checks)
}

func TestPRStatusOverviewAndNarrowHeader(tt *testing.T) {
	store := ReviewStore{Dir: tt.TempDir()}
	r := seedTestPRReview(tt, store, "", 42, "OPEN")
	r.Title = strings.Repeat("wide title ", 15)
	r.PR.Details = &PRDetails{Body: "A **small** change.", Author: "sam", Checks: &checkSummary{Failed: 1, Passed: 3}, Decision: "CHANGES_REQUESTED", Mergeable: "CONFLICTING"}
	a := NewAside(store, r, DefaultAsideInitialState())
	a.addMember(seedTestPRReview(tt, store, "", 43, "CLOSED"))
	header := strings.Split(t.RenderToPlainString(a, 52, 20), "\n")[0]
	for _, s := range []string{"#42", "▾", "conflict", "1/2"} {
		require.Contains(tt, header, s)
	}
	full := t.RenderToPlainString(a, 110, 36)
	for _, s := range []string{"@sam", "1 failed, 3 passed", "Changes requested", "Merge conflicts", "A small change."} {
		require.Contains(tt, full, s)
	}
	a.openSwitcher()
	require.Contains(tt, t.RenderToPlainString(a, 110, 36), "closed")
}
