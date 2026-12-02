package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pedro-rodiguero/agent-cockpit/internal/mux"
)

func TestNodePlaceAndRemove(t *testing.T) {
	tree := leaf("a").place("b", "a", onRight) // a | b
	tree = tree.place("c", "b", onBottom)      // a | (b / c)
	if got := tree.cards(); !equal(got, []string{"a", "b", "c"}) || tree.Stack || !tree.Kids[1].Stack {
		t.Fatalf("cards %v", got)
	}
	tree = tree.place("d", "a", onLeft) // joins the side-by-side split: d | a | (b / c)
	if len(tree.Kids) != 3 || tree.cards()[0] != "d" {
		t.Fatalf("cards %v kids %d", tree.cards(), len(tree.Kids))
	}
	tree = tree.without("b") // (b / c) becomes c
	if got := tree.cards(); !equal(got, []string{"d", "a", "c"}) || !tree.Kids[2].isLeaf() {
		t.Fatalf("after removing b: %v", got)
	}
	if !tree.flip("a") || !tree.Stack || leaf("x").flip("x") {
		t.Fatal("flip")
	}
	if tree.without("d").without("a").without("c") != nil {
		t.Fatal("an empty tree is nil")
	}
}

func TestNodeLayTilesTheArea(t *testing.T) {
	tree := leaf("a").place("b", "a", onRight).place("c", "b", onBottom)
	tree.grow("a", 2)
	area := rect{x: 0, y: 2, w: 120, h: 40}
	rects := map[string]rect{}
	var borders []border
	tree.lay(area, rects, &borders)
	a, b, c := rects["a"], rects["b"], rects["c"]
	if a.w+b.w != 120 || b.w != c.w || b.h+c.h != 40 || a.h != 40 || a.w <= b.w {
		t.Fatalf("a %v b %v c %v", a, b, c)
	}
	if len(borders) != 2 {
		t.Fatalf("%d borders", len(borders))
	}
	borders[0].resize(29, 10) // the line between a and the rest
	rects = map[string]rect{}
	tree.lay(area, rects, nil)
	if rects["a"].w != 30 {
		t.Fatalf("a is %d wide after the drag", rects["a"].w)
	}
}

func TestFromCellsAndNeighbours(t *testing.T) {
	cells := []rect{{0, 0, 60, 20}, {60, 0, 60, 20}, {0, 20, 120, 20}}
	tree := fromCells([]string{"a", "b", "c"}, cells)
	if !tree.Stack || len(tree.Kids) != 2 || tree.Kids[0].Stack || !tree.Kids[1].isLeaf() {
		t.Fatalf("tree %+v", tree)
	}
	if neighbour(cells, 0, 1, 0) != 1 || neighbour(cells, 1, 0, 1) != 2 || neighbour(cells, 2, 0, -1) != 0 || neighbour(cells, 0, -1, 0) != -1 {
		t.Fatal("neighbours")
	}
	c := rect{10, 10, 40, 20}
	for _, tc := range []struct {
		x, y int
		want side
	}{{12, 20, onLeft}, {48, 20, onRight}, {30, 11, onTop}, {30, 28, onBottom}, {30, 20, onCenter}} {
		if got := dropSide(c, tc.x, tc.y); got != tc.want {
			t.Fatalf("drop at %d,%d: %v, want %v", tc.x, tc.y, got, tc.want)
		}
	}
}

// Two panes side by side are stacked with -, and = brings the automatic grid back.
func TestStackTwoPanes(t *testing.T) {
	a, _ := paneGrid(t, 2)
	if c0, c1 := a.lay.cell(0), a.lay.cell(1); c0.y != c1.y {
		t.Fatalf("not side by side to start with: %v %v", c0, c1)
	}
	press(a, "-")
	a.relayout()
	c0, c1 := a.lay.cell(0), a.lay.cell(1)
	if !a.lay.free || c0.x != c1.x || c0.w != c1.w || c1.y != c0.y+c0.h {
		t.Fatalf("not stacked: %v %v", c0, c1)
	}
	if a.viewInfo() != "free layout" || loadArrangement(a.arr.path).Tree == nil {
		t.Fatalf("info %q, or the layout was not kept", a.viewInfo())
	}
	press(a, "j")
	if a.sel != paneKey("p2") {
		t.Fatalf("down from the top card selects %s", a.sel)
	}
	assertFullLines(t, a)
	press(a, "=")
	a.relayout()
	if a.lay.free || a.lay.cell(0).y != a.lay.cell(1).y {
		t.Fatal("= should bring the automatic grid back")
	}
}

// A card dropped on the bottom edge of another goes under it; a new pane then takes half of the largest.
func TestDropACardOnAnEdge(t *testing.T) {
	a, fs := paneGrid(t, 3)
	held, at := a.lay.cell(2), a.lay.cell(0)
	press(a, mouse(mouseLeft, held.x+5, held.y, false), mouse(mouseLeft+mouseMotion, at.x+at.w/2, at.y+at.h-2, false))
	lines, _ := a.compose()
	a.dragGhost(lines)
	if !strings.Contains(ansi.Strip(strings.Join(lines, "\n")), "▸ below") {
		t.Fatal("the held card's tag should say where it goes")
	}
	press(a, mouse(mouseLeft, at.x+at.w/2, at.y+at.h-2, true))
	a.relayout()
	p1, p3 := a.lay.cell(a.index(paneKey("p1"))), a.lay.cell(a.index(paneKey("p3")))
	if !a.lay.free || p3.x != p1.x || p3.y != p1.y+p1.h {
		t.Fatalf("p3 %v should be under p1 %v", p3, p1)
	}
	fs.panes = append(fs.panes, mux.PaneInfo{ID: "p4", Agent: "shell", Cwd: "/tmp", PID: 104, Started: fs.panes[0].Started, LastIO: fs.panes[0].LastIO})
	a.rebuild()
	a.relayout()
	if a.lay.count != 4 || !a.arr.Tree.has(paneIdentity(fs.panes[3])) {
		t.Fatalf("the new pane is not laid out: %d cards", a.lay.count)
	}
	area := 0
	for k := range a.lay.count {
		c := a.lay.cell(k)
		area += c.w * c.h
	}
	if area != a.lay.gridW*a.lay.bodyH {
		t.Fatalf("the cards cover %d cells of %d", area, a.lay.gridW*a.lay.bodyH)
	}
	assertFullLines(t, a)
}

func assertFullLines(t *testing.T, a *App) {
	t.Helper()
	lines, _ := a.compose()
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != a.w {
			t.Fatalf("line %d is %d wide, want %d", i, w, a.w)
		}
	}
}
