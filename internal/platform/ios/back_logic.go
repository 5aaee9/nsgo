package ios

import (
	"math"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	edgeBackCommitProgress float32 = 0.45
	edgeBackFlickMinProg   float32 = 0.04
	edgeBackFlickVelocity  float64 = 350
	edgeBackCancelVelocity float64 = -250
	edgeBackPopDuration            = 260 * time.Millisecond
	edgeBackCancelDuration         = 220 * time.Millisecond
	edgeBackMinDuration            = 80 * time.Millisecond
)

// edgeBackProgress maps a screen-edge pan translation into normalized [0, 1]
// progress in the inward swipe direction (rightward in LTR, leftward in RTL).
func edgeBackProgress(translationX, width float64, rtl bool) float32 {
	if width <= 0 || math.IsNaN(translationX) || math.IsNaN(width) {
		return 0
	}
	dx := translationX
	if rtl {
		dx = -dx
	}
	if dx <= 0 {
		return 0
	}
	if dx >= width {
		return 1
	}
	return float32(dx / width)
}

// shouldCommitEdgeBack decides whether releasing an edge-swipe back gesture at
// progress with horizontal velocityX (pt/s) should pop rather than cancel.
func shouldCommitEdgeBack(progress float32, velocityX float64, rtl bool) bool {
	vx := velocityX
	if rtl {
		vx = -vx
	}
	if math.IsNaN(vx) {
		vx = 0
	}
	if vx <= edgeBackCancelVelocity {
		return false
	}
	return progress >= edgeBackCommitProgress || (vx >= edgeBackFlickVelocity && progress >= edgeBackFlickMinProg)
}

// edgeBackSettleDuration chooses the settle duration from the release progress.
func edgeBackSettleDuration(from float32, pop, reducedMotion bool) time.Duration {
	if reducedMotion {
		return 0
	}
	dist := float64(from)
	base := edgeBackCancelDuration
	if pop {
		dist = 1 - float64(from)
		base = edgeBackPopDuration
	}
	if dist <= 0 {
		return 0
	}
	if dist > 1 {
		dist = 1
	}
	d := time.Duration(float64(base) * max(dist, 0.25))
	if d < edgeBackMinDuration {
		return edgeBackMinDuration
	}
	if d > base {
		return base
	}
	return d
}

// edgeBackSettleAt evaluates the ease-out cubic settle curve at elapsed time.
func edgeBackSettleAt(from float32, pop bool, elapsed, duration time.Duration) (float32, bool) {
	target := float32(0)
	if pop {
		target = 1
	}
	if duration <= 0 || elapsed >= duration {
		return target, true
	}
	if elapsed <= 0 {
		return from, false
	}
	u := float64(elapsed) / float64(duration)
	inv := 1 - u
	eased := 1 - inv*inv*inv
	return float32(float64(from) + (float64(target)-float64(from))*eased), false
}

// edgeBackLayerOffsets computes native iOS interactive pop positions for a
// custom back preview layer pair and optional dimming scrim at progress in [0, 1].
func edgeBackLayerOffsets(
	baseMovingX, baseUncoveredX, width driver.Points,
	baseScrimOpacity, progress float32,
	rtl bool,
) (movingX, uncoveredX driver.Points, scrimOpacity float32) {
	p := progress
	if p < 0 {
		p = 0
	} else if p > 1 {
		p = 1
	}
	dir := driver.Points(1)
	if rtl {
		dir = -1
	}
	movingX = baseMovingX + dir*width*driver.Points(p)
	uncoveredX = baseUncoveredX * driver.Points(1-p)
	scrimOpacity = baseScrimOpacity * (1 - p)
	return movingX, uncoveredX, scrimOpacity
}
