package core

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// LayoutBuilder builds its content in the same commit that lays it out.
// Build runs once, after the first visible layout. Read the box in a binding
// such as Show.When or View.StyleFunc to follow later size changes.
// Size the builder from outside: if its content resizes it, each dimension
// stops at the last value before a size repeats in the same commit.
type LayoutBuilder struct {
	Class     string
	Style     Style
	StyleFunc func() Style
	Build     func(cx *Scope, box LayoutBox) Node
	Ref       *Ref
	TestID    string
}

// LayoutBox is a LayoutBuilder's content box, inside its padding and border.
type LayoutBox struct{ width, height *Signal[Points] }

// Width reads the content width independently of the height.
func (b LayoutBox) Width() Points { return b.width.Get() }

// Height reads the content height independently of the width.
func (b LayoutBox) Height() Points { return b.height.Get() }

// Render implements Node.
func (b LayoutBuilder) Render(*Scope) Node { return b }

func (b LayoutBuilder) mountIn(t *Tree, cx *Scope, parent *node) {
	t.mountLayoutBuilder(cx, parent, b)
}

type layoutBuilderNode struct {
	build         func(*Scope, LayoutBox) Node // nil once built
	owner         *Scope
	region        *node
	box           LayoutBox
	width, height classContainer
}

func (t *Tree) mountLayoutBuilder(cx *Scope, parent *node, b LayoutBuilder) {
	n := t.newNode(driver.KindView, parent, cx)
	t.setClasses(n, b.Class)
	t.bindStyle(cx, n, b.Style, b.StyleFunc)
	n.setProps(driver.ViewProps{TestID: b.TestID})
	t.setRef(n, b.Ref)
	if b.Build == nil {
		return
	}
	owner := cx.current()
	n.ownExtra().builder = &layoutBuilderNode{
		build:  b.Build,
		owner:  owner,
		region: t.newRegion(n, cx),
		box:    LayoutBox{NewSignal[Points](owner, 0), NewSignal[Points](owner, 0)},
	}
	t.layoutBuilders = append(t.layoutBuilders, n)
}

func (t *Tree) beginLayoutBuilders() {
	t.layoutBuilders = slices.DeleteFunc(t.layoutBuilders, func(n *node) bool { return n.deleted })
	for _, n := range t.layoutBuilders {
		n.builder.width.begin()
		n.builder.height.begin()
	}
}

// syncLayoutBuilders visits parents before their children. Builders appended
// or marked dirty by an earlier build wait for the next layout.
func (t *Tree) syncLayoutBuilders() bool {
	changed := false
	for _, n := range t.layoutBuilders {
		if n.deleted || n.hidden || n.layoutDirty || n.owner.Disposed() {
			continue
		}
		b, size := n.builder, n.layoutContentBox().Size
		if math.IsNaN(float64(size.Width)) || math.IsNaN(float64(size.Height)) {
			continue
		}
		w, h := b.width.settle(size.Width), b.height.settle(size.Height)
		if !w && !h {
			continue
		}
		changed = true
		t.within(b.owner, func() {
			b.box.width.Set(b.width.width)
			b.box.height.Set(b.height.width)
			if build := b.build; build != nil {
				b.build = nil
				t.branch(b.owner, b.region, func(cx *Scope) Node { return build(cx, b.box) })
			}
		})
	}
	return changed
}
