package app.opendesktop.mobile;

import android.graphics.RectF;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewConfiguration;

/** Finger gestures on the native video surface. No per-frame or per-touch bridge traffic. */
final class ScreenTouch {
    interface Output { boolean send(String gesture, Object... values); }
    private enum Motion { NONE, PRESS, MOVE, DRAG, TWO, SCROLL, LOCAL }
    private static final int HOLD_MS = 400;
    private static final int DOUBLE_MS = Math.min(260, ViewConfiguration.getDoubleTapTimeout());
    private final View view;
    private final LocalViewport viewport;
    private final RectF picture;
    private final Output output;
    private final Runnable changed;
    private final int slop;
    private Motion motion = Motion.NONE;
    private boolean right, waiting;
    private float startX, startY, tapX, tapY, span, lastY;
    private long lastTap, lastUpdate;
    private final Runnable confirmTap = this::single;

    ScreenTouch(View view, LocalViewport viewport, Output output, Runnable changed) {
        this.view = view;
        this.viewport = viewport;
        this.picture = viewport.picture;
        this.output = output;
        this.changed = changed;
        slop = ViewConfiguration.get(view.getContext()).getScaledTouchSlop();
    }

    boolean rightClick() { return right; }

    void setRightClick(boolean on) {
        if (right == on) return;
        cancel();
        right = on;
        changed.run();
    }

    private void cancel() {
        view.removeCallbacks(confirmTap);
        waiting = false;
        motion = Motion.NONE;
        viewport.cancel();
    }

    void reset() {
        cancel();
        if (right) {
            right = false;
            changed.run();
        }
    }

    private float x(float px) { return Math.max(0, Math.min(1, (px - picture.left) / picture.width())); }
    private float y(float py) { return Math.max(0, Math.min(1, (py - picture.top) / picture.height())); }

    private void single() {
        if (!waiting) return;
        waiting = false;
        output.send("click", x(tapX), y(tapY));
    }

    // Return true only when the local crop needs laying out again.
    boolean handle(MotionEvent e, boolean enabled) {
        int type = e.getActionMasked();
        if (type == MotionEvent.ACTION_CANCEL) { reset(); return false; }
        if (!enabled) return viewport.local(e, true) && type == MotionEvent.ACTION_MOVE;
        if (type == MotionEvent.ACTION_DOWN) {
            startX = e.getX();
            startY = e.getY();
            if (!picture.contains(startX, startY)) { reset(); return false; }
            view.removeCallbacks(confirmTap);
            if (waiting && (e.getEventTime() - lastTap > DOUBLE_MS ||
                Math.hypot(startX - tapX, startY - tapY) > slop * 2)) single();
            motion = Motion.PRESS;
            lastUpdate = 0;
            return false;
        }
        if (motion == Motion.NONE) return false;
        if (e.getPointerCount() > 2) { reset(); return false; }
        if (e.getPointerCount() == 2) return twoFingers(e);
        if (type == MotionEvent.ACTION_MOVE || type == MotionEvent.ACTION_UP) {
            oneFinger(e, type == MotionEvent.ACTION_UP);
        }
        return false;
    }

    private void oneFinger(MotionEvent e, boolean up) {
        float px = e.getX(), py = e.getY();
        long now = e.getEventTime();
        boolean held = now - e.getDownTime() >= HOLD_MS;
        if (motion == Motion.PRESS && Math.hypot(px - startX, py - startY) > slop) {
            if (right) { reset(); return; }
            single();
            motion = held ? Motion.DRAG : Motion.MOVE;
        }
        if (motion == Motion.MOVE && (up || now - lastUpdate >= 16)) {
            output.send("pointerMove", x(px), y(py));
            lastUpdate = now;
        }
        if (!up) return;
        if (motion == Motion.DRAG) {
            output.send("padDrag", x(startX), y(startY), x(px), y(py));
        } else if (motion == Motion.PRESS) {
            if (right) {
                reset();
                output.send("secondaryClick", x(startX), y(startY));
            } else if (held) {
                single();
                output.send("click", x(startX), y(startY));
            } else if (waiting) {
                waiting = false;
                output.send("padDouble", x(tapX), y(tapY));
            } else {
                // Only short taps wait for a potential second tap. Never send a third click.
                tapX = startX;
                tapY = startY;
                lastTap = now;
                waiting = true;
                view.postDelayed(confirmTap, DOUBLE_MS);
            }
        }
        motion = Motion.NONE;
    }

    private boolean twoFingers(MotionEvent e) {
        int type = e.getActionMasked();
        float midX = (e.getX(0) + e.getX(1)) / 2;
        float midY = (e.getY(0) + e.getY(1)) / 2;
        float distance = (float)Math.hypot(e.getX(1) - e.getX(0), e.getY(1) - e.getY(0));
        if (type == MotionEvent.ACTION_POINTER_DOWN) {
            reset();
            startX = midX;
            startY = lastY = midY;
            span = distance;
            lastUpdate = 0;
            // Automatic landscape fill is not a manual zoom. Preserve two-finger scrolling.
            motion = !viewport.filling() && viewport.scale() > 1 ? Motion.LOCAL : Motion.TWO;
            viewport.local(e, false);
            return false;
        }
        if (motion == Motion.TWO) {
            // Lock the interpretation until both fingers lift. At a zoomed scale
            // two fingers continue panning the local crop, not the remote page.
            if (Math.abs(distance - span) > slop) motion = Motion.LOCAL;
            else if (Math.abs(midY - startY) > slop && Math.abs(midY - startY) > Math.abs(midX - startX))
                motion = Motion.SCROLL;
        }
        boolean local = motion == Motion.LOCAL;
        if (local) viewport.local(e, false);
        if (motion == Motion.SCROLL && (type == MotionEvent.ACTION_POINTER_UP || e.getEventTime() - lastUpdate >= 32)) {
            int delta = Math.round((y(midY) - y(lastY)) * 10000);
            if (delta != 0) output.send("scrollPixels", x(startX), y(startY), delta);
            lastY = midY;
            lastUpdate = e.getEventTime();
        }
        if (type == MotionEvent.ACTION_POINTER_UP) cancel();
        return local && type == MotionEvent.ACTION_MOVE;
    }
}
