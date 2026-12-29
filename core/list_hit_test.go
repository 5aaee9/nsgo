package core

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func checkListHit(t *testing.T, ref *Ref, x, y Points, want int) {
	t.Helper()
	point := Point{X: x, Y: y}
	index, ok := ref.ListIndexAtPoint(point)
	if ok != (want >= 0) || ok && index != want {
		t.Errorf("ListIndexAtPoint(%v) = %d, %t, want %d (negative for no hit)", point, index, ok, want)
	}
}

func TestListIndexAtPointContentBounds(t *testing.T) {
	ref := new(Ref)
	h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
		return View{Style: Style{Transform: Transform{TranslateX: 10, TranslateY: 20}}, Children: []Node{
			List{Ref: ref, Count: func() int { return 2 }, EstimatedSize: 20, Gap: 4,
				Style:  Style{Width: Pt(120), Height: Pt(140), BorderWidth: 2, Padding: All(6)},
				Header: View{Style: Style{Height: Pt(12)}}, Footer: View{Style: Style{Height: Pt(12)}},
				Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }},
		}}
	})
	h.commit()
	// The first row starts at 20 + 2 + 6 + 12 + 4 in surface points.
	checkListHit(t, ref, 18, 44, 0)
	checkListHit(t, ref, 121, 63, 0)
	checkListHit(t, ref, 18, 68, 1)
	for _, x := range []Points{9, 11, 17, 122, 129, 130} {
		checkListHit(t, ref, x, 45, -1)
	}
	for _, y := range []Points{19, 21, 27, 33, 43, 64, 67, 88, 95, 120, 160} {
		checkListHit(t, ref, 50, y, -1)
	}
}

func TestListIndexAtPointScrolledSticky(t *testing.T) {
	ref := new(Ref)
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return List{Ref: ref, Style: Style{FlexGrow: 1}, Count: func() int { return 50 },
			EstimatedSize: 20, StickyHeaderIndices: []int{0, 5},
			Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: ref.n.id, Point: Point{Y: 90}})
	h.commit()
	// The next header has pushed the first ten points of row 0 offscreen.
	checkListHit(t, ref, 50, 9, 0)
	checkListHit(t, ref, 50, 10, 5)
	checkListHit(t, ref, 50, 30, 6)
	checkListHit(t, ref, 50, 100, -1)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: ref.n.id, Point: Point{Y: 145}})
	h.commit()
	checkListHit(t, ref, 50, 19, 5)
	checkListHit(t, ref, 50, 20, 8)
}

func TestListIndexAtPointParentViewport(t *testing.T) {
	page, list := new(Ref), new(Ref)
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return Scroll{Ref: page, Style: Style{Height: Pt(100)}, Children: []Node{
			View{Style: Style{Height: Pt(40)}},
			List{Ref: list, Viewport: ListViewportParent, Count: func() int { return 100 },
				EstimatedSize: 20, StickyHeaderIndices: []int{0},
				Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }},
		}}
	})
	h.commit()
	if list.n.list.byIndex[50] != nil {
		t.Fatal("expected row 50 outside the mounted window")
	}
	checkListHit(t, list, 10, 39, -1)
	checkListHit(t, list, 10, 1045, 50)
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: page.n.id, Point: Point{Y: 645}})
	h.commit()
	checkListHit(t, list, 10, 5, 0)
	checkListHit(t, list, 10, 20, 31)
}

func TestListIndexAtPointGrid(t *testing.T) {
	for _, direction := range []LayoutDirection{DirectionLTR, DirectionRTL} {
		ref := new(Ref)
		h := newHost(t, Size{Width: 320, Height: 100}, func(*Scope) Node {
			return List{Ref: ref, Style: Style{FlexGrow: 1, LayoutDirection: direction},
				Count: func() int { return 5 }, NumColumns: 3, ColumnGap: 10, EstimatedSize: 20,
				ColumnSpan: func(i int) int { return [...]int{2, 1, 3, 1, 1}[i] },
				Row: func(_ *Scope, row ListRow) Node {
					return View{StyleFunc: func() Style {
						if row.First() {
							return Style{Height: Pt(10)}
						}
						return Style{Height: Pt(20)}
					}}
				}}
		})
		h.commit()
		for _, tc := range []struct {
			x, y Points
			want int
		}{
			{0, 0, 0}, {105, 15, 0}, {209, 10, 0}, {210, 10, -1}, {220, 10, 1}, {319, 10, 1},
			{215, 20, 2}, {99, 40, 3}, {100, 40, -1}, {110, 40, 4}, {220, 40, -1},
		} {
			x := tc.x
			if direction == DirectionRTL {
				x = 319 - x
			}
			checkListHit(t, ref, x, tc.y, tc.want)
		}
	}
}

func TestListIndexAtPointFromFarEnd(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		ref := new(Ref)
		h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
			return List{Ref: ref, Style: Style{FlexGrow: 1, LayoutDirection: DirectionRTL},
				Count: func() int { return 3 }, Horizontal: horizontal, Inverted: !horizontal, EstimatedSize: 20,
				Row: func(*Scope, ListRow) Node { return View{Style: Style{Width: Pt(20), Height: Pt(20)}} }}
		})
		h.commit()
		for _, tc := range []struct {
			at   Points
			want int
		}{{39, -1}, {40, 2}, {59, 2}, {60, 1}, {80, 0}, {99, 0}, {100, -1}} {
			if horizontal {
				checkListHit(t, ref, tc.at, 10, tc.want)
			} else {
				checkListHit(t, ref, 10, tc.at, tc.want)
			}
		}
	}
}

func TestListIndexAtPointLifetime(t *testing.T) {
	view, list := new(Ref), new(Ref)
	var shown *Signal[bool]
	var count *Signal[int]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		shown, count = NewSignal(cx, true), NewSignal(cx, 0)
		return View{Ref: view, Children: []Node{Show{When: shown.Get, Then: func(*Scope) Node {
			return List{Ref: list, Style: Style{Height: Pt(80)}, Count: count.Get,
				Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
		}}}}
	})
	h.commit()
	checkListHit(t, nil, 10, 10, -1)
	checkListHit(t, view, 10, 10, -1)
	checkListHit(t, list, 10, 10, -1)
	count.Set(1)
	h.commit()
	checkListHit(t, list, 10, 10, 0)
	shown.Set(false)
	h.commit()
	checkListHit(t, list, 10, 10, -1)
}
