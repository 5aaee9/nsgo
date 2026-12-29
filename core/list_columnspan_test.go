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
