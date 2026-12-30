package android

import (
	"os"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// A popover or menu is an overlay that draws its own background, so a back
// gesture moves the overlay itself, and its exit starts from the pose the
// gesture left. A sheet still moves only the panel over its backdrop.
func TestModalBackMovesPanelWithItsBackground(t *testing.T) {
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
		return start + body
	}
	if !strings.Contains(section("private void paint(Node n) {", "l.apply(n.view"), "followModalBack(n, l);") {
		t.Error("paint does not draw the look under the gesture")
	}
	if !strings.Contains(section("void style(Node n,", "animator.start();"), "Look from = transitionStart(n);") {
		t.Error("a transition does not start from the pose the gesture left")
	}
	preview := section("private void previewModal(Node m)", "private boolean modalBackTakenOver()")
	reset := section("private void resetModalBack()", "private void cancelModalBack()")
	runJava(t, "ModalBackCheck", `package dev.oneo.nsgo;
import java.util.*;
class ModalBackCheck {
    static class View {
        ViewGroup parent;
        int left, top, right, bottom;
        float y, scaleX = 1, scaleY = 1, alpha = 1;
        View at(int l, int t, int r, int b) { left = l; top = t; right = r; bottom = b; return this; }
        ViewGroup getParent() { return parent; }
        int getLeft() { return left; }
        int getTop() { return top; }
        int getRight() { return right; }
        int getBottom() { return bottom; }
        int getWidth() { return right - left; }
        int getHeight() { return bottom - top; }
        void setPivotX(float v) {}
        void setPivotY(float v) {}
        float getTranslationY() { return y; }
        void setTranslationY(float v) { y = v; }
        float getScaleX() { return scaleX; }
        void setScaleX(float v) { scaleX = v; }
        float getScaleY() { return scaleY; }
        void setScaleY(float v) { scaleY = v; }
        float getAlpha() { return alpha; }
        void setAlpha(float v) { alpha = v; }
    }
    static class ViewGroup extends View {
        final List<View> kids = new ArrayList<>();
        ViewGroup add(View v) { v.parent = this; kids.add(v); return this; }
        int getChildCount() { return kids.size(); }
        View getChildAt(int i) { return kids.get(i); }
    }
    static class Look {
        float scaleX = 1, scaleY = 1, opacity = 1;
        Look copy() { Look l = new Look(); l.scaleX = scaleX; l.scaleY = scaleY; l.opacity = opacity; return l; }
    }
    static class Box { void resetApplied() {} }
    static class Node {
        final ViewGroup view, children;
        Box background;
        Look shown = new Look();
        int modal = -1;
        Node(ViewGroup v) { view = children = v; }
    }
    static class ValueAnimator {
        static boolean areAnimatorsEnabled() { return true; }
        void cancel() {}
    }
    final BackProgress backState = new BackProgress();
    final ModalBackPreview backModalPreview = new ModalBackPreview();
    final Map<View, Node> byView = new HashMap<>();
    final float density = 1;
    Node backScreen, backMove, backModal;
    boolean backModalFade, backModalRoot;
    List<View> backModalPanels = Collections.emptyList();
    float[] backModalBaseY, backModalBaseScaleX, backModalBaseScaleY, backModalBaseAlpha, backModalWritten;
    ValueAnimator backModalSettle;
    void restoreLook(Node n) {}
    void paint(Node n) {
        Look l = n.shown.copy();
        followModalBack(n, l);
        n.view.scaleX = l.scaleX;
        n.view.scaleY = l.scaleY;
        n.view.alpha = l.opacity;
    }
    `+preview+`
    `+reset+`
    static void near(float got, float want, String what) {
        if (Math.abs(got - want) > 0.001f) throw new AssertionError(what + ": " + got + ", want " + want);
    }
    static void still(View v, String what) {
        near(v.y, 0, what + " y");
        near(v.scaleX, 1, what + " scale");
        near(v.alpha, 1, what + " alpha");
    }
    static ViewGroup group(int l, int t, int r, int b) { return (ViewGroup) new ViewGroup().at(l, t, r, b); }
    public static void main(String[] args) {
        ViewGroup host = group(0, 0, 400, 800);
        View title = new View().at(6, 6, 214, 30), row = new View().at(6, 32, 214, 64);
        ViewGroup card = group(100, 300, 320, 370).add(title).add(row);
        host.add(card);
        ModalBackCheck v = new ModalBackCheck();
        Node menu = new Node(card);
        v.backState.active = true;
        v.backState.progress = 1;
        v.previewModal(menu);
        near(card.scaleX, 0.95f, "card scale");
        near(card.scaleY, 0.95f, "card scale");
        near(card.alpha, 0.9f, "card alpha");
        near(card.y, 0, "card stays at its anchor");
        still(title, "title in its card");
        still(row, "row in its card");
        if (v.transitionStart(menu) != menu.shown || v.backModal != menu)
            throw new AssertionError("a style during the gesture ended it");
        near(menu.shown.scaleX, 1, "a style during the gesture took its pose");
        v.resetModalBack();
        still(card, "card after a cancel");
        v.previewModal(menu);
        v.backState.active = false;
        Look from = v.transitionStart(menu);
        near(from.scaleX, 0.95f, "exit starts at the gesture scale");
        near(from.opacity, 0.9f, "exit starts at the gesture alpha");
        near(card.scaleX, 0.95f, "no jump at the handoff");
        if (v.backModal != null || v.backModalRoot) throw new AssertionError("the gesture still holds the card");
        View backdrop = new View().at(0, 0, 400, 800), panel = new View().at(0, 500, 400, 800);
        ViewGroup layer = group(0, 0, 400, 800).add(backdrop).add(panel);
        host.add(layer);
        v.backState.active = true;
        v.previewModal(new Node(layer));
        still(layer, "sheet layer");
        still(backdrop, "sheet backdrop");
        near(panel.y, ModalBackPreview.TRAVEL_DP, "sheet panel follows");
        v.resetModalBack();
        still(panel, "sheet panel after a cancel");
        System.out.println("ok");
    }
}`, "BackProgress.java", "ModalBackPreview.java", "Protocol.java")
}
