package main

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"mayoi/internal/linediff"
	"mayoi/locales"
)

// syncVSOrClassicPanes has the panes of a merge keep together as the
// style shows them: all three in the VS Code style, and the classic
// view's as it lays them out.
func (a *app) syncVSOrClassicPanes(v *mergeView) {
	if v.vscode && v.showBase {
		a.syncVSBasePanes(v)
		return
	}
	a.syncMergePanes(v)
}

// mergeVSCodeUI shows the VS Code style's merge: incoming and current
// above, the result below, with the actions of each conflict in them.
func (a *app) mergeVSCodeUI(c *ui.Context, v *mergeView) {
	p := a.pal
	if v.splitX <= 0 {
		v.splitX = 50
	}
	if v.splitY <= 0 {
		v.splitY = 40
	}
	if v.vsPairs == nil {
		v.vsPairs = linediff.Hunks(v.oursLines, v.theirsLines)
	}
	incomingLabel, currentLabel := v.vsIncomingLabel(), v.vsCurrentLabel()
	if v.showBase {
		incomingLabel, currentLabel = locales.MergeVSBasePane(), locales.MergeVSBasePane()
	}
	ui.Column(c.Key("vs-merge")).Fill().Background(p.editor).Children(func() {
		ui.SplitVerticalPercent(c.Key("vs-merge-v"), &v.splitY, func() {
			if v.stacked {
				ui.SplitVerticalPercent(c.Key("vs-merge-inputs-v"), &v.splitX, func() {
					a.vsMergePane(c, v, 2, incomingLabel, true)
				}, func() {
					a.vsMergePane(c, v, 0, currentLabel, false)
				}).Fill()
				return
			}
			ui.SplitPercent(c.Key("vs-merge-inputs"), &v.splitX, func() {
				a.vsMergePane(c, v, 2, incomingLabel, true)
			}, func() {
				a.vsMergePane(c, v, 0, currentLabel, false)
			}).Fill()
		}, func() {
			a.vsMergePane(c, v, 1, a.vsResultLabel(v), false)
		}).Fill()
	})
}

// vsMergePane is one pane of the VS Code style's merge: its head over a
// pane that scrolls its text both ways, with a row of actions above each
// conflict. Pane 1, the result, is the one edited.
func (a *app) vsMergePane(c *ui.Context, v *mergeView, k int, label string, incoming bool) {
	p, f := a.pal, a.font
	buf := v.vsPaneBuf(k)
	if buf == nil {
		return
	}
	key := fmt.Sprintf("vs-merge-pane-%d", k)
	ui.Column(c.Key(key)).Grow(1).MinWidth(0).MinHeight(0).Children(func() {
		a.vsMergeHead(c, v, k, label, incoming)
		pane := ui.ScrollHorizontal(c.Key(key + "-scroll")).TrackScroll(&v.panes[k].hscroll).
			FillWidth().Grow(1).MinHeight(0).Background(p.editor)
		pane.Children(func() {
			view := v.panes[k].hscroll.Bounds(c)
			view.H = v.panes[k].scroll.Bounds(c).H
			v.panes[k].viewH = view.H
			wrap := a.wrapsMerge(v)
			ver := buf.Version()
			textX := a.vsMergeTextX(v, k)
			contentW := view.W
			if !wrap {
				if v.panes[k].wideVer != ver+1 {
					v.panes[k].wideVer = ver + 1
					v.panes[k].widest = widestOf(v.vsPaneLines(k))
				}
				contentW = max(view.W, textXOf(f, v.panes[k].widest))
			}
			gaps := a.vsMergeGaps(v, k)
			v.panes[k].gaps = gaps
			area := ui.TextAreaBufferBase(c, buf).
				Font(f.family).FontSize(f.size).FontWeight(f.weight).FixedLineHeight(f.lineH).TextColor(p.text).
				TabSize(float32(f.tabSize)).FillHeight().Padding(editorPadY, textPadR, editorPadY, textX).
				Label(label).Tooltip(label)
			if k != 1 && !v.panes[k].topSet {
				// A new area puts its caret at the end: the sides start at
				// their first line, as the result does.
				area.SetTextSelection(0, 0)
				v.panes[k].topSet = true
			}
			if h := v.vsPaneHL(k); h != nil && h.Lexer() != nil {
				snap := buf.Snapshot()
				first, last := a.linesInView(a.mergeGeometry(v, k), v.panes[k].scroll.Y, view.H)
				h.Request(snap, first, last)
				area.TextRanges(v.panes[k].colors.ranges(h, p, snap, first, last, f.bold())...)
			}
			if len(gaps) > 0 {
				var gs []ui.TextGap
				for line, height := range gaps {
					gs = append(gs, ui.TextGap{Para: line, Height: height})
				}
				slices.SortFunc(gs, func(x, y ui.TextGap) int { return x.Para - y.Para })
				area.TextGaps(gs...)
			}
			if k == 1 {
				vimKeys := a.prefs().Vim && v.ed.vim.mode != vimInsert
				area.ReadOnly(vimKeys || a.chording() || v.ed.locked())
				a.takeKeys(area, placeEditor, func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						a.chooseMergeLine(v, 1, ev.Y)
					}
					if ev.Kind == ui.InputScroll && max(ev.DX, -ev.DX) > max(ev.DY, -ev.DY) {
						s := &v.panes[1].hscroll
						if x := clamp(s.X+ev.DX, 0, s.MaxX); x != s.X {
							s.X = x
							a.invalidate()
						}
						return true
					}
					if a.vsMergeKey(v, ev) {
						return true
					}
					return a.editorKey(v.ed, ev)
				})
				a.mergeResultSync(c, area, ver)
			} else {
				area.ReadOnly(true)
				a.takeKeys(area, placeDiff, func(ev ui.InputEvent) bool {
					if v.showBase && ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						a.vsChooseMergeLine(v, k, ev.Y)
						return true
					}
					if a.vsMergeKey(v, ev) {
						return true
					}
					return a.mergePaneKey(v, k, ev)
				})
			}
			if contentW > 0 {
				area.Width(contentW)
			} else {
				area.FillWidth()
			}
			if wrap {
				v.panes[k].hscroll.X = 0
				area.TrackLines(&v.panes[k].lines)
			} else {
				area.NoWrap()
				if len(gaps) > 0 {
					area.TrackLines(&v.panes[k].lines)
				}
			}
			area.TrackScroll(&v.panes[k].scroll).
				ScrollbarInsets(2, max(0, v.panes[k].hscroll.MaxX-v.panes[k].hscroll.X)+2, 2, 0)
			snap := buf.Snapshot()
			area.Draw(func(pt *ui.Painter, r ui.Rect) { a.paintVSMergePane(pt, v, k, r, textX, snap, view.W) })
			a.vsMergeLenses(c, v, k, view, textX)
		})
		if k == 1 {
			a.vsCompleteButton(c, v)
		}
	})
}

// vsMergeHead is the head of a pane: what it is, and the buttons that
// open the file and hold more actions.
func (a *app) vsMergeHead(c *ui.Context, v *mergeView, k int, label string, incoming bool) {
	p := a.pal
	row := ui.Row(c.Key(fmt.Sprintf("vs-merge-head-%d", k))).Height(24).Padding(0, 8, 0, 8).Gap(6).
		AlignItems(ui.Center).Background(p.chrome)
	row.Children(func() {
		ui.Text(c, label).FontSize(10.5).FontWeight(600).LetterSpacing(0.3).TextColor(p.muted).SingleLine().Shrink(1)
		ui.Spacer(c)
		if k == 1 {
			col := p.addedFg
			if v.unresolved() > 0 {
				col = p.dangerFg
			}
			if n := len(v.regions); n > 0 {
				idx := v.chosen
				if idx < 0 || idx >= n {
					idx = 0
				}
				ui.Text(c, locales.MergeVSConflictIndex(strconv.Itoa(idx+1), strconv.Itoa(n))).
					FontSize(10.5).TextColor(p.muted).SingleLine().Shrink(0)
				ui.Text(c, "·").FontSize(10.5).TextColor(p.faint).SingleLine().Shrink(0)
			}
			ui.Text(c, v.vsConflictsLeft()).FontSize(10.5).TextColor(col).SingleLine().Shrink(0)
			if a.mergeIconButton(c, "vs-prev", iconArrowUp, locales.ConflictPrev(), locales.MergePrevConflict()) {
				a.post(func() { a.stepVSMergeRegion(v, -1) })
			}
			if a.mergeIconButton(c, "vs-next", iconArrowDown, locales.ConflictNext(), locales.MergeNextConflict()) {
				a.post(func() { a.stepVSMergeRegion(v, 1) })
			}
		}
		if a.iconButton(c.Key(fmt.Sprintf("vs-open-%d", k)), iconOpenFile, locales.MergeVSOpenFile(), false).Clicked() {
			a.post(func() { a.openPath(v.path, true) })
		}
		more := a.iconButton(c.Key(fmt.Sprintf("vs-more-%d", k)), iconMore, locales.MergeMoreActions(), false)
		more.Menu(func(m *ui.Menu) {
			a.vsMergeMenu(m, v, k, incoming)
		})
	})
}

// vsMergeMenu is the menu of a pane's head.
func (a *app) vsMergeMenu(m *ui.Menu, v *mergeView, k int, incoming bool) {
	if k != 1 {
		if incoming {
			if m.Item(locales.MergeVSAcceptAllIncoming()).Chosen() {
				a.post(func() { a.resolveUsingMerge(v, false) })
			}
			if m.Item(locales.MergeVSIgnoreAllIncoming()).Chosen() {
				a.post(func() { a.ignoreAllMerge(v, false) })
			}
			if m.Item(locales.MergeVSCompareBase()).Chosen() {
				a.post(func() { a.compareMergeContents(v, "base", "theirs") })
			}
		} else {
			if m.Item(locales.MergeVSAcceptAllCurrent()).Chosen() {
				a.post(func() { a.resolveUsingMerge(v, true) })
			}
			if m.Item(locales.MergeVSIgnoreAllCurrent()).Chosen() {
				a.post(func() { a.ignoreAllMerge(v, true) })
			}
			if m.Item(locales.MergeVSCompareBase()).Chosen() {
				a.post(func() { a.compareMergeContents(v, "base", "ours") })
			}
		}
		m.Separator()
	}
	m.Separator()
	base := locales.MergeVSShowBase()
	if v.showBase {
		base = locales.MergeVSHideBase()
	}
	if m.Item(base).Checked(v.showBase).Chosen() {
		a.post(func() { a.vsShowBase(v, !v.showBase) })
	}
	if k != 1 {
		non := locales.MergeVSShowNonConflicts()
		if v.showNonConflicts {
			non = locales.MergeVSHideNonConflicts()
		}
		if m.Item(non).Checked(v.showNonConflicts).Chosen() {
			a.post(func() { a.vsShowNonConflicts(v, !v.showNonConflicts) })
		}
	}
	if m.Item(locales.MergeVSResetResult()).Chosen() {
		a.post(func() { a.resetVSMerge(v) })
	}
	if k == 1 && m.Item(locales.MergeVSComplete()).Chosen() {
		a.post(func() { a.completeVSMerge(v) })
	}
	if m.Item(locales.MergeVSSwitchLayout()).Chosen() {
		a.post(func() {
			v.stacked = !v.stacked
			a.invalidate()
		})
	}
}

// vsMergeLenses is the actions above the conflicts of a pane, and the
// checkboxes of its two sides.
func (a *app) vsMergeLenses(c *ui.Context, v *mergeView, k int, view ui.Rect, textX float32) {
	g := a.mergeGeometry(v, k)
	sc := v.panes[k].scroll.Y
	hs := v.panes[k].hscroll.X
	lines := v.vsPaneLineCount(k)
	ui.Box(c.Key(fmt.Sprintf("vs-lenses-%d", k))).Absolute().Top(0).Left(0).Right(0).Bottom(0).Clip().PassThrough().Children(func() {
		for i, r := range v.regions {
			lo, _ := v.vsRegionLines(r, k)
			if lo < 0 || lo > lines {
				continue
			}
			if lo == lines {
				lo = max(0, lines-1)
			}
			y := editorPadY + g.top(lo) - g.gaps[lo] - sc
			if y+a.font.lineH < 0 || y > view.H {
				continue
			}
			if k == 1 {
				a.vsResultLens(c, v, i, r, y, textX-hs)
				continue
			}
			row := ui.Row(c.Key(fmt.Sprintf("vs-lens-%d-%d", k, i))).Absolute().Left(textX - hs).Top(y).
				Height(a.font.lineH).Gap(6).AlignItems(ui.Center)
			row.Children(func() {
				a.vsInputLens(c, v, k, i)
			})
			if !v.showBase {
				a.vsInputCheck(c, v, k, i, y)
			}
		}
		if v.showNonConflicts && k != 1 && !v.showBase {
			side := btoi(k == 2)
			for _, h := range notHeldStrict(v.regions, v.own[side]) {
				ln := h.blo
				if ln < 0 || ln >= lines {
					if h.blo == h.bhi && h.blo > 0 {
						ln = h.blo - 1
					} else {
						continue
					}
				}
				y := editorPadY + g.top(ln) - g.gaps[ln] - sc
				if y+a.font.lineH < 0 || y > view.H {
					continue
				}
				hunk, s := h, side
				row := ui.Row(c.Key(fmt.Sprintf("vs-hunk-lens-%d-%d-%d", s, h.alo, h.blo))).
					Absolute().Left(textX - hs).Top(y).Height(a.font.lineH).Gap(6).AlignItems(ui.Center)
				row.Children(func() {
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("vs-hunk-ignore-%d-%d-%d", s, hunk.alo, hunk.blo))).
						Height(a.font.lineH).Label(locales.MergeVSIgnoreChange()).Cursor(ui.CursorPointer)
					if btn.Hovered() {
						ui.Text(c, locales.MergeVSIgnoreChange()).FontSize(a.font.size * 0.85).TextColor(a.pal.text)
					} else {
						ui.Text(c, locales.MergeVSIgnoreChange()).FontSize(a.font.size * 0.85).TextColor(a.pal.muted)
					}
					if btn.Clicked() {
						a.post(func() { a.ignoreMergeHunk(v, s, hunk) })
					}
				})
			}
		}
	})
}

// vsInputLens is the row above a conflict of an input pane: take the
// side, combine it, or ignore it.
func (a *app) vsInputLens(c *ui.Context, v *mergeView, k, i int) {
	p := a.pal
	side := p.addedFg
	accept := locales.MergeVSAcceptCurrent()
	left := true
	if k == 2 {
		side = p.incomingFg
		accept = locales.MergeVSAcceptIncoming()
		left = false
	}
	btn := func(label string, col ui.Color, act func()) {
		b := ui.ButtonBase(c.Key(fmt.Sprintf("vs-lens-btn-%d-%d-%s", k, i, label))).Height(a.font.lineH).
			Label(label).Cursor(ui.CursorPointer)
		if b.Hovered() {
			col = p.text
		}
		b.Children(func() { ui.Text(c, label).FontSize(a.font.size * 0.85).TextColor(col) })
		if b.Clicked() {
			a.post(func() {
				v.chosen, v.current = i, i
				act()
			})
		}
	}
	sep := func() { ui.Text(c, "|").FontSize(a.font.size * 0.8).TextColor(p.faint) }
	btn(accept, side, func() { a.takeMergeSide(v, i, left); a.flashMergeRegion(v, i) })
	if _, ok := v.acceptsCombination(i); ok {
		sep()
		btn(vsCombination(left), side, func() { a.acceptCombination(v, i, left); a.flashMergeRegion(v, i) })
	}
	sep()
	btn(locales.MergeVSIgnore(), p.muted, func() { a.dropMergeSide(v, i, left); a.flashMergeRegion(v, i) })
}

// vsResultLens is the status row above a conflict of the result, whose
// actions show as the pointer comes over it.
func (a *app) vsResultLens(c *ui.Context, v *mergeView, i int, r *mergeRegion, y, left float32) {
	p := a.pal
	st := v.stateOf(r)
	col := p.muted
	switch st {
	case regionLeft, regionBoth:
		col = p.addedFg
	case regionRight:
		col = p.incomingFg
	case regionEdited:
		col = p.changed
	case regionIgnored:
		col = p.muted
	}
	row := ui.ButtonBase(c.Key(fmt.Sprintf("vs-res-lens-%d", i))).Absolute().Left(left).Right(10).Top(y).
		Height(a.font.lineH).Gap(6).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer)
	if row.Clicked() {
		a.post(func() {
			v.chosen, v.current = i, i
			a.invalidate()
		})
	}
	row.Children(func() {
		ui.Text(c, v.vsState(r)).FontSize(10.5).TextColor(col).SingleLine()
		if row.Hovered() {
			sep := func() { ui.Text(c, "|").FontSize(a.font.size * 0.8).TextColor(p.faint) }
			btn := func(label string, col ui.Color, act func()) {
				b := ui.ButtonBase(c.Key(fmt.Sprintf("vs-res-lens-btn-%d-%s", i, label))).Height(a.font.lineH).
					Label(label).Cursor(ui.CursorPointer)
				if b.Hovered() {
					col = p.text
				}
				b.Children(func() { ui.Text(c, label).FontSize(a.font.size * 0.85).TextColor(col) })
				if b.Clicked() {
					a.post(func() {
						v.chosen, v.current = i, i
						act()
					})
				}
			}
			sep()
			btn(locales.MergeVSAcceptIncoming(), p.incomingFg, func() { a.takeMergeSide(v, i, false); a.flashMergeRegion(v, i) })
			sep()
			btn(locales.MergeVSAcceptCurrent(), p.addedFg, func() { a.takeMergeSide(v, i, true); a.flashMergeRegion(v, i) })
			if _, ok := v.acceptsCombination(i); ok {
				sep()
				btn(vsCombination(true), p.changed, func() { a.acceptCombination(v, i, true); a.flashMergeRegion(v, i) })
			}
			sep()
			btn(locales.MergeVSIgnore(), p.muted, func() { a.ignoreMergeRegion(v, i); a.flashMergeRegion(v, i) })
			sep()
			btn(locales.MergeVSResetRegion(), p.muted, func() { a.resetMergeRegion(v, i) })
		}
		if st != regionUndecided {
			ui.Spacer(c)
			ui.Icon(c, iconCheck).FontSize(13).TextColor(p.added)
		}
	})
}

// vsInputCheck is the checkbox of a side of a conflict: checked while the
// side's lines stand in the result.
func (a *app) vsInputCheck(c *ui.Context, v *mergeView, k, i int, y float32) {
	p := a.pal
	r := v.regionAt(i)
	if r == nil {
		return
	}
	st := v.stateOf(r)
	checked := k == 0 && (st == regionLeft || st == regionBoth) ||
		k == 2 && (st == regionRight || st == regionBoth)
	b := ui.ButtonBase(c.Key(fmt.Sprintf("vs-check-%d-%d", k, i))).Absolute().Right(10).Top(y+a.font.lineH+2).
		Size(16, 16).Radius(3).Label(locales.MergeVSIgnore()).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(p.hover)
	}
	if checked {
		b.Children(func() { ui.Icon(c, iconCheck).FontSize(13).TextColor(p.added) })
	} else {
		b.Border(1, p.border)
	}
	if b.Clicked() {
		left := k == 0
		a.post(func() { a.toggleVSMergeSide(v, i, left) })
	}
}

// vsCompleteButton is the button at the foot of the result that ends the
// file's conflict.
func (a *app) vsCompleteButton(c *ui.Context, v *mergeView) {
	p := a.pal
	ui.Row(c.Key("vs-merge-complete")).Absolute().Right(14).Bottom(14).Children(func() {
		b := ui.PrimaryButton(c.Key("vs-merge-complete-button"), locales.MergeVSComplete()).Height(28)
		b.Tooltip(locales.MergeVSComplete()).Shadow(0, 2, 8, 0, p.shadow)
		pressPose(b)
		if b.Clicked() {
			a.post(func() { a.completeVSMerge(v) })
		}
	})
}

// vsMergeGaps gives the line each conflict starts at the room of the row
// above it, and each change no conflict holds that the panes show.
func (a *app) vsMergeGaps(v *mergeView, k int) map[int]float32 {
	n := v.vsPaneLineCount(k)
	if n == 0 {
		return nil
	}
	gaps := map[int]float32{}
	add := func(line int, height float32) {
		if line < 0 || line >= n {
			return
		}
		gaps[line] += height
	}
	// The panes stand at the same lines: the lines one lacks that the
	// other has take the room of a blank row.
	if k != 1 && !v.showBase {
		for line, height := range v.align[btoi(k == 2)] {
			add(line, height)
		}
	}
	for _, r := range v.regions {
		lo, _ := v.vsRegionLines(r, k)
		if lo >= n {
			lo = n - 1
		}
		add(lo, a.font.lineH)
	}
	if v.showNonConflicts && k != 1 && !v.showBase {
		for _, h := range notHeldStrict(v.regions, v.own[btoi(k == 2)]) {
			lo := h.blo
			if lo == n && h.blo == h.bhi {
				lo = n - 1 // a deletion at the end of the file
			}
			add(lo, a.font.lineH)
		}
	}
	if len(gaps) == 0 {
		return nil
	}
	return gaps
}

// vsMergeTextX is where a pane's text starts, past its line numbers.
func (a *app) vsMergeTextX(v *mergeView, k int) float32 {
	digits := max(len(strconv.Itoa(v.vsPaneLineCount(k))), 2)
	return float32(digits)*a.font.charW + 18
}

// paintVSMergePane paints the line numbers, the tint of each conflict and
// its mark in a pane of the VS Code style's merge, and the words each side
// changed.
func (a *app) paintVSMergePane(pt *ui.Painter, v *mergeView, k int, r ui.Rect, textX float32, snap ui.TextSnapshot, viewW float32) {
	p := a.pal
	g := a.mergeGeometry(v, k)
	sc := v.panes[k].scroll.Y
	lineH := a.font.lineH
	lines := v.vsPaneLineCount(k)
	first := max(g.at(sc-editorPadY)-1, 0)
	last := min(g.at(sc+v.panes[k].viewH)+2, lines-1)
	fill := func(lo, hi int, col ui.Color) {
		for i := max(lo, first); i < min(hi, last+1); i++ {
			if g.hidden(i) {
				continue
			}
			y := r.Y + editorPadY + g.top(i) - sc
			pt.Fill(ui.Rect{X: r.X + textX, Y: y, W: max(0, r.W-textX), H: lineH}, col, 0)
		}
	}
	rail := func(lo, hi int, col ui.Color) {
		y := r.Y + editorPadY + g.top(lo) - sc
		bot := y + lineH*float32(max(hi-lo, 1))
		pt.Fill(ui.Rect{X: r.X + textX, Y: y, W: 3, H: max(bot-y, 2)}, col, 0)
	}
	// words paints the runs of a line that changed brighter than its block.
	words := func(line int, spans []linediff.Span, col ui.Color) {
		if len(spans) == 0 || g.lines != nil || line < 0 || line >= snap.LineCount() {
			return
		}
		text := snap.Line(line)
		y := r.Y + editorPadY + g.top(line) - sc
		for _, sp := range spans {
			lo, hi := min(max(sp.Start, 0), len(text)), min(max(sp.End, 0), len(text))
			if lo >= hi {
				continue
			}
			x0 := a.font.width(text[:lo])
			x1 := a.font.width(text[:hi])
			pt.Fill(ui.Rect{X: r.X + textX + x0 - v.panes[k].hscroll.X, Y: y, W: max(x1-x0, 2), H: lineH}, col, 0)
		}
	}
	for i, reg := range v.regions {
		lo, hi := v.vsRegionLines(reg, k)
		if lo < 0 || hi < lo {
			continue
		}
		col := p.added
		if k == 2 {
			col = p.incoming
		}
		if k == 1 {
			switch v.stateOf(reg) {
			case regionUndecided:
				col = p.danger
			case regionRight:
				col = p.incoming
			case regionBoth, regionEdited:
				col = p.changed
			case regionIgnored:
				col = p.muted
			}
		}
		if k != 1 && v.showBase {
			col = p.danger // the common version stands where the sides differ
		}
		alpha := float32(0.10)
		if k == 1 {
			alpha = 0.08
		}
		if i == v.chosen {
			alpha += 0.06
		}
		fill(lo, hi, col.Alpha(alpha))
		rail(lo, hi, col.Alpha(0.55))
		// The lines the side changed read brighter than those it only
		// includes, and the words it changed brighter still.
		if k != 1 && v.showBase {
			for i := max(lo, first); i < min(hi, last+1); i++ {
				words(i, v.baseWordSpans[i], col.Alpha(0.24))
			}
			continue
		}
		if k != 1 {
			own := v.own[btoi(k == 2)]
			for _, h := range own {
				a0, a1 := max(h.blo, lo), min(h.bhi, hi)
				if a0 >= a1 {
					continue
				}
				fill(a0, a1, col.Alpha(0.18))
				for i := max(a0, first); i < min(a1, last+1); i++ {
					words(i, v.wordSpans[btoi(k == 2)][i], col.Alpha(0.28))
				}
			}
		}
	}
	// The changes no conflict holds show, when the setting has it, with
	// the actions above them.
	if v.showNonConflicts && k != 1 && !v.showBase {
		side := btoi(k == 2)
		col := p.added
		if k == 2 {
			col = p.incoming
		}
		for _, h := range notHeldStrict(v.regions, v.own[side]) {
			fill(h.blo, h.bhi, col.Alpha(0.06))
			for i := max(h.blo, first); i < min(h.bhi, last+1); i++ {
				words(i, v.wordSpans[side][i], col.Alpha(0.24))
			}
		}
	}
	// The blank, hatched rows of the lines the other side has and this one
	// lacks, which keep the two sides at the same lines.
	if k != 1 && !v.showBase {
		side := btoi(k == 2)
		for line, ah := range v.align[side] {
			if ah <= 0 || line < first || line > last+2 {
				continue
			}
			gapTop := r.Y + editorPadY + g.top(line) - g.gaps[line] - sc
			lens := float32(0)
			for _, reg := range v.regions {
				if lo, _ := v.vsRegionLines(reg, k); lo == line {
					lens = lineH
					break
				}
			}
			if lens == 0 && v.showNonConflicts {
				for _, h := range notHeldStrict(v.regions, v.own[side]) {
					if h.blo == line {
						lens = lineH
						break
					}
				}
			}
			y := gapTop + lens
			if y+ah < r.Y || y > r.Y+r.H {
				continue
			}
			rect := ui.Rect{X: r.X + textX, Y: y, W: max(0, r.W-textX), H: ah}
			pt.Clip(r, 0, func() {
				pt.Fill(rect, p.text.Alpha(0.035), 0)
				for x := rect.X - rect.H; x < rect.X+rect.W; x += 8 {
					pt.StrokePolyline([][2]float32{{x, rect.Y + rect.H}, {x + rect.H, rect.Y}}, 1, p.faint.Alpha(0.22))
				}
			})
		}
	}
	// The result's words: those of the side it took, or of the base where
	// no side stands.
	if k == 1 {
		for _, reg := range v.regions {
			if reg.atLo < 0 || reg.atHi <= reg.atLo {
				continue
			}
			st := v.stateOf(reg)
			spans := func(line int) []linediff.Span { return nil }
			col := p.danger
			switch st {
			case regionLeft:
				if reg.atHi-reg.atLo == reg.oursHi-reg.oursLo {
					spans = func(line int) []linediff.Span { return v.wordSpans[0][reg.oursLo+line-reg.atLo] }
					col = p.added
				}
			case regionRight:
				if reg.atHi-reg.atLo == reg.theirsHi-reg.theirsLo {
					spans = func(line int) []linediff.Span { return v.wordSpans[1][reg.theirsLo+line-reg.atLo] }
					col = p.incoming
				}
			case regionUndecided, regionIgnored:
				if reg.atHi-reg.atLo == reg.baseHi-reg.baseLo {
					spans = func(line int) []linediff.Span { return v.baseWordSpans[reg.baseLo+line-reg.atLo] }
				}
			}
			for i := max(reg.atLo, first); i < min(reg.atHi, last+1); i++ {
				words(i, spans(i), col.Alpha(0.24))
			}
		}
	}
	// The line numbers, and the mark of each conflict in their gutter.
	for i := first; i <= last; i++ {
		if g.hidden(i) {
			continue
		}
		y := r.Y + editorPadY + g.top(i) - sc
		s := strconv.Itoa(i + 1)
		span := ui.Span{Text: s, Size: a.font.size * 0.78, Color: p.gutter}
		w, h := pt.MeasureText(0, span)
		pt.RichText(r.X+textX-10-w, y+(lineH-h)/2, 0, span)
	}
	// The mark of each conflict in the gutter of its line numbers, and
	// along the right edge where the scroll bar goes.
	for _, reg := range v.regions {
		lo, _ := v.vsRegionLines(reg, k)
		if lo < 0 || lo > last || lo < first {
			continue
		}
		y := r.Y + editorPadY + g.top(lo) - sc
		pt.Fill(ui.Rect{X: r.X + 4, Y: y + lineH/2 - 2, W: 4, H: 4}, p.changed, 2)
	}
	if viewW > 30 && lines > 1 {
		x := r.X + viewW - 12
		for _, reg := range v.regions {
			lo, hi := v.vsRegionLines(reg, k)
			if lo < 0 {
				continue
			}
			col := p.added
			if k == 2 {
				col = p.incoming
			}
			if k == 1 {
				switch v.stateOf(reg) {
				case regionUndecided:
					col = p.danger
				case regionRight:
					col = p.incoming
				case regionBoth, regionEdited:
					col = p.changed
				case regionIgnored:
					col = p.muted
				}
			}
			if k != 1 && v.showBase {
				col = p.danger
			}
			y := r.Y + float32(lo)/float32(lines)*r.H
			h := max(float32(max(hi-lo, 1))/float32(lines)*r.H, 3)
			pt.Fill(ui.Rect{X: x, Y: y, W: 3, H: h}, col.Alpha(0.8), 1)
		}
	}
	if k == 1 {
		a.paintMergeFlash(pt, v, r)
	}
}
