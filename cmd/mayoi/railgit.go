package main

import (
	"fmt"
	"strings"
	"time"

	"mayoi/internal/bg"
	"mayoi/internal/git"
	"mayoi/internal/remote"
	"mayoi/locales"
)

// railGitEvery is how often the rail reads again the work tree of a
// project it has not started, for its wide tab.
const railGitEvery = 10 * time.Second

// railGit is what the rail read of a project's work tree: the line under
// its folder's name, for which folder, when, and whether a read is going.
type railGit struct {
	dir  string
	line string
	at   time.Time
	busy bool
}

// railBranch is the branch a project has checked out and what its work
// tree holds: "main", "main · 3 files", "main · 2↓ 1↑", and both. It is
// "" outside a work tree, or before its status is read.
func railBranch(a *app) string {
	repo := a.repository()
	st := repo.git.status
	if st == nil {
		return ""
	}
	name := repo.branch()
	if name == "" {
		return ""
	}
	return railBranchText(name, a.changeCount(), st.Ahead, st.Behind)
}

// railGitLine is the line under a project's name, read in the background
// when the project has not started and its own git status is not read
// yet. It posts to a, the project shown, whose queue drains.
func (f *frame) railGitLine(a *app, h *desktop, dir string) string {
	if f.railGit == nil {
		f.railGit = map[*desktop]railGit{}
	}
	rg := f.railGit[h]
	if rg.dir != dir {
		rg = railGit{dir: dir}
	}
	if !rg.busy && dir != "" && (!remote.Is(dir) || remote.IsConnected(dir)) &&
		(rg.at.IsZero() || time.Since(rg.at) >= railGitEvery) {
		rg.busy = true
		bg.Go(func() {
			defer recoverCrash()
			line := ""
			if r, err := git.Open(dir); err == nil {
				if st, err := r.Status(); err == nil {
					line = railGitStatus(st)
				}
			}
			a.post(func() {
				// A read for a folder the project left is dropped, as a
				// read for the one it shows now may be going.
				if cur := f.railGit[h]; cur.dir == dir {
					f.railGit[h] = railGit{dir: dir, line: line, at: time.Now()}
				}
			})
		})
	}
	f.railGit[h] = rg
	return rg.line
}

// railGitStatus is the branch line of a work tree read on its own.
func railGitStatus(st *git.Status) string {
	name := st.Branch
	if name == "" {
		name = git.ShortHash(st.Head)
	}
	if name == "" {
		return ""
	}
	return railBranchText(name, len(st.Entries), st.Ahead, st.Behind)
}

// railBranchText is a wide tab's line under its name: its branch, the
// files that changed and how far behind or ahead it is, as "main · 3
// files · 2↓ 1↑".
func railBranchText(name string, changes, ahead, behind int) string {
	line := name
	if changes > 0 {
		line += " · " + locales.ScmCardFiles(changes)
	}
	var sync []string
	if behind > 0 {
		sync = append(sync, fmt.Sprintf("%d↓", behind))
	}
	if ahead > 0 {
		sync = append(sync, fmt.Sprintf("%d↑", ahead))
	}
	if len(sync) > 0 {
		line += " · " + strings.Join(sync, " ")
	}
	return line
}
