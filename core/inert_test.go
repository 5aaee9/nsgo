package core

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The pointer goes through an inert view to what is behind it, whatever the views inside ask for.
func TestInertPassesPointerThrough(t *testing.T) {
	var inert *Signal[bool]
	fill := Style{Position: Absolute, Left: Pt(0), Top: Pt(0), Width: Pt(100), Height: Pt(100)}
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		return View{Children: []Node{
			View{TestID: "behind", Style: fill, OnPress: press},
			View{TestID: "sheet", Style: fill, InertFunc: inert.Get, OnPress: press, Children: []Node{
				View{TestID: "button", Style: fill, PointerEvents: PointerEventsOn, OnPress: press},
			}},
		}}
	})
	for i, step := range []struct {
		inert bool
		want  string
	}{{false, "button"}, {true, "behind"}, {false, "button"}} {
		inert.Set(step.inert)
		h.commit()
		if got, want := h.tree.HitTest(Point{X: 50, Y: 50}), h.find(step.want).id; got != want {
			t.Errorf("step %d: hit view %d, want %s (%d)", i, got, step.want, want)
		}
	}
}

// An inert subtree is sent out of input and accessibility, keeps its look, and comes back exactly as it was.
func TestInertProjection(t *testing.T) {
	var inert *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		return View{TestID: "box", InertFunc: inert.Get, LiveRegion: LiveRegionPolite, Children: []Node{
			View{TestID: "button", Class: "disabled:opacity-50", Focusable: func() bool { return true }, OnPress: press},
			Text{TestID: "text", Content: "Hello"},
			Input{TestID: "field"},
		}}
	})
	h.commit()
	ids := []string{"box", "button", "text", "field"}
	before := map[string]driver.ViewProps{}
	for _, id := range ids {
		before[id] = *h.find(id).sent.props
	}
	field := h.find("field")
	inert.Set(true)
	h.commit()
	for _, id := range ids {
		p := h.find(id).sent.props
		if !p.ElementsHidden || p.Accessible != driver.AccessibleNo || p.LiveRegion != LiveRegionNone ||
			!p.Disabled || !p.NoFocus || p.Focusable || p.PointerEvents != PointerEventsNone {
			t.Errorf("%s inert: sent props = %+v", id, p)
		}
	}
	if !field.input.sent.Disabled || field.input.config.Disabled {
		t.Errorf("field inert: sent Disabled = %v, own %v, want only the sent one set", field.input.sent.Disabled, field.input.config.Disabled)
	}
	if got := h.find("button").style.Opacity.Value(); got != 1 {
		t.Errorf("an inert view took its disabled style: opacity %v", got)
	}
	inert.Set(false)
	h.commit()
	for _, id := range ids {
		if p := *h.find(id).sent.props; p != before[id] {
			t.Errorf("%s active again: sent props = %+v, want %+v", id, p, before[id])
		}
	}
	if field.input.sent.Disabled {
		t.Error("the field stays disabled once active again")
	}
}

// A subtree turning inert with the focus in it gives the focus up once, in the same batch, and does not take it back.
func TestInertBlursFocus(t *testing.T) {
	for _, id := range []string{"field", "button"} {
		t.Run(id, func(t *testing.T) {
			var inert *Signal[bool]
			blurs := 0
			h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
				inert = NewSignal(cx, false)
				return View{InertFunc: inert.Get, Children: []Node{
					Input{TestID: "field", OnBlur: func() { blurs++ }},
					View{TestID: "button", OnPress: press, OnBlur: func() { blurs++ }},
				}}
			})
			h.root.Env().set(Environment{OS: OSMacOS, Idiom: IdiomDesktop})
			h.commit()
			n := h.find(id)
			h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: n.id})
			h.commit()
			inert.Set(true)
			b := h.commit()
			if got := countItems(b, driver.ItemBlur, n.id); got != 1 || kinds(b)[driver.ItemBlur] != 1 {
				t.Fatalf("turning inert sent %d blurs of the focus, %d in all, want one", got, kinds(b)[driver.ItemBlur])
			}
			h.tree.touch(n)
			if got := kinds(h.commit())[driver.ItemBlur]; got != 0 {
				t.Fatalf("the next commit sent %d blurs before the platform answered, want none", got)
			}
			h.tree.Dispatch(driver.Event{Kind: driver.EventBlur, ID: n.id})
			h.commit()
			if blurs != 1 || h.tree.focus != nil {
				t.Fatalf("OnBlur ran %d times, focus = %v; want once and none", blurs, h.tree.focus)
			}
			inert.Set(false)
			if c := command(h.commit(), driver.ItemFocus); c != nil {
				t.Fatalf("active again: %+v, want no focus asked for", c)
			}
		})
	}
}

func TestInertSkipsFocusTraversal(t *testing.T) {
	var root *Scope
	var a, b, c Ref
	var last *Signal[bool]
	h := newHost(t, Size{Width: 300, Height: 200}, func(cx *Scope) Node {
		root, last = cx, NewSignal(cx, false)
		button := func(ref *Ref) Node {
			return View{Ref: ref, Style: Style{Width: Pt(100), Height: Pt(40)}, OnPress: press}
		}
		return View{Children: []Node{
			button(&a),
			View{Inert: true, Children: []Node{button(&b)}},
			View{InertFunc: last.Get, Children: []Node{button(&c)}},
		}}
	})
	h.root.Env().set(Environment{OS: OSMacOS, Idiom: IdiomDesktop})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: a.n.id})
	h.commit()
	if !MoveFocus(root, FocusDirNext, false) {
		t.Fatal("MoveFocus found no stop past the inert view")
	}
	if it := command(h.commit(), driver.ItemFocus); it == nil || it.ID != c.n.id {
		t.Fatalf("MoveFocus sent %+v, want the view past the inert one (%d)", it, c.n.id)
	}
	b.Focus()
	b.SetAccessibilityFocus()
	if batch := h.commit(); command(batch, driver.ItemFocus) != nil || command(batch, driver.ItemAccessibilityFocus) != nil {
		t.Fatal("a ref in an inert view asked for the focus")
	}
	// Asked for while active, dropped as the view turns inert before the commit.
	c.Focus()
	last.Set(true)
	if it := command(h.commit(), driver.ItemFocus); it != nil {
		t.Fatalf("a view turned inert took a focus asked for before: %+v", it)
	}
}

func TestInertRestsKeys(t *testing.T) {
	var inert *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		if err := cx.Keymap().Bind("", "f2", Action{Name: "demo::Run"}); err != nil {
			t.Fatal(err)
		}
		cx.OnKey("f1", func() {})
		return View{Children: []Node{View{InertFunc: inert.Get, Children: []Node{Func(func(cx *Scope) Node {
			cx.OnKey("f3", func() {})
			cx.OnAction("demo::Run", func(ActionEvent) {})
			return View{}
		})}}}}
	})
	h.commit()
	for i, on := range []bool{false, true, false} {
		if i > 0 {
			inert.Set(on)
			if _, sent := sentKeys(h.commit()); !sent {
				t.Errorf("step %d: no keymap sent", i)
			}
		}
		keys, _ := sentKeysOf(h.tree.keymap())
		slices.Sort(keys)
		want := []string{"f1", "f2", "f3"}
		if on {
			want = []string{"f1"}
		}
		if !slices.Equal(keys, want) {
			t.Errorf("step %d: keymap = %q, want %q", i, keys, want)
		}
	}
}

// Nothing in an inert view hears back, from the moment it turns inert.
func TestInertRestsBack(t *testing.T) {
	backs := 0
	for _, c := range []struct {
		name    string
		content Node
	}{
		{"handler", Func(func(cx *Scope) Node {
			cx.OnBackPress(func() bool { backs++; return true })
			return View{}
		})},
		{"overlay", Overlay{OnCancel: func() { backs++ }, Children: []Node{View{}}}},
		{"stack", Stack{Style: Style{FlexGrow: 1}, Children: []Node{
			Screen{TestID: "home"},
			Screen{TestID: "detail", OnDismiss: func() { backs++ }},
		}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			backs = 0
			var inert *Signal[bool]
			h := newHost(t, Size{Width: 200, Height: 300}, func(cx *Scope) Node {
				inert = NewSignal(cx, false)
				return View{Style: Style{FlexGrow: 1}, Children: []Node{
					View{Style: Style{FlexGrow: 1}, InertFunc: inert.Get, Children: []Node{c.content}},
				}}
			})
			h.commit()
			back := func(when string, want int) {
				t.Helper()
				h.tree.Dispatch(driver.Event{Kind: driver.EventBack})
				if backs != want {
					t.Fatalf("%s: back was heard %d times, want %d", when, backs, want)
				}
			}
			inert.Set(true)
			back("before the commit", 0)
			h.commit()
			back("inert", 0)
			inert.Set(false)
			h.commit()
			back("active again", 1)
		})
	}
}

// Input the platform sent before it heard of the change runs nothing.
func TestInertBlocksBeforeCommit(t *testing.T) {
	var inert *Signal[bool]
	var log []string
	add := func(s string) { log = append(log, s) }
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		return View{InertFunc: inert.Get, Children: []Node{View{
			TestID: "button", Style: Style{Width: Pt(100), Height: Pt(100)},
			OnPress:       func(PressEvent) { add("press") },
			OnPressDown:   func(PressEvent) { add("down") },
			OnPressUp:     func(PressEvent) { add("up") },
			OnLongPress:   func(PressEvent) { add("long") },
			OnMouseEnter:  func(MouseEvent) { add("enter") },
			OnMouseDown:   func(MouseButtonEvent) { add("mouse down") },
			OnAuxClick:    func(AuxClickEvent) { add("aux") },
			OnContextMenu: func(ContextMenuEvent) { add("menu") },
			OnTouch:       func(TouchEvent) { add("touch") },
			OnPan:         func(PanEvent) { add("pan") },
			OnWheel:       func(WheelEvent) bool { add("wheel"); return true },
			OnKeyDown:     func(KeyEvent) bool { add("key"); return true },
		}}}
	})
	h.commit()
	id := h.find("button").id
	send := func() {
		for _, kind := range []driver.EventKind{driver.EventPressDown, driver.EventPressUp, driver.EventPress, driver.EventLongPress,
			driver.EventMouseEnter, driver.EventContextMenu, driver.EventWheel, driver.EventKeyDown} {
			h.tree.Dispatch(driver.Event{Kind: kind, ID: id, Text: "k"})
		}
		h.tree.Dispatch(driver.Event{Kind: driver.EventMouseDown, ID: id, Button: driver.MouseButtonLeft})
		h.tree.Dispatch(driver.Event{Kind: driver.EventAuxClick, ID: id, Index: int(id), Button: driver.MouseButtonMiddle})
		h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: id, Phase: GestureBegan})
		h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	}
	inert.Set(true)
	send()
	if h.tree.Wheel(driver.Event{Kind: driver.EventWheel, ID: id}) || h.tree.KeyDown(driver.Event{Kind: driver.EventKeyDown, ID: id, Text: "k"}) {
		t.Error("an inert view used a wheel turn or a key")
	}
	h.commit()
	if len(log) != 0 {
		t.Fatalf("an inert view heard %q", log)
	}
	inert.Set(false)
	h.commit()
	send()
	h.commit()
	for _, want := range []string{"press", "down", "up", "long", "enter", "mouse down", "aux", "menu", "touch", "pan", "wheel", "key"} {
		if !slices.Contains(log, want) {
			t.Errorf("active again, the view heard %q, without %q", log, want)
		}
	}
}

// What ends or changes by itself still reaches an inert view, or the app would keep a state that is over.
func TestInertLetsStateEventsThrough(t *testing.T) {
	var inert *Signal[bool]
	var log []string
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		return View{InertFunc: inert.Get, Children: []Node{
			View{TestID: "pad", Style: Style{Height: Pt(50)},
				OnPress:      press,
				OnBlur:       func() { log = append(log, "blur") },
				OnMouseLeave: func(MouseEvent) { log = append(log, "leave") },
				OnPan: func(e PanEvent) {
					if e.Phase == GestureEnded {
						log = append(log, "pan ended")
					}
				}},
			Scroll{TestID: "scroll", Style: Style{Height: Pt(100)}, Children: []Node{View{Style: Style{Height: Pt(500)}}}},
		}}
	})
	h.commit()
	pad, scroll := h.find("pad"), h.find("scroll")
	h.tree.Dispatch(driver.Event{Kind: driver.EventFocus, ID: pad.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseEnter, ID: pad.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: pad.id, Phase: GestureBegan})
	h.commit()
	inert.Set(true)
	h.commit()
	if pad.states&(stateHovered|statePressed) != 0 {
		t.Errorf("states = %b, want an inert view neither hovered nor pressed", pad.states)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventBlur, ID: pad.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventMouseLeave, ID: pad.id})
	h.tree.Dispatch(driver.Event{Kind: driver.EventPan, ID: pad.id, Phase: GestureEnded})
	h.tree.Dispatch(driver.Event{Kind: driver.EventScroll, ID: scroll.id, Point: Point{Y: 40}})
	if want := []string{"blur", "leave", "pan ended"}; !slices.Equal(log, want) {
		t.Errorf("log = %q, want %q", log, want)
	}
	if got := scroll.scroll.Offset.Y; got != 40 {
		t.Errorf("offset = %v, want the platform's 40", got)
	}
}

// A touch responder turning inert hears the touches taken from it, and claims none of the finger's later moves.
func TestInertEndsTouches(t *testing.T) {
	var inert *Signal[bool]
	var log []string
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		return View{InertFunc: inert.Get, Style: Style{Width: Pt(100), Height: Pt(100)},
			OnTouch: func(e TouchEvent) {
				if e.Phase == TouchCancel {
					log = append(log, "cancel")
				} else {
					log = append(log, "touch")
				}
			},
			Responder: &Responder{Claims: []TouchClaim{{OnMove: true}},
				OnGrant:     func(ResponderEvent) { log = append(log, "grant") },
				OnTerminate: func(ResponderEvent) { log = append(log, "terminate") }}}
	})
	h.commit()
	h.tree.Dispatch(finger(GestureBegan, Point{X: 20, Y: 20}, 0))
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 40}, 16))
	if !slices.Contains(log, "grant") {
		t.Fatalf("log = %q, want the move claimed", log)
	}
	log = nil
	inert.Set(true)
	h.commit()
	h.tree.Dispatch(finger(GestureChanged, Point{X: 20, Y: 60}, 32))
	h.tree.Dispatch(finger(GestureEnded, Point{X: 20, Y: 60}, 48))
	if want := []string{"terminate", "cancel"}; !slices.Equal(log, want) {
		t.Fatalf("log = %q, want %q", log, want)
	}
}

// A finger on an inert view takes no touches from the one that goes down with it on another view.
func TestInertFingerLeavesOtherFingers(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("native=%v", native), func(t *testing.T) {
			var inert *Signal[bool]
			var log []string
			note := func(kind string) func(ResponderEvent) {
				return func(e ResponderEvent) { log = append(log, fmt.Sprintf("%s %v", kind, e.Position)) }
			}
			at := func(left Points) Style {
				return Style{Position: Absolute, Left: Pt(left), Top: Pt(0), Width: Pt(100), Height: Pt(100)}
			}
			h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
				inert = NewSignal(cx, false)
				return View{Children: []Node{
					View{TestID: "sheet", Style: at(0), InertFunc: inert.Get,
						OnTouch: func(e TouchEvent) { log = append(log, fmt.Sprintf("sheet %d", e.Phase)) }},
					View{TestID: "pad", Style: at(100),
						OnTouch: func(e TouchEvent) {
							log = append(log, fmt.Sprintf("touch %d", e.Phase))
							if len(e.Touches) != 1 || e.Touches[0].ID != 2 {
								t.Errorf("phase %d lists %+v, want finger 2 alone", e.Phase, e.Touches)
							}
						},
						Responder: &Responder{Claims: []TouchClaim{{}}, OnGrant: note("grant"), OnMove: note("move"), OnRelease: note("release")}},
				}}
			})
			h.commit()
			sheet, pad := h.find("sheet").id, h.find("pad").id
			send := func(phase GesturePhase, y Points, ids ...int) {
				ev := driver.Event{Kind: driver.EventTouch, Phase: phase}
				targets, points := map[int]NodeID{}, []Point{}
				for _, id := range ids {
					x, target := Points(50), sheet
					if id == 2 {
						x, target = 120, pad
					}
					ev.Touches = append(ev.Touches, Touch{ID: id, PagePosition: Point{X: x, Y: y}, Changed: true})
					targets[id] = target
					points = append(points, Point{X: x - 100, Y: y})
				}
				if native {
					ev.TouchGeometry = &driver.TouchGeometry{Positions: map[NodeID][]Point{pad: points}}
					if phase == GestureBegan {
						ev.TouchGeometry.Targets = targets
					}
				}
				h.tree.Dispatch(ev)
			}
			// The platform still finds the sheet until the commit.
			inert.Set(true)
			send(GestureBegan, 20, 1, 2)
			h.commit()
			send(GestureChanged, 30, 1, 2)
			send(GestureEnded, 30, 1, 2)
			want := []string{"touch 1", "grant {20 20}", "touch 2", "move {20 30}", "touch 3", "release {20 30}"}
			if !slices.Equal(log, want) {
				t.Fatalf("log = %q, want %q", log, want)
			}
			if h.tree.touches.responder != nil || len(h.tree.touches.paths) != 0 || len(h.tree.inertFingers) != 0 {
				t.Fatal("touch state is left after every finger lifted")
			}

			inert.Set(false)
			h.commit()
			log = nil
			inert.Set(true)
			send(GestureBegan, 20, 1)
			send(GestureEnded, 20, 1)
			if len(log) != 0 {
				t.Fatalf("a finger on an inert view alone was heard: %q", log)
			}
			inert.Set(false)
			h.commit()
			send(GestureBegan, 20, 1)
			send(GestureEnded, 20, 1)
			if want := []string{"sheet 1", "sheet 3"}; !slices.Equal(log, want) {
				t.Fatalf("active again: log = %q, want %q", log, want)
			}
		})
	}
}

// What mounts in or moves into an inert view is inert with it, and what moves out is not.
func TestInertCoversLateChildren(t *testing.T) {
	var more *Signal[bool]
	var where *Signal[int]
	var box, open, item *Element
	h := newHost(t, Size{Width: 200, Height: 200}, func(cx *Scope) Node {
		more, where = NewSignal(cx, false), NewSignal(cx, 0)
		held := NewHolder(cx, func(*Scope) Node { return View{TestID: "held"} })
		box, open, item = NewElement(cx, View{Inert: true}), NewElement(cx, View{}), NewElement(cx, View{TestID: "item"})
		open.Insert(item, nil)
		place := func(at int) Node {
			return Show{When: func() bool { return where.Get() == at }, Then: func(*Scope) Node { return held.Place() }}
		}
		return View{Children: []Node{
			box, open, place(0),
			View{Inert: true, Children: []Node{
				Show{When: more.Get, Then: func(*Scope) Node { return View{TestID: "late", Children: []Node{Text{TestID: "text", Content: "Hi"}}} }},
				place(1),
			}},
		}}
	})
	h.commit()
	check := func(when, id string, want bool) {
		t.Helper()
		n := h.find(id)
		if n.inert != want || n.sent.props.ElementsHidden != want || (n.sent.props.PointerEvents == PointerEventsNone) != want {
			t.Errorf("%s: %s inert = %v, sent %+v; want %v", when, id, n.inert, n.sent.props, want)
		}
	}
	check("mounted", "item", false)
	check("mounted", "held", false)
	more.Set(true)
	where.Set(1)
	box.Insert(item, nil)
	h.commit()
	for _, id := range []string{"late", "text", "held", "item"} {
		check("moved in", id, true)
	}
	where.Set(0)
	open.Insert(item, nil)
	h.commit()
	check("moved out", "held", false)
	check("moved out", "item", false)
	box.Insert(item, nil)
	h.commit()
	check("moved in again", "item", true)
	box.Set(View{})
	h.commit()
	check("set active", "item", false)
}

// An overlay is inert with the view it is declared in, wherever it mounts; a modal is a scope of its own.
func TestInertOverlayAndModal(t *testing.T) {
	var ok, name Ref
	pressed := 0
	h := newHost(t, Size{Width: 200, Height: 200}, func(*Scope) Node {
		return View{Children: []Node{View{Inert: true, Children: []Node{
			Overlay{TestID: "overlay", Children: []Node{View{TestID: "in-overlay", OnPress: press}}},
			Modal{TestID: "modal", Children: []Node{
				View{TestID: "ok", Ref: &ok, LabelledBy: []*Ref{&name}, Style: Style{Width: Pt(50), Height: Pt(50)}, OnPress: func(PressEvent) { pressed++ }},
				Text{Ref: &name, Content: "Fine"},
			}},
		}}}}
	})
	h.root.Env().set(Environment{OS: OSMacOS, Idiom: IdiomDesktop})
	h.commit()
	for _, id := range []string{"overlay", "in-overlay"} {
		if p := h.find(id).sent.props; !p.ElementsHidden || p.PointerEvents != PointerEventsNone {
			t.Errorf("%s sent props = %+v, want inert", id, p)
		}
	}
	for _, id := range []string{"modal", "ok"} {
		if p := h.find(id).sent.props; p.ElementsHidden || p.Disabled || p.PointerEvents == PointerEventsNone {
			t.Errorf("%s sent props = %+v, want active", id, p)
		}
	}
	if got := ok.n.sent.props.Label; got != "Fine" {
		t.Errorf("label in the modal = %q, want Fine", got)
	}
	if got := h.tree.HitTest(Point{X: 20, Y: 20}); got != ok.n.id {
		t.Errorf("hit view %d, want the modal's button (%d)", got, ok.n.id)
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventPress, ID: ok.n.id})
	if pressed != 1 {
		t.Errorf("the modal's button was pressed %d times, want once", pressed)
	}
	ok.Focus()
	if it := command(h.commit(), driver.ItemFocus); it == nil || it.ID != ok.n.id {
		t.Errorf("Focus in the modal sent %+v, want its button (%d)", it, ok.n.id)
	}
}

func TestInertNested(t *testing.T) {
	var outer, inner *Signal[bool]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		outer, inner = NewSignal(cx, true), NewSignal(cx, true)
		return View{InertFunc: outer.Get, Children: []Node{
			View{TestID: "beside"},
			View{InertFunc: inner.Get, Children: []Node{View{TestID: "inside"}}},
		}}
	})
	for i, step := range []struct{ outer, inner, beside, inside bool }{
		{true, true, true, true},
		{false, true, false, true},
		{true, false, true, true},
		{false, false, false, false},
	} {
		outer.Set(step.outer)
		inner.Set(step.inner)
		h.commit()
		beside, inside := h.find("beside").sent.props.ElementsHidden, h.find("inside").sent.props.ElementsHidden
		if beside != step.beside || inside != step.inside {
			t.Errorf("step %d: beside hidden = %v, inside %v; want %v, %v", i, beside, inside, step.beside, step.inside)
		}
	}
}

// A group's label leaves out the text of an inert view inside it.
func TestInertGroupLabel(t *testing.T) {
	var inert *Signal[bool]
	h := newHost(t, Size{Width: 200, Height: 100}, func(cx *Scope) Node {
		inert = NewSignal(cx, false)
		return View{TestID: "card", Accessible: true, Children: []Node{
			Text{Content: "Alpha"},
			View{InertFunc: inert.Get, Children: []Node{Text{Content: "Beta"}}},
		}}
	})
	for i, on := range []bool{false, true, false} {
		inert.Set(on)
		h.commit()
		want := "Alpha Beta"
		if on {
			want = "Alpha"
		}
		if got := h.find("card").sent.props.Label; got != want {
			t.Errorf("step %d: label = %q, want %q", i, got, want)
		}
	}
}
