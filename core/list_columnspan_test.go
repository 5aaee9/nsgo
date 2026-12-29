package core

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestListColumnSpanLinesAndRanges(t *testing.T) {
	grid := newListState()
	grid.columns, grid.spanned = 3, true
	grid.estimated, grid.viewport, grid.offset = 20, 15, 20
	grid.nextSpans = []int32{3, 1, 1, 1, 3, 2, 2}
	grid.setCount(len(grid.nextSpans))
	if want := []int32{0, 1, 4, 5, 6, 7}; !slices.Equal(grid.lines, want) {
		t.Fatalf("line starts = %v, want %v", grid.lines, want)
	}
	if first, last, ok, _ := grid.window(); !ok || first != 0 || last != 4 {
		t.Errorf("window = %d..%d, %t, want 0..4", first, last, ok)
	}
	if first, last, ok := grid.viewableItems(); !ok || first != 1 || last != 3 {
		t.Errorf("viewable = %d..%d, %t, want 1..3", first, last, ok)
	}
	if ranges, count := grid.prefetch(); count != 1 || ranges[0] != [2]int{5, 6} {
		t.Errorf("prefetch = %v, want 5..6", ranges[:count])
	}
	grid.measured(2, 35)
	if grid.rowExtent(1) != 35 || grid.itemAt(4) != 55 {
		t.Errorf("line height = %v, next line at %v, want 35 and 55", grid.rowExtent(1), grid.itemAt(4))
	}
}

func TestListColumnSpanUniformGrid(t *testing.T) {
	plain, spanned := testList(11, 20, 100), testList(11, 20, 100)
	spanned.spanned = true
	spanned.nextSpans = []int32{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}
	for _, grid := range []*listState{plain, spanned} {
		grid.gap, grid.crossGap = 5, 10
		grid.setColumns(3)
		grid.measured(4, 35)
	}
	for i := range plain.count {
		x, width := spanned.itemColumn(320, i)
		wantX, wantWidth := plain.itemColumn(320, i)
		if x != wantX || width != wantWidth || spanned.itemAt(i) != plain.itemAt(i) || spanned.rowExtent(i) != plain.rowExtent(i) {
			t.Errorf("item %d differs from a uniform grid", i)
		}
	}
}

func TestListColumnSpanPlacement(t *testing.T) {
	for _, tc := range []struct {
		name       string
		horizontal bool
		inverted   bool
		direction  LayoutDirection
		first      Point
		second     Point
		third      Point
	}{
		{name: "vertical", second: Point{X: 220}, third: Point{Y: 20}},
		{name: "rtl", direction: DirectionRTL, first: Point{X: 110}, third: Point{Y: 20}},
		{name: "inverted", inverted: true, first: Point{Y: 80}, second: Point{X: 220, Y: 80}, third: Point{Y: 60}},
		{name: "horizontal", horizontal: true, second: Point{Y: 220}, third: Point{X: 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size, item := Size{Width: 320, Height: 100}, Style{Height: Pt(20)}
			if tc.horizontal {
				size, item = Size{Width: 100, Height: 320}, Style{Width: Pt(20)}
			}
			ref := new(Ref)
			h := newHost(t, size, func(*Scope) Node {
				return List{Ref: ref, Style: Style{FlexGrow: 1, LayoutDirection: tc.direction},
					Horizontal: tc.horizontal, Inverted: tc.inverted, EstimatedSize: 20,
					Count: func() int { return 3 }, NumColumns: 3, ColumnGap: 10,
					ColumnSpan: func(i int) int { return [...]int{2, 0, 4}[i] },
					Row:        func(*Scope, ListRow) Node { return View{Style: item} }}
			})
			h.commit()
			list := ref.n.list
			for i, want := range []Point{tc.first, tc.second, tc.third} {
				frame := list.byIndex[i].node.frame
				width := [...]Points{210, 100, 320}[i]
				if frame.Origin != want || list.cross(frame.Size) != width {
					t.Errorf("item %d at %+v, want origin %v, cross size %v", i, frame, want, width)
				}
			}
		})
	}
}

func TestListColumnSpanIgnoredInOneColumn(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return List{Count: func() int { return 3 }, Style: Style{FlexGrow: 1},
			ColumnSpan: func(int) int {
				t.Error("single column read a span")
				return 1
			},
			Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
	})
	h.commit()
}

func TestListColumnSpanChangeKeepsPosition(t *testing.T) {
	ref := new(Ref)
	var spans *Signal[[]int]
	reads := 0
	h := newHost(t, Size{Width: 300, Height: 80}, func(cx *Scope) Node {
		spans = NewSignalFunc(cx, make([]int, 60), nil)
		return List{Ref: ref, Style: Style{FlexGrow: 1}, NumColumns: 3, EstimatedSize: 20,
			Count: func() int { return 60 }, Key: func(i int) any { return i },
			ColumnSpan: func(i int) int {
				reads++
				return spans.Get()[i]
			},
			Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
	})
	h.commit()
	h.paced()
	reads = 0
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: ref.n.id, Point: Point{Y: 85}})
	h.commit()
	h.paced()
	if reads != 0 {
		t.Errorf("scroll read %d spans", reads)
	}
	before, ok := ref.ListPosition()
	if !ok || before.Index != 12 || before.Offset != 5 {
		t.Fatalf("initial position = %+v, %t", before, ok)
	}
	next := make([]int, 60)
	next[0], next[1], next[2] = 3, 3, 3
	next[12], next[13] = 2, -1
	h.setIndexed(spans, next)
	if width := ref.n.list.byIndex[12].node.frame.Size.Width; width != 200 {
		t.Errorf("repacked item width = %v, want 200", width)
	}
	if after, ok := ref.ListPosition(); !ok || after != before || ref.n.list.st.offset != 125 {
		t.Errorf("after repacking: position = %+v, offset = %v, want %+v at 125", after, ref.n.list.st.offset, before)
	}
}

func TestListColumnSpanChangeFollowsEnd(t *testing.T) {
	for _, tc := range []struct {
		name string
		rtl  bool
	}{
		{"vertical", false},
		{"horizontal RTL", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size, style, row := Size{Width: 300, Height: 80}, Style{FlexGrow: 1}, Style{Height: Pt(20)}
			if tc.rtl {
				size, row = Size{Width: 80, Height: 300}, Style{Width: Pt(20)}
				style.LayoutDirection = DirectionRTL
			}
			ref := new(Ref)
			var spans *Signal[[]int]
			h := newHost(t, size, func(cx *Scope) Node {
				spans = NewSignalFunc(cx, make([]int, 30), nil)
				return List{Ref: ref, Style: style, Horizontal: tc.rtl, Alignment: ListAlignEnd,
					Count: func() int { return 30 }, NumColumns: 3, EstimatedSize: 20,
					ColumnSpan: func(i int) int { return spans.Get()[i] },
					Row:        func(*Scope, ListRow) Node { return View{Style: row} }}
			})
			h.commit()
			h.paced()
			st := &ref.n.list.st
			if st.pin != nil || st.contentLen() != 200 || st.offset != st.endOffset() {
				t.Fatalf("initial length=%v offset=%v end=%v pin=%+v", st.contentLen(), st.offset, st.endOffset(), st.pin)
			}
			next := make([]int, 30)
			next[27] = 3
			h.setIndexed(spans, next)
			if st.contentLen() != 220 || st.offset != st.endOffset() {
				t.Errorf("after repacking: length=%v offset=%v, want 220 at end %v", st.contentLen(), st.offset, st.endOffset())
			}

			ref.ScrollToIndexAt(6, 0, -5, false)
			h.commit()
			h.paced()
			next = slices.Clone(next)
			next[0], next[1], next[2] = 3, 3, 3
			h.setIndexed(spans, next)
			if pos, ok := ref.ListPosition(); !ok || pos.Index != 6 || pos.Offset != 5 {
				t.Errorf("away from end: position=%+v, want 5 into item 6", pos)
			}
		})
	}
}

func TestListNumColumnsFuncKeepsPosition(t *testing.T) {
	for _, tc := range []struct {
		name         string
		spanned      bool
		top2, width2 Points
		top4, width4 Points
	}{
		{"uniform", false, 120, 160, 60, 80},
		{"spanned", true, 180, 320, 120, 240},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ref := new(Ref)
			var columns *Signal[int]
			var span func(int) int
			reads := 0
			if tc.spanned {
				span = func(i int) int {
					reads++
					if i%4 == 0 {
						return 3
					}
					return 1
				}
			}
			h := newHost(t, Size{Width: 320, Height: 80}, func(cx *Scope) Node {
				columns = NewSignal(cx, 2)
				return List{Ref: ref, Style: Style{FlexGrow: 1}, ContentOffset: Point{Y: tc.top2 + 5},
					Count: func() int { return 60 }, Key: func(i int) any { return i }, EstimatedSize: 20,
					NumColumnsFunc: columns.Get, ColumnSpan: span,
					Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
			})
			h.commit()
			h.paced()
			list := ref.n.list
			cell := list.byIndex[12]
			check := func(n int, top, width Points) {
				t.Helper()
				if ref.n.list != list || cell == nil || list.byIndex[12] != cell {
					t.Fatalf("%d columns: lost list or cell 12", n)
				}
				if list.st.columns != n || list.st.spanned != (tc.spanned && n > 1) {
					t.Fatalf("%d columns: got columns=%d spanned=%t", n, list.st.columns, list.st.spanned)
				}
				if pos, ok := ref.ListPosition(); !ok || pos.Index != 12 || pos.Offset != 5 {
					t.Errorf("%d columns: position=%+v, want 5 into item 12", n, pos)
				}
				if frame := cell.node.frame; frame.Origin.Y != top || frame.Size.Width != width {
					t.Errorf("%d columns: item 12 frame=%+v, want y=%v width=%v", n, frame, top, width)
				}
			}
			check(2, tc.top2, tc.width2)
			columns.Set(4)
			h.commit()
			h.paced()
			check(4, tc.top4, tc.width4)
			reads = 0
			columns.Set(1)
			h.commit()
			h.paced()
			check(1, 240, 320)
			columns.Set(0)
			h.commit()
			check(1, 240, 320)
			if reads != 0 {
				t.Errorf("one column read %d spans", reads)
			}
			columns.Set(2)
			h.commit()
			h.paced()
			check(2, tc.top2, tc.width2)
		})
	}
}

func TestListNumColumnsFuncWithPrepend(t *testing.T) {
	ref := new(Ref)
	var columns *Signal[int]
	var ids *Signal[[]int]
	h := newHost(t, Size{Width: 320, Height: 80}, func(cx *Scope) Node {
		columns = NewSignal(cx, 4)
		ids = NewSignalFunc(cx, keysFrom(0, 60), nil)
		return List{Ref: ref, Style: Style{FlexGrow: 1}, ContentOffset: Point{Y: 65},
			Count: func() int { return len(ids.Get()) }, Key: func(i int) any { return ids.Get()[i] },
			NumColumnsFunc: columns.Get, EstimatedSize: 20,
			Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
	})
	h.commit()
	h.paced()
	list := ref.n.list
	cell := list.byIndex[12]
	h.root.Batch(func() {
		columns.Set(1)
		ids.Set(keysFrom(-1, 61))
	})
	h.commit()
	h.paced()
	if cell == nil || list.byIndex[13] != cell || list.st.offset != 265 {
		t.Errorf("after prepend: offset=%v, want the same cell 5 into item 13 at 265", list.st.offset)
	}
}

func TestListNumColumnsFuncRemeasuresCells(t *testing.T) {
	ref := new(Ref)
	var columns *Signal[int]
	h := newHost(t, Size{Width: 320, Height: 80}, func(cx *Scope) Node {
		columns = NewSignal(cx, 4)
		return List{Ref: ref, Style: Style{FlexGrow: 1}, Count: func() int { return 80 },
			NumColumnsFunc: columns.Get, EstimatedSize: 40,
			Row: func(*Scope, ListRow) Node { return View{Style: Style{Width: Pct(100), AspectRatio: 4}} }}
	})
	h.commit()
	h.paced()
	list := ref.n.list
	if size := list.st.sizes[12]; size != 20 {
		t.Fatalf("initial item 12 height=%v, want 20", size)
	}
	columns.Set(1)
	h.commit()
	h.paced()
	if size := list.st.sizes[12]; !isNaN(size) {
		t.Errorf("offscreen item 12 retained its old measurement %v", size)
	}
	if size := list.st.sizes[0]; size != 80 {
		t.Errorf("visible item 0 height=%v, want 80", size)
	}
	ref.ScrollToIndexAt(50, 0, 0, false)
	h.commit()
	h.paced()
	if cell := list.byIndex[50]; cell == nil || cell.node.frame.Size != (Size{Width: 320, Height: 80}) || list.st.sizes[50] != 80 {
		t.Errorf("recycled item 50 did not measure at the new width: height=%v", list.st.sizes[50])
	}
}

func TestListColumnSpanPrependKeepsKeyedRow(t *testing.T) {
	for _, count := range []int{200, indexedFullLimit + 1} {
		ref := new(Ref)
		var ids *Signal[[]int]
		h := newHost(t, Size{Width: 300, Height: 80}, func(cx *Scope) Node {
			ids = NewSignalFunc(cx, keysFrom(0, count), nil)
			return List{Ref: ref, Style: Style{FlexGrow: 1}, NumColumns: 3, EstimatedSize: 20, InitialScrollIndex: 100,
				Count: func() int { return len(ids.Get()) }, Key: func(i int) any { return ids.Get()[i] },
				ColumnSpan: func(i int) int {
					if ids.Get()[i]%4 == 0 {
						return 3
					}
					return 1
				},
				Row: func(*Scope, ListRow) Node { return View{Style: Style{Height: Pt(20)}} }}
		})
		h.commit()
		h.paced()
		list := ref.n.list
		cell := list.byIndex[100]
		if cell == nil || list.st.offset != 1000 {
			t.Fatalf("%d items: missing initial row or wrong offset %v", count, list.st.offset)
		}
		h.setIndexed(ids, append([]int{-4}, keysFrom(0, count)...))
		if list.byIndex[101] != cell || list.st.offset != 1020 || cell.node.frame.Origin.Y != list.st.offset {
			t.Errorf("%d items: row 100 moved to index %d at %v, viewport at %v", count, cell.index, cell.node.frame.Origin.Y, list.st.offset)
		}
	}
}
