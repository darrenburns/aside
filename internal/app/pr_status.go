package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Capture only a summary of check contexts. In particular, URLs, log messages
// and potentially hundreds of job names don't belong in every saved review.
type PRDetails struct {
	Author     string        `json:"author,omitempty"`
	Body       string        `json:"body,omitempty"`
	Decision   string        `json:"decision,omitempty"`
	Mergeable  string        `json:"mergeable,omitempty"`
	MergeState string        `json:"merge_state,omitempty"`
	AutoMerge  bool          `json:"auto_merge,omitempty"`
	Labels     []string      `json:"labels,omitempty"`
	Checks     *checkSummary `json:"checks,omitempty"`
	CheckedAt  time.Time     `json:"checked_at"`
}

type checkSummary struct {
	Passed  int  `json:"passed"`
	Failed  int  `json:"failed"`
	Pending int  `json:"pending"`
	Skipped int  `json:"skipped"`
	Unknown int  `json:"unknown"`
	Partial bool `json:"partial,omitempty"`
}

type ghCheck struct {
	Status     string
	Conclusion string
	State      string
}

func summarizeChecks(checks []ghCheck) *checkSummary {
	if checks == nil {
		return nil
	}
	// gh pr view can return only the first page. Never infer all-green
	// from a full page, even when every returned check succeeded.
	s := &checkSummary{Partial: len(checks) >= 100}
	for _, c := range checks {
		state := c.State
		if state == "" {
			state = c.Conclusion
		}
		if state == "" {
			state = c.Status
		}
		switch state {
		case "SUCCESS":
			s.Passed++
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			s.Failed++
		case "PENDING", "QUEUED", "IN_PROGRESS", "WAITING", "REQUESTED", "EXPECTED":
			s.Pending++
		case "SKIPPED", "NEUTRAL":
			s.Skipped++
		default:
			s.Unknown++
		}
	}
	return s
}

type ghPR struct {
	Number                                           int
	BaseRefOid, HeadRefOid, BaseRefName, HeadRefName string
	Title, URL, State                                string
	IsDraft                                          bool
	Body                                             string
	Author                                           struct{ Login string }
	ReviewDecision, Mergeable, MergeStateStatus      string
	AutoMergeRequest                                 *struct{}
	Labels                                           []struct{ Name string }
	StatusCheckRollup                                []ghCheck
}

func (m ghPR) details(at time.Time) *PRDetails {
	if m.Author.Login == "" && m.Body == "" && m.StatusCheckRollup == nil && m.ReviewDecision == "" &&
		m.Mergeable == "" && m.MergeStateStatus == "" && m.AutoMergeRequest == nil && len(m.Labels) == 0 {
		return nil
	}
	d := &PRDetails{
		Author: m.Author.Login, Body: m.Body, Decision: m.ReviewDecision,
		Mergeable: m.Mergeable, MergeState: m.MergeStateStatus, AutoMerge: m.AutoMergeRequest != nil,
		Checks: summarizeChecks(m.StatusCheckRollup), CheckedAt: at,
	}
	for _, l := range m.Labels {
		d.Labels = append(d.Labels, l.Name)
	}
	return d
}

func runGH(ctx context.Context, repo string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = repo
	if cmd.Dir == "" {
		cmd.Dir = os.TempDir()
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("gh: %s: %w", strings.TrimSpace(stderr.String()), err)
	}
	return data, nil
}

const prFields = "number,headRefOid,baseRefName,headRefName,title,url,state,isDraft"
const extraPRFields = ",author,body,reviewDecision,mergeable,mergeStateStatus,autoMergeRequest,labels,statusCheckRollup"

// gh reports connection errors on stderr, without a distinct exit code.
// Removing fields helps with missing permissions, but cannot repair a
// disconnected network. Keep compatibility retries for unrecognized errors.
func ghConnectionFailed(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, reason := range []string{"error connecting to ", "no such host", "network is unreachable", "connection refused", "i/o timeout", "tls handshake timeout"} {
		if strings.Contains(msg, reason) {
			return true
		}
	}
	return false
}

func readGHPR(ctx context.Context, repo, ref string, capture bool) (ghPR, error) {
	var m ghPR
	fields := prFields
	if capture {
		fields += ",baseRefOid"
	}
	read := func(fields string) error {
		data, err := runGH(ctx, repo, "pr", "view", ref, "--json", fields)
		if err != nil {
			return err
		}
		m = ghPR{}
		return json.Unmarshal(data, &m)
	}
	err := read(fields + extraPRFields)
	// Older gh releases lack baseRefOid. Verify the REST result belongs
	// to the same head before using its base to compute the diff.
	legacy := capture && err != nil && strings.Contains(err.Error(), "Unknown JSON field: \"baseRefOid\"")
	if legacy {
		fields = prFields
		err = read(fields + extraPRFields)
	}
	if err != nil && ctx.Err() == nil && !ghConnectionFailed(err) {
		// Some tokens can see the PR but cannot read check runs.
		err = read(fields + strings.TrimSuffix(extraPRFields, ",statusCheckRollup"))
		if err != nil && capture && ctx.Err() == nil && !ghConnectionFailed(err) {
			err = read(fields)
		}
	}
	if err != nil {
		return m, err
	}
	if legacy {
		p, ok := parsePRURL(m.URL)
		if !ok {
			return m, errors.New("invalid PR URL from gh")
		}
		data, err := runGH(ctx, repo, "api", "--hostname", p.Host, fmt.Sprintf("repos/%s/%s/pulls/%d", p.Owner, p.Repo, p.Number), "--jq", "[.base.sha,.head.sha] | @tsv")
		if err != nil {
			return m, err
		}
		base, head, ok := strings.Cut(strings.TrimSpace(string(data)), "\t")
		if !ok || head != m.HeadRefOid {
			return m, errors.New("PR changed while reading its base")
		}
		m.BaseRefOid = base
	}
	return m, nil
}

// Live status belongs to the pane. Never advance the stored review revision,
// replace a diff, or mark feedback read just because a check completed.
type livePRStatus struct {
	checked     time.Time
	head        string
	meta        PRMeta
	unavailable bool
	offline     bool
}

func (a *Aside) prStatus(id string, pr *PRMeta) *PRMeta {
	if pr == nil {
		return nil
	}
	live, ok := a.livePRs[id]
	if !ok || (pr.Details != nil && !live.checked.After(pr.Details.CheckedAt)) {
		return pr
	}
	return &live.meta
}

func fetchPRStatus(ctx context.Context, meta PRMeta, now time.Time) livePRStatus {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	m, err := readGHPR(ctx, "", meta.URL, false)
	live := livePRStatus{checked: now, meta: meta}
	if err != nil || m.HeadRefOid == "" || m.State == "" || prReviewID(m.URL) != prReviewID(meta.URL) {
		live.unavailable = true
		live.offline = ghConnectionFailed(err) || errors.Is(ctx.Err(), context.DeadlineExceeded)
		return live
	}
	live.head = m.HeadRefOid
	live.meta.State, live.meta.Draft = m.State, m.IsDraft
	live.meta.Details = m.details(now)
	return live
}

func (a *Aside) watchPRStatus(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.dispatch(func() { a.pollNextPR(ctx, time.Now()) })
			}
		}
	}()
}

// Run at most one request at a time. Give the active PR priority and
// spread inactive members over successive ticks. Never poll global history.
func (a *Aside) pollNextPR(ctx context.Context, now time.Time) {
	if a.pollingPR || ctx.Err() != nil {
		return
	}
	entries := a.setEntries()
	if r := a.review; r.IsPR() {
		entries = append([]worktreeEntry{prEntry(r, r.Snapshots[r.Current].Head)}, entries...)
	}
	for i, e := range entries {
		id := e.ReviewID
		if i > 0 && id == a.review.ID {
			continue
		}
		pr := a.prStatus(id, e.PR)
		if pr == nil || pr.State == "MERGED" || pr.State == "CLOSED" || a.refreshingPR == id {
			continue
		}
		target, ok := parsePRURL(pr.URL)
		if !ok || now.Before(a.ghRetryAfter[target.Host]) {
			continue
		}
		delay := 3 * time.Minute
		if id == a.review.ID {
			delay = time.Minute
		}
		last := a.livePRs[id].checked
		if pr.Details != nil && last.Before(pr.Details.CheckedAt) {
			last = pr.Details.CheckedAt
		}
		if now.Sub(last) < delay {
			continue
		}
		a.pollingPR = true
		go func(meta PRMeta) {
			live := a.statusPoller.check(ctx, a.store, target, meta, now)
			a.dispatch(func() {
				a.pollingPR = false
				if live.offline {
					if a.ghRetryAfter == nil {
						a.ghRetryAfter = make(map[string]time.Time)
					}
					a.ghRetryAfter[target.Host] = time.Now().Add(time.Minute)
				}
				if live.unavailable {
					live.head = a.livePRs[id].head
				}
				a.livePRs[id] = live
				if a.switcher.Visible.Peek() {
					a.switcher.SetItems(a.switcherItems())
				}
				a.bump()
			})
		}(*pr)
		return
	}
}
