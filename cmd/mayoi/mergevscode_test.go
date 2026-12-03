package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// vsMergeOf waits for the merge editor of the active tab to load and
// returns it.
func (hs *harness) vsMergeOf() *mergeView {
	for i := 0; i < 400; i++ {
		hs.settle()
		if tm := hs.a.activeTab(); tm != nil && tm.merge != nil && tm.merge.loaded && !tm.merge.loading {
			return tm.merge
		}
	}
	hs.t.Fatal("no merge editor")
	return nil
}

// TestVSCodeConflictInline: a conflicted file opens as text, with the
// actions of each conflict above it, and the button to the merge editor.
func TestVSCodeConflictInline(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = "" // the default: the VS Code style
	hs.mergeRepo("a\nm\nz\n", "a\nours\nz\n", "a\nside\nz\n")
	path := hs.path("shared.txt")
	hs.a.openPath(path, true)
	hs.settle()
	tm := hs.a.activeTab()
	if tm == nil || tm.merge != nil || tm.ed == nil {
		t.Fatalf("the conflict does not open as text: %+v", tm)
	}
	d := tm.ed.document
	if !hs.a.conflictUI(d) {
		t.Fatal("no conflict UI")
	}
	for _, s := range []string{"Accept Current Change", "Accept Incoming Change", "Keep Both Changes", "Compare Changes", "Resolve in Merge Editor"} {
		if !hs.tt.HasText(s) {
			t.Errorf("no %q: %q", s, hs.tt.Texts())
		}
	}
	hs.shot("conflict-inline")
	if err := hs.tt.Click("Accept Current Change"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if got := d.buf.String(); strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "ours") {
		t.Errorf("the current side did not resolve the conflict: %q", got)
	}
	if !tm.ed.undo() {
		t.Fatal("no step of undo")
	}
	hs.settle()
	if !strings.Contains(d.buf.String(), "<<<<<<<") {
		t.Errorf("undo did not bring the markers back: %q", d.buf.String())
	}
	if err := hs.tt.Click("Keep Both Changes"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if got := d.buf.String(); got != "a\nours\nside\nz\n" {
		t.Errorf("keeping both sides gives %q", got)
	}
	if !tm.ed.undo() {
		t.Fatal("no step of undo")
	}
	hs.settle()
	if err := hs.tt.Click("Compare Changes"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if tm := hs.a.activeTab(); tm == nil || tm.diff == nil {
		t.Fatal("comparing the sides opened no diff")
	}
}

// TestVSCodeMergeCombination: a conflict whose sides changed different
// words combines, and its checkboxes, ignore and reset take the sides in
// and out again.
func TestVSCodeMergeCombination(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = "vscode"
	hs.mergeRepo("a\nx := f(a, b)\nz\n", "a\ny := f(a, b)\nz\n", "a\nx := f(a, c)\nz\n")
	path := hs.path("shared.txt")
	hs.a.openMergeEditor(path, true)
	v := hs.vsMergeOf()
	if len(v.regions) != 1 || !v.combineOK[0] {
		t.Fatalf("the conflict does not combine: %+v %+v", v.regions, v.combineOK)
	}
	if !hs.tt.HasText("Accept Combination (Current First)") || !hs.tt.HasText("Accept Combination (Incoming First)") {
		t.Errorf("no combination action: %q", hs.tt.Texts())
	}
	a := hs.a
	if len(v.wordSpans[0]) == 0 || len(v.wordSpans[1]) == 0 {
		t.Fatalf("no words changed worked out: %+v", v.wordSpans)
	}
	if spans := v.wordSpans[0][1]; len(spans) == 0 || spans[0].Start != 0 || spans[0].End < 1 {
		t.Errorf("the current side's changed word is not the line's start: %+v", spans)
	}
	a.vsShowBase(v, true)
	hs.settle()
	if !v.showBase {
		t.Fatal("Show Base did not turn on")
	}
	if !hs.tt.HasText("BASE") {
		t.Errorf("no base head: %q", hs.tt.Texts())
	}
	if got := v.vsPaneLines(0); len(got) < 2 || got[1] != "x := f(a, b)" {
		t.Errorf("the pane does not show the base: %q", got)
	}
	hs.shot("vs-merge-base")
	a.vsShowBase(v, false)
	hs.settle()
	if v.showBase {
		t.Fatal("Show Base did not turn off")
	}
	a.toggleVSMergeSide(v, 0, false)
	hs.settle()
	if st := v.stateOf(v.regions[0]); st != regionRight {
		t.Errorf("checking incoming leaves %v", st)
	}
	a.toggleVSMergeSide(v, 0, false)
	hs.settle()
	if st := v.stateOf(v.regions[0]); st != regionUndecided {
		t.Errorf("unchecking incoming leaves %v, want the base", st)
	}
	a.acceptCombination(v, 0, true)
	hs.settle()
	if got := v.doc.buf.String(); got != "a\ny := f(a, c)\nz\n" {
		t.Errorf("the combination gives %q", got)
	}
	a.ignoreMergeRegion(v, 0)
	hs.settle()
	if st := v.stateOf(v.regions[0]); st != regionIgnored {
		t.Errorf("ignoring leaves %v", st)
	}
	if v.unresolved() != 0 {
		t.Errorf("%d conflicts unresolved after ignoring", v.unresolved())
	}
	a.resetVSMerge(v)
	hs.settle()
	if st := v.stateOf(v.regions[0]); st != regionUndecided {
		t.Errorf("after reset the conflict is %v, want unresolved", st)
	}
}

// TestVSCodeMergeEditor: the button opens the VS Code style's merge, its
// result starts as the base, and completing it stages the file and closes
// the tab.
func TestVSCodeMergeEditor(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = "vscode"
	hs.mergeRepo("a\nm\nz\n", "a\nours\nz\n", "a\nside\nz\n")
	path := hs.path("shared.txt")
	hs.a.openPath(path, true)
	hs.settle()
	if err := hs.tt.Click("Resolve in Merge Editor"); err != nil {
		t.Fatal(err)
	}
	v := hs.vsMergeOf()
	if !v.vscode {
		t.Fatal("the merge is not the VS Code style")
	}
	if got := v.doc.buf.String(); got != "a\nm\nz\n" {
		t.Errorf("the result does not start as the base: %q", got)
	}
	for _, s := range []string{"INCOMING", "CURRENT", "RESULT", "1 conflict remaining", "Conflict 1 of 1", "No changes accepted yet", "Complete Merge"} {
		if !hs.tt.HasText(s) {
			t.Errorf("no %q: %q", s, hs.tt.Texts())
		}
	}
	if r, ok := hs.tt.Find("No changes accepted yet"); ok {
		hs.tt.Move(r.X+r.W/2, r.Y+r.H/2)
		hs.settle()
		if !hs.tt.HasText("Reset") {
			t.Errorf("hovering the result shows no actions: %q", hs.tt.Texts())
		}
	}
	hs.shot("vs-merge")
	a := hs.a
	a.takeMergeSide(v, 0, false)
	hs.settle()
	if st := v.stateOf(v.regions[0]); st != regionRight {
		t.Errorf("state %v, want incoming", st)
	}
	if got := v.doc.buf.String(); got != "a\nside\nz\n" {
		t.Errorf("the incoming side did not land: %q", got)
	}
	if !hs.tt.HasText("Accepted Incoming") {
		t.Errorf("no state text: %q", hs.tt.Texts())
	}
	hs.shot("vs-merge-taken")
	a.completeVSMerge(v)
	hs.settleGit()
	hs.settle()
	if e := a.git.entries[path]; e.Conflicted() {
		t.Errorf("the file stands conflicted: %+v", e)
	}
	if a.mergeTab(path) != nil {
		t.Error("the merge editor did not close")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "a\nside\nz\n" {
		t.Errorf("the file is %q, %v", b, err)
	}
}

// TestVSCodeMergeEditorKeepsInlineWork: a conflict accepted in the text
// before the merge editor opens stands accepted there.
func TestVSCodeMergeEditorKeepsInlineWork(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = "vscode"
	hs.mergeRepo("a\nm\nz\n", "a\nours\nz\n", "a\nside\nz\n")
	path := hs.path("shared.txt")
	hs.a.openPath(path, true)
	hs.settle()
	if err := hs.tt.Click("Accept Current Change"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if err := hs.tt.Click("Resolve in Merge Editor"); err != nil {
		t.Fatal(err)
	}
	v := hs.vsMergeOf()
	if got := v.doc.buf.String(); got != "a\nours\nz\n" {
		t.Errorf("the inline work is lost: %q", got)
	}
	if st := v.stateOf(v.regions[0]); st != regionLeft {
		t.Errorf("the conflict is %v, want current accepted", st)
	}
	if v.unresolved() != 0 {
		t.Errorf("%d conflicts unresolved", v.unresolved())
	}
}

// TestVSCodeShowNonConflicts: the changes no conflict holds show with the
// action that takes one out of the result.
func TestVSCodeShowNonConflicts(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = "vscode"
	hs.mergeRepo("a\nb\nc\nm\ny\nz\n", "a\nB\nc\nours\ny\nz\n", "a\nb\nc\nside\ny\nZ\n")
	path := hs.path("shared.txt")
	hs.a.openMergeEditor(path, true)
	v := hs.vsMergeOf()
	if got := v.doc.buf.String(); got != "a\nB\nc\nm\ny\nZ\n" {
		t.Fatalf("the result is %q, want the base with the changes no conflict holds", got)
	}
	hunks := notHeldStrict(v.regions, v.own[0])
	if len(hunks) == 0 {
		t.Fatal("no change of the current side that no conflict holds")
	}
	a := hs.a
	a.vsShowNonConflicts(v, true)
	hs.settle()
	if !v.showNonConflicts {
		t.Fatal("Show Non-Conflicting Changes did not turn on")
	}
	if gaps := a.vsMergeGaps(v, 0); gaps[hunks[0].blo] == 0 {
		t.Errorf("the change has no row above it: %+v", gaps)
	}
	hs.shot("vs-merge-nonconflicts")
	a.ignoreMergeHunk(v, 0, hunks[0])
	hs.settle()
	if got := v.doc.buf.String(); got != "a\nb\nc\nm\ny\nZ\n" {
		t.Errorf("ignoring the change gives %q", got)
	}
}

// TestConflictNavigation: the text view and the merge editor both step
// from conflict to conflict.
func TestConflictNavigation(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = ""
	hs.mergeRepo("a\nb\nc\nd\ne\nf\ng\nh\n", "a\nO\nc\nd\ne\nf\nO2\nh\n", "a\nT\nc\nd\ne\nf\nT2\nh\n")
	path := hs.path("shared.txt")
	hs.a.openPath(path, true)
	hs.settle()
	d := hs.a.activeTab().ed
	if d == nil || len(d.currentConflicts()) != 2 {
		t.Fatalf("the file does not show two conflicts: %+v", d)
	}
	if err := hs.tt.Click("Next Conflict"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	snap := d.buf.Snapshot()
	first := snap.LineAt(d.sel[1])
	if first < 1 {
		t.Fatalf("next did not reach the first conflict: line %d", first)
	}
	if err := hs.tt.Click("Next Conflict"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if line := snap.LineAt(d.sel[1]); line <= first {
		t.Errorf("next did not reach the second conflict: line %d, want past %d", line, first)
	}
	if err := hs.tt.Click("Previous Conflict"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if line := snap.LineAt(d.sel[1]); line != first {
		t.Errorf("previous gave line %d, want %d", line, first)
	}
	hs.a.openMergeEditor(path, true)
	v := hs.vsMergeOf()
	if len(v.regions) != 2 {
		t.Fatalf("the merge has %d conflicts", len(v.regions))
	}
	if err := hs.tt.Click("Next Conflict"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if v.chosen != 1 {
		t.Errorf("the merge editor's next chose %d, want 1", v.chosen)
	}
	if !hs.tt.HasText("Conflict 2 of 2") {
		t.Errorf("the head shows no current index: %q", hs.tt.Texts())
	}
}

// TestVSCodeMergeScrollsTogether: a tall merge opens at its first line,
// and the three panes scroll together.
func TestVSCodeMergeScrollsTogether(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = ""
	var base, ours, theirs strings.Builder
	for i := 0; i < 160; i++ {
		line := fmt.Sprintf("line %d\n", i)
		base.WriteString(line)
		switch i {
		case 80:
			ours.WriteString("OURS\n")
			theirs.WriteString("THEIRS\n")
		case 81:
			ours.WriteString("ours two\n")
			theirs.WriteString("theirs two\n")
		default:
			ours.WriteString(line)
			theirs.WriteString(line)
		}
	}
	hs.mergeRepo(base.String(), ours.String(), theirs.String())
	path := hs.path("shared.txt")
	hs.a.openMergeEditor(path, true)
	v := hs.vsMergeOf()
	if y := [3]float32{v.panes[0].scroll.Y, v.panes[1].scroll.Y, v.panes[2].scroll.Y}; y != [3]float32{} {
		t.Fatalf("the merge opens scrolled to %v", y)
	}
	hs.shot("vs-merge-top")
	lineH := hs.a.font.lineH
	v.panes[0].scroll.Y = 30 * lineH
	hs.a.invalidate()
	hs.settle()
	if v.panes[1].scroll.Y == 0 || v.panes[2].scroll.Y == 0 {
		t.Errorf("scrolling the incoming side did not carry the others: %v %v",
			v.panes[1].scroll.Y, v.panes[2].scroll.Y)
	}
	hs.shot("vs-merge-scrolled")
	v.panes[1].scroll.Y = 50 * lineH
	hs.a.invalidate()
	hs.settle()
	if v.panes[0].scroll.Y == 0 || v.panes[2].scroll.Y == 0 {
		t.Errorf("scrolling the result did not carry the sides: %v %v",
			v.panes[0].scroll.Y, v.panes[2].scroll.Y)
	}
}

// TestVSCodeMergeAlignsSides: the side with fewer lines gives the lines
// the other has the room of blank rows, so the two stand at the same
// lines.
func TestVSCodeMergeAlignsSides(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.settings.MergeStyle = ""
	hs.mergeRepo("a\nb\nm\nd\ne\n", "a\nb\nours\nd\ne\n", "a\nb\nside\nEXTRA1\nEXTRA2\nd\ne\n")
	path := hs.path("shared.txt")
	hs.a.openMergeEditor(path, true)
	v := hs.vsMergeOf()
	lineH := hs.a.font.lineH
	if got := v.align[0][3]; got != 2*lineH {
		t.Errorf("the current side gives %v, want %v", got, 2*lineH)
	}
	if len(v.align[1]) != 0 {
		t.Errorf("the incoming side gives room it needs not: %+v", v.align[1])
	}
	gaps := hs.a.vsMergeGaps(v, 0)
	if gaps[2] < lineH {
		t.Errorf("the conflict has no row above it: %+v", gaps)
	}
	if gaps[3] != 2*lineH {
		t.Errorf("the blank rows are %v, want %v", gaps[3], 2*lineH)
	}
	hs.shot("vs-merge-align")
}

// TestConflictClassicStyle: the classic setting opens the classic merge
// view from the same entry point.
func TestConflictClassicStyle(t *testing.T) {
	hs := newHarness(t, true)
	hs.mergeRepo("a\nm\nz\n", "a\nours\nz\n", "a\nside\nz\n")
	hs.a.openConflict(hs.path("shared.txt"), true)
	hs.settle()
	tm := hs.a.activeTab()
	if tm == nil || tm.merge == nil || tm.merge.vscode {
		t.Fatalf("the classic setting does not open the classic merge: %+v", tm)
	}
}
