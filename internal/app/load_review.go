package app

// Load saved data on the requesting worker before handing control to Terma.
// Only UI construction and deciding whether to switch require the event loop.
type paneReview struct {
	review *Review
	state  reviewUIState
	seen   int
	files  map[string]string
	doc    *DiffDocument
}

func (s ReviewStore) preparePane(r *Review) paneReview {
	if r == nil {
		return paneReview{}
	}
	return paneReview{review: r, state: s.LoadReviewUIState(r.ID), seen: s.SeenRevisions()[r.ID], files: s.SeenFiles(r.ID)}
}

func (s ReviewStore) prepareControl(req controlRequest) (paneReview, []*Review, error) {
	if req.Op != "show" {
		return paneReview{}, nil, nil
	}
	r, err := s.Read(req.ReviewID)
	if err != nil {
		return paneReview{}, nil, err
	}
	var set []*Review
	if req.ReviewSet != nil {
		set, err = readSet(s, r, req.ReviewSet)
		if err != nil {
			return paneReview{}, nil, err
		}
	}
	return s.preparePane(r), set, nil
}

func (a *Aside) switchSaved(e worktreeEntry) {
	a.loading = e.ReviewID
	store := a.store
	a.switchSeq++
	seq := a.switchSeq
	cached := a.workspaces[e.ReviewID] != nil
	load := func() {
		r, err := store.Read(e.ReviewID)
		pane := store.preparePane(r)
		if err == nil && !cached {
			pane.doc, err = store.snapshotDocument(r.Snapshots[r.Current])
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
			a.openPane(pane, e)
		})
	}
	if a.async {
		go load()
	} else {
		load()
	}
}
