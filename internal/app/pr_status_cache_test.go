package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func statusCacheFixture(t *testing.T) (ReviewStore, parsedPRURL, PRMeta, func(string) int) {
	t.Helper()
	store := ReviewStore{Dir: t.TempDir()}
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST"} {
		t.Setenv(key, "")
	}
	cfg := t.TempDir()
	t.Setenv("GH_CONFIG_DIR", cfg)
	require.NoError(t, os.WriteFile(filepath.Join(cfg, "hosts.yml"), []byte("test"), 0600))
	require.NoError(t, os.MkdirAll(store.instancesDir(), 0700))
	for _, id := range []string{"a", "b"} {
		require.NoError(t, os.WriteFile(filepath.Join(store.instancesDir(), id+".json"), []byte("{}"), 0600))
	}
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("STATUS_CALLS", log)
	t.Setenv("VIEWER", "42")
	writeMockGH(t, `#!/bin/sh
echo "$1" >> "$STATUS_CALLS"
if [ "$1" = api ]; then
 if [ "$VIEWER" = offline ]; then echo "error connecting to api.github.com" >&2; exit 1; fi
 echo "$VIEWER"; exit 0
fi
if [ "$VIEWER" = fail ]; then echo "error connecting to api.github.com" >&2; exit 1; fi
sleep 0.05
printf '{"url":"%s","state":"OPEN","headRefOid":"bbbb","body":"private live body","reviewDecision":"APPROVED"}' "$3"
`)
	target, _ := parsePRURL("https://github.com/acme/widget/pull/7")
	meta := PRMeta{URL: target.URL, Details: &PRDetails{Body: "saved body"}}
	return store, target, meta, func(cmd string) int {
		data, err := os.ReadFile(log)
		require.NoError(t, err)
		return strings.Count(string(data), cmd+"\n")
	}
}

func TestStatusCoalescesOnlyVerifiedPanes(t *testing.T) {
	store, target, meta, count := statusCacheFixture(t)
	now := time.Now()
	var pollers [5]prStatusPoller
	var results [5]livePRStatus
	var wg sync.WaitGroup
	for i := range pollers {
		wg.Go(func() { results[i] = pollers[i].check(t.Context(), store, target, meta, now) })
	}
	wg.Wait()
	require.Equal(t, 1, count("pr"))
	require.Equal(t, 5, count("api"))
	for _, live := range results {
		require.False(t, live.unavailable)
		require.Equal(t, "bbbb", live.head)
		require.Equal(t, "APPROVED", live.meta.Details.Decision)
		require.Contains(t, []string{"saved body", "private live body"}, live.meta.Details.Body)
	}
	files, err := filepath.Glob(filepath.Join(store.Dir, "ui", "pr-status", "*", "*.json"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	data, err := os.ReadFile(files[0])
	require.NoError(t, err)
	require.NotContains(t, string(data), "body")
	require.Equal(t, "saved body", meta.Details.Body)
	p := &pollers[0]
	live := p.check(t.Context(), store, target, meta, now)
	require.Equal(t, "saved body", live.meta.Details.Body)
	require.Equal(t, 5, count("api"))
	require.Equal(t, 1, count("pr"))

	t.Setenv("VIEWER", "73")
	require.NoError(t, atomicWriteFile(ghAccountConfig(target.Host), []byte("new login"), ".cfg-*"))
	p.check(t.Context(), store, target, meta, now)
	require.Equal(t, 6, count("api"))
	require.Equal(t, 2, count("pr"), "different viewer")
	p.check(t.Context(), store, target, meta, now.Add(time.Minute))
	require.Equal(t, 3, count("pr"), "expired status")
	t.Setenv("GH_TOKEN", "test")
	p.check(t.Context(), store, target, meta, now)
	require.Equal(t, 4, count("pr"), "environment tokens bypass sharing")
	require.Equal(t, 6, count("api"))
}

func TestStatusCacheFallsBackAndHonorsOffline(t *testing.T) {
	store, target, meta, count := statusCacheFixture(t)
	run := func() livePRStatus {
		return new(prStatusPoller).check(context.Background(), store, target, meta, time.Now())
	}
	t.Setenv("VIEWER", "offline")
	require.True(t, run().offline)
	require.Equal(t, 0, count("pr"))
	t.Setenv("VIEWER", "unknown")
	require.False(t, run().unavailable)
	require.False(t, run().unavailable)
	require.Equal(t, 2, count("pr"))
	require.Equal(t, 3, count("api"))
	require.NoError(t, os.Remove(filepath.Join(store.instancesDir(), "b.json")))
	require.False(t, run().unavailable)
	require.Equal(t, 3, count("pr"))
	require.Equal(t, 3, count("api"), "no lookup for a single pane")
}
