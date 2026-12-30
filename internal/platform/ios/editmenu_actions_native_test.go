//go:build ios && nsgotest

package ios

import (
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
