package app

// Read a file's sides and the mappings needed for earlier comments as a
// single job. Even unchanged paths can require a remote partial-clone fetch.
// The job owns its maps. Cached immutable line slices can be shared.
type fileRead struct {
	path     string
	texts    map[string]textResult
	missing  map[string]fileSide
	mappings map[string]fileSide
}

type fileSide struct{ snapshot, side string }

func textKey(snapshot, path, side string) string    { return snapshot + "\x00" + path + "\x00" + side }
func mappingKey(from, to, path, side string) string { return from + "\x00" + textKey(to, path, side) }

func (a *Aside) planRead(file *DiffFile) fileRead {
	job := fileRead{path: file.DisplayPath}
	current := a.review.Current
	need := func(snapshot, side string) {
		key := textKey(snapshot, job.path, side)
		if cached, ok := a.texts[key]; ok {
			if job.texts == nil {
				job.texts = make(map[string]textResult)
			}
			job.texts[key] = cached
			return
		}
		if job.missing == nil {
			job.missing = make(map[string]fileSide)
		}
		job.missing[key] = fileSide{snapshot, side}
	}
	need(current, "new")
	if a.compareFrom != "" {
		if file.OldPath != "" {
			need(a.compareFrom, "new")
		}
	} else if len(file.Hunks) != 0 || file.OldPath != file.NewPath {
		need(current, "old")
	}

	for _, thread := range a.review.Threads {
		anchor := thread.Anchor
		if anchor.Path != job.path || anchor.IsFile() || anchor.Snapshot == current || !a.isThreadVisibleInDiff(thread) {
			continue
		}
		if a.compareFrom != "" && anchor.Snapshot == a.compareFrom && anchor.Side == "new" {
			continue
		}
		follow := func(side string) {
			key := mappingKey(anchor.Snapshot, current, job.path, side)
			if _, ok := a.lineMaps[key]; ok {
				return
			}
			need(anchor.Snapshot, side)
			need(current, side)
			if job.mappings == nil {
				job.mappings = make(map[string]fileSide)
			}
			job.mappings[key] = fileSide{anchor.Snapshot, side}
		}
		old, newRange := anchor.Ranges()
		if a.compareFrom == "" && old.valid() {
			follow("old")
		}
		if newRange.valid() {
			follow("new")
		}
	}
	return job
}

func (job *fileRead) load(store ReviewStore, r *Review, doc *DiffDocument) map[string]lineMap {
	if job.texts == nil {
		job.texts = make(map[string]textResult)
	}
	for key, source := range job.missing {
		var snapshotDoc *DiffDocument
		if source.snapshot == r.Current {
			snapshotDoc = doc
		}
		job.texts[key] = readSideText(store, r, source.snapshot, job.path, source.side, snapshotDoc)
	}
	mapped := make(map[string]lineMap, len(job.mappings))
	for key, source := range job.mappings {
		from := job.texts[textKey(source.snapshot, job.path, source.side)]
		to := job.texts[textKey(r.Current, job.path, source.side)]
		mapped[key] = mapTextResults(from, to)
	}
	return mapped
}

// Allow one job per workspace, then service only the most recent selection.
// Never render a completed job over a different file or character selection.
func (a *Aside) deferFileText(file *DiffFile) bool {
	job := a.planRead(file)
	if len(job.missing) == 0 && len(job.mappings) == 0 {
		return false
	}
	a.startFileRead(job)
	return true
}

func (a *Aside) startFileRead(job fileRead) {
	w := a.workspace
	w.waitingForText = true
	if w.readingText {
		return
	}
	w.readingText = true
	store, r, doc := a.store, w.review, w.parsedDoc
	go func() {
		mapped := job.load(store, r, doc)
		a.dispatch(func() {
			w.readingText = false
			for key, result := range job.texts {
				if result.err != nil {
					if w != a.workspace || w.review.Current != r.Current || w.active != job.path {
						continue
					}
					// Render an error once. A later refresh or revisit can retry.
					defer delete(w.texts, key)
				}
				w.texts[key] = result
			}
			for key, m := range mapped {
				w.lineMaps[key] = m
			}
			if w != a.workspace || !w.waitingForText || a.hasCharSelection() || a.selectionDragging() {
				return
			}
			a.renderActive(true)
			a.bump()
		})
	}()
}
