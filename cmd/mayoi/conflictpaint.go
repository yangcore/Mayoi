package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

// conflictGaps gives the line of a conflict's start the room of the row
// of actions above it, as the code lenses of plugins have.
func (a *app) conflictGaps(d *editor, g *geometry) {
	if a.livePreview(d) || !a.conflictUI(d.document) {
		return
	}
	if g.gaps == nil {
		g.gaps = map[int]float32{}
		if g.laid() == nil {
			g.folds = &d.lines
		}
	}
	for _, b := range d.currentConflicts() {
		if !g.hidden(b.start) && g.gaps[b.start] == 0 {
			g.gaps[b.start] = a.font.lineH
		}
	}
}

// conflictTextRanges colors the marker lines of the conflicts in view:
// their keys dim, the branch each names in its side's color.
func (a *app) conflictTextRanges(d *editor, snap ui.TextSnapshot, first, last int) []ui.TextRange {
	if !a.conflictUI(d.document) {
		return nil
	}
	p := a.pal
	var out []ui.TextRange
	add := func(line int, key, label ui.Color) {
		if line < first || line > last {
			return
		}
		s, e := snap.LineRange(line)
		if e-s < 7 {
			return
		}
		out = append(out, ui.TextRange{Start: s, End: s + 7, Color: key})
		if e > s+7 && label.A != 0 {
			out = append(out, ui.TextRange{Start: s + 7, End: e, Color: label})
		}
	}
	for _, b := range d.currentConflicts() {
		add(b.start, p.muted, p.addedFg)
		add(b.sep, p.muted, ui.Color{})
		add(b.end, p.muted, p.incomingFg)
	}
	return out
}

// paintConflicts tints the blocks of the conflicts in view and names the
// sides on their markers, as the editor of VS Code does. It also marks
// the conflicts along the view's right edge.
func (a *app) paintConflicts(pt *ui.Painter, d *editor, snap ui.TextSnapshot, g geometry, first, last int, r ui.Rect, textX, gutterW, viewW float32) {
	if !a.conflictUI(d.document) {
		return
	}
	p := a.pal
	lineH := a.font.lineH
	fill := func(lo, hi int, col ui.Color) {
		for i := max(lo, first-1); i < min(hi, last+2); i++ {
			if g.hidden(i) {
				continue
			}
			y := r.Y + editorPadY + g.top(i) - d.vscroll.Y
			pt.Fill(ui.Rect{X: r.X + gutterW, Y: y, W: max(0, viewW-gutterW), H: conflictLineHeight(g, i, lineH)}, col, 0)
		}
	}
	suffix := func(line int, text string, col ui.Color) {
		if text == "" || g.lines != nil {
			return
		}
		s, e := snap.LineRange(line)
		span := ui.Span{Text: text, Font: a.font.family, Size: a.font.size * 0.85, Color: col}
		_, h := pt.MeasureText(0, span)
		y := r.Y + editorPadY + g.top(line) - d.vscroll.Y
		x := r.X + textX + a.font.width(snap.Slice(s, e)) - d.hscroll.X + a.font.charW
		pt.RichText(x, y+(lineH-h)/2, 0, span)
	}
	for _, b := range d.currentConflicts() {
		ownLo, ownHi := b.ours()
		thLo, thHi := b.theirs()
		fill(ownLo, ownHi, p.added.Alpha(0.10))
		fill(thLo, thHi, p.incoming.Alpha(0.10))
		fill(b.start, b.start+1, p.added.Alpha(0.16))
		fill(b.sep, b.sep+1, p.muted.Alpha(0.05))
		fill(b.end, b.end+1, p.incoming.Alpha(0.16))
		suffix(b.start, locales.ConflictCurrentSuffix(), p.addedFg)
		suffix(b.end, locales.ConflictIncomingSuffix(), p.incomingFg)
	}
	// Along the right edge, where the scroll bar goes: the conflicts of
	// the whole file, as the overview does for Git's marks.
	lines := snap.LineCount()
	if lines > 1 && viewW > 20 {
		x := r.X + viewW - 10
		for _, b := range d.currentConflicts() {
			y := r.Y + float32(b.start)/float32(lines)*r.H
			h := max(float32(b.end-b.start)/float32(lines)*r.H, 3)
			pt.Fill(ui.Rect{X: x, Y: y, W: 3, H: h}, p.removed, 0)
		}
	}
}

// conflictLineHeight is the height of a line of a conflict, all its rows.
func conflictLineHeight(g geometry, i int, lineH float32) float32 {
	if g.hidden(i) {
		return 0
	}
	if l := g.laid(); l != nil {
		return float32(len(l.Rows(i))) * lineH
	}
	return lineH
}

// conflictLensButtons is the row of actions above a conflict: take the
// current side, take the incoming one, keep both, or compare them.
func (a *app) conflictLensButtons(c *ui.Context, d *editor, line int) {
	if !a.conflictUI(d.document) {
		return
	}
	b, ok := d.conflictAt(line)
	if !ok {
		return
	}
	p := a.pal
	button := func(label string, col ui.Color, act func()) {
		key := fmt.Sprintf("conflict-%d-%d-%s", d.id, d.buf.Version(), label)
		btn := ui.ButtonBase(c.Key(key)).Height(a.font.lineH).Label(label).Cursor(ui.CursorPointer)
		if btn.Hovered() {
			col = p.text
		}
		btn.Children(func() { ui.Text(c, label).FontSize(a.font.size * 0.85).TextColor(col) })
		if btn.Clicked() {
			a.post(act)
		}
	}
	sep := func() {
		ui.Text(c, "|").FontSize(a.font.size * 0.8).TextColor(p.faint)
	}
	button(locales.ConflictAcceptCurrent(), p.addedFg, func() { a.acceptConflict(d.document, b, conflictCurrent) })
	sep()
	button(locales.ConflictAcceptIncoming(), p.incomingFg, func() { a.acceptConflict(d.document, b, conflictIncoming) })
	sep()
	button(locales.ConflictAcceptBoth(), p.muted, func() { a.acceptConflict(d.document, b, conflictBoth) })
	sep()
	button(locales.ConflictCompare(), p.muted, func() { a.compareConflict(d.document, b) })
}

// conflictButtonView is the button at the foot of the editor that opens
// the merge editor of a file in conflict.
func (a *app) conflictButtonView(c *ui.Context, d *editor) {
	if d == nil || a.livePreview(d) || !a.conflictButton(d.document) {
		return
	}
	row := ui.Row(c.Key("conflict-resolve")).Absolute().Right(18).Bottom(18).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		if a.mergeIconButton(c, "conflict-prev", iconArrowUp, locales.ConflictPrev(), locales.MergePrevConflict()) {
			a.post(func() { a.conflictStep(d, -1) })
		}
		if a.mergeIconButton(c, "conflict-next", iconArrowDown, locales.ConflictNext(), locales.MergeNextConflict()) {
			a.post(func() { a.conflictStep(d, 1) })
		}
		b := ui.PrimaryButton(c.Key("conflict-resolve-button"), locales.ConflictResolveInMergeEditor()).Height(26)
		b.Tooltip(locales.ConflictResolveInMergeEditor())
		pressPose(b)
		if b.Clicked() {
			path := d.path
			a.post(func() { a.openMergeEditor(path, true) })
		}
	})
}
