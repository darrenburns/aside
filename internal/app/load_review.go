package app

import "errors"

// Load saved data on the requesting worker before handing control to Terma.
// Only UI construction and deciding whether to switch require the event loop.
type paneReview struct {
	review      *Review
	state       reviewUIState
	seen        int
	files       map[string]string
	doc         *DiffDocument
	fingerprint string
}

func (s ReviewStore) preparePane(r *Review) paneReview {
	if r == nil {
		return paneReview{}
	}
	return paneReview{review: r, state: s.LoadReviewUIState(r.ID), seen: s.SeenRevisions()[r.ID], files: s.SeenFiles(r.ID)}
}

// Like Open, return the current diff in memory. A comment-only revision can
// reuse the workspace's parsed document. Only call this on a new, unshared
// Review on the reader before handing it to the UI.
func (s ReviewStore) loadCurrentDiff(r, displayed *Review) error {
	if r == nil {
		return nil
	}
	snap := r.Snapshots[r.Current]
	if snap.DiffBlob == "" || snap.Diff != "" {
		return nil
	}
	if displayed != nil && displayed.ID == r.ID && displayed.Current == r.Current &&
		displayed.Snapshots[r.Current].DiffBlob == snap.DiffBlob {
		return nil
	}
	diff, err := s.snapshotDiff(snap)
	if err != nil {
		return err
	}
	snap.Diff = diff
	r.Snapshots[r.Current] = snap
	return nil
}

func (s ReviewStore) prepareControl(req controlRequest, displayed *Review) (paneReview, []*Review, error) {
	if req.Op != "show" {
		return paneReview{}, nil, nil
	}
	if req.Session != "" && !sessionPattern.MatchString(req.Session) {
		return paneReview{}, nil, errors.New("invalid agent session")
	}
	r, err := s.Read(req.ReviewID)
	if err != nil {
		return paneReview{}, nil, err
	}
	var set []*Review
	if req.ReviewSet != nil {
		set, err = readSet(s, r, req.ReviewSet)
	} else if req.Session != "" && len(req.SessionSet) > 0 {
		set, err = s.sessionSet(r, req.SessionSet)
	}
	if err != nil {
		return paneReview{}, nil, err
	}
	if err := s.loadCurrentDiff(r, displayed); err != nil {
		return paneReview{}, nil, err
	}
	return s.preparePane(r), set, nil
}

func (a *Aside) loadWorkspace(e worktreeEntry, capture bool) {
	a.loading = e.ReviewID
	store := a.store
	a.switchSeq++
	seq := a.switchSeq
	var cached *Review
	if w := a.workspaces[e.ReviewID]; w != nil {
		cached = w.review
	}
	load := func() {
		var r *Review
		var err error
		var fingerprint string
		if capture {
			r, fingerprint, err = openLiveReviewWithFingerprint(store, e.Path, e.Source)
		} else {
			r, err = store.Read(e.ReviewID)
		}
		pane := store.preparePane(r)
		pane.fingerprint = fingerprint
		if err == nil && cached == nil {
			pane.doc, err = store.snapshotDocument(r.Snapshots[r.Current])
		} else if err == nil {
			err = store.loadCurrentDiff(r, cached)
		}
		a.dispatch(func() {
			if seq != a.switchSeq || a.loading != e.ReviewID {
				return
			}
			a.loading = ""
			if err != nil {
				if e.Removed {
					a.notifyWarning(e.Name() + " was removed before Aside captured it")
				} else {
					a.notifyError(err.Error())
				}
				return
			}
			if capture {
				a.status.Set("")
			}
			a.openPane(pane, e)
		})
	}
	if a.async() || capture {
		go load()
	} else {
		load()
	}
}
