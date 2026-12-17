package app

import (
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

func (a *Aside) enqueue(q *serialIO, job func()) {
	if !a.async {
		job()
		return
	}
	q.push(job)
}

// Terma dispatches inline outside Run. Do not touch a retired workspace from
// a worker completing during shutdown.
func (a *Aside) dispatch(fn func()) {
	if !a.async {
		fn()
		return
	}
	t.Dispatch(func() {
		if !a.closed.Load() {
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
	a.helpers.wait()
	var errs []error
	for id, w := range a.workspaces {
		if p := w.writing; p != nil && p.err != nil {
			errs = append(errs, fmt.Errorf("save review %s: %w", id, p.err))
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
	err      error  // Read at shutdown after the writer drains.
	finish   func() // UI only. Deferred while another workspace is active.
	navigate func() // Most recent navigation requested while saving a draft.
}

type writeResult struct {
	err     error
	apply   func() // UI only, even on a partial success.
	deliver func() // Optional external helper, independent of the current pane.
}

// Only a single local mutation may be pending per workspace. The store still
// owns validation, locking, conflict detection and atomic publication.
func (a *Aside) writeReview(work func() writeResult) {
	w := a.workspace
	if w.writing != nil {
		return
	}
	pending := &pendingWrite{}
	w.writing = pending
	if w.editing.Peek() {
		w.editor.ReadOnly.Set(true)
	}
	a.bump()
	a.enqueue(&a.writes, func() {
		result := work()
		pending.err = result.err
		a.dispatch(func() {
			pending.finish = func() {
				w.writing = nil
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
			if a.workspace == w {
				pending.finish()
			}
		})
		if result.deliver != nil {
			a.enqueue(&a.helpers, result.deliver)
		}
	})
}
