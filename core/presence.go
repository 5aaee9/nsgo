package core

import "slices"

// Presence is Show whose branches leave with their exits, as gpui-base's
// Presence and Motion's AnimatePresence: when When changes, the branch it
// held stays in the region, before the one built for the new value, until
// every exit its parts registered with Scope.OnExit has called done. A
// branch whose parts registered none goes at once, as Show's does.
//
// By default, a leaving branch never comes back: if When changes back
// before it is gone, a new branch is built beside it. With Reversible,
// a branch still leaving comes back in place instead. With Wait, the
// new branch is built only once the branches leaving are gone, as
// AnimatePresence's wait mode, so in-flow content never shows twice.
type Presence struct {
	When func() bool
	Then func(cx *Scope) Node
	Else func(cx *Scope) Node
	Wait bool
	// Reversible brings a branch still leaving back in place when its value
	// returns, instead of building another beside it.
	Reversible bool
}

// Render implements Node.
func (p Presence) Render(*Scope) Node { return p }

// PresenceOf is Presence keyed by a comparable value: a change of Key's value sends the branch Content built for the old value away through its exits and builds one for the new value. With Wait, the new branch waits until every leaving branch is gone. MaxLeaving bounds the branches leaving at once, the oldest going at once past it; 0 sets no bound.
type PresenceOf[K comparable] struct {
	Key        func() K
	Content    func(cx *Scope, key K) Node
	Wait       bool
	MaxLeaving int
	// Reversible brings a branch still leaving back in place when its value
	// returns, instead of building another beside it.
	Reversible bool
}

// Render implements Node.
func (p PresenceOf[K]) Render(*Scope) Node { return p }

// presenceKey gives the parts of a Presence's branch the branch.
var presenceKey = NewKey[*presenceBranch]("core.presence", nil)

// presenceBranch is one branch of a Presence: what it built and the
// exits its parts registered.
type presenceBranch struct {
	scope   *Scope
	node    *node
	present *Signal[bool]
	value   any
	seq     int
	run     uint64
	exits   []func(done func())
	returns []func()
	left    int  // exits still playing
	gone    bool // disposed
}

// OnExit has exit play when the Presence branch cx is in leaves: exit
// starts what the part does to leave, such as a Motion's exit, and calls
// done once it ends, which it may do at once. The branch goes once every
// exit registered in it has called done. Outside a Presence, exit never
// runs and the part goes with its branch at once.
func (cx *Scope) OnExit(exit func(done func())) {
	if b := presenceKey.Use(cx); b != nil && !b.gone {
		b.exits = append(b.exits, exit)
	}
}

// OnReturn runs fn when a Reversible Presence brings the branch cx is in back.
func (cx *Scope) OnReturn(fn func()) {
	if fn == nil {
		return
	}
	if b := presenceKey.Use(cx); b != nil && !b.gone {
		b.returns = append(b.returns, fn)
	}
}

// Present reports whether the Presence branch cx is in is shown, false
// once it started leaving: a part reads it to stop taking presses as it
// goes. Outside a Presence it is true.
func (cx *Scope) Present() bool {
	if b := presenceKey.Use(cx); b != nil {
		return b.present.Get()
	}
	return true
}

// mount implements regionMounter: one render effect builds a branch for
// When's value and sends the one it replaces away through its exits.
// Branches belong to owner, not to the effect, so they outlive its runs.
func (p Presence) mount(t *Tree, region *node, owner *Scope) {
	mountPresence(t, region, owner, func() any { return p.When() }, func(value any) func(*Scope) Node {
		if value.(bool) {
			return p.Then
		}
		return p.Else
	}, p.Wait, 0, p.Reversible)
}

// mount implements regionMounter as Presence's does, with a branch for each value of Key.
func (p PresenceOf[K]) mount(t *Tree, region *node, owner *Scope) {
	mountPresence(t, region, owner, func() any { return p.Key() }, func(value any) func(*Scope) Node {
		if p.Content == nil {
			return nil
		}
		return func(cx *Scope) Node { return p.Content(cx, value.(K)) }
	}, p.Wait, p.MaxLeaving, p.Reversible)
}

// mountPresence is the branches of a Presence or PresenceOf: content gives the function that builds the branch of a value of key, nil for none; past maxLeaving branches leaving, the oldest goes at once (0: no bound).
func mountPresence(t *Tree, region *node, owner *Scope, key func() any, content func(value any) func(*Scope) Node, wait bool, maxLeaving int, reversible bool) {
	when := NewMemoFunc[any](owner, key, func(a, b any) bool { return a == b })
	var cur *presenceBranch
	var leaving []*presenceBranch
	waiting := false // Wait holds the next branch until those leaving go
	seq := 0
	order := func() {
		if reversible {
			branches := make([]*presenceBranch, 0, len(leaving)+1)
			branches = append(branches, leaving...)
			if cur != nil {
				branches = append(branches, cur)
			}
			slices.SortFunc(branches, func(a, b *presenceBranch) int { return a.seq - b.seq })
			nodes := make([]*node, len(branches))
			for i, b := range branches {
				nodes[i] = b.node
			}
			t.setChildren(region, nodes)
			return
		}
		nodes := make([]*node, 0, len(leaving)+1)
		for _, b := range leaving {
			nodes = append(nodes, b.node)
		}
		if cur != nil {
			nodes = append(nodes, cur.node)
		}
		t.setChildren(region, nodes)
	}
	build := func(value any) {
		cur = nil
		fn := content(value)
		if fn == nil {
			return
		}
		seq++
		b := &presenceBranch{scope: &Scope{}, value: value, seq: seq}
		owner.adopt(b.scope)
		b.present = NewSignal(b.scope, true)
		b.node = t.newRegion(region, b.scope)
		t.within(b.scope, func() {
			presenceKey.Provide(b.scope, b)
			t.mount(b.scope, b.node, fn(b.scope))
		})
		cur = b
	}
	revive := func(value any) bool {
		if !reversible {
			return false
		}
		for i := len(leaving) - 1; i >= 0; i-- {
			b := leaving[i]
			if b.value != value {
				continue
			}
			leaving = slices.Delete(leaving, i, i+1)
			// Invalidate the leaving round's done callbacks before starting return callbacks.
			b.run++
			b.left = 0
			cur, waiting = b, false
			b.present.Set(true)
			for _, fn := range slices.Clone(b.returns) {
				t.within(b.scope, fn)
			}
			return true
		}
		return false
	}
	var remove func(b *presenceBranch)
	remove = func(b *presenceBranch) {
		if b.gone {
			return
		}
		b.gone = true
		for i, l := range leaving {
			if l == b {
				leaving = append(leaving[:i], leaving[i+1:]...)
				break
			}
		}
		b.scope.Dispose()
		t.discard(b.node)
		if waiting && len(leaving) == 0 {
			waiting = false
			build(when.GetUntracked())
		}
		order()
	}
	leave := func(b *presenceBranch) {
		if len(b.exits) == 0 {
			b.gone = true
			b.scope.Dispose()
			t.discard(b.node)
			return
		}
		for maxLeaving > 0 && len(leaving) >= maxLeaving {
			remove(leaving[0])
		}
		leaving = append(leaving, b)
		b.present.Set(false)
		b.run++
		run := b.run
		var exits []func(done func())
		if reversible {
			exits = slices.Clone(b.exits)
		} else {
			exits = b.exits
			b.exits = nil
		}
		b.left = len(exits)
		for _, exit := range exits {
			called := false
			t.within(b.scope, func() {
				exit(func() {
					if called || b.gone || b.run != run {
						return
					}
					called = true
					if b.left--; b.left == 0 {
						remove(b)
					}
				})
			})
		}
	}
	first := true
	owner.renderEffect(func() {
		value := when.Get()
		owner.Untrack(func() {
			if first {
				first = false
				build(value)
				order()
				return
			}
			prev := cur
			cur = nil
			// Revive before leaving prev so MaxLeaving cannot evict the returning branch.
			back := revive(value)
			if prev != nil {
				leave(prev)
			}
			switch {
			case back:
			case wait && len(leaving) > 0:
				waiting = true
			case !waiting:
				build(value)
			}
			order()
		})
	})
}
