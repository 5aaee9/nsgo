package core

import (
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestLayoutBuilderFirstBatchAndResize(t *testing.T) {
	var ref Ref
	var box LayoutBox
	var state *Signal[Points]
	var builds, queries, narrow int
	h := newHost(t, Size{Width: 320, Height: 200}, func(*Scope) Node {
		return LayoutBuilder{
			Ref:   &ref,
			Style: Style{FlexGrow: 1, Padding: All(8), BorderWidth: 2},
			Build: func(cx *Scope, b LayoutBox) Node {
				builds++
				box = b
				state = NewSignal(cx, Points(10))
				return Group{
					View{TestID: "state", StyleFunc: func() Style { return Style{Height: Pt(state.Get())} }},
					Show{
						When: func() bool {
							queries++
							return b.Width() >= 300
						},
						Then: func(*Scope) Node { return View{TestID: "wide", Style: Style{Height: Pt(20)}} },
						Else: func(*Scope) Node {
							narrow++
							return View{TestID: "narrow", Style: Style{Height: Pt(30)}}
						},
					},
				}
			},
		}
	})
	first := frames(h.commit())
	wide, kept := h.find("wide"), h.find("state")
	if got := first[wide.id].Size; got != (Size{Width: 300, Height: 20}) || narrow != 0 || h.tree.commits != 1 {
		t.Fatalf("first batch: wide %v, narrow built %d times, commits %d", got, narrow, h.tree.commits)
	}
	if content, ok := ref.ContentBox(); !ok || content.Size != (Size{Width: 300, Height: 180}) ||
		box.Width() != content.Size.Width || box.Height() != content.Size.Height {
		t.Fatalf("box %v x %v, ref content %v (mounted %v)", box.Width(), box.Height(), content, ok)
	}
	before := queries
	h.tree.Resize(Size{Width: 320, Height: 240}, Geometry{})
	h.commit()
	if box.Height() != 220 || queries != before {
		t.Fatalf("height %v, width query ran %d extra times", box.Height(), queries-before)
	}
	state.Set(15)
	h.tree.Resize(Size{Width: 319, Height: 240}, Geometry{})
	resized := frames(h.commit())
	if got := resized[h.find("narrow").id].Size; got != (Size{Width: 299, Height: 30}) || !wide.deleted {
		t.Fatalf("narrow %v, wide deleted %v", got, wide.deleted)
	}
	if builds != 1 || kept != h.find("state") || kept.frame.Size.Height != 15 {
		t.Fatalf("built %d times, state frame %v", builds, kept.frame)
	}
}

func TestLayoutBuilderNestedContainerQuery(t *testing.T) {
	h := newHost(t, Size{Width: 600, Height: 200}, func(*Scope) Node {
		return LayoutBuilder{Class: "@container", Build: func(*Scope, LayoutBox) Node {
			return LayoutBuilder{Class: "p-1 @md:p-4", Build: func(cx *Scope, box LayoutBox) Node {
				return View{TestID: "half", StyleFunc: func() Style {
					return Style{Width: Pt(box.Width() / 2), Height: Pt(10)}
				}}
			}}
		}}
	})
	check := func(want Points) {
		t.Helper()
		batch := h.commit()
		if got := frames(batch)[h.find("half").id].Size.Width; got != want {
			t.Fatalf("half the inner content width = %v, want %v", got, want)
		}
	}
	check(284) // (600 - 2*16) / 2
	h.tree.Resize(Size{Width: 400, Height: 200}, Geometry{})
	check(196) // (400 - 2*4) / 2
}

func TestLayoutBuilderNestedPastPassLimit(t *testing.T) {
	h := newHost(t, Size{Width: 200, Height: 100}, func(*Scope) Node {
		var child Node = View{TestID: "leaf", Style: Style{Height: Pt(10)}}
		for range maxContainerPasses + 1 {
			inner := child
			child = LayoutBuilder{Build: func(*Scope, LayoutBox) Node { return inner }}
		}
		return child
	})
	batch := h.commit()
	if got := frames(batch)[h.find("leaf").id].Size; got != (Size{Width: 200, Height: 10}) {
		t.Fatalf("nested leaf in first batch = %v", got)
	}
}

func TestLayoutBuilderStopsContentHeightCycle(t *testing.T) {
	var reads int
	h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
		return LayoutBuilder{TestID: "fit", Build: func(cx *Scope, box LayoutBox) Node {
			return View{StyleFunc: func() Style {
				reads++
				if box.Height() == 20 {
					return Style{Height: Pt(40)}
				}
				return Style{Height: Pt(20)}
			}}
		}}
	})
	h.commit()
	if got := h.find("fit").frame.Size.Height; got != 20 || reads != 3 {
		t.Fatalf("height %v after %d reads, want 20 after reading 0, 20, 40", got, reads)
	}
	if batch := h.commit(); len(batch.Items) != 0 || reads != 3 {
		t.Fatalf("cycle restarted: %d items, %d total reads", len(batch.Items), reads)
	}
}

func TestLayoutBuilderWaitsForVisibleLayout(t *testing.T) {
	var visible, mounted *Signal[bool]
	var builds int
	h := newHost(t, Size{Width: 180, Height: 100}, func(cx *Scope) Node {
		visible, mounted = NewSignal(cx, false), NewSignal(cx, true)
		return Show{When: mounted.Get, Then: func(*Scope) Node {
			return LayoutBuilder{
				StyleFunc: func() Style {
					if !visible.Get() {
						return Style{Display: DisplayNone}
					}
					return Style{}
				},
				Build: func(cx *Scope, box LayoutBox) Node {
					builds++
					return View{TestID: "shown", Style: Style{Width: Pt(box.Width() / 2), Height: Pt(10)}}
				},
			}
		}}
	})
	h.commit()
	if builds != 0 {
		t.Fatal("built while hidden")
	}
	visible.Set(true)
	h.commit()
	if got := h.find("shown").frame.Size.Width; got != 90 || builds != 1 {
		t.Fatalf("shown width %v, built %d times", got, builds)
	}
	mounted.Set(false)
	h.commit()
	if len(h.tree.layoutBuilders) != 0 {
		t.Fatal("discarded builder still tracked")
	}
}

func TestLayoutBuilderInListRow(t *testing.T) {
	h := newHost(t, Size{Width: 240, Height: 120}, func(*Scope) Node {
		return List{
			Style:         Style{Height: Pt(120)},
			Count:         func() int { return 1 },
			EstimatedSize: 40,
			Row: func(*Scope, ListRow) Node {
				return LayoutBuilder{Style: Style{Height: Pt(40)}, Build: func(cx *Scope, box LayoutBox) Node {
					return View{TestID: "row", Style: Style{Width: Pt(box.Width() / 2), Height: Pt(box.Height())}}
				}}
			},
		}
	})
	batch := h.commit()
	if got := frames(batch)[h.find("row").id].Size; got != (Size{Width: 120, Height: 40}) {
		t.Fatalf("row in first batch = %v", got)
	}
}

type layoutBuilderPreparer struct {
	ApproxTextEngine
	prepared int
}

func (p *layoutBuilderPreparer) PrepareBatch(texts []*driver.AttributedText) []driver.PreparedText {
	p.prepared += len(texts)
	out := make([]driver.PreparedText, len(texts))
	for i, text := range texts {
		out[i] = p.Prepare(text)
	}
	return out
}

func TestLayoutBuilderPreparesNewText(t *testing.T) {
	h := newHost(t, Size{Width: 240, Height: 400}, func(*Scope) Node {
		return LayoutBuilder{Build: func(*Scope, LayoutBox) Node {
			rows := make(Group, prepareMinBatch)
			for i := range rows {
				rows[i] = Text{TestID: strconv.Itoa(i), Content: strconv.Itoa(i)}
			}
			return rows
		}}
	})
	p := &layoutBuilderPreparer{}
	h.tree.textPreparer = p
	batch := h.commit()
	if got := frames(batch)[h.find("0").id].Size.Height; got <= 0 || p.prepared != prepareMinBatch {
		t.Fatalf("first text height %v, prepared %d texts, want %d", got, p.prepared, prepareMinBatch)
	}
}
