package app

import (
	"context"
	"fmt"
	"time"
)

// Saving and submitting are one queued action. A quit between the two must
// not drop the submit, and a failed submit must leave the saved draft intact.
func (a *Aside) writeFeedback(save func() (*Review, error), submit bool, saved func()) {
	w, displayed, thread := a.workspace, a.review, a.activeThread
	mode := a.compose
	store, copyText := a.store, a.copyFeedback
	target := a.wakeTarget()
	a.writeReview(submit, func(previous *Review) writeResult {
		source := displayed
		if previous != nil {
			source = previous
		}
		writes := 0
		if save != nil {
			draft, err := save()
			if err != nil {
				return writeResult{err: err}
			}
			source = draft
			writes++
		}
		var submitted *Review
		var submitErr error
		var ids []string
		var waiting bool
		if submit {
			for _, th := range source.Threads {
				if !th.Submitted || th.hasDraft() || th.PendingReopen {
					ids = append(ids, th.ID)
				}
			}
			// A waiter may exit immediately after publication, before a slow
			// clipboard helper finishes. Check both sides of the write.
			target = target.forReview(source.ID)
			waiting = target.hasWaiter(source.ID)
			submitted, submitErr = store.submitToSession(source.ID, target.session)
			if submitErr == nil {
				waiting = waiting || target.hasWaiter(source.ID)
				writes++
				a.updateUIState(source.ID, func(st *reviewUIState) { st.LastReviewedSnapshot = displayed.Current })
			}
		}
		var seq uint64
		var outcome *deliveryOutcome // Accessed only on the event loop.
		changed := submitted
		if changed == nil && save != nil {
			changed = source
		}
		result := writeResult{review: changed, err: submitErr, apply: func() {
			if save != nil {
				a.editing.Set(false)
				a.cursor = nil
				a.clearSelection()
				a.activeThread = thread
				if mode == composeNew && len(source.Threads) > 0 {
					a.activeThread = source.Threads[len(source.Threads)-1].ID
				}
				a.markThreadRead(a.activeThread)
			}
			if submitted != nil {
				w.lastReviewed = displayed.Current
				if a.roundBanner != nil && a.roundBanner.ToSnapshot == displayed.Current {
					a.roundBanner = nil
				}
				a.applyFeedbackUpdate(submitted, writes)
				a.playDispatchAscent(ids)
				if outcome == nil {
					a.status.Set("Feedback submitted")
					seq = a.startSubmitFeedback("Submitted", "Submitted", false)
				} else {
					a.status.Set(outcome.status)
					a.startSubmitFeedback(outcome.message, outcome.short, outcome.warning)
				}
			} else if save != nil {
				a.applyFeedbackUpdate(source, writes)
			}
			if saved != nil {
				saved()
			}
		}}
		if submitted != nil {
			result.deliver = func() {
				sent := target.deliver(submitted, source.Revision, waiting, copyText)
				a.dispatch(func() {
					outcome = &sent
					if seq == 0 || w.lastSubmit != seq {
						return
					}
					w.delivery = &sent
					if a.workspace == w {
						a.showDelivery()
					}
				})
			}
		}
		return result
	})
}

func (a *Aside) wakeTarget() wakeTarget {
	target := wakeTarget{store: a.store, hostCfg: a.hostCfg, host: a.host, owner: a.owner, selfEndpoint: a.selfEndpoint, instanceID: a.instanceID}
	if a.session != "" && (a.review.ID == a.sessionReviewID || a.memberIndex(a.review.ID) >= 0) {
		target.session = a.session
	}
	return target
}

func (target wakeTarget) hasWaiter(id string) bool {
	return target.store.HasActiveWaiter(id) || (target.session != "" && target.store.HasActiveWaiter(waiterID(id, target.session)))
}

func (a *Aside) showDelivery() {
	sent := a.delivery
	if sent == nil {
		return
	}
	a.delivery = nil
	a.status.Set(sent.status)
	if a.submit == nil {
		// A slow helper may outlast the original confirmation.
		a.startSubmitFeedback(sent.message, sent.short, sent.warning)
	} else {
		a.updateSubmitFeedback(a.workspace, a.lastSubmit, sent.message, sent.short, sent.warning)
	}
}

type deliveryOutcome struct {
	status, message, short string
	warning                bool
}

func (target wakeTarget) deliver(r *Review, prevRev int, waiting bool, copyText func(string) error) deliveryOutcome {
	copyErr := copyText(feedbackMarkdown(r, 0))
	if waiting || target.hasWaiter(r.ID) {
		return deliveryOutcome{"Feedback submitted · woke waiting agent", "Sent to agent", "Sent", false}
	}
	label := r.Title
	if r.IsPR() {
		label = prDisplayTitle(r)
	}
	prompt := fmt.Sprintf("Review feedback submitted on %s (review %s, revision %d). Run `aside review feedback --id %s --since %d` and address it.", label, r.ID, r.Revision, r.ID, prevRev)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h, ep, ok := target.resolveWakeTarget(ctx)
	if ok && h != nil && h.SendPrompt(ctx, ep.Endpoint, prompt) == nil {
		return deliveryOutcome{"Feedback submitted · sent to " + ep.Host + ":" + ep.Endpoint, "Sent to agent", "Sent", false}
	}
	if copyErr != nil {
		return deliveryOutcome{"Feedback submitted · " + copyErr.Error(), "Copy failed", "Copy failed", true}
	}
	return deliveryOutcome{"Feedback submitted · copied for your agent (also available via aside review feedback)", "Copied", "Copied", false}
}
