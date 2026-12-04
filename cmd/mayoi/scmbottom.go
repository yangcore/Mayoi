package main

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"mayoi/locales"
)

// scmSections is where the commits and the repository panel head the
// rows of the source control view, -1 for a section it does not have.
func scmSections(rows []scmRow) (commits, repo int) {
	commits, repo = -1, -1
	for i, r := range rows {
		switch {
		case commits < 0 && r.header && r.panel == nil && r.group == groupCommits:
			commits = i
		case repo < 0 && r.header && r.panel != nil:
			repo = i
		}
	}
	return commits, repo
}

// scmBottomAt is where the commits and repository sections start in the
// rows of the source control view, which sit at the bottom of the whole
// view, or len(rows) when it has neither.
func scmBottomAt(rows []scmRow) int {
	commits, repo := scmSections(rows)
	switch {
	case commits < 0 && repo < 0:
		return len(rows)
	case commits < 0:
		return repo
	case repo < 0:
		return commits
	}
	return min(commits, repo)
}

// scmSplit shows the changes above the commits and repository sections,
// which sit at the bottom. Each open section scrolls in its own pane, as
// tall as a drag on the top edge of its header leaves it; one left at
// zero shares what the changes do not use, and the sections closed keep
// their headers at the very bottom.
func (a *gitContext) scmSplit(c *ui.Context, rows []scmRow, at int) {
	s, w := a.scm, a.app.window
	commits, repo := scmSections(rows)
	commitsEnd := len(rows)
	if repo > commits {
		commitsEnd = repo
	}
	commitsOpen := commits >= 0 && !s.collapsed[groupCommits] && commitsEnd > commits+1
	repoOpen := repo >= 0 && a.app.settings.ScmRepositoryOpen && repo+1 < len(rows)
	openCount := 0
	if commitsOpen {
		openCount++
	}
	if repoOpen {
		openCount++
	}
	headers := 0
	if commits >= 0 {
		headers++
	}
	if repo >= 0 {
		headers++
	}
	const minPane = float32(40)
	body := ui.Column(c.Key("scm-split")).Grow(1).MinHeight(0)
	body.Children(func() {
		height := body.Bounds().H
		if height <= 0 {
			_, height = c.Size()
			height = max(height-200, 1)
		}
		least := float32(headers)*scmRowHeight + 8
		// fill is the room the open sections share, after the changes
		// take what they show, or half the view when they show much.
		fill := max(height-least-float32(at)*scmRowHeight-8, min(height/2, 280))
		var commitsH, repoH float32
		switch {
		case commitsOpen && repoOpen:
			commitsH, repoH = w.ScmCommitsHeight, w.ScmRepoHeight
			unset := 0
			if commitsH <= 0 {
				unset++
			}
			if repoH <= 0 {
				unset++
			}
			if unset > 0 {
				room := fill
				if commitsH > 0 {
					room -= commitsH
				}
				if repoH > 0 {
					room -= repoH
				}
				share := max(room/float32(unset), minPane)
				if commitsH <= 0 {
					commitsH = share
				}
				if repoH <= 0 {
					repoH = share
				}
			}
		case commitsOpen:
			commitsH = w.ScmCommitsHeight
			if commitsH <= 0 {
				commitsH = fill
			}
		case repoOpen:
			repoH = w.ScmRepoHeight
			if repoH <= 0 {
				repoH = fill
			}
		}
		// The panes keep the changes room to show, however tall a drag
		// left them.
		if sum := commitsH + repoH; sum > 0 {
			most := max(height-80-least, minPane*float32(openCount))
			if sum > most {
				k := most / sum
				commitsH, repoH = commitsH*k, repoH*k
				if commitsH > 0 && commitsH < minPane {
					commitsH = minPane
				}
				if repoH > 0 && repoH < minPane {
					repoH = minPane
				}
			}
		}
		a.scmListElement(c, rows, 0, at, &s.list, "scm", 0).MinHeight(0)
		bottom := ui.Column(c.Key("scm-bottom")).Height(least + commitsH + repoH).Shrink(0)
		var action func()
		// The edge above the commits moves the whole bottom, the changes
		// taking or giving the room; the edge above the repository, when
		// the commits are open, moves the one between them, the commits
		// and the repository trading height.
		dragCommits := func(d float32) {
			most := max(height-80-least-repoH, minPane)
			w.ScmCommitsHeight = clamp(commitsH-d, minPane, most)
		}
		dragRepo := func(d float32) {
			if commitsOpen {
				growth := clamp(-d, minPane-repoH, commitsH-minPane)
				w.ScmRepoHeight = repoH + growth
				w.ScmCommitsHeight = commitsH - growth
				return
			}
			most := max(height-80-least, minPane)
			w.ScmRepoHeight = clamp(repoH-d, minPane, most)
		}
		bottom.Children(func() {
			if commits >= 0 {
				if commitsOpen {
					a.scmHeaderRow(c, rows[commits], &action, dragCommits)
					ui.Box(c).FillWidth().Height(commitsH).Shrink(0).Children(func() {
						a.scmListElement(c, rows, commits+1, commitsEnd, &s.bottom, "scm-commits", 0)
					})
				} else {
					a.scmHeaderRow(c, rows[commits], &action, nil)
				}
			}
			if repo >= 0 {
				if repoOpen {
					a.scmHeaderRow(c, rows[repo], &action, dragRepo)
					ui.Box(c).FillWidth().Height(repoH).Shrink(0).Children(func() {
						a.scmListElement(c, rows, repo+1, len(rows), &s.repo, "scm-repo", 0)
					})
				} else {
					a.scmHeaderRow(c, rows[repo], &action, nil)
				}
			}
		})
		if action != nil {
			action()
		}
	})
}

// scmHeaderRow is the header of a section at the bottom of the source
// control view, over its content. drag, when set, resizes the section from
// the edge above the header.
func (a *gitContext) scmHeaderRow(c *ui.Context, r scmRow, action *func(), drag func(float32)) {
	ui.Box(c).FillWidth().Height(scmRowHeight).Shrink(0).BorderWidth(1, 0, 0, 0).BorderColor(a.app.pal.border).
		Padding(0, 6).Children(func() {
		if r.panel != nil {
			a.scmPanelRowView(c, r, action)
		} else {
			a.scmHeader(c, r, action)
		}
		if drag != nil {
			a.app.splitter(c, edgeTop, drag)
		}
	})
}

// scmListElement is a list of the rows from..to, over all the rows so
// that a row chosen in either of the view's lists is the same row: those
// out of the list take no room. box, when above zero, is the height of a
// box around the list, for the changes alone.
func (a *gitContext) scmListElement(c *ui.Context, rows []scmRow, from, to int, state *ui.ListState, key string, box float32) ui.Element {
	p, s := a.app.pal, a.scm
	state.Selected = &s.row
	state.Header = func(i int) bool { return i >= from && i < to && rows[i].header }
	state.Key = func(i int) any {
		if i < 0 || i >= len(rows) {
			return i
		}
		return rows[i].key
	}
	state.Label = func(i int) string {
		if i < from || i >= to {
			return ""
		}
		return a.scmRowLabel(rows, i)
	}
	base := c.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = p.active, p.text, p.hover
	if s.row >= 0 && s.row < len(rows) && rows[s.row].choice() != "" && !s.selection.Has(rows[s.row].key) {
		quiet.Accent = p.chrome
	}
	c.SetTheme(&quiet)
	var action func()
	var out ui.Element
	build := func() {
		out = ui.List(c.Key(key), state, len(rows), func(i int) {
			if i < from || i >= to {
				ui.Box(c).Height(0)
				return
			}
			a.scmRowElement(c, rows, i, &action)
		}).Grow(1).Padding(0, 6, 8, 6)
		out.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				s.scrolledAt = ev.Time
			}
			return a.scmInput(ev, rows)
		})
		if box > 0 {
			out.Fill()
		}
	}
	if box > 0 {
		ui.Box(c.Key(key + "-box")).FillWidth().Height(box).Shrink(0).Children(build)
	} else {
		build()
	}
	c.SetTheme(base)
	if action != nil {
		action()
	}
	a.scmListInput(out, rows, state.ScrollIntoView)
	return out
}

// scmRowLabel names a row of the source control view for assistive
// technology, and for choosing it by typing its first letters.
func (a *gitContext) scmRowLabel(rows []scmRow, i int) string {
	switch r := rows[i]; {
	case r.panel != nil:
		return r.panel.label
	case r.header:
		return ""
	case r.scope:
		return locales.ScmPathHistory(a.historyLabel())
	case r.empty:
		return a.historyEmpty()
	case r.note != "":
		return r.note
	case r.dir != "":
		return r.name
	case r.commit != nil:
		return r.commit.Subject
	case r.more:
		return locales.ScmShowMoreCommits()
	}
	return filepath.Base(rows[i].e.Path)
}

// scmRowElement draws row i of the source control view.
func (a *gitContext) scmRowElement(c *ui.Context, rows []scmRow, i int, action *func()) {
	switch r := rows[i]; {
	case r.panel != nil:
		a.scmPanelRowView(c, r, action)
	case r.header:
		a.scmHeader(c, r, action)
	case r.commit != nil:
		a.scmCommit(c, r, action)
	case r.under != nil:
		a.scmCommitFile(c, i, r, action)
	case r.scope:
		a.scmScope(c)
	case r.empty:
		a.scmEmpty(c)
	case r.more:
		a.scmMore(c, action)
	case r.dir != "":
		a.scmFolder(c, r, action)
	default:
		a.scmFile(c, r, action)
	}
}
