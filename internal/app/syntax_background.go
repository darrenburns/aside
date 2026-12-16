package app

import (
	"context"

	t "github.com/darrenburns/terma"
)

// Keep small edits and fully cached files synchronous. Count fallback hunks
// too, since older snapshots and oversized files may have no full sides.
const backgroundSyntaxBytes = 8 << 10

func (r syntaxRequest) needsWorker(view *DiffFile) bool {
	if r.syntax.lexer == nil {
		return false
	}
	size := 0
	if r.syntax.old == nil {
		size += len(r.old.text)
	}
	if r.syntax.new == nil && r.old != r.new {
		size += len(r.new.text)
	}
	if size >= backgroundSyntaxBytes {
		return true
	}
	if r.old.lines == 0 || r.new.lines == 0 {
		for _, hunk := range view.Hunks {
			// A single missing changed line can cause the whole hunk to
			// be tokenised, including context from the other side.
			fallback := r.old.lines == 0 && r.new.lines == 0
			hunkBytes := 0
			for _, line := range hunk.Lines {
				if (r.old.lines == 0 && line.Kind == DiffLineRemove) ||
					(r.new.lines == 0 && line.Kind == DiffLineAdd) {
					fallback = true
				}
				hunkBytes += len(line.Content) + 1
			}
			if fallback {
				size += hunkBytes
				if size >= backgroundSyntaxBytes {
					return true
				}
			}
		}
	}
	return false
}

// A view and its hunk slices are immutable once parsed/expanded. Each
// renderActive creates a new job, even when reopening the same path.
type syntaxJob struct {
	view    *DiffFile
	request syntaxRequest
	moves   map[*DiffLine]*movedBlock
}

func (a *Aside) renderWithSyntax(file, view *DiffFile) (*RenderedFile, *SideBySideRenderedFile) {
	r := a.prepareSyntax(file)
	if a.backgroundSyntax && r.needsWorker(view) {
		// The plain and highlighted models must have identical split rows
		// and move identities, including for indentation-sensitive files.
		moves := detectMoves(view, lexerName(r.syntax.lexer))
		a.pendingSyntax = &syntaxJob{view: view, request: r, moves: moves}
		// An explicit empty syntax bypasses even hunk lexing. The initial
		// model already has all rows, intraline marks, tabs and widths.
		return renderDiffPair(view, true, &fileSyntax{}, moves)
	}
	r.highlight()
	a.rememberSyntax(r)
	return buildRenderedPairWithSyntax(view, true, &r.syntax)
}

// Launch from layout so even the first render can defer work until Terma
// owns Dispatch. Only one worker can run, with the latest visible job next.
func (a *Aside) startSyntax() {
	job := a.pendingSyntax
	if job == nil || a.syntaxRunning || a.active != job.view.DisplayPath {
		return
	}
	a.syntaxRunning = true
	r := job.request
	// A superseded job may have warmed the same sides while we waited.
	r.syntax.old = a.syntaxCache[r.old]
	r.syntax.new = a.syntaxCache[r.new]
	// Task binds ctx to Terma's runtime. Dispatch executes inline after
	// shutdown, so check that context inside the callback as well.
	t.NewTask[struct{}]().Start(func(ctx context.Context) (struct{}, error) {
		r.highlight()
		if ctx.Err() != nil {
			return struct{}{}, nil
		}
		u, s := renderDiffPair(job.view, true, &r.syntax, job.moves)
		t.Dispatch(func() {
			if ctx.Err() != nil {
				return
			}
			a.finishSyntax(job, r, u, s)
			a.startSyntax()
		})
		return struct{}{}, nil
	})
}

func (a *Aside) finishSyntax(job *syntaxJob, r syntaxRequest, unified *RenderedFile, split *SideBySideRenderedFile) {
	a.syntaxRunning = false
	a.rememberSyntax(r)
	if a.pendingSyntax != job {
		return
	}
	a.pendingSyntax = nil
	if a.active != job.view.DisplayPath {
		return
	}
	// setSections and SetRenderedPair would clear selections and drag state.
	// Replace just the model slices on the current sections, which may now
	// have different boundaries or layout because a composer opened.
	a.fileUnified, a.fileSplit = unified, split
	for _, section := range a.sections {
		state := section.Code
		if state == nil {
			continue
		}
		u := *unified
		if prev := state.SideBySide.Peek(); prev != nil {
			s := *split
			s.Rows = split.Rows[section.Start : section.Start+len(prev.Rows)]
			state.SideBySide.Set(&s)
			u.Lines = nil
		} else {
			u.Lines = unified.Lines[section.Start : section.Start+len(state.Rendered.Peek().Lines)]
		}
		state.Rendered.Set(&u)
	}
}
