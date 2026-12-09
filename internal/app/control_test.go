package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	terma "github.com/darrenburns/terma"
)

// fakeTerminalHost implements TerminalHost for deterministic routing tests.
type fakeTerminalHost struct {
	name          string
	self          string
	siblings      []string
	siblingsCalls int
	spawned       []fakeSpawnCall
	spawnEndpoint string
	spawnErr      error
	focused       []string
	sent          []fakeSendCall
}

type fakeSpawnCall struct {
	self  string
	argv  []string
	dir   string
	focus bool
}

type fakeSendCall struct {
	endpoint string
	text     string
}

func (f *fakeTerminalHost) Name() string {
	if f.name != "" {
		return f.name
	}
	return "hc"
}

func (f *fakeTerminalHost) Self() (string, bool) {
	return f.self, f.self != ""
}

func (f *fakeTerminalHost) Siblings(context.Context, string) ([]string, error) {
	f.siblingsCalls++
	return append([]string(nil), f.siblings...), nil
}

func (f *fakeTerminalHost) SpawnRight(_ context.Context, self string, argv []string, dir string, focus bool) (string, error) {
	f.spawned = append(f.spawned, fakeSpawnCall{self: self, argv: append([]string(nil), argv...), dir: dir, focus: focus})
	if f.spawnErr != nil {
		return "", f.spawnErr
	}
	return f.spawnEndpoint, nil
}

func (f *fakeTerminalHost) Focus(_ context.Context, endpoint string) error {
	f.focused = append(f.focused, endpoint)
	return nil
}

func (f *fakeTerminalHost) SendPrompt(_ context.Context, endpoint, text string) error {
	f.sent = append(f.sent, fakeSendCall{endpoint: endpoint, text: text})
	return nil
}

func seedTestPRReview(t *testing.T, store ReviewStore, repo string, num int, state string) *Review {
	t.Helper()
	url := "https://github.com/acme/widget/pull/" + string(rune('0'+num/10)) + string(rune('0'+num%10))
	if num < 10 {
		url = "https://github.com/acme/widget/pull/" + string(rune('0'+num))
	}
	snap := ReviewSnapshot{
		ID:   digest("snap-" + url),
		Diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n package a\n+// line\n",
		Base: "aaaa1111",
		Head: "bbbb2222",
	}
	meta := PRMeta{
		Number:  num,
		URL:     url,
		Repo:    "acme/widget",
		HeadRef: "feat/pr",
		BaseRef: "main",
		State:   state,
	}
	r, err := store.OpenPR(repo, "Fix auth", meta, snap)
	if err != nil {
		t.Fatalf("seed PR %d: %v", num, err)
	}
	return r
}

func TestParseHerdrAppPanesAndSplitTerminal(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int
	}{
		{
			name: "real herdr-app spaces tabs terminals",
			raw: `{
				"spaces": [{
					"id": "sp1", "name": "aside", "folder": "/tmp/aside", "active": true,
					"tabs": [{
						"id": "tab1", "name": "1", "active": true, "settled": false,
						"terminals": [
							{"terminal": "t1", "pane": "p1", "status": "idle", "app": "claude", "name": "fix login", "sub_agents": []},
							{"terminal": "t2", "pane": "p2", "status": "working", "app": null, "name": "aside", "sub_agents": []}
						]
					}]
				}],
				"recent": []
			}`,
			want: 2,
		},
		{
			name: "flat array",
			raw:  `[{"id":"p1","tab":"tab1","terminal":"t1"},{"id":"p2","tab":"tab1","terminal":"t2"}]`,
			want: 2,
		},
		{
			name: "nested tabs",
			raw:  `{"tabs":[{"id":"tab1","panes":[{"id":"p1","terminal":"t1"},{"id":"p2","terminal":"t2"}]}]}`,
			want: 2,
		},
		{
			name: "nested windows",
			raw:  `{"windows":[{"id":"w1","tabs":[{"id":"tab1","panes":[{"pane_id":"p1","terminal_id":"t1"}]}]}]}`,
			want: 1,
		},
	}
	for _, tc := range cases {
		panes, err := parseHerdrAppPanes([]byte(tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(panes) != tc.want {
			t.Fatalf("%s: got %d panes, want %d", tc.name, len(panes), tc.want)
		}
	}
	// Real herdr-app pane.split returns {"pane": "p15", "terminal": "t9"} where pane is a string.
	if got := parseHerdrAppSplitTerminal([]byte(`{"pane":"p15","terminal":"t9"}`)); got != "t9" {
		t.Fatalf("parseHerdrAppSplitTerminal(real) = %q, want t9", got)
	}
	if got := parseHerdrAppSplitTerminal([]byte(`{"result":{"pane":{"terminal":"t9"}}}`)); got != "t9" {
		t.Fatalf("parseHerdrAppSplitTerminal(nested) = %q, want t9", got)
	}
}

func TestHCHostCLIAdapterAndUnsetsHCTerminalIDOnSend(t *testing.T) {
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "calls.log")

	herdrApp := filepath.Join(binDir, "herdr-app")
	herdrAppScript := `#!/bin/sh
echo "herdr-app $*" >> "` + logPath + `"
if [ "$1" = "ls" ]; then
  echo '{"spaces":[{"id":"sp1","name":"aside","tabs":[{"id":"tab1","name":"1","active":true,"terminals":[{"terminal":"t1","pane":"pane-1","status":"idle","app":"claude","name":null,"sub_agents":[]},{"terminal":"t2","pane":"pane-2","status":"working","app":null,"name":"aside","sub_agents":[]}]},{"id":"tab2","name":"2","active":false,"terminals":[{"terminal":"t3","pane":"pane-3","status":"idle","app":"claude","name":null,"sub_agents":[]}]}]}],"recent":[]}'
  exit 0
fi
if [ "$1" = "do" ] && [ "$2" = "pane.split" ]; then
  echo '{"pane":"pane-9","terminal":"t9"}'
  exit 0
fi
echo '{"ok":true}'
`
	if err := os.WriteFile(herdrApp, []byte(herdrAppScript), 0755); err != nil {
		t.Fatal(err)
	}

	hcScriptPath := filepath.Join(binDir, "hc")
	hcScript := `#!/bin/sh
echo "hc_env=${HC_TERMINAL_ID:-UNSET} $*" >> "` + logPath + `"
`
	if err := os.WriteFile(hcScriptPath, []byte(hcScript), 0755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HC_TERMINAL_ID", "t1")

	h := hcHost{}
	if id, ok := h.Self(); !ok || id != "t1" {
		t.Fatalf("Self = (%q, %v), want (t1, true)", id, ok)
	}
	siblings, err := h.Siblings(context.Background(), "t1")
	if err != nil {
		t.Fatalf("Siblings: %v", err)
	}
	if strings.Join(siblings, ",") != "t1,t2" {
		t.Fatalf("Siblings = %v, want [t1 t2] (tab2 t3 must be excluded)", siblings)
	}
	detailed, err := h.DetailedSiblings(context.Background(), "t1")
	if err != nil {
		t.Fatalf("DetailedSiblings: %v", err)
	}
	if len(detailed) != 2 || detailed[0].Description != "claude · idle" || detailed[1].Description != "aside · working" {
		t.Fatalf("DetailedSiblings = %+v, want claude · idle and aside · working", detailed)
	}
	spawned, err := h.SpawnRight(context.Background(), "t1", []string{"aside", "--review", "pr-1"}, "/tmp/repo", false)
	if err != nil || spawned != "t9" {
		t.Fatalf("SpawnRight = (%q, %v), want (t9, nil)", spawned, err)
	}
	if err := h.Focus(context.Background(), "t9"); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	if err := h.SendPrompt(context.Background(), "t1", "Review submitted"); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}

	rawLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(rawLog)
	if !strings.Contains(logText, `"direction":"right"`) || !strings.Contains(logText, `"pane":"pane-1"`) {
		t.Fatalf("expected pane.split JSON payload with pane-1 and direction right, got:\n%s", logText)
	}
	// herdr-app strictly rejects unknown args on pane.split (cwd, focus, env).
	if strings.Contains(logText, `"cwd":`) || strings.Contains(logText, `"focus":`) || strings.Contains(logText, `"env":`) {
		t.Fatalf("pane.split must not send unsupported cwd/focus/env fields:\n%s", logText)
	}
	// focus=false should restore focus to caller pane-1.
	if !strings.Contains(logText, `pane.focus {"pane":"pane-1"}`) {
		t.Fatalf("expected focus=false to restore focus to pane-1, got:\n%s", logText)
	}
	if !strings.Contains(logText, `"terminal":"t9"`) {
		t.Fatalf("expected pane.focus payload for t9, got:\n%s", logText)
	}
	if !strings.Contains(logText, "hc_env=UNSET send t1 Review submitted") {
		t.Fatalf("expected hc send with HC_TERMINAL_ID unset, got:\n%s", logText)
	}
}

func TestPairPickerDiagnosticsAndDescriptions(t *testing.T) {
	a := appFixture(t)

	// 1. Active host is none -> explains active host and config path.
	a.host = noneHost{}
	a.selfEndpoint = HostEndpoint{}
	a.openPairPicker()
	if got := a.status.Peek(); !strings.Contains(got, `active host is "none"`) || !strings.Contains(got, "config.yaml") {
		t.Fatalf("noneHost pair status = %q, want active host and config hint", got)
	}

	// 2. Host is hc but HC_TERMINAL_ID unset -> explains missing env var.
	a.host = hcHost{}
	a.selfEndpoint = HostEndpoint{}
	a.openPairPicker()
	if got := a.status.Peek(); !strings.Contains(got, "HC_TERMINAL_ID") {
		t.Fatalf("hc unset env pair status = %q, want HC_TERMINAL_ID hint", got)
	}

	// 3. Host is custom without siblings-command -> explains active host and config option.
	a.host = customHost{cfg: hostConfig{Launcher: "custom"}}
	a.selfEndpoint = HostEndpoint{Host: "custom", Endpoint: "pane-1"}
	a.openPairPicker()
	if got := a.status.Peek(); !strings.Contains(got, "siblings-command") {
		t.Fatalf("custom host pair status = %q, want siblings-command hint", got)
	}

	// 4. Real herdr-app ls output lists sibling with app/status hint.
	binDir := t.TempDir()
	herdrApp := filepath.Join(binDir, "herdr-app")
	script := `#!/bin/sh
echo '{"spaces":[{"id":"sp1","tabs":[{"id":"tab1","terminals":[{"terminal":"t1","pane":"p1","status":"idle","app":"claude","name":null},{"terminal":"t2","pane":"p2","status":"working","app":null,"name":"aside"}]}]}]}'
`
	if err := os.WriteFile(herdrApp, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	a.host = hcHost{}
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "t2"}
	a.openPairPicker()
	lvl := a.palette.CurrentLevel()
	if lvl == nil || len(lvl.Items) != 1 || lvl.Items[0].Label != "hc:t1" || lvl.Items[0].Hint != "claude · idle" {
		t.Fatalf("pair picker items = %+v, want single hc:t1 with hint 'claude · idle'", lvl)
	}
}

func TestControlRoutingTabIsolationPairingHandoverAndQueueing(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	pr42 := seedTestPRReview(t, store, "", 42, "OPEN")
	pr77 := seedTestPRReview(t, store, "", 77, "OPEN")
	pr88 := seedTestPRReview(t, store, "", 88, "OPEN")
	prMerged := seedTestPRReview(t, store, "", 19, "MERGED")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Tab 1: Aside lives in hc:t2, initially viewing open PR #42, paired to agent hc:t1.
	a := NewAside(store, pr42, DefaultAsideInitialState())
	a.instanceID = "tab1-aside"
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "t2"}
	a.owner = HostEndpoint{Host: "hc", Endpoint: "t1"}
	a.WatchControl(ctx)
	if a.control == nil {
		t.Fatal("expected control server to start")
	}
	defer a.control.Close()
	if err := store.SavePaneBinding("hc", "t1", a.instanceID, "t2"); err != nil {
		t.Fatal(err)
	}

	// 1. Tab 2 agent (hc:t3) has NO Aside in its tab -> MUST NOT hijack Tab 1's t2; must spawn right!
	tab2Host := &fakeTerminalHost{name: "hc", self: "t3", siblings: []string{"t3"}, spawnEndpoint: "t4"}
	res := showReviewInUI(ctx, store, pr77, ShowOptions{Host: tab2Host, AsideBin: "/usr/local/bin/aside"})
	if res.Action != "spawned" || res.Endpoint != "t4" {
		t.Fatalf("Tab 2 should spawn its own sibling Aside, got %+v", res)
	}
	if len(tab2Host.spawned) != 1 || tab2Host.spawned[0].self != "t3" {
		t.Fatalf("expected 1 SpawnRight call for t3, got %+v", tab2Host.spawned)
	}
	if owner, ok := store.OwnerForReview(pr77.ID); !ok || owner.Host != "hc" || owner.Endpoint != "t3" {
		t.Fatalf("expected review owner for PR #77 to be hc:t3, got %+v (%v)", owner, ok)
	}

	// 2. Tab 1 agent (hc:t1) calls show for PR #77 -> verifies persisted binding
	// is still in Tab 1 via Siblings, and because Aside is reading open PR #42,
	// PR #77 queues instead of hijacking!
	tab1Host := &fakeTerminalHost{name: "hc", self: "t1", siblings: []string{"t1", "t2"}}
	res = showReviewInUI(ctx, store, pr77, ShowOptions{Host: tab1Host})
	if res.Action != "queued" {
		t.Fatalf("expected queued while reading open PR #42, got %+v", res)
	}
	if tab1Host.siblingsCalls != 1 {
		t.Fatalf("expected Siblings verification for persisted pairing, got %d calls", tab1Host.siblingsCalls)
	}
	if a.review.ID != pr42.ID {
		t.Fatalf("Aside should still be on PR #42, got %s", a.review.ID)
	}
	rendered := terma.RenderToPlainString(a, 120, 20)
	if !strings.Contains(rendered, "▸ PR #77 ready") {
		t.Fatalf("expected queued PR alert in header, got:\n%s", rendered)
	}

	// Queue a second PR (#88) -> multi-slot header shows "▸ 2 PRs ready".
	res = showReviewInUI(ctx, store, pr88, ShowOptions{Host: tab1Host})
	if res.Action != "queued" || len(a.incoming) != 2 {
		t.Fatalf("expected 2 queued PRs, got action=%s incoming=%+v", res.Action, a.incoming)
	}
	rendered = terma.RenderToPlainString(a, 120, 20)
	if !strings.Contains(rendered, "▸ 2 PRs ready") {
		t.Fatalf("expected multi-PR queued alert, got:\n%s", rendered)
	}

	// 3. Automatic handover: PR #19 is MERGED (session done), t1 exits Tab 1, new agent t5 starts in Tab 1.
	a.openReviewInPlace(prMerged)
	_ = terma.RenderToPlainString(a, 120, 20)
	tab1NewAgent := &fakeTerminalHost{name: "hc", self: "t5", siblings: []string{"t5", "t2"}}
	res = showReviewInUI(ctx, store, pr88, ShowOptions{Host: tab1NewAgent, Focus: true})
	if res.Action != "switched" || !res.Focused {
		t.Fatalf("expected automatic handover switch + focus on merged PR, got %+v", res)
	}
	if a.review.ID != pr88.ID {
		t.Fatalf("expected Aside to switch to PR #88, got %s", a.review.ID)
	}
	if a.owner.Endpoint != "t5" {
		t.Fatalf("expected Aside owner to hand over to t5, got %+v", a.owner)
	}
	if owner, ok := store.OwnerForAside(a.instanceID, "hc", "t2"); !ok || owner.Endpoint != "t5" {
		t.Fatalf("expected bindings.json pane owner to update to t5, got %+v (%v)", owner, ok)
	}
	_ = terma.RenderToPlainString(a, 120, 20) // Drain pending focus before snapshot tests.
}

func TestShowCLILongSocketPathAndConfigPreservation(t *testing.T) {
	// Verify long data dir path (>95 bytes) still works via TempDir socket fallback.
	longDir := filepath.Join(t.TempDir(), strings.Repeat("nested-aside-data-dir-", 4))
	store := ReviewStore{Dir: longDir}
	pr42 := seedTestPRReview(t, store, "", 42, "OPEN")
	pr77 := seedTestPRReview(t, store, "", 77, "OPEN")
	if got := instanceSocketPath(store, "inst-long"); len(got) > 95 {
		t.Fatalf("instanceSocketPath exceeded 95 bytes: %d (%q)", len(got), got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := NewAside(store, pr42, DefaultAsideInitialState())
	a.instanceID = "inst-long"
	a.WatchControl(ctx)
	if a.control == nil {
		t.Fatal("expected control server with long data dir to start")
	}
	defer a.control.Close()

	// Exercise `aside show --id <id> --force` via CLI against the running instance.
	t.Setenv("ASIDE_DATA_DIR", longDir)
	t.Setenv("HC_TERMINAL_ID", "")
	t.Setenv("HC_SESSION", "")
	t.Setenv("HC_SOCKET", "")
	var out, errOut bytes.Buffer
	if err := run([]string{"show", "--id", pr77.ID, "--force", "--no-config"}, strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("aside show failed: %v (stderr: %s)", err, errOut.String())
	}
	var res ShowResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode show output: %v\n%s", err, out.String())
	}
	if res.Action != "switched" || res.ReviewID != pr77.ID || a.review.ID != pr77.ID {
		t.Fatalf("unexpected show result %+v (active=%s)", res, a.review.ID)
	}
	_ = terma.RenderToPlainString(a, 100, 20) // Drain pending focus.

	// Verify saveStartupConfig preserves new launcher/reuse-scope/auto-apply-updates keys.
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	initialYAML := "launcher: custom\nopen-command: echo {{review_id}}\nsend-command: echo {{text}}\nreuse-scope: global\nauto-apply-updates: false\n"
	if err := os.WriteFile(cfgPath, []byte(initialYAML), 0644); err != nil {
		t.Fatal(err)
	}
	wrap := false
	if err := saveStartupConfig(cfgPath, startupConfig{Wrap: &wrap}); err != nil {
		t.Fatalf("saveStartupConfig: %v", err)
	}
	reloaded, err := readStartupConfig(cfgPath, true)
	if err != nil {
		t.Fatalf("readStartupConfig: %v", err)
	}
	if reloaded.Launcher == nil || *reloaded.Launcher != "custom" || reloaded.ReuseScope == nil || *reloaded.ReuseScope != "global" || reloaded.AutoApplyUpdates == nil || *reloaded.AutoApplyUpdates {
		t.Fatalf("saveStartupConfig dropped host keys: %+v", reloaded)
	}
}

func TestCrossTabBindingNeverHijacksOtherTabAndMissingHCTerminalIDUsesVisibleTab(t *testing.T) {
	store := ReviewStore{Dir: t.TempDir()}
	pr42 := seedTestPRReview(t, store, "", 42, "OPEN")
	pr77 := seedTestPRReview(t, store, "", 77, "OPEN")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Aside lives in hc:t2 (Space 1, Tab 1).
	a := NewAside(store, pr42, DefaultAsideInitialState())
	a.instanceID = "tab1-aside"
	a.selfEndpoint = HostEndpoint{Host: "hc", Endpoint: "t2"}
	a.owner = HostEndpoint{Host: "hc", Endpoint: "t1"}
	a.WatchControl(ctx)
	if a.control == nil {
		t.Fatal("expected control server to start")
	}
	defer a.control.Close()

	// Stale cross-tab binding: hc:t1 used to be paired with t2, but t1 is now in
	// a tab without t2 (e.g. pane moved or hc recycled terminal IDs).
	if err := store.SavePaneBinding("hc", "t1", a.instanceID, "t2"); err != nil {
		t.Fatal(err)
	}
	movedHost := &fakeTerminalHost{name: "hc", self: "t1", siblings: []string{"t1"}, spawnEndpoint: "t9"}
	res := showReviewInUI(ctx, store, pr77, ShowOptions{Host: movedHost, AsideBin: "/usr/local/bin/aside"})
	if res.Action != "spawned" || res.Endpoint != "t9" {
		t.Fatalf("stale cross-tab binding must spawn in caller's tab instead of reusing other tab, got %+v", res)
	}
	if a.review.ID != pr42.ID || len(a.incoming) != 0 {
		t.Fatalf("other tab's Aside must stay untouched, got review=%s incoming=%d", a.review.ID, len(a.incoming))
	}
	// The stale cross-tab binding should have been replaced with the new sibling t9.
	bindings := store.LoadBindings()
	if pb := bindings.Panes["hc:t1"]; pb.AsideEndpoint != "t9" {
		t.Fatalf("expected hc:t1 binding updated to new same-tab pane t9, got %+v", pb)
	}

	// Now test missing HC_TERMINAL_ID (e.g. MCP/daemon stripped env var) while
	// herdr-app is open on Tab 2 (t3, pane-3) and Aside t2 is in hidden Tab 1.
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "herdr.log")
	statusFile := filepath.Join(binDir, "status.json")
	if err := os.WriteFile(statusFile, []byte(`{"space":"sp1","tab":"tab2","focused_pane":"pane-3","agent":"t3"}`), 0600); err != nil {
		t.Fatal(err)
	}
	herdrApp := filepath.Join(binDir, "herdr-app")
	herdrScript := `#!/bin/sh
echo "herdr-app $*" >> "` + logPath + `"
if [ "$1" = "ls" ]; then
  echo '{"spaces":[{"id":"sp1","name":"one","active":true,"tabs":[{"id":"tab1","name":"1","active":false,"terminals":[{"terminal":"t1","pane":"pane-1","app":"claude","sub_agents":[{"terminal":"t15","app":"claude"}]},{"terminal":"t2","pane":"pane-2","name":"aside"}]},{"id":"tab2","name":"2","active":true,"terminals":[{"terminal":"t3","pane":"pane-3","app":"claude"}]}]},{"id":"sp2","name":"two","active":false,"tabs":[{"id":"tab1","name":"1","active":true,"terminals":[{"terminal":"t4","pane":"pane-4","app":"claude"}]}]}]}'
  exit 0
fi
if [ "$1" = "status" ]; then
  cat "` + statusFile + `"
  exit 0
fi
if [ "$1" = "do" ] && [ "$2" = "pane.split" ]; then
  echo '{"pane":"pane-12","terminal":"t12"}'
  exit 0
fi
echo '{"ok":true}'
`
	if err := os.WriteFile(herdrApp, []byte(herdrScript), 0755); err != nil {
		t.Fatal(err)
	}
	hcScript := `#!/bin/sh
if [ "$1" = "get" ] && [ "$2" = "--json" ] && [ "$3" = "t16" ]; then
  echo '{"address":"t16","parent":"t3"}'
  exit 0
fi
echo '{}'
`
	if err := os.WriteFile(filepath.Join(binDir, "hc"), []byte(hcScript), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HC_TERMINAL_ID", "")
	t.Setenv("HC_SESSION", "")
	t.Setenv("HC_SOCKET", "")

	// 1. Visible tab is tab2 (no Aside) -> MUST NOT hijack t2 in tab1; must split pane-3 right!
	res = showReviewInUI(ctx, store, pr77, ShowOptions{AsideBin: "/usr/local/bin/aside"})
	if res.Action != "spawned" || res.Endpoint != "t12" {
		t.Fatalf("missing HC_TERMINAL_ID with active tab2 should spawn right in tab2, got %+v", res)
	}
	rawLog, _ := os.ReadFile(logPath)
	if !strings.Contains(string(rawLog), `"pane":"pane-3"`) || !strings.Contains(string(rawLog), `"direction":"right"`) {
		t.Fatalf("expected pane.split on visible tab2's pane-3, got:\n%s", string(rawLog))
	}

	// 2. Visible tab is tab1 (which DOES contain Aside t2) -> reuses t2!
	if err := os.WriteFile(statusFile, []byte(`{"space":"sp1","tab":"tab1","focused_pane":"pane-1","agent":"t1"}`), 0600); err != nil {
		t.Fatal(err)
	}
	res = showReviewInUI(ctx, store, pr77, ShowOptions{AsideBin: "/usr/local/bin/aside"})
	if res.Action != "queued" || res.Endpoint != "t2" {
		t.Fatalf("visible tab1 containing Aside t2 should reuse t2, got %+v", res)
	}

	// 3. Space-scoped tab IDs: sp2/tab1 (t4) must NOT treat sp1/tab1 (t1, t2) as siblings.
	h := hcHost{}
	sp2Sibs, err := h.Siblings(ctx, "t4")
	if err != nil {
		t.Fatalf("Siblings(t4): %v", err)
	}
	if strings.Join(sp2Sibs, ",") != "t4" {
		t.Fatalf("sp2/tab1 siblings = %v, want only [t4] (must not collide with sp1/tab1)", sp2Sibs)
	}

	// 4. Nested sub_agent (t15 under t1) resolves to sp1/tab1 and splits pane-1.
	subSibs, err := h.Siblings(ctx, "t15")
	if err != nil {
		t.Fatalf("Siblings(t15): %v", err)
	}
	if strings.Join(subSibs, ",") != "t1,t2" {
		t.Fatalf("sub_agent t15 siblings = %v, want [t1 t2]", subSibs)
	}

	// 5. Child hc terminal (t16 -> parent t3) resolves to sp1/tab2 and splits pane-3.
	childSibs, err := h.Siblings(ctx, "t16")
	if err != nil {
		t.Fatalf("Siblings(t16): %v", err)
	}
	if strings.Join(childSibs, ",") != "t3" {
		t.Fatalf("child terminal t16 siblings = %v, want [t3]", childSibs)
	}
}
