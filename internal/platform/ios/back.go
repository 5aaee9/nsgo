//go:build ios

package ios

import (
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// Screen-edge interactive back for custom app layers and OnBackPressWith
// handlers: a UIScreenEdgePanGestureRecognizer on the root surface dispatches
// EventBackStarted, drives any ItemBackPreview layer pair natively on the
// CADisplayLink clock (or forwards EventBackProgress when a Go handler owns
// progress), and settles smoothly on release.

const (
	uiRectEdgeLeft  uint = 1 << 1
	uiRectEdgeRight uint = 1 << 3
)

var (
	selEdgeBackAction    = sel("nsgoEdgeBack:")
	selEdgeBackSetEdges  = sel("setEdges:")
	selSetLayerOpacity   = sel("setOpacity:")
	classEdgeBackDeleg   objc.Class
	edgeBackDeleg        objc.ID
	edgeBackSurfaces     = map[objc.ID]*surface{}
)

type edgeBackState struct {
	active           bool
	settling         bool
	settlePop        bool
	rtl              bool
	edge             int
	progress         float32
	settleFrom       float32
	settleStart      time.Duration
	settleDur        time.Duration
	width            driver.Points
	moving           *view
	uncovered        *view
	scrim            *view
	baseMovingX      driver.Points
	baseUncoveredX   driver.Points
	baseScrimOpacity float32
}

func registerBack() {
	classEdgeBackDeleg = register("NsgoEdgeBackDelegate", apple.Class("NSObject"),
		[]*objc.Protocol{objc.GetProtocol("UIGestureRecognizerDelegate")}, []objc.MethodDef{
			{Cmd: sel("gestureRecognizerShouldBegin:"), Fn: func(_ objc.ID, _ objc.SEL, r objc.ID) bool {
				s := edgeBackSurfaces[r]
				return s != nil && s.canEdgeBack()
			}},
		})
	edgeBackDeleg = objc.ID(classEdgeBackDeleg).Send(selNew)
}

func surfaceEdgeBack(self objc.ID, _ objc.SEL, r objc.ID) {
	if v := views[self]; v != nil {
		v.surface.handleEdgeBack(r)
	}
}

func (s *surface) watchBack() {
	if onTV() {
		return
	}
	cls := apple.Class("UIScreenEdgePanGestureRecognizer")
	if cls == 0 {
		return
	}
	r := objc.ID(cls).Send(selAlloc).Send(sel("initWithTarget:action:"), s.native, selEdgeBackAction)
	r.Send(selSetDeleg, edgeBackDeleg)
	s.edgeBack = r
	edgeBackSurfaces[r] = s
	s.updateBackEdge()
	s.native.Send(sel("addGestureRecognizer:"), r)
	r.Send(selRelease)

	native := s.native
	s.stops = append(s.stops, func() {
		if s.edgeBack != 0 {
			native.Send(sel("removeGestureRecognizer:"), s.edgeBack)
			delete(edgeBackSurfaces, s.edgeBack)
			s.edgeBack = 0
		}
		s.back = edgeBackState{}
	})
}

func (s *surface) updateBackEdge() {
	if s.edgeBack == 0 {
		return
	}
	edge := uiRectEdgeLeft
	if s.rtl {
		edge = uiRectEdgeRight
	}
	s.edgeBack.Send(selEdgeBackSetEdges, edge)
}

func (s *surface) canEdgeBack() bool {
	if s.closed || s.engine == nil || s.back.active || s.back.settling {
		return false
	}
	if len(s.sheetOrder) > 0 || s.fingers.blockView != nil {
		return false
	}
	for _, st := range s.navs {
		if st != nil && st.canSwipe() {
			return false
		}
	}
	return true
}

func (s *surface) handleEdgeBack(r objc.ID) {
	if s.closed || s.engine == nil {
		return
	}
	state := objc.Send[int](r, selState)
	bounds := objc.Send[apple.CGRect](s.native, selBounds)
	tr := objc.Send[apple.CGPoint](r, selTranslation, s.native)
	rtl := s.rtl
	if s.back.active {
		rtl = s.back.rtl
	}
	progress := edgeBackProgress(tr.X, bounds.Size.Width, rtl)
	switch state {
	case stateBegan:
		edge := driver.BackEdgeLeft
		if rtl {
			edge = driver.BackEdgeRight
		}
		s.back = edgeBackState{
			active:   true,
			rtl:      rtl,
			edge:     edge,
			progress: progress,
			width:    driver.Points(bounds.Size.Width),
		}
		s.engine.Dispatch(driver.Event{
			Kind:  driver.EventBackStarted,
			Index: edge,
			Phase: driver.GestureBegan,
			Value: progress,
		})
	case stateChanged:
		if !s.back.active {
			return
		}
		s.back.progress = progress
		if bounds.Size.Width > 0 {
			s.back.width = driver.Points(bounds.Size.Width)
		}
		if s.back.moving != nil && s.back.uncovered != nil {
			s.placeBackPreview(progress)
		} else {
			s.engine.Dispatch(driver.Event{
				Kind:  driver.EventBackProgress,
				Index: s.back.edge,
				Phase: driver.GestureChanged,
				Value: progress,
			})
		}
	case stateEnded, stateCancelled, stateFailed:
		if !s.back.active {
			return
		}
		vel := objc.Send[apple.CGPoint](r, selVelocity, s.native)
		commit := state == stateEnded && shouldCommitEdgeBack(progress, vel.X, s.back.rtl)
		s.back.active = false
		s.back.progress = progress
		if bounds.Size.Width > 0 {
			s.back.width = driver.Points(bounds.Size.Width)
		}
		if s.back.moving != nil && s.back.uncovered != nil {
			s.startBackSettle(commit)
			return
		}
		edge := s.back.edge
		s.back = edgeBackState{}
		if commit {
			s.engine.Dispatch(driver.Event{
				Kind:  driver.EventBack,
				Index: edge,
				Phase: driver.GestureEnded,
				Value: 1,
			})
		} else {
			s.engine.Dispatch(driver.Event{
				Kind:  driver.EventBackCancelled,
				Index: edge,
				Phase: driver.GestureCancelled,
			})
		}
	}
}

func (s *surface) backViewByID(id driver.NodeID) *view {
	if id == 0 || int(id) >= len(s.views) {
		return nil
	}
	return s.views[id]
}

func (v *view) ensureLayer() objc.ID {
	if v.layer == 0 {
		v.layer = objc.ID(apple.Msg(v.native, selLayer))
	}
	return v.layer
}

func (s *surface) settleViewStyleForBack(v *view) {
	if v == nil {
		return
	}
	if v.transformTr != nil {
		v.transformTr = nil
		if v.effectTr == nil {
			delete(s.transitions, v)
		}
	}
	apple.ClearBoundAnimations(v.ensureLayer(), driver.AnimatedTransformMask|(1<<driver.PropOpacity))
}

func (s *surface) applyBackPreview(it driver.MountItem) {
	if !s.back.active || s.back.moving != nil || it.ID == 0 || it.Uncovered == 0 {
		return
	}
	moving := s.backViewByID(it.ID)
	uncovered := s.backViewByID(it.Uncovered)
	if moving == nil || uncovered == nil {
		return
	}
	scrim := s.backViewByID(it.Scrim)
	s.settleViewStyleForBack(moving)
	s.settleViewStyleForBack(uncovered)
	s.settleViewStyleForBack(scrim)

	s.back.moving = moving
	s.back.uncovered = uncovered
	s.back.scrim = scrim
	s.back.baseMovingX = moving.viewStyle().Transform.TranslateX
	s.back.baseUncoveredX = uncovered.viewStyle().Transform.TranslateX
	if scrim != nil {
		s.back.baseScrimOpacity = scrim.viewStyle().Opacity
	}
	s.placeBackPreview(s.back.progress)
}

func (s *surface) placeBackPreview(progress float32) {
	b := &s.back
	if b.moving == nil || b.uncovered == nil {
		return
	}
	w := b.width
	if w <= 0 {
		w = driver.Points(objc.Send[apple.CGRect](s.native, selBounds).Size.Width)
		if w <= 0 {
			return
		}
		b.width = w
	}
	mx, ux, so := edgeBackLayerOffsets(b.baseMovingX, b.baseUncoveredX, w, b.baseScrimOpacity, progress, b.rtl)
	apple.WithoutAnimation(func() {
		mtr := b.moving.viewStyle().Transform
		mtr.TranslateX = mx
		apple.SetTransformGeometry(b.moving.ensureLayer(), mtr, &b.moving.layerGeom)

		utr := b.uncovered.viewStyle().Transform
		utr.TranslateX = ux
		apple.SetTransformGeometry(b.uncovered.ensureLayer(), utr, &b.uncovered.layerGeom)

		if b.scrim != nil {
			apple.MsgSetFloat32(b.scrim.ensureLayer(), selSetLayerOpacity, so)
		}
	})
}

func (s *surface) startBackSettle(pop bool) {
	dur := edgeBackSettleDuration(s.back.progress, pop, s.motionReduced())
	if dur <= 0 {
		if pop {
			s.placeBackPreview(1)
		} else {
			s.placeBackPreview(0)
		}
		s.finishBackSettle(pop)
		return
	}
	s.back.settling = true
	s.back.settlePop = pop
	s.back.settleFrom = s.back.progress
	s.back.settleStart = s.clock()
	s.back.settleDur = dur
	s.startTicking()
}

func (s *surface) stepBackSettle(now time.Duration) {
	if !s.back.settling {
		return
	}
	p, done := edgeBackSettleAt(s.back.settleFrom, s.back.settlePop, now-s.back.settleStart, s.back.settleDur)
	s.back.progress = p
	s.placeBackPreview(p)
	if done {
		s.finishBackSettle(s.back.settlePop)
	}
}

func (s *surface) finishBackSettle(pop bool) {
	moving := s.back.moving
	uncovered := s.back.uncovered
	scrim := s.back.scrim
	edge := s.back.edge
	s.back = edgeBackState{}

	if pop {
		// Leave the layers at t=1 until the engine's Previewed batch applies
		// their final styles, clearing drawn so RestyleLayer applies whole.
		if moving != nil {
			moving.drawn = nil
		}
		if uncovered != nil {
			uncovered.drawn = nil
		}
		if scrim != nil {
			scrim.drawn = nil
		}
		if moving != nil && s.engine != nil && !s.closed {
			s.engine.Dispatch(driver.Event{Kind: driver.EventBack, ID: moving.id})
		}
		return
	}

	apple.WithoutAnimation(func() {
		if moving != nil {
			moving.drawn = nil
			moving.restyle()
		}
		if uncovered != nil {
			uncovered.drawn = nil
			uncovered.restyle()
		}
		if scrim != nil {
			scrim.drawn = nil
			scrim.restyle()
		}
	})
	if s.engine != nil && !s.closed {
		s.engine.Dispatch(driver.Event{
			Kind:  driver.EventBackCancelled,
			Index: edge,
			Phase: driver.GestureCancelled,
		})
	}
}

func (s *surface) dropBackView(v *view) {
	b := &s.back
	if v == nil || (v != b.moving && v != b.uncovered && v != b.scrim) {
		return
	}
	if v == b.scrim {
		b.scrim = nil
		return
	}
	moving, uncovered, scrim := b.moving, b.uncovered, b.scrim
	wasActive, edge := b.active, b.edge
	s.back = edgeBackState{}
	apple.WithoutAnimation(func() {
		for _, keep := range []*view{moving, uncovered, scrim} {
			if keep != nil && keep != v {
				keep.drawn = nil
				keep.restyle()
			}
		}
	})
	if wasActive && s.engine != nil && !s.closed {
		s.engine.Dispatch(driver.Event{
			Kind:  driver.EventBackCancelled,
			Index: edge,
			Phase: driver.GestureCancelled,
		})
	}
}
