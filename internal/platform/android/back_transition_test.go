package android

import (
	"os"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestBackMotion(t *testing.T) {
	testhost.RequireSource(t)
	runJava(t, "BackMotionCheck", `package dev.oneo.nsgo;
class BackMotionCheck {
    public static void main(String[] args) {
        BackProgress b = new BackProgress();
        BackProgress.Sink sink = (kind, edge, phase, p) -> {};
        b.start(0, false, 0, sink);
        if (b.slideFraction() != 0 || b.finishMillis(0) != 200) throw new AssertionError("start");
        b.move(0.5f, 16_000_000, true, sink);
        if (b.slideFraction() != 0.25f) throw new AssertionError("half drag");
        if (b.finishMillis(20_000_000) != 120 || b.finishMillis(120_000_000) <= 120)
            throw new AssertionError("flick must expire on hold");
        b.move(0.4f, 32_000_000, true, sink);
        if (b.slideFraction() >= 0.25f || b.finishMillis(32_000_000) <= 120)
            throw new AssertionError("reversal");
        b.start(1, true, 40_000_000, sink);
        if (b.slideFraction() != 0.4f || b.finishMillis(40_000_000) != 120) throw new AssertionError("full drag");
        float last = BackProgress.snapBack(0);
        if (last != 0) throw new AssertionError("spring start");
        for (int i = 1; i <= 100; i++) {
            float next = BackProgress.snapBack(i / 100f);
            if (!(last <= next && next <= 1)) throw new AssertionError("overshoot");
            last = next;
        }
        if (last != 1) throw new AssertionError("spring end");
        System.out.println("ok");
    }
}`, "BackProgress.java", "Protocol.java")
}

// Exercise the runtime's slide and handoff on the JVM. A cancelled animator
// must not write its old target over a newer style when the preview starts.
func TestBackPreviewTakesSettledStyles(t *testing.T) {
	testhost.RequireSource(t)
	source, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	section := func(start, end string) string {
		t.Helper()
		_, rest, ok := strings.Cut(string(source), start)
		body, _, found := strings.Cut(rest, end)
		if !ok || !found {
			t.Fatalf("missing NsgoView section from %q to %q", start, end)
		}
		return body
	}
	slide := section("private void previewLayers(", "private void configureBackSettle(")
	style := section("void style(Node n,", "runKeyframes(n, keyframes);")
	_, cancel, ok := strings.Cut(style, "if (n.animator != null)")
	if !ok {
		t.Fatal("missing style cancellation")
	}
	runJava(t, "BackTransitionCheck", `package dev.oneo.nsgo;
class BackTransitionCheck {
    static class View {
        ViewGroup parent;
        ViewGroup getParent() { return parent; }
        float x;
        float alpha = 1;
        int visibility;
        int getWidth() { return 400; }
        float getTranslationX() { return x; }
        void setTranslationX(float value) { x = value; }
        float getAlpha() { return alpha; }
        void setAlpha(float value) { alpha = value; }
        int getVisibility() { return visibility; }
        void setVisibility(int value) { visibility = value; }
        void invalidate() {}
    }
    static class ViewGroup extends View {
        final java.util.ArrayList<Node> children = new java.util.ArrayList<>();
        void add(Node n) { children.add(n); }
        int size() { return children.size(); }
        int indexOfChild(View v) { return children.indexOf(v); }
        View getChildAt(int i) { return children.get(i); }
        Node valueAt(int i) { return children.get(i); }
    }
    final ViewGroup nodes = new ViewGroup();
    static class Node extends View {
        final View view = this;
        final Object header = new Object();
        final int id = 1;
        Node background;
        void resetApplied() {}
        float target;
        boolean started = true;
        Node animator = this;
        boolean isStarted() { return started; }
        void cancel() { started = false; }
        void end() { started = false; x = target; }
    }
    final BackProgress backState = new BackProgress();
    Node backScreen, backBelow, backScrim, backMove;
    boolean backLayers;
    float backBase, backBelowBase, backScrimAlpha, backAt;
    void replaceStyle(Node n) { if (n.animator != null)`+cancel+` }
    static final int VISIBLE = 0, GONE = 8, LAYOUT_DIRECTION_RTL = 1;
    int backBelowVisibility, direction, pops;
    int getLayoutDirection() { return direction; }
    void visibilityChanged() {}
    void paint(Node n) { n.x = n.target; }
    void event(int kind, int id, int a, int b, int c, String text) {
        if (kind != Protocol.EVENT_BACK) throw new AssertionError("unexpected event");
        pops++;
    }
    private void previewLayers(`+slide+`
    public static void main(String[] args) {
        BackTransitionCheck view = new BackTransitionCheck();
        view.backState.active = true;
        Node top = new Node(), below = new Node(), scrim = new Node();
        top.x = 50;
        below.target = -100;
        scrim.alpha = 0.8f;
        view.backState.progress = 0.5f;
        view.previewLayers(top, below, scrim);
        if (view.backBase != 0 || view.backBelowBase != -100 || view.backScrimAlpha != 0.8f)
            throw new AssertionError("preview sampled an unfinished transition");
        if (top.x != 100 || below.x != -75 || scrim.alpha != 0.6f)
            throw new AssertionError("page, underlying view and scrim must slide together");
        view.placeBack(0);
        view.backMove = top;
        view.finishBackSlide(false);
        if (top.x != 0 || below.x != -100 || scrim.alpha != 0.8f || view.pops != 0 || view.backMove != null)
            throw new AssertionError("cancel must restore the original layers");
        view.previewLayers(top, below, scrim);
        view.placeBack(1);
        if (top.x != 400 || below.x != 0 || scrim.alpha != 0) throw new AssertionError("slide end");
        view.finishBackSlide(true);
        if (top.visibility != GONE || below.x != 0 || scrim.alpha != 0 || view.pops != 1)
            throw new AssertionError("commit must leave the revealed page in place");

        view = new BackTransitionCheck();
        view.backState.active = true;
        below = new Node();
        top = new Node();
        view.replaceStyle(top);
        top.x = 8;
        view.previewLayers(top, below, null);
        if (top.started || view.backBase != 8 || view.backBelowBase != 0)
            throw new AssertionError("preview replayed a cancelled or finished transition");
        view = new BackTransitionCheck();
        top = new Node();
        below = new Node();
        top.x = 20;
        below.target = -25;
        view.backState.active = true;
        top.parent = view.nodes;
        view.nodes.add(below);
        view.nodes.add(top);
        view.direction = LAYOUT_DIRECTION_RTL;
        below.visibility = GONE;
        view.backState.progress = 1;
        view.previewBack(top);
        if (view.backBase != 0 || view.backBelowBase != -25)
            throw new AssertionError("native preview sampled an unfinished transition");
        if (top.x != -160 || Math.abs(below.x - 35) > 0.001f || below.visibility != VISIBLE)
            throw new AssertionError("RTL stack preview");
        view.placeBack(0);
        view.finishBackSlide(false);
        if (below.x != -25 || below.visibility != GONE) throw new AssertionError("stack cancel");
        System.out.println("ok");
    }
}`, "BackProgress.java", "Protocol.java")
}
