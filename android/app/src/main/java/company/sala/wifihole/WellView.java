package company.sala.wifihole;

import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Path;
import android.text.Layout;
import android.text.StaticLayout;
import android.text.TextPaint;
import android.text.TextUtils;
import android.view.View;
import android.view.ViewGroup;
import android.graphics.Typeface;
import company.sala.wifihole.core.Engine;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.function.Consumer;

/** The wormhole diagram, with the nearby devices sitting on its rim. */
final class WellView extends ViewGroup {
    private static final double TAU = Math.PI * 2;
    private final float dp = getResources().getDisplayMetrics().density;
    private final Paint thin = new Paint(Paint.ANTI_ALIAS_FLAG), hot = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final List<Engine.Device> peers = new ArrayList<>();
    private List<Engine.Transfer> busy = new ArrayList<>();
    private final Consumer<Engine.Device> tap;
    private final float[] pt = new float[2];

    WellView(Context c, Consumer<Engine.Device> tap) {
        super(c);
        this.tap = tap;
        setWillNotDraw(false);
        thin.setStyle(Paint.Style.STROKE);
        thin.setStrokeWidth(dp);
        hot.setColor(c.getColor(R.color.pull));
        hot.setStrokeWidth(2 * dp);
        setMinimumHeight((int) (240 * dp));
    }

    void setDevices(List<Engine.Device> l) {
        peers.clear();
        peers.addAll(l);
        removeAllViews();
        for (Engine.Device p : l) {
            Node n = new Node(getContext(), p);
            n.setOnClickListener(v -> tap.accept(p));
            addView(n);
        }
        rings();
    }

    void setJobs(Collection<Engine.Transfer> all) {
        List<Engine.Transfer> b = new ArrayList<>();
        for (Engine.Transfer t : all) if (t.state.equals("active") || t.state.equals("paused")) b.add(t);
        busy = b;
        rings();
        invalidate();
    }

    private void rings() {
        for (int i = 0; i < getChildCount(); i++) {
            Node n = (Node) getChildAt(i);
            float f = 0;
            for (Engine.Transfer t : busy) if (t.peerID.equals(n.p.id)) f = t.total == 0 ? 1 : (float) t.done / t.total;
            n.setPart(f);
        }
    }

    private void at(double k, double a) {
        float w = getWidth(), h = getHeight(), rx = Math.min(w * .36f, 260 * dp), ry = Math.min(h * .27f, rx * .8f), deep = Math.min(h * .2f, 130 * dp);
        pt[0] = (float) (w / 2 + rx * k * Math.cos(a));
        pt[1] = (float) (h * .43f + ry * k * Math.sin(a) + deep * Math.pow(1 - k, 2.6));
    }

    private static double angle(int i, int n) { return n == 1 ? -Math.PI / 2 : n == 2 ? Math.PI + i * Math.PI : -Math.PI / 2 + i * TAU / n; }

    @Override protected void onMeasure(int w, int h) {
        setMeasuredDimension(MeasureSpec.getSize(w), Math.max(MeasureSpec.getSize(h), getSuggestedMinimumHeight()));
        int s = MeasureSpec.makeMeasureSpec((int) (116 * dp), MeasureSpec.EXACTLY);
        for (int i = 0; i < getChildCount(); i++) getChildAt(i).measure(s, s);
    }

    @Override protected void onLayout(boolean ch, int l, int t, int r, int b) {
        int n = getChildCount(), cols = Math.max(1, (int) (getWidth() / (116 * dp))), s = (int) (116 * dp);
        for (int i = 0; i < n; i++) {
            float x, y;
            if (n > 6) {
                x = getWidth() * (i % cols + .5f) / cols;
                y = 40 * dp + (i / cols) * Math.min(s, Math.max(1, getHeight() - s) / (float) Math.max(1, (n - 1) / cols));
            } else {
                at(1, angle(i, n));
                x = Math.max(s / 2f, Math.min(getWidth() - s / 2f, pt[0]));
                y = pt[1];
            }
            int left = (int) (x - s / 2f), top = (int) Math.max(0, y - 36 * dp);
            getChildAt(i).layout(left, top, left + s, top + s);
        }
    }

    private void curve(Canvas c, Paint p, double a, double from, double to, boolean ring) {
        Path q = new Path();
        int n = ring ? 72 : 22;
        for (int i = 0; i <= n; i++) {
            if (ring) at(from, TAU * i / n); else at(from + (to - from) * i / n, a);
            if (i == 0) q.moveTo(pt[0], pt[1]); else q.lineTo(pt[0], pt[1]);
        }
        c.drawPath(q, p);
    }

    @Override protected void onDraw(Canvas c) {
        if (peers.size() > 6 || peers.isEmpty()) return;
        int ink = getContext().getColor(R.color.well) & 0xFFFFFF;
        for (int j = 0; j < 11; j++) {
            thin.setColor((j == 10 ? 0x90000000 : 0x4D000000) | ink);
            curve(c, thin, 0, .1 + .9 * Math.pow(j / 10.0, 1.35), 0, true);
        }
        thin.setColor(0x33000000 | ink);
        for (int i = 0; i < 24; i++) curve(c, thin, i / 24.0 * TAU, 1, .1, false);
        boolean still = !ValueAnimator.areAnimatorsEnabled(), again = false;
        double time = still ? .5 : (System.currentTimeMillis() % 1_400_000) / 1400.0;
        for (Engine.Transfer t : busy) {
            int i = 0;
            while (i < peers.size() && !peers.get(i).id.equals(t.peerID)) i++;
            if (i == peers.size()) continue;
            double a = angle(i, peers.size());
            hot.setStyle(Paint.Style.STROKE);
            curve(c, hot, a, 1, .1, false);
            if (!t.state.equals("active")) continue;
            hot.setStyle(Paint.Style.FILL);
            for (int d = 0; d < 4; d++) {
                double f = (time + d / 4.0) % 1;
                if (t.incoming) f = 1 - f;
                at(.1 + .9 * f, a);
                c.drawCircle(pt[0], pt[1], (float) (2 + 4 * f) * dp, hot);
            }
            again = !still;
        }
        if (again) postInvalidateOnAnimation();
    }

    private final class Node extends View {
        final Engine.Device p;
        private float part;
        private final Paint q = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final StaticLayout label;

        Node(Context c, Engine.Device p) {
            super(c);
            this.p = p;
            setContentDescription(p.online ? "Send to " + p.name : p.name + ", not on this Wi-Fi");
            setAlpha(p.online ? 1 : .5f);
            setFocusable(true);
            setBackground(null);
            TextPaint t = new TextPaint(Paint.ANTI_ALIAS_FLAG);
            t.setTextSize(14 * getResources().getDisplayMetrics().scaledDensity);
            t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
            t.setColor(c.getColor(R.color.ink));
            label = StaticLayout.Builder.obtain(p.name, 0, p.name.length(), t, (int) (108 * dp)).setAlignment(Layout.Alignment.ALIGN_CENTER)
                    .setMaxLines(2).setEllipsize(TextUtils.TruncateAt.END).setIncludePad(false).build();
        }

        void setPart(float f) { if (f != part) { part = f; invalidate(); } }

        @Override protected void drawableStateChanged() { super.drawableStateChanged(); invalidate(); }

        @Override protected void onDraw(Canvas c) {
            float x = getWidth() / 2f, y = 36 * dp, r = 32 * dp;
            q.setStyle(Paint.Style.FILL);
            q.setColor(getContext().getColor(R.color.sheet));
            c.drawCircle(x, y, r, q);
            q.setStyle(Paint.Style.STROKE);
            q.setStrokeWidth(3.5f * dp);
            q.setColor(getContext().getColor(isPressed() || isFocused() ? R.color.pull : R.color.line));
            c.drawCircle(x, y, r, q);
            if (part > 0) {
                q.setColor(getContext().getColor(R.color.pull));
                c.drawArc(x - r, y - r, x + r, y + r, -90, 360 * part, false, q);
            }
            q.setColor(getContext().getColor(R.color.ink));
            q.setStrokeWidth(2 * dp);
            q.setStrokeJoin(Paint.Join.ROUND);
            q.setStrokeCap(Paint.Cap.ROUND);
            if (p.os.equals("android")) {
                c.drawRoundRect(x - 7 * dp, y - 13 * dp, x + 7 * dp, y + 13 * dp, 3 * dp, 3 * dp, q);
                c.drawLine(x - 2 * dp, y + 9 * dp, x + 2 * dp, y + 9 * dp, q);
            } else if (p.os.equals("mac")) {
                c.drawRect(x - 10 * dp, y - 9 * dp, x + 10 * dp, y + 5 * dp, q);
                c.drawLine(x - 14 * dp, y + 9 * dp, x + 14 * dp, y + 9 * dp, q);
            } else {
                c.drawRect(x - 12 * dp, y - 11 * dp, x + 12 * dp, y + 4 * dp, q);
                c.drawLine(x, y + 4 * dp, x, y + 11 * dp, q);
                c.drawLine(x - 5 * dp, y + 11 * dp, x + 5 * dp, y + 11 * dp, q);
            }
            float wide = 0;
            for (int i = 0; i < label.getLineCount(); i++) wide = Math.max(wide, label.getLineWidth(i));
            q.setStyle(Paint.Style.FILL);
            q.setColor(getContext().getColor(R.color.paper));
            float top = 73 * dp;
            c.drawRoundRect(x - wide / 2 - 5 * dp, top - 2 * dp, x + wide / 2 + 5 * dp, top + label.getHeight() + 2 * dp, 5 * dp, 5 * dp, q);
            c.save();
            c.translate(x - 54 * dp, top);
            label.draw(c);
            c.restore();
        }
    }
}
