package core

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPresenceKeepsABranchUntilItsExitsEnd(t *testing.T) {
	var open *Signal[bool]
	var done []func()
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get,
			Then: func(cx *Scope) Node {
				cx.OnExit(func(d func()) { done = append(done, d) })
				cx.OnExit(func(d func()) { done = append(done, d) })
				return Text{ContentFunc: func() string {
					if cx.Present() {
						return "sheet"
					}
					return "leaving"
				}}
			},
			Else: func(cx *Scope) Node { return Text{Content: "closed", TestID: "closed"} },
		}}}
	})
	h.commit()
	box := h.find("box")
	shown := func() (out []string) {
		for _, c := range box.sent.children {
			out = append(out, c.text.content)
		}
		return out
	}
	open.Set(false)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"leaving", "closed"}) {
		t.Fatalf("while the sheet leaves the box shows %q", got)
	}
	if len(done) != 2 {
		t.Fatalf("%d exits started, want 2", len(done))
	}
	done[0]()
	done[0]() // a second call counts once
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"leaving", "closed"}) {
		t.Fatalf("with an exit playing the box shows %q", got)
	}
	done[1]()
	b := h.commit()
	if got := shown(); !slices.Equal(got, []string{"closed"}) {
		t.Fatalf("once the exits end the box shows %q", got)
	}
	if kinds(b)[driver.ItemDelete] != 1 {
		t.Errorf("the sheet's view was not deleted: %v", kinds(b))
	}

	// Without exits a branch goes at once, as Show's.
	open.Set(true)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"sheet"}) {
		t.Fatalf("closed left without exits, yet the box shows %q", got)
	}
}

func TestPresenceWaitsForTheLeavingBranch(t *testing.T) {
	var open *Signal[bool]
	var done func()
	builds := 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Wait: true,
			Then: func(cx *Scope) Node {
				builds++
				cx.OnExit(func(d func()) { done = d })
				return Text{Content: "a", TestID: "a"}
			},
			Else: func(cx *Scope) Node { return Text{Content: "b"} },
		}}}
	})
	h.commit()
	box := h.find("box")
	shown := func() (out []string) {
		for _, c := range box.sent.children {
			out = append(out, c.text.content)
		}
		return out
	}
	open.Set(false)
	h.commit()
	open.Set(true)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"a"}) || builds != 1 {
		t.Fatalf("while a leaves the box shows %q after %d builds", got, builds)
	}
	done()
	h.commit()
	// What When says once a is gone is built: a again.
	if got := shown(); !slices.Equal(got, []string{"a"}) || builds != 2 {
		t.Fatalf("once a left the box shows %q after %d builds", got, builds)
	}
}

func TestPresenceDropsUnmountedChildCallbacks(t *testing.T) {
	var open, mounted *Signal[bool]
	var returned bool
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		mounted = NewSignal(cx, true)
		return View{Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				cx.OnExit(func(func()) {}) // Keep the branch available for reversal.
				cx.OnReturn(func() { returned = true })
				return Dynamic(func(*Scope) Node {
					if !mounted.Get() {
						return nil
					}
					cx.OnExit(func(func()) { t.Error("unmounted child ran its exit") })
					cx.OnReturn(func() { t.Error("unmounted child ran its return") })
					return Text{TestID: "child", Content: "child"}
				})
			},
		}}}
	})
	h.commit()
	if !h.has("child") {
		t.Fatal("child did not mount")
	}
	mounted.Set(false)
	h.commit()
	if h.has("child") {
		t.Fatal("child stayed mounted")
	}
	open.Set(false)
	h.commit()
	open.Set(true)
	h.commit()
	if !returned {
		t.Fatal("the surviving branch did not return")
	}
}

func TestPresenceFinishesExitWhenChildUnmounts(t *testing.T) {
	var open, mounted *Signal[bool]
	var done func()
	builds := 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		mounted = NewSignal(cx, true)
		return View{Children: []Node{Presence{When: open.Get, Wait: true,
			Then: func(cx *Scope) Node {
				return Show{When: mounted.Get, Then: func(cx *Scope) Node {
					cx.OnExit(func(finish func()) { done = finish })
					return Text{TestID: "child", Content: "child"}
				}}
			},
			Else: func(cx *Scope) Node {
				builds++
				return Text{TestID: "next", Content: "next"}
			},
		}}}
	})
	h.commit()
	open.Set(false)
	h.commit()
	if done == nil || !h.has("child") || builds != 0 {
		t.Fatal("the next branch did not wait for the child's exit")
	}
	mounted.Set(false)
	h.commit()
	if h.has("child") || !h.has("next") {
		t.Fatal("unmounting the exiting child did not release the waiting branch")
	}
	done()
	h.commit()
	if builds != 1 || !h.has("next") {
		t.Fatalf("after late done: builds=%d, next=%v", builds, h.has("next"))
	}
}

func TestPresenceIgnoresLateDoneAfterOwnerDisposal(t *testing.T) {
	var mounted, open *Signal[bool]
	var done func()
	builds := 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		mounted = NewSignal(cx, true)
		open = NewSignal(cx, true)
		return View{Children: []Node{Show{When: mounted.Get, Then: func(cx *Scope) Node {
			return Presence{When: open.Get, Wait: true,
				Then: func(cx *Scope) Node {
					cx.OnExit(func(finish func()) { done = finish })
					return Text{TestID: "item", Content: "item"}
				},
				Else: func(cx *Scope) Node {
					builds++
					return Text{Content: "next"}
				},
			}
		}}}}
	})
	h.commit()
	open.Set(false)
	h.commit()
	if done == nil || !h.has("item") || builds != 0 {
		t.Fatal("the branch was not waiting for its exit")
	}
	mounted.Set(false)
	h.commit()
	if h.has("item") || builds != 0 {
		t.Fatal("disposing the owner should drop both branches")
	}
	done()
	h.commit()
	if builds != 0 {
		t.Fatalf("late done built the waiting branch %d times", builds)
	}
}

func TestPresenceOfSwitchesKeys(t *testing.T) {
	var selected *Signal[string]
	var owner *Scope
	built := []string{}
	exits := map[string]func(){}
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		owner = cx
		selected = NewSignal(cx, "a")
		return View{TestID: "box", Children: []Node{PresenceOf[string]{Key: selected.Get, Content: func(cx *Scope, key string) Node {
			built = append(built, key)
			cx.OnExit(func(done func()) { exits[key] = done })
			return Text{Content: key}
		}}}}
	})
	h.commit()
	box := h.find("box")
	owner.Batch(func() {
		selected.Set("b")
		selected.Set("c")
	})
	h.commit()
	if !slices.Equal(built, []string{"a", "c"}) {
		t.Fatalf("built %v, want a and c", built)
	}
	if got := box.sent.children; len(got) != 2 {
		t.Fatalf("branches = %d, want leaving and current", len(got))
	}
	exits["a"]()
	h.commit()
	if got := box.sent.children; len(got) != 1 {
		t.Fatalf("after exit branches = %d, want current alone", len(got))
	}
}

func TestPresenceOfWaitsForTheLeavingBranch(t *testing.T) {
	var selected *Signal[string]
	var leave func()
	built := 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		selected = NewSignal(cx, "a")
		return View{TestID: "box", Children: []Node{PresenceOf[string]{Key: selected.Get, Wait: true, Content: func(cx *Scope, key string) Node {
			built++
			cx.OnExit(func(done func()) { leave = done })
			return Text{Content: key}
		}}}}
	})
	h.commit()
	box := h.find("box")
	selected.Set("b")
	h.commit()
	if built != 1 || len(box.sent.children) != 1 {
		t.Fatalf("while leaving built %d branches %d, want one branch and one build", built, len(box.sent.children))
	}
	leave()
	h.commit()
	if built != 2 || len(box.sent.children) != 1 {
		t.Fatalf("after leaving built %d branches %d, want two builds and one branch", built, len(box.sent.children))
	}
}

func TestPresenceOfBoundsLeavingBranches(t *testing.T) {
	var selected *Signal[string]
	exits := map[string]func(){}
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		selected = NewSignal(cx, "a")
		return View{TestID: "box", Children: []Node{PresenceOf[string]{Key: selected.Get, MaxLeaving: 1, Content: func(cx *Scope, key string) Node {
			cx.OnExit(func(done func()) { exits[key] = done })
			return Text{Content: key}
		}}}}
	})
	h.commit()
	box := h.find("box")
	selected.Set("b")
	h.commit()
	selected.Set("c")
	h.commit()
	if got := box.sent.children; len(got) != 2 {
		t.Fatalf("branches = %d, want one leaving and current", len(got))
	}
	exits["b"]()
	h.commit()
	if got := box.sent.children; len(got) != 1 {
		t.Fatalf("after current exit branches = %d, want current alone", len(got))
	}
}

func TestMotionExitKeepsItsViewUntilItEnds(t *testing.T) {
	var open *Signal[bool]
	var m *Motion
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Then: func(cx *Scope) Node {
			m = NewMotion(cx, nil)
			m.Exit(FadeOut.Spec())
			return View{TestID: "toast", Style: Style{Animated: m.Style()}}
		}}}}
	})
	h.commit()
	open.Set(false)
	b := h.commit()
	if !h.has("toast") {
		t.Fatal("the toast left before its exit")
	}
	for _, it := range b.Items {
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimStart {
				h.tree.Dispatch(driver.Event{Kind: driver.EventAnimation, Count: op.ID, Finished: true})
			}
		}
	}
	h.commit()
	if h.has("toast") {
		t.Fatal("the toast stayed after its exit")
	}
}

func TestPresenceReversesInPlace(t *testing.T) {
	var open *Signal[bool]
	var owner *Scope
	var dones []func()
	builds, returns := 0, 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		owner = cx
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				builds++
				cx.OnExit(func(d func()) { dones = append(dones, d) })
				cx.OnReturn(func() { returns++ })
				return Text{TestID: "toast", ContentFunc: func() string {
					if cx.Present() {
						return "shown"
					}
					return "leaving"
				}}
			},
		}}}
	})
	h.commit()
	box := h.find("box")
	shown := func() (out []string) {
		for _, c := range box.sent.children {
			out = append(out, c.text.content)
		}
		return out
	}
	id := h.find("toast").id

	open.Set(false)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"leaving"}) || len(dones) != 1 {
		t.Fatalf("while leaving: shown=%q dones=%d", got, len(dones))
	}

	open.Set(true)
	b := h.commit()
	if builds != 1 {
		t.Fatalf("builds = %d, want 1", builds)
	}
	if returns != 1 {
		t.Fatalf("returns = %d, want 1", returns)
	}
	if got := h.find("toast").id; got != id {
		t.Fatalf("node ID changed from %d to %d", id, got)
	}
	if got := shown(); !slices.Equal(got, []string{"shown"}) {
		t.Fatalf("after return: shown=%q, want [shown]", got)
	}
	if kinds(b)[driver.ItemCreate] != 0 || kinds(b)[driver.ItemDelete] != 0 {
		t.Fatalf("reversing emitted create/delete: %v", kinds(b))
	}

	// Same-batch toggle is coalesced by the memo and triggers neither exit nor return.
	owner.Batch(func() {
		open.Set(false)
		open.Set(true)
	})
	h.commit()
	if len(dones) != 1 || returns != 1 {
		t.Fatalf("same-batch toggle triggered exit/return: dones=%d returns=%d", len(dones), returns)
	}
}

func TestPresenceReverseIgnoresStaleDone(t *testing.T) {
	var open *Signal[bool]
	var dones []func()
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				cx.OnExit(func(d func()) { dones = append(dones, d) })
				return Text{TestID: "item", Content: "a"}
			},
		}}}
	})
	h.commit()

	open.Set(false)
	h.commit()
	if len(dones) != 1 {
		t.Fatalf("dones = %d, want 1", len(dones))
	}
	open.Set(true)
	h.commit()

	// Stale done after returning must not dispose the revived branch.
	dones[0]()
	b := h.commit()
	if !h.has("item") || kinds(b)[driver.ItemDelete] != 0 {
		t.Fatalf("stale done after return removed item: has=%v kinds=%v", h.has("item"), kinds(b))
	}

	// Leave a second time: the first round's done is still ignored; the new done removes once.
	open.Set(false)
	h.commit()
	if len(dones) != 2 {
		t.Fatalf("dones = %d, want 2", len(dones))
	}
	dones[0]()
	h.commit()
	if !h.has("item") {
		t.Fatal("stale done from earlier round removed item during second exit")
	}
	dones[1]()
	dones[1]()
	b = h.commit()
	if h.has("item") || kinds(b)[driver.ItemDelete] != 1 {
		t.Fatalf("second exit did not remove once: has=%v kinds=%v", h.has("item"), kinds(b))
	}
}

func TestPresenceReverseReplaysExits(t *testing.T) {
	var open *Signal[bool]
	var exit1Runs, exit2Runs int
	var done1, done2 func()
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				cx.OnExit(func(d func()) { exit1Runs++; done1 = d })
				cx.OnExit(func(d func()) { exit2Runs++; done2 = d })
				return Text{TestID: "item", Content: "a"}
			},
		}}}
	})
	h.commit()

	open.Set(false)
	h.commit()
	if exit1Runs != 1 || exit2Runs != 1 {
		t.Fatalf("first exit runs = (%d, %d), want (1, 1)", exit1Runs, exit2Runs)
	}
	open.Set(true)
	h.commit()

	open.Set(false)
	h.commit()
	if exit1Runs != 2 || exit2Runs != 2 {
		t.Fatalf("second exit runs = (%d, %d), want (2, 2)", exit1Runs, exit2Runs)
	}
	done1()
	h.commit()
	if !h.has("item") {
		t.Fatal("item removed before second exit finished")
	}
	done2()
	h.commit()
	if h.has("item") {
		t.Fatal("item stayed after all second-round exits finished")
	}
}

func TestPresenceReverseWithElse(t *testing.T) {
	var open *Signal[bool]
	var thenDone, elseDone func()
	thenBuilds, elseBuilds := 0, 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				thenBuilds++
				cx.OnExit(func(d func()) { thenDone = d })
				return Text{TestID: "then", ContentFunc: func() string {
					if cx.Present() {
						return "then"
					}
					return "then-leaving"
				}}
			},
			Else: func(cx *Scope) Node {
				elseBuilds++
				cx.OnExit(func(d func()) { elseDone = d })
				return Text{TestID: "else", ContentFunc: func() string {
					if cx.Present() {
						return "else"
					}
					return "else-leaving"
				}}
			},
		}}}
	})
	h.commit()
	box := h.find("box")
	shown := func() (out []string) {
		for _, c := range box.sent.children {
			out = append(out, c.text.content)
		}
		return out
	}
	thenID := h.find("then").id

	open.Set(false)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"then-leaving", "else"}) {
		t.Fatalf("after false: shown=%q", got)
	}
	elseID := h.find("else").id

	open.Set(true)
	b := h.commit()
	if thenBuilds != 1 || elseBuilds != 1 {
		t.Fatalf("builds = (then:%d, else:%d), want (1, 1)", thenBuilds, elseBuilds)
	}
	if h.find("then").id != thenID || h.find("else").id != elseID {
		t.Fatal("branch node IDs changed on reverse")
	}
	if got := shown(); !slices.Equal(got, []string{"then", "else-leaving"}) {
		t.Fatalf("after reverse: shown=%q, want [then else-leaving]", got)
	}
	if kinds(b)[driver.ItemCreate] != 0 || kinds(b)[driver.ItemDelete] != 0 {
		t.Fatalf("unexpected create/delete on reverse: %v", kinds(b))
	}

	thenDone()
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"then", "else-leaving"}) {
		t.Fatalf("stale thenDone changed children: %q", got)
	}
	elseDone()
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"then"}) {
		t.Fatalf("after elseDone: shown=%q, want [then]", got)
	}
}

func TestPresenceReverseWait(t *testing.T) {
	var open *Signal[bool]
	var thenDone func()
	thenBuilds, elseBuilds := 0, 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Wait: true, Reversible: true,
			Then: func(cx *Scope) Node {
				thenBuilds++
				cx.OnExit(func(d func()) { thenDone = d })
				return Text{ContentFunc: func() string {
					if cx.Present() {
						return "a"
					}
					return "a-leaving"
				}}
			},
			Else: func(cx *Scope) Node {
				elseBuilds++
				return Text{Content: "b"}
			},
		}}}
	})
	h.commit()
	box := h.find("box")
	shown := func() (out []string) {
		for _, c := range box.sent.children {
			out = append(out, c.text.content)
		}
		return out
	}

	open.Set(false)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"a-leaving"}) || elseBuilds != 0 {
		t.Fatalf("while waiting: shown=%q elseBuilds=%d", got, elseBuilds)
	}
	open.Set(true)
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"a"}) || thenBuilds != 1 || elseBuilds != 0 {
		t.Fatalf("after reverse in wait mode: shown=%q builds=(%d,%d)", got, thenBuilds, elseBuilds)
	}
	thenDone()
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"a"}) || thenBuilds != 1 || elseBuilds != 0 {
		t.Fatalf("after stale done in wait mode: shown=%q builds=(%d,%d)", got, thenBuilds, elseBuilds)
	}
}

func TestPresenceOfReverseMaxLeaving(t *testing.T) {
	var selected *Signal[string]
	builds := map[string]int{}
	returns := map[string]int{}
	exits := map[string]func(){}
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		selected = NewSignal(cx, "a")
		return View{TestID: "box", Children: []Node{PresenceOf[string]{Key: selected.Get, MaxLeaving: 1, Reversible: true,
			Content: func(cx *Scope, key string) Node {
				builds[key]++
				cx.OnExit(func(done func()) { exits[key] = done })
				cx.OnReturn(func() { returns[key]++ })
				return Text{ContentFunc: func() string {
					if cx.Present() {
						return key
					}
					return key + "-leaving"
				}}
			},
		}}}
	})
	h.commit()
	box := h.find("box")
	shown := func() (out []string) {
		for _, c := range box.sent.children {
			out = append(out, c.text.content)
		}
		return out
	}

	selected.Set("b")
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"a-leaving", "b"}) {
		t.Fatalf("after b: shown=%q", got)
	}
	selected.Set("a")
	h.commit()
	if builds["a"] != 1 || builds["b"] != 1 || returns["a"] != 1 {
		t.Fatalf("builds=%v returns=%v, want a=1 b=1 return[a]=1", builds, returns)
	}
	if got := shown(); !slices.Equal(got, []string{"a", "b-leaving"}) {
		t.Fatalf("after returning to a: shown=%q, want [a b-leaving]", got)
	}
	exits["b"]()
	h.commit()
	if got := shown(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("after b left: shown=%q, want [a]", got)
	}
}

func TestPresenceReverseWithoutExitRebuilds(t *testing.T) {
	var open *Signal[bool]
	builds := 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				builds++
				return Text{TestID: "item", Content: "a"}
			},
		}}}
	})
	h.commit()
	open.Set(false)
	h.commit()
	if h.has("item") {
		t.Fatal("branch without exits stayed after leaving")
	}
	open.Set(true)
	h.commit()
	if builds != 2 || !h.has("item") {
		t.Fatalf("builds=%d has=%v, want 2 and true", builds, h.has("item"))
	}
}

func TestPresenceDefaultStillRebuilds(t *testing.T) {
	var open *Signal[bool]
	var dones []func()
	builds := 0
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get,
			Then: func(cx *Scope) Node {
				builds++
				cx.OnExit(func(d func()) { dones = append(dones, d) })
				return Text{Content: "a"}
			},
		}}}
	})
	h.commit()
	box := h.find("box")
	open.Set(false)
	h.commit()
	open.Set(true)
	h.commit()
	if builds != 2 || len(box.sent.children) != 2 {
		t.Fatalf("default mode: builds=%d children=%d, want 2 and 2", builds, len(box.sent.children))
	}
	dones[0]()
	h.commit()
	if len(box.sent.children) != 1 {
		t.Fatalf("after first branch left: children=%d, want 1", len(box.sent.children))
	}
}

func TestMotionExitReverses(t *testing.T) {
	var open *Signal[bool]
	var m *Motion
	builds := 0
	enter := MotionSpec{Tracks: []MotionTrack{{Channel: MotionOpacity, Stops: Stops(0, 0.8)}}}
	exitSpec := FadeOut.Spec()
	h := newHost(t, Size{Width: 100, Height: 200}, func(cx *Scope) Node {
		open = NewSignal(cx, true)
		return View{TestID: "box", Children: []Node{Presence{When: open.Get, Reversible: true,
			Then: func(cx *Scope) Node {
				builds++
				m = NewMotion(cx, &enter)
				m.Exit(exitSpec)
				return View{TestID: "toast", Style: Style{Animated: m.Style()}}
			},
		}}}
	})
	h.commit()
	id := h.find("toast").id

	// Start exit animation.
	open.Set(false)
	b := h.commit()
	var exitID uint32
	for _, it := range b.Items {
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimStart {
				exitID = op.ID
			}
		}
	}
	if exitID == 0 {
		t.Fatal("exit did not start an animation")
	}

	// Return mid-exit: should animate back to rest (0.8) without rebuilding or deleting.
	open.Set(true)
	b = h.commit()
	if builds != 1 || h.find("toast").id != id {
		t.Fatalf("toast rebuilt on return: builds=%d id=%d want %d", builds, h.find("toast").id, id)
	}
	var returnAnim *Animation
	for _, it := range b.Items {
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimStart {
				returnAnim = op.Animation
			}
		}
	}
	if returnAnim == nil || returnAnim.Kind != AnimationParallel || len(returnAnim.Steps) != 1 {
		t.Fatalf("return animation = %+v, want Parallel with 1 step", returnAnim)
	}
	step := returnAnim.Steps[0]
	if step.Kind != AnimationTiming || step.Value != m.Value(MotionOpacity).AnimatedNodeID() ||
		step.To != 0.8 || step.Timing.Duration != exitSpec.Timing.Duration {
		t.Fatalf("return step = %+v, want Timing to 0.8 over %v", step, exitSpec.Timing.Duration)
	}

	// Stale animation finish from the interrupted exit must not remove the node.
	h.tree.Dispatch(driver.Event{Kind: driver.EventAnimation, Count: exitID, Finished: false})
	h.commit()
	if !h.has("toast") {
		t.Fatal("stale exit end event removed the revived toast")
	}

	// A second exit runs cleanly and removes the node when finished.
	open.Set(false)
	b = h.commit()
	var exitID2 uint32
	for _, it := range b.Items {
		for _, op := range it.Animation() {
			if op.Kind == driver.AnimStart {
				exitID2 = op.ID
			}
		}
	}
	if exitID2 == 0 {
		t.Fatal("second exit did not start an animation")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventAnimation, Count: exitID2, Finished: true})
	h.commit()
	if h.has("toast") {
		t.Fatal("toast stayed after second exit finished")
	}
}
