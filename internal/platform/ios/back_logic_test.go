package ios

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestEdgeBackProgress(t *testing.T) {
	if got := edgeBackProgress(100, 400, false); got != 0.25 {
		t.Fatalf("LTR 100/400 = %v, want 0.25", got)
	}
	if got := edgeBackProgress(-100, 400, true); got != 0.25 {
		t.Fatalf("RTL -100/400 = %v, want 0.25", got)
	}
	if got := edgeBackProgress(-40, 400, false); got != 0 {
		t.Fatalf("LTR negative = %v, want 0", got)
	}
	if got := edgeBackProgress(600, 400, false); got != 1 {
		t.Fatalf("LTR overflow = %v, want 1", got)
	}
	if got := edgeBackProgress(math.NaN(), 400, false); got != 0 {
		t.Fatalf("NaN translation = %v, want 0", got)
	}
	if got := edgeBackProgress(100, 0, false); got != 0 {
		t.Fatalf("zero width = %v, want 0", got)
	}
}

func TestShouldCommitEdgeBack(t *testing.T) {
	cases := []struct {
		name string
		prog float32
		vel  float64
		rtl  bool
		want bool
	}{
		{"past threshold slowly", 0.45, 0, false, true},
		{"below threshold slowly", 0.30, 80, false, false},
		{"inward flick commits", 0.12, 420, false, true},
		{"rtl inward flick commits", 0.12, -420, true, true},
		{"reverse flick cancels even past halfway", 0.60, -300, false, false},
		{"rtl reverse flick cancels", 0.60, 300, true, false},
		{"tiny movement flick ignored", 0.01, 500, false, false},
	}
	for _, tc := range cases {
		if got := shouldCommitEdgeBack(tc.prog, tc.vel, tc.rtl); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEdgeBackSettle(t *testing.T) {
	if d := edgeBackSettleDuration(0.5, true, true); d != 0 {
		t.Fatalf("reduced motion duration = %v, want 0", d)
	}
	if d := edgeBackSettleDuration(0.5, true, false); d != 130*time.Millisecond {
		t.Fatalf("pop from 0.5 duration = %v, want 130ms", d)
	}
	if d := edgeBackSettleDuration(0.95, true, false); d != edgeBackMinDuration {
		t.Fatalf("short pop duration = %v, want %v", d, edgeBackMinDuration)
	}
	if p, done := edgeBackSettleAt(0.2, true, 0, 200*time.Millisecond); p != 0.2 || done {
		t.Fatalf("start settle = (%v, %v), want (0.2, false)", p, done)
	}
	if p, done := edgeBackSettleAt(0.2, true, 100*time.Millisecond, 200*time.Millisecond); p <= 0.8 || done {
		t.Fatalf("mid ease-out settle = (%v, %v), want >0.8, false", p, done)
	}
	if p, done := edgeBackSettleAt(0.2, true, 200*time.Millisecond, 200*time.Millisecond); p != 1 || !done {
		t.Fatalf("end pop settle = (%v, %v), want (1, true)", p, done)
	}
	if p, done := edgeBackSettleAt(0.3, false, 200*time.Millisecond, 200*time.Millisecond); p != 0 || !done {
		t.Fatalf("end cancel settle = (%v, %v), want (0, true)", p, done)
	}
}

func TestEdgeBackLayerOffsets(t *testing.T) {
	mx, ux, so := edgeBackLayerOffsets(0, -112, 400, 1, 0.5, false)
	if mx != 200 || ux != -56 || so != 0.5 {
		t.Fatalf("LTR 0.5 = (%v, %v, %v), want (200, -56, 0.5)", mx, ux, so)
	}
	mx, ux, so = edgeBackLayerOffsets(0, 112, 400, 0.8, 0.25, true)
	if mx != -100 || ux != 84 || math.Abs(float64(so-0.6)) > 1e-5 {
		t.Fatalf("RTL 0.25 = (%v, %v, %v), want (-100, 84, 0.6)", mx, ux, so)
	}
}
