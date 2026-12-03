package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/git"
	"mayoi/internal/highlight"
	"mayoi/internal/linediff"
	"mayoi/locales"
)

// openConflict shows where a file in conflict is resolved: the VS Code
// style's text editor, with its inline actions, or the classic merge view.
func (a *app) openConflict(path string, focus bool) {
	if t := a.mergeTab(path); t != nil {
		if c, i := a.locate(t); c != nil {
			a.keepTab(t)
			a.activate(c, i, focus)
		}
		return
	}
	if a.prefs().MergeStyle == "classic" {
		a.openMerge(path, focus)
		return
	}
	a.openPath(path, focus)
	if i := a.docIndex(path); i >= 0 {
		a.docs[i].merging = true
	}
}

// openMergeForStyle opens the merge view of a file in conflict in the
// style the settings choose.
func (a *app) openMergeForStyle(path string, focus bool) {
	if a.prefs().MergeStyle == "classic" {
		a.openMerge(path, focus)
		return
	}
	a.openMergeEditor(path, focus)
}

// openMergeEditor shows the merge of a file in conflict in the VS Code
// style's editor.
func (a *app) openMergeEditor(path string, focus bool) {
	a.openMergeEditorIn(a.column(), a.column().active+1, path, focus)
}

// openMergeEditorIn shows the merge of a file in conflict in a tab of a
// column, in the VS Code style.
func (a *app) openMergeEditorIn(col *column, at int, path string, focus bool) {
	if t := a.mergeTab(path); t != nil {
		if c, i := a.locate(t); c != nil {
			a.keepTab(t)
			a.activate(c, i, focus)
		}
		return
	}
	e, ok := a.git.entries[path]
	if !ok || !e.Conflicted() {
		a.openPath(path, focus)
		return
	}
	var op git.Op
	if st := a.git.status; st != nil {
		op = st.Op
	}
	v := &mergeView{path: path, entry: e, op: op, chosen: -1, current: -1, vscode: true, splitX: 50, splitY: 40}
	at = a.addTab(col, at, &colTab{merge: v})
	a.activate(col, at, focus)
	a.rememberTabs()
	a.refreshMerge(v)
}

// makeVSCodeMergeResult makes the result of the VS Code style's merge:
// the file as Git wrote it, with each conflict it still holds left at its
// base lines, and the conflicts resolved in the file already kept.
func (a *app) makeVSCodeMergeResult(v *mergeView, data []byte, diskErr error) {
	text := v.base
	fromFile := false
	open := -1
	if i := a.docIndex(v.path); i >= 0 {
		open = i
		text = a.docs[i].buf.Snapshot().String()
		v.crlf = a.docs[i].crlf
		fromFile = true
	} else if diskErr == nil && !isBinary(data) {
		work := string(data)
		if strings.Contains(work, "\r\n") {
			v.crlf = true
			work = strings.ReplaceAll(work, "\r\n", "\n")
		}
		text = work
		fromFile = true
	}
	if fromFile {
		snap := ui.NewTextBuffer(text).Snapshot()
		blocks := conflictBlocks(snap)
		if len(blocks) > 0 {
			if len(blocks) != len(v.regions) {
				fromFile = false
			} else {
				src := snap.String()
				hadNL := strings.HasSuffix(src, "\n")
				last := snap.LineCount()
				if hadNL {
					last-- // the empty line after the last newline
				}
				var out []string
				at := 0
				for i, b := range blocks {
					for l := at; l < b.start; l++ {
						out = append(out, snap.Line(l))
					}
					r := v.regions[i]
					out = append(out, clipLines(v.baseLines, r.baseLo, r.baseHi)...)
					at = b.end + 1
				}
				for l := at; l < last; l++ {
					out = append(out, snap.Line(l))
				}
				text = strings.Join(out, "\n")
				if hadNL {
					text += "\n"
				}
			}
		}
	}
	if !fromFile {
		text = v.base
	}
	if open >= 0 {
		v.doc = a.docs[open]
		v.doc.takeText([]byte(text), v.doc.encoding)
		v.crlf = v.doc.crlf
	} else {
		a.nextID++
		v.doc = newDocument(a.nextID, v.path, text, highlight.New(highlight.Lexer(v.path), a.invalidate))
		v.doc.crlf, v.doc.diskCRLF = v.crlf, v.crlf
		a.docs = append(a.docs, v.doc)
		if a.tree != nil {
			a.tree.Watch(v.path)
		}
	}
	v.ed = newEditor(v.doc)
	v.syncRegions()
	if !fromFile {
		a.applyNonConflicts(v, applyAll)
	}
	v.start = v.doc.buf.Snapshot().String()
	if r := a.git.repo; r != nil {
		v.oursShort = git.ShortHash(r.Head())
	}
	if v.theirs.Ref != "" {
		v.theirsShort = git.ShortHash(v.theirs.Ref)
	}
	a.workOutCombinations(v)
	if v.chosen < 0 && len(v.regions) > 0 {
		v.chosen, v.current = 0, 0
	}
}

// workOutCombinations works out, once, the lines each conflict combines
// to with the current side first, and whether it can.
func (a *app) workOutCombinations(v *mergeView) {
	v.own = [2][]sideHunk{
		hunksOf(v.baseLines, v.oursLines),
		hunksOf(v.baseLines, v.theirsLines),
	}
	if v.vsPairs == nil {
		v.vsPairs = linediff.Hunks(v.oursLines, v.theirsLines)
	}
	a.workOutAlignment(v)
	v.combineText = make([][]string, len(v.regions))
	v.combineOK = make([]bool, len(v.regions))
	for i, r := range v.regions {
		if lines, ok := combineMerge(v.regionBase(r), v.regionOurs(r), v.regionTheirs(r), true); ok {
			v.combineText[i], v.combineOK[i] = lines, true
		}
	}
	a.workOutWordSpans(v)
}

// workOutAlignment works out, once, the lines each input pane lacks that
// the other has, and the room it gives them: the panes stand at the same
// lines.
func (a *app) workOutAlignment(v *mergeView) {
	v.align = [2]map[int]float32{{}, {}}
	for _, h := range v.vsPairs {
		n := min(h.ALen, h.BLen)
		if h.ALen > n {
			// The current side has lines the incoming side lacks.
			if line := h.B + n; line < len(v.theirsLines) {
				v.align[1][line] += float32(h.ALen-n) * a.font.lineH
			}
		} else if h.BLen > n {
			// The incoming side has lines the current side lacks.
			if line := h.A + n; line < len(v.oursLines) {
				v.align[0][line] += float32(h.BLen-n) * a.font.lineH
			}
		}
	}
}

// workOutWordSpans works out, once, the words each side changed from the
// base, by line, and those of the base the sides changed, which the panes
// paint brighter than the lines around them.
func (a *app) workOutWordSpans(v *mergeView) {
	v.wordSpans = [2]map[int][]linediff.Span{{}, {}}
	v.baseWordSpans = map[int][]linediff.Span{}
	for side, hs := range v.own {
		baseLines, sideLines := v.baseLines, v.oursLines
		if side == 1 {
			sideLines = v.theirsLines
		}
		for _, h := range hs {
			n := min(h.ahi-h.alo, h.bhi-h.blo)
			for off := 0; off < n; off++ {
				b, s := lineAt(baseLines, h.alo+off), lineAt(sideLines, h.blo+off)
				if b == nil || s == nil {
					continue
				}
				bsp, ssp := linediff.Words(*b, *s)
				if len(ssp) > 0 {
					v.wordSpans[side][h.blo+off] = append(v.wordSpans[side][h.blo+off], ssp...)
				}
				if len(bsp) > 0 {
					v.baseWordSpans[h.alo+off] = mergeWordSpans(v.baseWordSpans[h.alo+off], bsp...)
				}
			}
			for off := n; off < h.bhi-h.blo; off++ {
				if s := lineAt(sideLines, h.blo+off); s != nil {
					v.wordSpans[side][h.blo+off] = append(v.wordSpans[side][h.blo+off], linediff.Span{Start: 0, End: len(*s)})
				}
			}
			for off := n; off < h.ahi-h.alo; off++ {
				if b := lineAt(baseLines, h.alo+off); b != nil {
					v.baseWordSpans[h.alo+off] = mergeWordSpans(v.baseWordSpans[h.alo+off], linediff.Span{Start: 0, End: len(*b)})
				}
			}
		}
	}
}

// lineAt returns the line i of lines, nil when it does not stand.
func lineAt(lines []string, i int) *string {
	if i < 0 || i >= len(lines) {
		return nil
	}
	return &lines[i]
}

// mergeWordSpans joins spans that touch or overlap, in order.
func mergeWordSpans(spans []linediff.Span, more ...linediff.Span) []linediff.Span {
	all := append(spans, more...)
	slices.SortFunc(all, func(x, y linediff.Span) int { return x.Start - y.Start })
	out := all[:0]
	for _, sp := range all {
		if n := len(out); n > 0 && sp.Start <= out[n-1].End {
			if sp.End > out[n-1].End {
				out[n-1].End = sp.End
			}
			continue
		}
		out = append(out, sp)
	}
	return out
}

// vsPaneBuf, vsPaneLines, vsPaneHL and vsPaneLineCount are a pane's text
// as the VS Code style shows it: its side, or the common version while
// Show Base is on.
func (v *mergeView) vsPaneBuf(k int) *ui.TextBuffer {
	if v.showBase && k != 1 {
		return v.baseBuf
	}
	return v.paneBuf(k)
}

func (v *mergeView) vsPaneLines(k int) []string {
	if v.showBase && k != 1 {
		return v.baseLines
	}
	return v.paneLines(k)
}

func (v *mergeView) vsPaneHL(k int) *highlight.Highlighter {
	if v.showBase && k != 1 {
		return v.baseHL
	}
	return v.paneHL(k)
}

func (v *mergeView) vsPaneLineCount(k int) int { return len(v.vsPaneLines(k)) }

// vsRegionLines is where a region stands in a pane: its side's lines, or
// its base's while Show Base is on.
func (v *mergeView) vsRegionLines(r *mergeRegion, k int) (int, int) {
	if v.showBase && k != 1 {
		return r.baseLo, r.baseHi
	}
	return v.regionLines(r, k)
}

// vsShowBase shows the common version in the input panes, or the sides
// again.
func (a *app) vsShowBase(v *mergeView, on bool) {
	if on && v.baseBuf == nil {
		v.baseBuf = ui.NewTextBuffer(v.base)
		v.baseHL = highlight.New(highlight.Lexer(v.path), a.invalidate)
	}
	v.showBase = on
	for _, k := range []int{0, 2} {
		v.panes[k].topSet = false
		v.panes[k].scroll.Y = 0
		v.panes[k].hscroll.X = 0
		v.lastY[k] = -1 // the sides lead, and the result follows them
	}
	v.lastY[1] = v.panes[1].scroll.Y
	a.invalidate()
}

// vsShowNonConflicts shows the changes no conflict holds in the input
// panes, with the action that takes each out of the result.
func (a *app) vsShowNonConflicts(v *mergeView, on bool) {
	v.showNonConflicts = on
	a.invalidate()
}

// notHeldStrict returns the changes of a side that no conflict covers: a
// change that only touches a conflict's edge is one of its own, which Git
// writes outside the markers.
func notHeldStrict(regions []*mergeRegion, hs []sideHunk) []sideHunk {
	var out []sideHunk
	for _, h := range hs {
		held := false
		for _, r := range regions {
			if h.alo < r.baseHi && h.ahi > r.baseLo {
				held = true
				break
			}
		}
		if !held {
			out = append(out, h)
		}
	}
	return out
}

// ignoreMergeHunk puts the base's lines of a change no conflict holds
// back in the result, as one step of undo.
func (a *app) ignoreMergeHunk(v *mergeView, side int, h sideHunk) {
	if v.doc == nil || v.ed == nil {
		return
	}
	result := v.resultLines()
	hs := hunksOf(v.baseLines, result)
	lines := v.oursLines
	if side == 1 {
		lines = v.theirsLines
	}
	want := clipLines(lines, h.blo, h.bhi)
	lo, hi := v.locateBase(result, hs, h.alo, h.ahi, want)
	if lo < 0 {
		return
	}
	v.replaceLines(lo, hi, clipLines(v.baseLines, h.alo, h.ahi))
}

// combineMerge merges the lines of a conflict's sides, current first or
// incoming first, and reports whether it could: word by word where the
// sides changed different words, and both in order where the base has no
// line for them to share.
func combineMerge(base, ours, theirs []string, currentFirst bool) ([]string, bool) {
	if text, ok := simpleMerge(base, ours, theirs); ok {
		return text, true
	}
	if slices.Equal(ours, theirs) {
		return append([]string{}, ours...), true
	}
	switch {
	case len(ours) == 0:
		return append([]string{}, theirs...), true
	case len(theirs) == 0:
		return append([]string{}, ours...), true
	case len(base) == 0:
		if currentFirst {
			return append(append([]string{}, ours...), theirs...), true
		}
		return append(append([]string{}, theirs...), ours...), true
	}
	return nil, false
}

// regionBase, regionOurs and regionTheirs return the lines of a region
// of each version.
func (v *mergeView) regionBase(r *mergeRegion) []string {
	return clipLines(v.baseLines, r.baseLo, r.baseHi)
}

func (v *mergeView) regionOurs(r *mergeRegion) []string {
	return clipLines(v.oursLines, r.oursLo, r.oursHi)
}

func (v *mergeView) regionTheirs(r *mergeRegion) []string {
	return clipLines(v.theirsLines, r.theirsLo, r.theirsHi)
}

// acceptsCombination reports whether the conflict can be combined, and
// the lines it combines to with the current side first.
func (v *mergeView) acceptsCombination(i int) ([]string, bool) {
	if i >= 0 && i < len(v.combineOK) && v.combineOK[i] {
		return v.combineText[i], true
	}
	return nil, false
}

// acceptCombination puts the combined lines of a conflict in the result,
// current first or incoming first.
func (a *app) acceptCombination(v *mergeView, i int, currentFirst bool) {
	r := v.regionAt(i)
	if r == nil {
		return
	}
	lines, ok := v.acceptsCombination(i)
	if !currentFirst || !ok {
		lines, ok = combineMerge(v.regionBase(r), v.regionOurs(r), v.regionTheirs(r), currentFirst)
	}
	if ok {
		a.replaceMergeRegion(v, r, lines)
	}
}

// ignoreMergeRegion puts the base's lines of a conflict back and counts
// it handled, as the result's Ignore does.
func (a *app) ignoreMergeRegion(v *mergeView, i int) {
	r := v.regionAt(i)
	if r == nil {
		return
	}
	a.replaceMergeRegion(v, r, v.regionBase(r))
	if v.ignored == nil {
		v.ignored = map[baseRange]bool{}
	}
	v.ignored[baseRange{r.baseLo, r.baseHi}] = true
}

// ignoreAllMerge puts the base's lines of every conflict back, as one
// step of undo, and counts them handled.
func (a *app) ignoreAllMerge(v *mergeView, left bool) {
	if v.doc == nil || v.ed == nil {
		return
	}
	snap := v.doc.buf.Snapshot()
	var edits []textEdit
	last := -1
	for _, r := range v.regions {
		if r.atLo < 0 || r.atLo < last {
			continue
		}
		if e, ok := mergeTextEdit(snap, r.atLo, r.atHi, v.regionBase(r)); ok {
			edits = append(edits, e)
		}
		last = r.atHi
		if v.ignored == nil {
			v.ignored = map[baseRange]bool{}
		}
		v.ignored[baseRange{r.baseLo, r.baseHi}] = true
	}
	if len(edits) > 0 {
		v.ed.edit(v.ed.sel, edits...)
	}
	v.syncRegions()
}

// resetVSMerge puts the result the merge opened with back, as one step
// of undo, and takes back what every conflict took.
func (a *app) resetVSMerge(v *mergeView) {
	if v.doc == nil || v.ed == nil {
		return
	}
	snap := v.doc.buf.Snapshot()
	if snap.String() != v.start {
		v.ed.edit(v.ed.sel, textEdit{0, snap.Len(), v.start})
	}
	v.ignored = nil
	v.syncRegions()
}

// completeVSMerge saves and stages the result, which ends the file's
// conflict, and closes the merge editor.
func (a *app) completeVSMerge(v *mergeView) {
	a.markMergeResolved(v, func() {
		if t := a.mergeTab(v.path); t != nil {
			a.closeTab(t, nil, nil)
		}
	})
}

// vsState is how a conflict's result reads in the VS Code style.
func (v *mergeView) vsState(r *mergeRegion) string {
	switch v.stateOf(r) {
	case regionLeft:
		return locales.MergeVSStateCurrent()
	case regionRight:
		return locales.MergeVSStateIncoming()
	case regionBoth:
		return locales.MergeVSStateBoth()
	case regionEdited:
		return locales.MergeVSStateEdited()
	case regionIgnored:
		return locales.MergeVSStateIgnored()
	}
	return locales.MergeVSNoChanges()
}

// vsConflictsLeft is the line of the result's head: how many conflicts
// still need a side, or that none does.
func (v *mergeView) vsConflictsLeft() string {
	if n := v.unresolved(); n > 0 {
		return locales.MergeVSConflictsLeft(n)
	}
	return locales.MergeVSAllResolved()
}

// vsPriority is the order a combination puts the sides in.
func vsPriority(currentFirst bool) string {
	if currentFirst {
		return locales.MergeVSPriorityCurrent()
	}
	return locales.MergeVSPriorityIncoming()
}

// vsCombination is the label of a conflict's combination action.
func vsCombination(currentFirst bool) string {
	return locales.MergeVSAcceptCombination(vsPriority(currentFirst))
}

// vsSideTitle names a side as the merge editor's head does: its short
// hash, and the ref it comes from.
func vsSideTitle(short string, side git.MergeSide) string {
	var parts []string
	if short != "" {
		parts = append(parts, short)
	}
	if ref := vsSideRef(side.Name); ref != "" {
		parts = append(parts, ref)
	}
	return strings.Join(parts, " · ")
}

// vsSideRef names the ref a side comes from, "" for a side whose name is
// a hash or none.
func vsSideRef(name string) string {
	if name == "" || name == "HEAD" || name == "Theirs" {
		return ""
	}
	if strings.HasPrefix(name, "refs/") {
		return name
	}
	if isHash(name) {
		return ""
	}
	if strings.ContainsAny(name, "~^@") || strings.HasPrefix(name, "origin/") {
		return name
	}
	return "refs/heads/" + name
}

// isHash reports whether s reads as a Git hash, short or whole.
func isHash(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

// vsIncomingLabel is the head of the incoming pane.
func (v *mergeView) vsIncomingLabel() string {
	return strings.TrimSpace(locales.MergeVSIncomingPane(vsSideTitle(v.theirsShort, v.theirs)))
}

// vsCurrentLabel is the head of the current pane.
func (v *mergeView) vsCurrentLabel() string {
	return strings.TrimSpace(locales.MergeVSCurrentPane(vsSideTitle(v.oursShort, v.ours)))
}

// vsResultLabel is the head of the result pane.
func (a *app) vsResultLabel(v *mergeView) string {
	return locales.MergeVSResultPane(a.relOrPath(v.path))
}

// syncVSBasePanes has the three panes scroll together while the inputs
// show the base: both inputs stand at the same lines, and the result
// follows the base it merged.
func (a *app) syncVSBasePanes(v *mergeView) {
	for k := range 3 {
		if v.panes[k].sweeping {
			return
		}
	}
	moved := -1
	for k := range 3 {
		if v.panes[k].scroll.Y != v.lastY[k] {
			moved = k
			break
		}
	}
	if moved >= 0 && v.doc != nil {
		hs := linediff.Hunks(v.baseLines, v.resultLines())
		end := func(k int) float32 {
			return max(0, 2*editorPadY+a.mergeGeometry(v, k).top(v.vsPaneLineCount(k))-v.panes[k].viewH)
		}
		h := v.panes[moved].viewH
		s := v.panes[moved].scroll.Y
		off := clamp(min(s, h/2)+h/2-min(end(moved)-s, h/2), 0, h)
		line := a.mergeGeometry(v, moved).atF(s + off - editorPadY)
		base := line
		if moved == 1 {
			base = mapMergeLine(hs, line, true) // the result maps back to the base
		}
		for k := range 3 {
			if k == moved {
				continue
			}
			at := base
			if k == 1 {
				at = mapMergeLine(hs, base, false)
			}
			v.panes[k].scroll.Y = clamp(editorPadY+a.mergeGeometry(v, k).topF(at)-off, 0, end(k))
		}
	}
	for k := range 3 {
		v.lastY[k] = v.panes[k].scroll.Y
	}
}

// vsChooseMergeLine takes the region a click in a pane went to, by the
// lines that pane shows: a side's, or the base's while Show Base is on.
func (a *app) vsChooseMergeLine(v *mergeView, pane int, y float32) {
	line := a.mergeGeometry(v, pane).at(y + v.panes[pane].scroll.Y - editorPadY)
	for i, r := range v.regions {
		lo, hi := v.vsRegionLines(r, pane)
		if line >= lo && line < max(hi, lo+1) {
			v.chosen, v.current = i, i
			a.invalidate()
			return
		}
	}
}

// stepVSMergeRegion goes to the next conflict, or the previous one for a
// step of -1, round the ends.
func (a *app) stepVSMergeRegion(v *mergeView, step int) {
	if len(v.regions) == 0 {
		return
	}
	at := max(v.chosen, v.current, 0)
	v.chosen = ((at+step)%len(v.regions) + len(v.regions)) % len(v.regions)
	v.current = v.chosen
	a.revealVSMergeRegion(v, v.chosen)
	a.invalidate()
}

// revealVSMergeRegion scrolls each pane so a conflict shows a third of
// the way down.
func (a *app) revealVSMergeRegion(v *mergeView, i int) {
	r := v.regionAt(i)
	if r == nil {
		return
	}
	room := v.panes[1].viewH - a.font.lineH*4
	if room <= 0 {
		return
	}
	at := [3]int{r.oursLo, max(r.atLo, 0), r.theirsLo}
	if v.showBase {
		at[0], at[2] = r.baseLo, r.baseLo
	}
	for k, line := range at {
		g := a.mergeGeometry(v, k)
		y := max(0, editorPadY+g.top(line)-room/3)
		if k == 1 {
			y = max(0, y-g.gaps[line])
		}
		v.panes[k].scroll.Y = y
	}
	v.lastY = [3]float32{v.panes[0].scroll.Y, v.panes[1].scroll.Y, v.panes[2].scroll.Y}
	a.invalidate()
}

// vsMergeKey takes the VS Code style's keys: Alt+1 accepts incoming,
// Alt+2 current and Alt+3 their combination, and ] and [ step between
// conflicts.
func (a *app) vsMergeKey(v *mergeView, ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown || len(v.regions) == 0 {
		return false
	}
	i := v.chosen
	if i < 0 || i >= len(v.regions) {
		i = 0
	}
	if ev.Mods == ui.Alt {
		switch ev.Key {
		case ui.Key1:
			a.takeMergeSide(v, i, false)
			a.flashMergeRegion(v, i)
			return true
		case ui.Key2:
			a.takeMergeSide(v, i, true)
			a.flashMergeRegion(v, i)
			return true
		case ui.Key3:
			a.acceptCombination(v, i, true)
			a.flashMergeRegion(v, i)
			return true
		}
	}
	if ev.Mods&^ui.Shift == 0 {
		switch ev.Key {
		case ui.KeyBracketRight:
			a.stepVSMergeRegion(v, 1)
			return true
		case ui.KeyBracketLeft:
			a.stepVSMergeRegion(v, -1)
			return true
		}
	}
	return false
}

// resetMergeRegion puts the base's lines of a conflict back, unchecked.
func (a *app) resetMergeRegion(v *mergeView, i int) {
	r := v.regionAt(i)
	if r == nil {
		return
	}
	a.replaceMergeRegion(v, r, v.regionBase(r))
	delete(v.ignored, baseRange{r.baseLo, r.baseHi})
}

// toggleVSMergeSide checks or unchecks a side of a conflict, taking it
// into the result or out again.
func (a *app) toggleVSMergeSide(v *mergeView, i int, left bool) {
	r := v.regionAt(i)
	if r == nil {
		return
	}
	st := v.stateOf(r)
	if left {
		switch st {
		case regionLeft:
			a.resetMergeRegion(v, i)
		case regionBoth:
			a.takeMergeSide(v, i, false)
		default:
			a.takeMergeSide(v, i, true)
		}
		return
	}
	switch st {
	case regionRight:
		a.resetMergeRegion(v, i)
	case regionBoth:
		a.takeMergeSide(v, i, true)
	default:
		a.takeMergeSide(v, i, false)
	}
}
