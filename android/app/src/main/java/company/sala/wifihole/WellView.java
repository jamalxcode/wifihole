package company.sala.wifihole;

import android.animation.ValueAnimator;
import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.DashPathEffect;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.InsetDrawable;
import android.graphics.drawable.RippleDrawable;
import android.text.Layout;
import android.text.StaticLayout;
import android.text.TextPaint;
import android.text.TextUtils;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ImageButton;
import java.util.ArrayList;
import java.util.Collection;
import java.util.List;
import java.util.function.Consumer;

/** The wormhole, with my devices sitting on its rim and the worm living inside. */
final class WellView extends ViewGroup {
    private static final double TAU = Math.PI * 2;
    private static final int WIDE = 128; // of a device with its name, in dp
    private final float dp = getResources().getDisplayMetrics().density;
    private final Paint thin = new Paint(Paint.ANTI_ALIAS_FLAG), hot = new Paint(Paint.ANTI_ALIAS_FLAG), smooth = new Paint(Paint.ANTI_ALIAS_FLAG | Paint.FILTER_BITMAP_FLAG);
    private final List<Engine.Device> peers = new ArrayList<>();
    private final List<Node> nodes = new ArrayList<>();
    private final List<View> folds = new ArrayList<>();
    private List<Engine.Transfer> busy = new ArrayList<>();
    private final Consumer<Engine.Device> tap, folder;
    private final float[] pt = new float[2];
    private Bitmap worm;
    private long wormAt;
    private boolean wormIn;
    // the shape, worked out from the size
    private float cx, cy, rx, ry, deep, mx, my, hx, hy;
    private double low;

    WellView(Context c, Consumer<Engine.Device> tap, Consumer<Engine.Device> folder) {
        super(c);
        this.tap = tap;
        this.folder = folder;
        setWillNotDraw(false);
        thin.setStyle(Paint.Style.STROKE);
        thin.setStrokeWidth(dp);
        setMinimumHeight((int) (270 * dp));
    }

    void setDevices(List<Engine.Device> l) {
        List<String> ticks = new ArrayList<>();
        for (Node n : nodes) if (n.tick) ticks.add(n.p.id);
        peers.clear();
        peers.addAll(l);
        nodes.clear();
        folds.clear();
        removeAllViews();
        for (Engine.Device p : l) {
            Node n = new Node(getContext(), p);
            n.setOnClickListener(v -> tap.accept(p));
            nodes.add(n);
            addView(n);
            if (ticks.contains(p.id)) ok(p.id);
            if (!p.online) { folds.add(null); continue; }
            ImageButton f = new ImageButton(getContext());
            f.setImageResource(R.drawable.ic_folder);
            f.setImageTintList(ColorStateList.valueOf(getContext().getColor(R.color.soft)));
            GradientDrawable g = new GradientDrawable();
            g.setShape(GradientDrawable.OVAL);
            g.setColor(getContext().getColor(R.color.sheet));
            g.setStroke((int) (1.5f * dp), getContext().getColor(R.color.line));
            f.setBackground(new InsetDrawable(new RippleDrawable(ColorStateList.valueOf(getContext().getColor(R.color.line)), g, null), (int) (6 * dp)));
            f.setPadding((int) (15 * dp), (int) (15 * dp), (int) (15 * dp), (int) (15 * dp));
            f.setScaleType(android.widget.ImageView.ScaleType.FIT_CENTER);
            f.setContentDescription(Words.t("Send a folder to {0}", Words.iso(p.name)));
            f.setOnClickListener(v -> folder.accept(p));
            folds.add(f);
            addView(f);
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

    /** A green tick on a device, for a moment. */
    void ok(String id) {
        for (Node n : nodes) if (n.p.id.equals(id)) {
            n.tick = true;
            n.invalidate();
            postDelayed(() -> { for (Node k : nodes) if (k.p.id.equals(id)) { k.tick = false; k.invalidate(); } }, 4000);
        }
    }

    /** The worm climbs out with what arrived, or takes down what is sent. */
    void worm(boolean in) {
        if (peers.isEmpty() || peers.size() > 6 || !in && wormTime() >= 0) return;
        if (worm == null) worm = BitmapFactory.decodeResource(getResources(), R.drawable.worm);
        wormIn = in;
        wormAt = System.currentTimeMillis();
        invalidate();
    }

    /** From 0 to 1, or less than 0 when it isn't there. */
    private double wormTime() {
        double t = (System.currentTimeMillis() - wormAt) / (wormIn ? 3200.0 : 1900.0);
        return t < 1 ? t : -1;
    }

    private void rings() {
        for (Node n : nodes) {
            float f = 0;
            for (Engine.Transfer t : busy) if (t.state.equals("active") && t.peerID.equals(n.p.id)) f = t.total == 0 ? 1 : (float) t.done / t.total;
            n.setPart(f);
        }
    }

    @Override protected void onSizeChanged(int w, int h, int ow, int oh) {
        float top = 48 * dp, below = 78 * dp;
        rx = Math.max(60 * dp, Math.min(Math.min(w / 2f - 66 * dp, 380 * dp), h * .95f));
        ry = Math.max(46 * dp, Math.min((h - top - below) / 2, rx * .95f));
        cx = w / 2f;
        cy = top + ry + Math.max(0, (h - top - below - 2 * ry) / 2);
        deep = Math.min(ry * .72f, 150 * dp);
        hx = Math.max(27 * dp, rx * .17f);
        hy = hx * .34f;
        mx = cx;
        my = cy + deep * .62f;
        low = hx / rx;
    }

    /** A point on the surface: k is 1 on the rim and `low` at the mouth. */
    private void at(double k, double a) {
        double x = cx + rx * k * Math.cos(a), y = cy + ry * k * Math.sin(a) + deep * Math.pow(1 - k, 2.6);
        double f = Math.pow(Math.max(0, 1 - (k - low) / .45), 2); // the rings flow into the mouth
        pt[0] = (float) (x + (mx + hx * k / low * Math.cos(a) - x) * f);
        pt[1] = (float) (y + (my + hy * k / low * Math.sin(a) - y) * f);
    }

    private static double angle(int i, int n) { return n == 1 ? -Math.PI / 2 : n == 2 ? Math.PI + i * Math.PI : -Math.PI / 2 + i * TAU / n; }

    @Override protected void onMeasure(int w, int h) {
        setMeasuredDimension(MeasureSpec.getSize(w), Math.max(MeasureSpec.getSize(h), getSuggestedMinimumHeight()));
        int s = MeasureSpec.makeMeasureSpec((int) (WIDE * dp), MeasureSpec.EXACTLY), f = MeasureSpec.makeMeasureSpec((int) (48 * dp), MeasureSpec.EXACTLY);
        for (Node n : nodes) n.measure(s, MeasureSpec.makeMeasureSpec((int) (146 * dp), MeasureSpec.EXACTLY));
        for (View v : folds) if (v != null) v.measure(f, f);
    }

    @Override protected void onLayout(boolean ch, int l, int t, int r, int b) {
        int n = nodes.size(), cols = Math.max(1, (int) (getWidth() / (WIDE * dp))), s = (int) (WIDE * dp), tall = (int) (146 * dp);
        for (int i = 0; i < n; i++) {
            float x, y;
            if (n > 6) {
                x = getWidth() * (i % cols + .5f) / cols;
                y = 46 * dp + (i / cols) * Math.min(tall, Math.max(1, getHeight() - tall) / (float) Math.max(1, (n - 1) / cols));
            } else {
                double a = angle(i, n);
                x = Math.max(s / 2f, Math.min(getWidth() - s / 2f, (float) (cx + rx * Math.cos(a))));
                y = (float) (cy + ry * Math.sin(a));
            }
            int left = (int) (x - s / 2f), top = (int) Math.max(0, y - 44 * dp);
            nodes.get(i).layout(left, top, left + s, top + tall);
            View f = folds.get(i);
            int side = Words.arabic ? (int) (x - 54 * dp) : (int) (x + 6 * dp), z = (int) (48 * dp);
            if (f != null) f.layout(side, top + (int) (50 * dp), side + z, top + (int) (50 * dp) + z);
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
        for (int j = 1; j < 10; j++) {
            thin.setColor((j == 9 ? 0x99000000 : 0x4D000000) | ink);
            curve(c, thin, 0, low + (1 - low) * Math.pow(j / 9.0, 1.3), 0, true);
        }
        thin.setColor(0x33000000 | ink);
        for (int i = 0; i < 24; i++) curve(c, thin, i / 24.0 * TAU, 1, low, false);
        hot.setStyle(Paint.Style.FILL);
        hot.setColor(getContext().getColor(R.color.hole));
        c.drawOval(mx - hx, my - hy, mx + hx, my + hy, hot);
        hot.setColor(getContext().getColor(R.color.go));
        hot.setStrokeWidth(2.5f * dp);
        boolean still = !ValueAnimator.areAnimatorsEnabled(), again = false;
        double time = still ? .5 : (System.currentTimeMillis() % 1_400_000) / 1400.0;
        for (Engine.Transfer t : busy) {
            int i = 0;
            while (i < peers.size() && !peers.get(i).id.equals(t.peerID)) i++;
            if (i == peers.size()) continue;
            double a = angle(i, peers.size());
            boolean active = t.state.equals("active");
            hot.setStyle(Paint.Style.STROKE);
            hot.setPathEffect(active ? null : new DashPathEffect(new float[]{5 * dp, 6 * dp}, 0));
            curve(c, hot, a, 1, low, false);
            hot.setPathEffect(null);
            if (!active) continue;
            hot.setStyle(Paint.Style.FILL);
            for (int d = 0; d < 4; d++) {
                double f = (time + d / 4.0) % 1;
                if (t.incoming) f = 1 - f;
                at(low + (1 - low) * f, a);
                c.drawCircle(pt[0], pt[1], (float) (3 + 4 * f) * dp, hot);
            }
            again = !still;
        }
        double w = wormTime();
        if (w >= 0) {
            drawWorm(c, w, still);
            if (still) postInvalidateDelayed(300); else again = true;
        }
        if (again) postInvalidateOnAnimation();
    }

    private static float ease(double x) { x = Math.max(0, Math.min(1, x)); return (float) (x * x * (3 - 2 * x)); }

    private void drawWorm(Canvas c, double t, boolean still) {
        // with one device or three and more, one sits at the top: stay below its name
        float room = peers.size() == 2 ? 210 * dp : my - (cy - ry) - 68 * dp;
        float h = Math.max(80 * dp, Math.min(Math.min(my - 6 * dp, 210 * dp), room)), w = h * worm.getWidth() / worm.getHeight(), body = .335f;
        float up = still ? 1 : wormIn ? ease(t / .16) * (1 - ease((t - .78) / .22)) : ease(t / .25) * (1 - ease((t - .55) / .45));
        float lean = still || !wormIn || t < .36 || t > .6 ? 0 : (float) Math.sin((t - .36) / .24 * TAU) * -3;
        float fat = Math.max(hx, w * .27f), left = mx - w * body, top = my + hy - h * up * 1.03f + h * .03f;
        c.save();
        Path q = new Path();
        q.moveTo(0, -h);
        q.lineTo(getWidth(), -h);
        q.lineTo(getWidth(), my);
        q.lineTo(mx + fat, my);
        q.arcTo(new RectF(mx - fat, my - hy, mx + fat, my + hy), 0, 180);
        q.lineTo(0, my);
        q.close();
        c.clipPath(q);
        c.rotate(lean, mx, my);
        c.drawBitmap(worm, null, new RectF(left, top, left + w, top + h), smooth);
        c.restore();
    }

    static int icon(Engine.Device p) {
        switch (p.kind) {
            case "laptop": return R.drawable.ic_laptop;
            case "desktop": return p.os.equals("mac") ? R.drawable.ic_desktop : R.drawable.ic_tower;
            case "phone": return R.drawable.ic_phone;
            case "tablet": return R.drawable.ic_tablet;
            default: // an older version doesn't say
                switch (p.os) {
                    case "mac": return R.drawable.ic_laptop;
                    case "android": return R.drawable.ic_phone;
                    case "windows": case "linux": return R.drawable.ic_tower;
                    default: return R.drawable.ic_other;
                }
        }
    }

    private final class Node extends View {
        final Engine.Device p;
        boolean tick;
        private float part;
        private final Paint q = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final StaticLayout label;
        private final Drawable face, mark;

        Node(Context c, Engine.Device p) {
            super(c);
            this.p = p;
            setContentDescription(p.online ? Words.t("Send to {0}", Words.iso(p.name)) : Words.t("{0} is away", Words.iso(p.name)));
            setFocusable(true);
            setBackground(null);
            TextPaint t = new TextPaint(Paint.ANTI_ALIAS_FLAG);
            t.setTextSize(15 * getResources().getDisplayMetrics().scaledDensity);
            t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
            t.setColor(c.getColor(p.online ? R.color.ink : R.color.soft));
            String s = p.online ? p.name : Words.iso(p.name) + "\n" + Words.t("Away");
            label = StaticLayout.Builder.obtain(s, 0, s.length(), t, (int) ((WIDE - 8) * dp)).setAlignment(Layout.Alignment.ALIGN_CENTER)
                    .setMaxLines(p.online ? 2 : 3).setEllipsize(TextUtils.TruncateAt.END).setIncludePad(false).build();
            face = c.getDrawable(icon(p)).mutate();
            face.setTint(c.getColor(p.online ? R.color.ink : R.color.soft));
            mark = c.getDrawable(R.drawable.ic_tick).mutate();
            mark.setTint(c.getColor(R.color.paper));
        }

        void setPart(float f) { if (f != part) { part = f; invalidate(); } }

        @Override protected void drawableStateChanged() { super.drawableStateChanged(); invalidate(); }

        @Override protected void onDraw(Canvas c) {
            float x = getWidth() / 2f, y = 44 * dp, r = 40 * dp;
            q.setStyle(Paint.Style.FILL);
            q.setColor(getContext().getColor(R.color.sheet));
            c.drawCircle(x, y, r, q);
            q.setStyle(Paint.Style.STROKE);
            q.setStrokeWidth(4 * dp);
            q.setColor(getContext().getColor(isPressed() || isFocused() ? R.color.focus : R.color.line));
            if (!p.online) { q.setStrokeWidth(2 * dp); q.setPathEffect(new DashPathEffect(new float[]{6 * dp, 5 * dp}, 0)); }
            c.drawCircle(x, y, r, q);
            q.setPathEffect(null);
            if (part > 0) {
                q.setColor(getContext().getColor(R.color.go));
                c.drawArc(x - r, y - r, x + r, y + r, -90, 360 * part, false, q);
            }
            int z = (int) (20 * dp);
            face.setBounds((int) x - z, (int) y - z, (int) x + z, (int) y + z);
            face.draw(c);
            if (tick) {
                float a = x + (Words.arabic ? -30 : 30) * dp, b = 15 * dp;
                q.setStyle(Paint.Style.FILL);
                q.setColor(getContext().getColor(R.color.good));
                c.drawCircle(a, b, 14 * dp, q);
                int k = (int) (9 * dp);
                mark.setBounds((int) a - k, (int) b - k, (int) a + k, (int) b + k);
                mark.draw(c);
            }
            float wide = 0;
            for (int i = 0; i < label.getLineCount(); i++) wide = Math.max(wide, label.getLineWidth(i));
            q.setStyle(Paint.Style.FILL);
            q.setColor(getContext().getColor(R.color.paper));
            float top = 91 * dp;
            c.drawRoundRect(x - wide / 2 - 6 * dp, top - 2 * dp, x + wide / 2 + 6 * dp, top + label.getHeight() + 2 * dp, 5 * dp, 5 * dp, q);
            c.save();
            c.translate(x - label.getWidth() / 2f, top);
            label.draw(c);
            c.restore();
        }
    }
}
