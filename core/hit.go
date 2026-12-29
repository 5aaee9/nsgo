package core

import "time"

// PointerHit is a reference reached by a committed-geometry pointer hit test.
// Position is in that reference's element.
type PointerHit struct {
	Ref      *Ref
	Position Point
}

// HitTest returns the supplied references reached by p in surface points,
// innermost first. Live references must be in one surface; references from a
// different surface than the first live one are ignored. One tree walk follows
// committed transforms, scrolling, clipping, pointer events and stacking;
// disabled subtrees and views below a modal receive nothing. base/dragdrop uses
// the batch form to avoid walking the tree again for every registered target.
// Native animations between commits are not sampled by this query.
func HitTest(p Point, refs ...*Ref) []PointerHit {
	var tree *Tree
	nodes := make(map[*node]*Ref, len(refs))
	for _, r := range refs {
		if !r.placed() || !r.n.alive() {
			continue
		}
		if tree == nil {
			tree = r.t
		}
		if r.t == tree && tree.labelActive(r.n) {
			nodes[r.n] = r
		}
	}
	if tree == nil || tree.view == nil || len(nodes) == 0 {
		return nil
	}
	var hits []PointerHit
	for n := tree.hitLeaf(p); n != nil; n = n.nativeParent() {
		if r := nodes[n]; r != nil {
			hits = append(hits, PointerHit{Ref: r, Position: n.surfacePoint(p)})
		}
	}
	return hits
}

// ScrollAtEdge moves the innermost scroll view or list under surface point p toward the edge that p rests near, by as much as a drag held there for elapsed does, and reports whether one moved. from names the surface, as a reference of HitTest does. base/dragdrop calls it for the frames of a drag, and views with DragValue scroll the same way by themselves.
func ScrollAtEdge(from *Ref, p Point, elapsed time.Duration) bool {
	if !from.placed() || !from.n.alive() || from.t.view == nil {
		return false
	}
	return from.t.dragScroll(p, min(elapsed, time.Second/30))
}

// hitLeaf keeps a disabled foreground view from passing a drag through to a sibling behind it.
func (t *Tree) hitLeaf(p Point) *node {
	leaf := t.hitLeafAt(p)
	for n := leaf; n != nil; n = n.nativeParent() {
		if n.isDisabled() {
			return nil
		}
	}
	return leaf
}

// disabledWithin reports whether n or a view around it is disabled, as a
// disabled view's subtree takes no drop, the way hitLeaf starts no drag in it.
func disabledWithin(n *node) bool {
	for ; n != nil; n = n.nativeParent() {
		if n.isDisabled() {
			return true
		}
	}
	return false
}

// hitLeafAt is the innermost view under p, disabled or not.
func (t *Tree) hitLeafAt(p Point) *node {
	id, _ := hitWith(t.view, p, func(*node) bool { return true })
	return t.node(id)
}

// HitTest reports whether p, in surface points, reaches the element or one of
// its descendants and returns p in its coordinates, using HitTest's committed
// geometry and interaction boundaries.
func (r *Ref) HitTest(p Point) (Point, bool) {
	hits := HitTest(p, r)
	if len(hits) == 0 {
		return Point{}, false
	}
	return hits[0].Position, true
}

// ListIndexAtPoint returns the index of the List item at p in surface points.
// It uses the list's row positions after the last commit, including estimates
// for unmounted items. Each grid item covers its line's full height or width.
// A pinned sticky row wins over the rows beneath it. Gaps, padding, the header
// and footer, and points outside the list return false.
// Unlike HitTest, it ignores other views covering or clipping the list.
func (r *Ref) ListIndexAtPoint(p Point) (int, bool) {
	if !r.placed() || r.n.list == nil || r.n.hidden {
		return 0, false
	}
	return r.n.list.indexAt(r.n.surfacePoint(p))
}

func (ln *listNode) indexAt(p Point) (int, bool) {
	st, v := &ln.st, ln.view
	if st.count == 0 || st.rows.tree == nil {
		return 0, false
	}
	b := v.style.borders()
	if p.X < b.Left || p.Y < b.Top || p.X >= v.frame.Size.Width-b.Right || p.Y >= v.frame.Size.Height-b.Bottom {
		return 0, false
	}
	local := Size{Width: p.X - b.Left, Height: p.Y - b.Top}
	main, cross := ln.main(local), ln.cross(local)
	sc := v.scroll
	if st.parent && ln.outer != nil {
		sc = ln.outer.scroll
	}
	var offset Points
	if sc != nil {
		offset = sc.main(sc.Offset)
	}
	// surfacePoint already includes the scroll of every ancestor.
	if !st.parent {
		main += offset
	}
	across := func(i int) bool {
		x, w := st.itemColumn(st.crossSize, i)
		if v.rtl && !ln.spec.Horizontal {
			x = st.crossSize - x - w
		}
		return cross >= x && cross < x+w
	}
	for _, sticky := range ln.sticky {
		shift := sticky.StickyShift(offset)
		if shift == 0 {
			continue
		}
		for i, cell := range ln.byIndex {
			if cell.node.id != sticky.Cell {
				continue
			}
			size := ln.main(cell.node.frame.Size)
			at := st.toContent(st.itemAt(i), size) + shift
			if main >= at && main < at+size && across(i) {
				return i, true
			}
			break
		}
	}

	natural := main - st.leadRoom()
	if st.inverted {
		natural = st.contentLen() - st.leadRoom() - main
	}
	body := st.blocks().body
	if natural < body || natural > body+st.itemsLen() {
		return 0, false
	}
	row := min(st.rows.find(natural-body), st.rowCount()-1)
	// Counted from the far end, a point on a boundary belongs to the row before.
	for _, r := range [...]int{row, row - 1} {
		if r < 0 {
			continue
		}
		size := st.rowSize(r)
		at := st.toContent(body+st.rows.sum(r), size)
		if main < at || main >= at+size {
			continue
		}
		for i, end := st.rowStart(r), st.rowEnd(r); i <= end; i++ {
			if across(i) {
				return i, true
			}
		}
	}
	return 0, false
}
