//go:build ios && nsgotest

package ios

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNativeEditMenuDispatchesCustomAction(t *testing.T) {
	if onTV() {
		t.Skip("touch edit menu")
	}
	const wait = 10 * time.Second
	var field core.Ref
	chosen := make(chan string, 1)
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.Edges{Top: 300}}, Children: []core.Node{
			core.Input{Ref: &field, TestID: "field", DefaultValue: "text", Style: core.Style{Height: core.Pt(44)},
				OnEditMenuAction: func(name string) { chosen <- name }},
		}}
	})
	app.Press("id:field")
	id := app.Find("id:field").ID
	// choose sends the command of the menu's second custom action down the responder chain, as UIKit does.
	choose := func() (sent bool) {
		onMainSync(func() {
			uiApp := objc.ID(apple.Class("UIApplication")).Send(sel("sharedApplication"))
			sent = objc.Send[bool](uiApp, sel("sendAction:to:from:forEvent:"), editMenuItem(1), objc.ID(0), objc.ID(0), objc.ID(0))
		})
		return sent
	}
	// With standard actions before the custom ones, and alone.
	for _, standard := range []core.EditAction{core.EditSelectAll, 0} {
		app.Post(func() {
			at, _ := field.Bounds()
			field.OpenEditMenuWith(at, standard, []core.SelectionAction{{Name: "bold", Label: "Bold"}, {Name: "format", Label: "Format"}})
		})
		app.WaitUntil(wait, func() bool {
			labels := NativeEditMenuLabelsForTest()
			return slices.Contains(labels, "Format") && slices.Contains(labels, "Select All") == (standard != 0)
		})
		if !choose() {
			t.Fatal("no responder took the Format command")
		}
		select {
		case got := <-chosen:
			if got != "format" {
				t.Fatalf("OnEditMenuAction got %q, want format", got)
			}
		case <-time.After(wait):
			t.Fatal("the Format command did not reach OnEditMenuAction")
		}
		var open bool
		onMainSync(func() { open = runner.views[id].input.editMenuOpen() })
		if open || choose() {
			t.Fatalf("after its choice the menu is open: %t, or still offers Format", open)
		}
	}
}

// As when the keyboard brings up the composer in which a long press selects a word.
func TestNativeEditMenuOpensWhereAMovingInputComesToRest(t *testing.T) {
	if onTV() {
		t.Skip("touch edit menu")
	}
	const wait = 10 * time.Second
	var scope *core.Scope
	var page, field core.Ref
	var raised *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope, raised = cx, core.NewSignal(cx, false)
		return core.View{Ref: &page, StyleFunc: func() core.Style {
			top := core.Points(400)
			if raised.Get() {
				top = 200
			}
			return core.Style{FlexGrow: 1, Padding: core.Edges{Top: top}}
		}, Children: []core.Node{core.Input{Ref: &field, TestID: "field", DefaultValue: "text", Style: core.Style{Height: core.Pt(44)}}}}
	})
	app.Press("id:field")
	id := app.Find("id:field").ID
	// Without a step of the test, which would wait for the input to rest.
	scope.Post(func() {
		page.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{Duration: 5 * time.Second}})
		raised.Set(true)
		field.Measure(func(_, at core.Bounds, _ bool) { field.OpenEditMenu(at, core.EditSelectAll) })
	})
	var open, moving bool
	var rect apple.CGRect
	for end := time.Now().Add(wait); !open && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		onMainSync(func() {
			v := runner.views[id]
			m := runner.motions[v]
			open, moving, rect = v.input.editMenuOpen(), m != nil && m.Frame != nil, v.input.editMenuRect
		})
	}
	if !open || !moving {
		t.Fatalf("the menu is open: %t, as the input moves: %t", open, moving)
	}
	if math.Abs(rect.Origin.X) > 1 || math.Abs(rect.Origin.Y) > 1 {
		t.Fatalf("the menu opened on the bounds of an input still moving will stand %v, %v away from it", rect.Origin.X, rect.Origin.Y)
	}
}
