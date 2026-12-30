package dev.oneo.nsgo;

/**
 * Pure state and wire-parameter logic for Android 14+ predictive back
 * gestures, shared by NsgoView and host JVM tests.
 */
final class BackProgress {
    interface Sink {
        void emit(int kind, int edge, int phase, float progress);
    }

    boolean active;
    boolean fromRight;
    float progress;
    private float startY, deltaY, velocity;
    private long sampledAt;
    private static final long VELOCITY_WINDOW_NS = 80_000_000L;

    // Ease only native movement. Custom handlers receive the platform progress unchanged.
    float drag() {
        return progress + 0.5f * progress * (1 - progress);
    }

    float offsetY(float height, float density, float fraction) {
        // Shrinking to 90% frees 5% on each side. Keep the same inset as the horizontal lean.
        float limit = Math.max(0, height * 0.05f - 8 * density) * fraction;
        return Math.max(-limit, Math.min(deltaY * 0.15f, limit));
    }

    int finishMillis(long now) {
        // Project through the short release window; a pause discards the last flick.
        float projected = now - sampledAt < VELOCITY_WINDOW_NS ? Math.max(0, velocity) * 0.08f : 0;
        return 200 - Math.round(80 * clamp(drag() + projected));
    }

    static float snapBack(float fraction) {
        // Critically damped response, normalized to reach rest on the last frame.
        double t = 8 * fraction;
        return (float) ((1 - (1 + t) * Math.exp(-t)) / (1 - 9 * Math.exp(-8)));
    }

    static float clamp(float progress) {
        if (Float.isNaN(progress) || progress <= 0f) return 0f;
        if (progress >= 1f) return 1f;
        return progress;
    }

    int edge() {
        return fromRight ? Protocol.BACK_EDGE_RIGHT : Protocol.BACK_EDGE_LEFT;
    }

    void start(float initialProgress, boolean rightEdge, float y, long now, Sink sink) {
        startY = y;
        sampledAt = now;
        velocity = deltaY = 0;
        float p = clamp(initialProgress);
        active = true;
        fromRight = rightEdge;
        progress = p;
        sink.emit(Protocol.EVENT_BACK_STARTED, edge(), Protocol.GESTURE_BEGAN, p);
    }

    /**
     * Updates gesture progress. Returns true when active; when hasNativePreview
     * is false, forwards EVENT_BACK_PROGRESS to sink with the original edge.
     */
    boolean move(float nextProgress, float y, long now, boolean hasNativePreview, Sink sink) {
        if (!active) return false;
        float p = clamp(nextProgress);
        long elapsed = now - sampledAt;
        velocity = elapsed > 0 && elapsed < VELOCITY_WINDOW_NS ? (p - progress) * 1e9f / elapsed : 0;
        sampledAt = now;
        deltaY = Float.isFinite(y - startY) ? y - startY : 0;
        progress = p;
        if (!hasNativePreview) {
            sink.emit(Protocol.EVENT_BACK_PROGRESS, edge(), Protocol.GESTURE_CHANGED, p);
        }
        return true;
    }

    /** Cancels an active gesture, reporting EVENT_BACK_CANCELLED. Returns true if one was active. */
    boolean cancel(Sink sink) {
        if (!active) return false;
        active = false;
        sink.emit(Protocol.EVENT_BACK_CANCELLED, edge(), Protocol.GESTURE_CANCELLED, 0f);
        return true;
    }

    /**
     * Finishes a back invocation: returns true when this invocation came from an
     * active predictive back gesture (and emits gesture-finished EVENT_BACK when
     * hasNativePreview is false), or false for a plain one-step back button press.
     */
    boolean invoke(boolean hasNativePreview, Sink sink) {
        boolean fromGesture = active;
        active = false;
        if (fromGesture && !hasNativePreview) {
            sink.emit(Protocol.EVENT_BACK, edge(), Protocol.GESTURE_ENDED, 1f);
        }
        return fromGesture;
    }
}
