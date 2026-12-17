package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"

	t "github.com/darrenburns/terma"
)

// A lane runs jobs in submission order. Enqueuing never waits for a slow
// writer or helper. The worker exits when idle, and the app drains accepted
// work before returning from Run.
type serialIO struct {
	mu   sync.Mutex
	jobs []func()
	idle chan struct{}
}

func (q *serialIO) push(job func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, job)
	if q.idle == nil {
		q.idle = make(chan struct{})
		go q.run()
	}
}

func (q *serialIO) run() {
	for {
		q.mu.Lock()
		if len(q.jobs) == 0 {
			close(q.idle)
			q.jobs, q.idle = nil, nil
			q.mu.Unlock()
			return
		}
		job := q.jobs[0]
		q.jobs[0] = nil
		q.jobs = q.jobs[1:]
		q.mu.Unlock()
		job()
	}
}

func (q *serialIO) wait() {
	q.mu.Lock()
	done := q.idle
	q.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (a *Aside) async() bool { return a.postToUI != nil }

func (a *Aside) enqueue(q *serialIO, job func()) {
	if !a.async() {
		job()
		return
	}
	q.push(job)
}

// A Terma task inherits the lifetime of the event loop. That lifetime ends
// before Run restores the terminal, including on EOF and Ctrl+C. Keep all
// workers bound to it so a late Dispatch cannot run inline during teardown.
func (a *Aside) startWithTerma(signals context.Context, start func(context.Context)) {
	a.onReady = func() {
		t.NewTask[struct{}]().Start(func(ctx context.Context) (struct{}, error) {
			t.Dispatch(func() {
				if ctx.Err() == nil {
					a.lifetime = ctx
					start(ctx)
				}
			})
			select {
			case <-ctx.Done():
			case <-signals.Done():
				t.Dispatch(func() {
					if ctx.Err() == nil {
						t.Quit()
					}
				})
			}
			return struct{}{}, nil
		})
	}
}

// Terma dispatches inline outside Run. Do not touch a retired workspace from
// a worker completing during shutdown.
func (a *Aside) dispatch(fn func()) {
	if !a.async() {
		fn()
		return
	}
	a.postToUI(func() {
		if !a.closed.Load() && (a.lifetime == nil || a.lifetime.Err() == nil) {
			fn()
		}
	})
}

func (a *Aside) runHelper(run func(string) error, input, prefix, success string) {
	w := a.workspace
	a.enqueue(&a.helpers, func() {
		err := run(input)
		a.dispatch(func() {
			if a.workspace != w {
				return
			}
			if err != nil {
				a.notifyError(prefix + err.Error())
				return
			}
			a.notifySuccess(success)
		})
	})
}

func (a *Aside) flushIO() error {
	a.closed.Store(true)
	a.writes.wait() // May enqueue metadata or helper jobs.
	a.preferences.wait()
	a.registry.wait()
	a.helpers.wait()
	var errs []error
	for id, w := range a.workspaces {
		for p := w.writing; p != nil; p = p.next {
			if p.err != nil {
				errs = append(errs, fmt.Errorf("save review %s: %w", id, p.err))
			}
		}
	}
	return errors.Join(errs...)
}

func (a *Aside) updateUIState(id string, update func(*reviewUIState)) {
	store := a.store
	a.enqueue(&a.preferences, func() { _ = store.UpdateReviewUIState(id, update) })
}

func (a *Aside) saveSeenFiles() {
	store, id, seen := a.store, a.review.ID, maps.Clone(a.seen)
	a.enqueue(&a.preferences, func() { _ = store.SaveSeenFiles(id, seen) })
}

type pendingWrite struct {
	// The serial writer sets these fields before dispatching the completion.
	// A dependent submit uses the exact revision produced by this operation.
	err    error
	review *Review

	// UI only. At most one dependent submit can follow a pending edit.
	submitting bool
	next       *pendingWrite
	finish     func()
	navigate   func()
}

type writeResult struct {
	review  *Review
	err     error
	apply   func() // UI only, even on partial success.
	deliver func() // Optional external helper, independent of the current pane.
}

// A second submit is a no-op, but f after a pending reopen or draft edit
// must be queued behind it. Never submit if that edit fails.
func (a *Aside) writeReview(submit bool, work func(*Review) writeResult) {
	w, displayed := a.workspace, a.review
	prev := w.writing
	pending := &pendingWrite{submitting: submit}
	if prev != nil {
		if !submit || prev.submitting || prev.next != nil {
			return
		}
		prev.next = pending
		a.status.Set("Submitting after save…")
	} else {
		w.writing = pending
	}
	if w.editing.Peek() {
		w.editor.ReadOnly.Set(true)
	}
	a.bump()
	a.enqueue(&a.writes, func() {
		var result writeResult
		if prev == nil {
			result = work(nil)
		} else if prev.err == nil {
			result = work(prev.review)
		}
		// Another pane may have captured a new snapshot before this write.
		// A missing blob must never turn a successful save into a retry.
		_ = a.store.loadCurrentDiff(result.review, displayed)
		pending.review, pending.err = result.review, result.err
		a.dispatch(func() {
			pending.finish = func() {
				w.writing = pending.next
				w.editor.ReadOnly.Set(false)
				if result.apply != nil {
					result.apply()
				}
				if result.err != nil {
					a.notifyError(result.err.Error())
					if w.editing.Peek() && !a.switcher.Visible.Peek() && !a.palette.Visible.Peek() {
						a.refocusComposer()
					}
				} else if pending.navigate != nil {
					pending.navigate()
				}
				a.bump()
			}
			if w == a.workspace {
				a.finishWrites()
			}
		})
		if result.deliver != nil {
			a.enqueue(&a.helpers, result.deliver)
		}
	})
}

// A background completion may include another client's newer round. Keep
// the old sections intact until it is safe to restore the user's selection.
func (a *Aside) finishWrites() {
	for p := a.writing; p != nil && p.finish != nil; p = a.writing {
		if p.review != nil && !a.editing.Peek() && !a.canApplyReview(p.review) {
			return
		}
		p.finish()
	}
}
