package main

import "testing"

// The commits and repository sections sit at the bottom of the source
// control view: their headers when both are closed, and each open one
// above its own scroll, as tall as a drag on its top edge leaves it.
func TestScmBottomSectionsSitAtTheBottom(t *testing.T) {
	hs := newHarness(t, true)
	hs.gitRepo()
	hs.a.showSourceControl()
	hs.a.window.SidebarWidth = 320
	hs.a.scm.collapsed[groupCommits] = true
	hs.a.settings.ScmRepositoryOpen = false
	hs.a.scm.rows = nil
	hs.settle()
	head, ok := hs.tt.Find("COMMITS")
	if !ok || head.Y < 500 {
		t.Fatalf("the commits header is at %v, want the bottom of the view", head)
	}
	repo, ok := hs.tt.Find("REPOSITORY")
	if !ok || repo.Y < 500 {
		t.Fatalf("the repository header is at %v, want the bottom of the view", repo)
	}
	drag := func(y float32, by float32) {
		t.Helper()
		hs.tt.Press(150, y)
		for i := 1; i <= 4; i++ {
			hs.tt.Move(150, y+by*float32(i)/4)
			hs.settle()
		}
		hs.tt.Release(150, y+by)
		hs.settle()
	}
	// Open, the commits sit at the top of a pane at the bottom, and their
	// top edge drags that pane shorter.
	hs.a.scm.collapsed[groupCommits] = false
	hs.a.scm.rows = nil
	hs.settle()
	commit, ok := hs.tt.Find("first")
	if !ok || commit.Y < 400 {
		t.Fatalf("the commit is at %v, want the bottom pane", commit)
	}
	head, _ = hs.tt.Find("COMMITS")
	drag(head.Y-2, 80)
	if hs.a.window.ScmCommitsHeight <= 0 {
		t.Errorf("the commits pane did not keep its dragged height")
	}
	// The repository opens above its own scroll, and its top edge drags it
	// too.
	hs.a.settings.ScmRepositoryOpen = true
	hs.a.scm.rows = nil
	hs.settle()
	repo, ok = hs.tt.Find("REPOSITORY")
	if !ok {
		t.Fatal("no repository header with the panel open")
	}
	before := repo.Y
	drag(repo.Y-2, -60)
	if hs.a.window.ScmRepoHeight <= 0 {
		t.Errorf("the repository pane did not keep its dragged height")
	}
	repo, _ = hs.tt.Find("REPOSITORY")
	if repo.Y >= before {
		t.Errorf("the repository header did not move up as its pane grew: %v -> %v", before, repo.Y)
	}
	// A click on the header closes and opens it.
	if err := hs.tt.Click("REPOSITORY"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if hs.a.settings.ScmRepositoryOpen {
		t.Error("a click on the repository header did not close it")
	}
	if err := hs.tt.Click("REPOSITORY"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.a.settings.ScmRepositoryOpen {
		t.Error("a click on the repository header did not open it")
	}
	// With the commits closed, its edge shrinks the repository as well.
	hs.a.scm.collapsed[groupCommits] = true
	hs.a.scm.rows = nil
	hs.settle()
	repo, _ = hs.tt.Find("REPOSITORY")
	before = repo.Y
	drag(repo.Y-2, 60)
	repo, _ = hs.tt.Find("REPOSITORY")
	if repo.Y <= before {
		t.Errorf("the repository header did not move down as its pane shrank: %v -> %v", before, repo.Y)
	}
}
