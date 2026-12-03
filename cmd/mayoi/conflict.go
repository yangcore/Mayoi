package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

// conflictBlock is a conflict of a file's text as Git wrote it there: the
// lines of its <<<<<<< marker, of a ||||||| one when the merge is of that
// style, of its ======= and its >>>>>>>> one, and the labels of the two
// sides.
type conflictBlock struct {
	start, base, sep, end int // line indices; base is -1 without |||||||
	oursLabel             string
	theirsLabel           string
}

// hasBase reports whether the block has the base of a diff3 merge.
func (b conflictBlock) hasBase() bool { return b.base >= 0 }

// ours are the lines of the current side, theirs those of the incoming
// one, and base those of the common version.
func (b conflictBlock) ours() (int, int) {
	if b.hasBase() {
		return b.start + 1, b.base
	}
	return b.start + 1, b.sep
}

func (b conflictBlock) theirs() (int, int) { return b.sep + 1, b.end }

// conflictMarker reports whether line starts a conflict marker of kind,
// as "<<<<<<<", "=======" or ">>>>>>>".
func conflictMarker(line, kind string) bool { return strings.HasPrefix(line, kind) }

// conflictBlocks reads the conflicts of a text, in the order they stand.
func conflictBlocks(snap ui.TextSnapshot) []conflictBlock {
	var out []conflictBlock
	n := snap.LineCount()
	for i := 0; i < n; i++ {
		if !conflictMarker(snap.Line(i), "<<<<<<<") {
			continue
		}
		base, sep := -1, -1
		j := i + 1
		for ; j < n; j++ {
			line := snap.Line(j)
			if conflictMarker(line, "<<<<<<<") {
				break
			}
			if conflictMarker(line, "|||||||") {
				if base < 0 {
					base = j
				}
				continue
			}
			if conflictMarker(line, "=======") {
				sep = j
				break
			}
		}
		if sep < 0 {
			if j < n && conflictMarker(snap.Line(j), "<<<<<<<") {
				i = j - 1
			}
			continue
		}
		end := -1
		for k := sep + 1; k < n; k++ {
			line := snap.Line(k)
			if conflictMarker(line, "<<<<<<<") {
				break
			}
			if conflictMarker(line, ">>>>>>>") {
				end = k
				break
			}
		}
		if end < 0 {
			if sep+1 < n && conflictMarker(snap.Line(sep+1), "<<<<<<<") {
				i = sep
			}
			continue
		}
		out = append(out, conflictBlock{
			start: i, base: base, sep: sep, end: end,
			oursLabel:   conflictLabel(snap.Line(i), "<<<<<<<"),
			theirsLabel: conflictLabel(snap.Line(end), ">>>>>>>"),
		})
		i = end
	}
	return out
}

// conflictLabel returns what a marker names after its kind, as "HEAD" or
// "feature/shift-timeline".
func conflictLabel(line, kind string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, kind))
}

// currentConflicts returns the conflicts of a document, read again once
// its text changed, and none when its style is the classic one or it
// cannot be edited.
func (d *document) currentConflicts() []conflictBlock {
	if d == nil {
		return nil
	}
	ver := d.buf.Version()
	if d.conflictsOK && d.conflictsVer == ver {
		return d.conflicts
	}
	d.conflicts = conflictBlocks(d.buf.Snapshot())
	d.conflictsVer, d.conflictsOK = ver, true
	return d.conflicts
}

// conflictAt returns the conflict that starts at line, if one does.
func (d *document) conflictAt(line int) (conflictBlock, bool) {
	for _, b := range d.currentConflicts() {
		if b.start == line {
			return b, true
		}
	}
	return conflictBlock{}, false
}

// conflictUI reports whether the inline conflict resolution shows for a
// document: the VS Code style, an editable file, and markers in it.
func (a *app) conflictUI(d *document) bool {
	if d == nil || d.locked() {
		return false
	}
	if a.prefs().MergeStyle == "classic" {
		d.merging = false
		return false
	}
	if d.merging && a.git.looked && a.git.status != nil && !a.pathConflicted(d.path) {
		d.merging = false
	}
	if !d.merging {
		if !a.pathConflicted(d.path) {
			return false
		}
		d.merging = true
	}
	return len(d.currentConflicts()) > 0
}

// pathConflicted reports whether the repository holds a file in conflict.
func (a *app) pathConflicted(path string) bool {
	e, ok := a.git.entries[path]
	return a.git.looked && a.git.status != nil && ok && e.Conflicted()
}

// conflictButton reports whether the button to the merge editor shows: a
// file with markers, or one the repository still holds in conflict after
// its markers were accepted.
func (a *app) conflictButton(d *document) bool {
	if d == nil || a.prefs().MergeStyle == "classic" || d.locked() {
		return false
	}
	if d.merging || len(d.currentConflicts()) > 0 {
		return true
	}
	return a.pathConflicted(d.path)
}

// conflictSide is the side of a conflict an action takes.
type conflictSide uint8

const (
	conflictCurrent conflictSide = iota
	conflictIncoming
	conflictBoth
)

// conflictStep puts the caret at the next conflict's start, or the
// previous one for a step of -1, round the ends.
func (a *app) conflictStep(d *editor, step int) {
	if d == nil {
		return
	}
	blocks := d.currentConflicts()
	if len(blocks) == 0 {
		return
	}
	snap := d.buf.Snapshot()
	line := snap.LineAt(min(d.sel[1], snap.Len()))
	at := -1
	if step > 0 {
		for i, b := range blocks {
			if b.start > line {
				at = i
				break
			}
		}
		if at < 0 {
			at = 0
		}
	} else {
		for i := len(blocks) - 1; i >= 0; i-- {
			if blocks[i].start < line {
				at = i
				break
			}
		}
		if at < 0 {
			at = len(blocks) - 1
		}
	}
	start, _ := snap.LineRange(blocks[at].start)
	d.pending = &[2]int{start, start}
	d.landing = true
	a.invalidate()
}

// acceptConflict replaces a conflict's markers and the side it does not
// take with the lines of side, as one step of undo.
func (a *app) acceptConflict(d *document, b conflictBlock, side conflictSide) {
	if d == nil || d.locked() {
		return
	}
	ed := a.docEditor(d)
	if ed == nil {
		return
	}
	snap := d.buf.Snapshot()
	ownLo, ownHi := b.ours()
	thLo, thHi := b.theirs()
	ours := snapLines(snap, ownLo, ownHi)
	theirs := snapLines(snap, thLo, thHi)
	var lines []string
	switch side {
	case conflictCurrent:
		lines = ours
	case conflictIncoming:
		lines = theirs
	default:
		lines = append(append([]string{}, ours...), theirs...)
	}
	if e, ok := mergeTextEdit(snap, b.start, b.end+1, lines); ok {
		ed.edit(ed.sel, e)
	}
}

// compareConflict shows the two sides of a conflict against each other in
// a diff tab.
func (a *app) compareConflict(d *document, b conflictBlock) {
	if d == nil {
		return
	}
	snap := d.buf.Snapshot()
	ownLo, ownHi := b.ours()
	thLo, thHi := b.theirs()
	var cmp bufferComparison
	cmp.setText(0, strings.TrimSpace(locales.MergeVSCurrentPane("")), d.path, strings.Join(snapLines(snap, ownLo, ownHi), "\n"))
	cmp.setText(1, strings.TrimSpace(locales.MergeVSIncomingPane("")), d.path, strings.Join(snapLines(snap, thLo, thHi), "\n"))
	a.openBufferCompare(cmp, d.path)
}

// snapLines returns the lines lo up to hi of a snapshot, kept in bounds.
func snapLines(snap ui.TextSnapshot, lo, hi int) []string {
	lo = min(max(lo, 0), snap.LineCount())
	hi = min(max(hi, lo), snap.LineCount())
	if hi <= lo {
		return nil
	}
	out := make([]string, 0, hi-lo)
	for i := lo; i < hi; i++ {
		out = append(out, snap.Line(i))
	}
	return out
}
