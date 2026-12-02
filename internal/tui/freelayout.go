package tui

import "math"

// A free layout places the grid's cards anywhere: a tree of splits, each laying its parts side by side
// or one above the other, down to the cards, as tmux does with panes. The person makes one by dropping
// a card on the edge of another (it goes on that side) or by flipping a split with -; the grid's own
// shape no longer follows the number of cards until = brings the automatic grid back. Cards the tree
// does not hold yet, such as a new pane, take half of the largest card.

// node is a card (Card set) or a split of two or more parts.
type node struct {
	Card   string    `json:"card,omitempty"`
	Stack  bool      `json:"stack,omitempty"` // parts one above the other; side by side otherwise
	Kids   []*node   `json:"kids,omitempty"`
	Shares []float64 `json:"shares,omitempty"` // each part's share of the split, relative to the others
}

// side is where a card dropped on another goes.
type side int

const (
	onCenter side = iota // swaps places with it
	onLeft
	onRight
	onTop
	onBottom
)

func (s side) String() string {
	return [...]string{"swap", "left", "right", "above", "below"}[s]
}

// where says where a card dropped on s of another goes: "on the left", "below".
func (s side) where() string {
	return [...]string{"in its place", "on the left", "on the right", "above", "below"}[s]
}

// dropSideNow is the side of its target the card being dragged would land on now.
func (a *App) dropSideNow() side {
	held, _ := a.moving()
	if held < 0 {
		return onCenter
	}
	_, s := a.dropSpot(held, a.drag.x, a.drag.y)
	return s
}

// Smallest card a free layout makes when there is room for it; a smaller window gets smaller cards.
const (
	minFreeW = 24
	minFreeH = 6
)

func leaf(id string) *node { return &node{Card: id} }

func (n *node) isLeaf() bool { return n.Card != "" }

func (n *node) share(i int) float64 {
	if i < len(n.Shares) && n.Shares[i] > 0 {
		return n.Shares[i]
	}
	return 1
}

// cards lists the tree's cards in reading order: what the grid numbers them by.
func (n *node) cards() []string {
	if n == nil {
		return nil
	}
	if n.isLeaf() {
		return []string{n.Card}
	}
	var out []string
	for _, k := range n.Kids {
		out = append(out, k.cards()...)
	}
	return out
}

func (n *node) has(id string) bool { return n.find(id) != nil }

// find is the leaf for card id.
func (n *node) find(id string) *node {
	if n == nil {
		return nil
	}
	if n.isLeaf() {
		if n.Card == id {
			return n
		}
		return nil
	}
	for _, k := range n.Kids {
		if f := k.find(id); f != nil {
			return f
		}
	}
	return nil
}

// parentOf is the split holding the leaf for id, and the leaf's place in it.
func (n *node) parentOf(id string) (*node, int) {
	if n == nil || n.isLeaf() {
		return nil, -1
	}
	for i, k := range n.Kids {
		if k.isLeaf() && k.Card == id {
			return n, i
		}
		if p, j := k.parentOf(id); p != nil {
			return p, j
		}
	}
	return nil, -1
}

// keep is a copy of the tree holding only the cards keep accepts, with splits left with one part
// replaced by that part. nil when no card is left.
func (n *node) keep(ok func(id string) bool) *node {
	if n == nil {
		return nil
	}
	if n.isLeaf() {
		if ok(n.Card) {
			return leaf(n.Card)
		}
		return nil
	}
	c := &node{Stack: n.Stack}
	for i, k := range n.Kids {
		if kk := k.keep(ok); kk != nil {
			c.Kids = append(c.Kids, kk)
			c.Shares = append(c.Shares, n.share(i))
		}
	}
	switch len(c.Kids) {
	case 0:
		return nil
	case 1:
		return c.Kids[0]
	}
	return c
}

// without is the tree without card id.
func (n *node) without(id string) *node { return n.keep(func(c string) bool { return c != id }) }

// place puts card id on side s of the card at, which must be in the tree, and returns the new tree.
// Next to a card in a split of the same direction it joins that split, halving at's share; otherwise
// at becomes a split of the two.
func (n *node) place(id, at string, s side) *node {
	stack, after := s == onTop || s == onBottom, s == onRight || s == onBottom
	if p, i := n.parentOf(at); p != nil && p.Stack == stack {
		half := p.share(i) / 2
		p.fillShares()
		p.Shares[i] = half
		j := i
		if after {
			j = i + 1
		}
		p.Kids = append(p.Kids[:j], append([]*node{leaf(id)}, p.Kids[j:]...)...)
		p.Shares = append(p.Shares[:j], append([]float64{half}, p.Shares[j:]...)...)
		return n
	}
	t := n.find(at)
	parts := []*node{leaf(at), leaf(id)}
	if !after {
		parts[0], parts[1] = parts[1], parts[0]
	}
	*t = node{Stack: stack, Kids: parts, Shares: []float64{1, 1}}
	return n
}

func (n *node) fillShares() {
	for len(n.Shares) < len(n.Kids) {
		n.Shares = append(n.Shares, 1)
	}
	for i := range n.Shares {
		n.Shares[i] = n.share(i)
	}
}

// swap exchanges the places of cards a and b.
func (n *node) swap(a, b string) {
	la, lb := n.find(a), n.find(b)
	if la != nil && lb != nil {
		la.Card, lb.Card = lb.Card, la.Card
	}
}

// flip turns the split holding card id from side by side to one above the other, or back.
func (n *node) flip(id string) bool {
	p, _ := n.parentOf(id)
	if p == nil {
		return false
	}
	p.Stack = !p.Stack
	return true
}

// grow multiplies card id's share of its split by f.
func (n *node) grow(id string, f float64) {
	p, i := n.parentOf(id)
	if p == nil {
		return
	}
	p.fillShares()
	sum := 0.0
	for _, s := range p.Shares {
		sum += s
	}
	mean := sum / float64(len(p.Shares))
	p.Shares[i] = math.Max(minShare*mean, math.Min(maxShare*mean, p.Shares[i]*f))
}

// add puts card id in the tree by splitting the largest card in r across its longer side.
func (n *node) add(id string, r rect) *node {
	if n == nil {
		return leaf(id)
	}
	rects := map[string]rect{}
	n.lay(r, rects, nil)
	big, area := "", -1.0
	for _, c := range n.cards() {
		b := rects[c]
		if a := float64(b.w) * float64(b.h) * cellAspect; a > area {
			big, area = c, a
		}
	}
	b := rects[big]
	if float64(b.h)*cellAspect > float64(b.w) {
		return n.place(id, big, onBottom)
	}
	return n.place(id, big, onRight)
}

// border is the line between parts i and i+1 of a split, which the mouse drags to resize them.
type border struct {
	split *node
	i     int
	area  rect // the split's rect
	line  rect // the cells the line takes: the facing edges of the two parts
}

// lay gives each card of the tree its rect within r and lists the borders between parts.
func (n *node) lay(r rect, out map[string]rect, borders *[]border) {
	if n.isLeaf() {
		out[n.Card] = r
		return
	}
	weights := make([]float64, len(n.Kids))
	for i := range n.Kids {
		weights[i] = n.share(i)
	}
	total, least := r.w, minFreeW
	if n.Stack {
		total, least = r.h, minFreeH
	}
	at := 0
	for i, size := range splitShares(total, weights, least) {
		part := rect{x: r.x + at, y: r.y, w: size, h: r.h}
		if n.Stack {
			part = rect{x: r.x, y: r.y + at, w: r.w, h: size}
		}
		if borders != nil && i > 0 {
			line := rect{x: part.x - 1, y: r.y, w: 2, h: r.h}
			if n.Stack {
				line = rect{x: r.x, y: part.y - 1, w: r.w, h: 2}
			}
			*borders = append(*borders, border{split: n, i: i - 1, area: r, line: line})
		}
		n.Kids[i].lay(part, out, borders)
		at += size
	}
}

// resize moves border b so that the part before it ends at x or y, keeping both parts at least the
// smallest card.
func (b border) resize(x, y int) {
	n, i := b.split, b.i
	n.fillShares()
	start, total, least, pos := b.area.x, b.area.w, minFreeW, x
	if n.Stack {
		start, total, least, pos = b.area.y, b.area.h, minFreeH, y
	}
	sum := 0.0
	for _, s := range n.Shares {
		sum += s
	}
	before := 0.0
	for _, s := range n.Shares[:i] {
		before += s
	}
	from := start + int(math.Round(before/sum*float64(total)))
	to := from + int(math.Round((n.Shares[i]+n.Shares[i+1])/sum*float64(total)))
	end := max(from+least, min(to-least, pos+1))
	if to-from < 2*least {
		return
	}
	pair := n.Shares[i] + n.Shares[i+1]
	n.Shares[i] = pair * float64(end-from) / float64(to-from)
	n.Shares[i+1] = pair - n.Shares[i]
}

// fromCells is the tree for an even or arranged grid as drawn: its rows one above the other, the cards
// of each row side by side, each part as big as its card was.
func fromCells(ids []string, cells []rect) *node {
	if len(ids) == 0 {
		return nil
	}
	root := &node{Stack: true}
	var row *node
	rowY := -1
	for k, id := range ids {
		c := cells[k]
		if c.y != rowY {
			row, rowY = &node{}, c.y
			root.Kids = append(root.Kids, row)
			root.Shares = append(root.Shares, float64(c.h))
		}
		row.Kids = append(row.Kids, leaf(id))
		row.Shares = append(row.Shares, float64(c.w))
	}
	for i, r := range root.Kids {
		if len(r.Kids) == 1 {
			root.Kids[i] = r.Kids[0]
		}
	}
	if len(root.Kids) == 1 {
		return root.Kids[0]
	}
	return root
}

// dropSide is where a card dropped at (x, y) on card c goes: the edge the pointer is nearest to, when
// it is within a quarter of the card from it, or onto the card itself.
func dropSide(c rect, x, y int) side {
	fx := (float64(x-c.x) + 0.5) / float64(max(1, c.w))
	fy := (float64(y-c.y) + 0.5) / float64(max(1, c.h))
	best, s := 0.25, onCenter
	for _, e := range []struct {
		d float64
		s side
	}{{fx, onLeft}, {1 - fx, onRight}, {fy, onTop}, {1 - fy, onBottom}} {
		if e.d < best {
			best, s = e.d, e.s
		}
	}
	return s
}

// neighbour is the card k's nearest neighbour on the page in direction (dx, dy): the closest card
// past k's edge that overlaps it across, -1 when there is none.
func neighbour(cells []rect, k, dx, dy int) int {
	c, best, dist := cells[k], -1, math.MaxInt
	for j, o := range cells {
		if j == k {
			continue
		}
		var gap, overlap int
		switch {
		case dx > 0:
			gap, overlap = o.x-(c.x+c.w), min(c.y+c.h, o.y+o.h)-max(c.y, o.y)
		case dx < 0:
			gap, overlap = c.x-(o.x+o.w), min(c.y+c.h, o.y+o.h)-max(c.y, o.y)
		case dy > 0:
			gap, overlap = o.y-(c.y+c.h), min(c.x+c.w, o.x+o.w)-max(c.x, o.x)
		default:
			gap, overlap = c.y-(o.y+o.h), min(c.x+c.w, o.x+o.w)-max(c.x, o.x)
		}
		if gap < 0 || overlap <= 0 {
			continue
		}
		// Nearer first; among cards as near, the one sharing the most of k's side.
		if d := gap*10000 - overlap; d < dist {
			best, dist = j, d
		}
	}
	return best
}

// layFree lays the page out from the person's free layout, when there is one: every card on one page,
// where the tree puts it. The tree follows the cards: one that left the grid leaves it, and a new one
// takes half of the largest card.
func (a *App) layFree() bool {
	l := &a.lay
	if a.arr == nil || a.arr.Tree == nil || l.view != gridView || a.zoom || l.mainN == 0 {
		return false
	}
	ids := make([]string, l.mainN)
	in := map[string]bool{}
	for i, t := range a.tiles[:l.mainN] {
		ids[i] = t.identity()
		in[ids[i]] = true
	}
	body := rect{x: 0, y: l.bodyTop, w: l.gridW, h: l.bodyH}
	// The tree is replaced only when its cards change: a border being dragged holds on to its split.
	tree, changed := a.arr.Tree, false
	for _, id := range tree.cards() {
		if !in[id] {
			tree, changed = tree.keep(func(id string) bool { return in[id] }), true
			break
		}
	}
	for _, id := range ids {
		if !tree.has(id) {
			tree, changed = tree.add(id, body), true
		}
	}
	if changed {
		a.arr.Tree = tree
		a.arr.save(a.allTiles())
	}
	rects := map[string]rect{}
	l.borders = nil
	tree.lay(body, rects, &l.borders)
	l.free, l.first, l.count, l.perPage, l.page, l.pages = true, 0, l.mainN, l.mainN, 0, 1
	l.cells = make([]rect, l.mainN)
	for k, id := range ids {
		l.cells[k] = rects[id]
	}
	return true
}

// freeTree is the free layout to change, made from the grid as it is drawn when there is none yet.
func (a *App) freeTree() *node {
	if a.arr.Tree == nil {
		l := a.lay
		ids := make([]string, l.count)
		cells := make([]rect, l.count)
		for k := range l.count {
			ids[k], cells[k] = a.tiles[l.first+k].identity(), l.cell(k)
		}
		a.arr.Tree = fromCells(ids, cells)
	}
	return a.arr.Tree
}

// changedTree saves a change to the free layout and numbers the cards in its reading order.
func (a *App) changedTree() {
	a.arr.Order = a.arr.Tree.cards()
	a.arr.save(a.allTiles())
	a.rebuild()
}

// flipSplit lays the selected card and the ones it shares a split with one above the other instead of
// side by side, or back, with -.
func (a *App) flipSplit() {
	if !a.gridArranging() {
		return
	}
	id := a.tiles[a.cur()].identity()
	if !a.freeTree().flip(id) {
		a.say("a single card has nothing to stack with")
		return
	}
	a.changedTree()
	a.say("- flips it back · = returns to the automatic grid")
}

// dropCard puts the card at index from on side s of the card at index to: a free layout from then on,
// unless it is a swap in the automatic grid.
func (a *App) dropCard(from, to int, s side) {
	held, at := a.tiles[from].identity(), a.tiles[to].identity()
	switch {
	case s == onCenter && a.arr.Tree == nil:
		a.swapCards(from, to)
		return
	case s == onCenter:
		a.arr.Tree.swap(held, at)
	default:
		a.arr.Tree = a.freeTree().without(held).place(held, at, s)
	}
	a.changedTree()
}
