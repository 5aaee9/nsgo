//go:build ios && !tvos && nsgotest

package ios_test

import (
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// UIKit ends an animated scroll or a glide from within the call for the scroll that takes over from it, as when a list scrolls to a row and then finds it taller than its estimate. That is not where the view comes to rest, and the way from there is the app's scroll, not the user's.
func TestScrollToTakesOverFromAScrollUnderWay(t *testing.T) {
	type takeover struct {
		glide, animated bool
	}
	const from, to = 200, 100
	var ref core.Ref
	var mu sync.Mutex
	var tc takeover
	var gliding, took bool
	var way, ends []core.ScrollEvent
	app := nsgotest.Start(t, func(*core.Scope) core.Node {
		return core.Scroll{
			Ref: &ref, TestID: "s", Style: core.Style{Height: core.Pt(400)},
			OnMomentumStart: func(core.ScrollEvent) {
				mu.Lock()
				defer mu.Unlock()
				gliding = true
			},
			OnScroll: func(e core.ScrollEvent) {
				mu.Lock()
				defer mu.Unlock()
				if took {
					way = append(way, e)
				} else if e.Offset.Y > from && gliding == tc.glide {
					took = true
					ref.ScrollTo(core.Point{Y: to}, tc.animated)
				}
			},
			OnScrollEnd: func(e core.ScrollEvent) {
				mu.Lock()
				defer mu.Unlock()
				ends = append(ends, e)
			},
			Children: []core.Node{core.View{Style: core.Style{Height: core.Pt(20000)}}},
		}
	})
	app.WaitFor("id:s", 5*time.Second)
	for name, next := range map[string]takeover{
		"animated from an animation": {animated: true},
		"at once from an animation":  {},
		"animated from a glide":      {glide: true, animated: true},
		"at once from a glide":       {glide: true},
	} {
		t.Run(name, func(t *testing.T) {
			app.Post(func() { ref.ScrollTo(core.Point{}, false) })
			app.Settle()
			mu.Lock()
			tc, gliding, took, way, ends = next, false, false, nil, nil
			mu.Unlock()
			if next.glide {
				app.Fling("id:s", 2*from)
			} else {
				app.Post(func() { ref.ScrollTo(core.Point{Y: 2 * from}, true) })
			}
			app.WaitUntil(10*time.Second, func() bool {
				mu.Lock()
				defer mu.Unlock()
				return len(ends) > 0 && ends[len(ends)-1].Offset.Y == to
			})
			app.Settle()

			mu.Lock()
			defer mu.Unlock()
			if len(way) == 0 {
				t.Fatal("no scroll reported on the way")
			}
			for _, e := range way {
				if !e.Programmatic {
					t.Errorf("the scroll at %v counts as the user's", e.Offset.Y)
				}
			}
			if len(ends) != 1 {
				t.Errorf("came to rest %d times, first at %v, want once at %v", len(ends), ends[0].Offset.Y, to)
			}
		})
	}
}
