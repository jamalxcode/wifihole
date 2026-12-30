package company.sala.wifihole;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.DownloadManager;
import android.app.NotificationManager;
import android.content.ClipData;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.text.InputFilter;
import android.text.InputType;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.Switch;
import android.widget.TextView;
import android.widget.Toast;
import company.sala.wifihole.core.Engine;
import company.sala.wifihole.core.Names;
import java.io.IOException;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

public final class MainActivity extends Activity implements App.Screen {
    private static final int PICK = 1, NOTIFY = 2;

    private App app;
    private TextView name, seen, notice, hint, stagedText;
    private LinearLayout log, stagedBar;
    private WellView well;
    private float dp;

    private List<Engine.Peer> peers = new ArrayList<>();
    private Engine.Peer target;
    private boolean reading;
    private AlertDialog ask;
    private String asking;
    private final Set<String> answered = new HashSet<>();
    private final Map<String, Row> rows = new HashMap<>();

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        app = App.of(this);
        dp = getResources().getDisplayMetrics().density;
        build();
        if (b == null) shared(getIntent());
    }

    @Override protected void onNewIntent(Intent i) { super.onNewIntent(i); setIntent(i); shared(i); }

    @Override protected void onStart() {
        super.onStart();
        app.show(this);
        if (app.engine == null) { notice(app.fatal); return; }
        peers(app.engine.peers());
        notice(app.notice);
        me();
        stage(app.staged);
        for (Engine.Transfer t : new ArrayList<>(app.jobs.values())) row(t);
        well.setJobs(app.jobs.values());
        nextAsk();
    }

    @Override protected void onStop() { app.hide(); super.onStop(); }

    @Override protected void onDestroy() { if (ask != null) ask.dismiss(); super.onDestroy(); }

    /** Shared files can only be read while this screen exists, so leaving hides it instead of closing it. */
    @SuppressWarnings("deprecation")
    @Override public void onBackPressed() { if (app.engine != null && app.engine.busy()) moveTaskToBack(true); else super.onBackPressed(); }

    // ---- layout

    private int px(float d) { return Math.round(d * dp); }

    private TextView text(String s, float size, int color, boolean strong) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(size);
        t.setTextColor(getColor(color));
        if (strong) t.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        return t;
    }

    private Button button(String s, boolean filled) {
        Button b = new Button(this);
        b.setText(s);
        b.setAllCaps(false);
        b.setTextSize(15);
        b.setTextColor(getColor(filled ? R.color.paper : R.color.ink));
        GradientDrawable g = new GradientDrawable();
        g.setCornerRadius(8 * dp);
        if (filled) g.setColor(getColor(R.color.ink)); else g.setStroke(px(1.5f), getColor(R.color.line));
        b.setBackground(new android.graphics.drawable.RippleDrawable(ColorStateList.valueOf(getColor(R.color.line)), g, null));
        b.setMinHeight(px(48));
        b.setMinimumHeight(px(48));
        b.setMinWidth(0);
        b.setMinimumWidth(0);
        b.setPadding(px(16), 0, px(16), 0);
        b.setStateListAnimator(null);
        return b;
    }

    private static LinearLayout.LayoutParams lp(int w, int h, float weight) { return new LinearLayout.LayoutParams(w, h, weight); }

    private static final int FILL = ViewGroup.LayoutParams.MATCH_PARENT, WRAP = ViewGroup.LayoutParams.WRAP_CONTENT;

    private void build() {
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setFitsSystemWindows(true);

        LinearLayout head = new LinearLayout(this);
        head.setGravity(Gravity.CENTER_VERTICAL);
        head.setPadding(px(20), px(12), px(12), px(4));
        LinearLayout me = new LinearLayout(this);
        me.setOrientation(LinearLayout.VERTICAL);
        name = text("", 21, R.color.ink, true);
        name.setSingleLine();
        name.setEllipsize(TextUtils.TruncateAt.END);
        seen = text("", 14, R.color.soft, false);
        me.addView(name);
        me.addView(seen);
        LinearLayout.LayoutParams wide = lp(0, WRAP, 1);
        wide.setMarginEnd(px(12));
        head.addView(me, wide);
        Button again = button("Search", false), prefs = button("Settings", false);
        again.setOnClickListener(v -> { if (app.engine != null) { app.engine.refresh(); hint.setText("Searching…"); app.main.postDelayed(this::hint, 2500); } });
        prefs.setOnClickListener(v -> settings());
        LinearLayout.LayoutParams gap = lp(WRAP, WRAP, 0);
        gap.setMarginEnd(px(8));
        head.addView(again, gap);
        head.addView(prefs);
        root.addView(head);

        notice = text("", 15, R.color.ink, false);
        notice.setBackgroundColor(getColor(R.color.sheet));
        notice.setPadding(px(20), px(12), px(20), px(12));
        notice.setVisibility(View.GONE);
        root.addView(notice, lp(FILL, WRAP, 0));

        well = new WellView(this, this::choose);
        root.addView(well, lp(FILL, 0, 1));

        hint = text("", 15, R.color.soft, false);
        hint.setGravity(Gravity.CENTER);
        hint.setPadding(px(28), px(4), px(28), px(14));
        root.addView(hint, lp(FILL, WRAP, 0));

        stagedBar = new LinearLayout(this);
        stagedBar.setGravity(Gravity.CENTER_VERTICAL);
        stagedBar.setBackgroundColor(getColor(R.color.ink));
        stagedBar.setPadding(px(20), px(4), px(8), px(4));
        stagedText = text("", 15, R.color.paper, true);
        Button clear = button("Clear", true);
        clear.setOnClickListener(v -> stage(new ArrayList<>()));
        stagedBar.addView(stagedText, lp(0, WRAP, 1));
        stagedBar.addView(clear);
        stagedBar.setVisibility(View.GONE);
        root.addView(stagedBar, lp(FILL, WRAP, 0));

        log = new LinearLayout(this);
        log.setOrientation(LinearLayout.VERTICAL);
        ScrollView s = new ScrollView(this) {
            @Override protected void onMeasure(int w, int h) {
                super.onMeasure(w, MeasureSpec.makeMeasureSpec((int) (getResources().getDisplayMetrics().heightPixels * .34f), MeasureSpec.AT_MOST));
            }
        };
        s.setBackgroundColor(getColor(R.color.sheet));
        s.addView(log);
        root.addView(s, lp(FILL, WRAP, 0));
        setContentView(root);
    }

    private void me() {
        name.setText(app.engine.name());
        seen.setText(app.engine.visible() ? "Visible on this Wi-Fi" : "Hidden");
        hint();
    }

    private void hint() {
        if (app.engine == null) return;
        hint.setText(!app.engine.visible() ? "You're hidden. Turn on Visible in Settings to find and receive."
                : reading ? "Getting your files ready…"
                : peers.isEmpty() ? "Looking for devices. Open Wifihole on another one, on this same Wi-Fi."
                : app.staged.isEmpty() ? "Tap a device to send it files." : "Tap the device to send to.");
    }

    // ---- from the engine

    @Override public void peers(List<Engine.Peer> p) { peers = p; well.setPeers(p); hint(); }

    @Override public void notice(String s) { notice.setText(s); notice.setVisibility(s.isEmpty() ? View.GONE : View.VISIBLE); }

    @Override public void transfer(Engine.Transfer t) {
        row(t);
        well.setJobs(app.jobs.values());
        if (t.id.equals(asking) && !t.state.equals("waiting")) closeAsk();
        nextAsk();
    }

    // ---- sending

    private void choose(Engine.Peer p) {
        if (reading) return;
        if (!app.staged.isEmpty()) { send(p, app.staged); stage(new ArrayList<>()); return; }
        target = p;
        Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
        try { startActivityForResult(i, PICK); } catch (RuntimeException e) { toast("This phone has no file picker. Share files to Wifihole from another app."); }
    }

    private void send(Engine.Peer p, List<Engine.Source> l) {
        app.engine.send(p, l);
        app.wake();
    }

    private void toast(String s) { Toast.makeText(this, s, Toast.LENGTH_LONG).show(); }

    @Override protected void onActivityResult(int code, int result, Intent d) {
        super.onActivityResult(code, result, d);
        if (code != PICK || result != RESULT_OK || d == null) return;
        Set<Uri> u = new LinkedHashSet<>();
        clip(d.getClipData(), u);
        if (d.getData() != null) u.add(d.getData());
        read(u, null, target);
    }

    private static void clip(ClipData c, Set<Uri> to) {
        if (c != null) for (int i = 0; i < c.getItemCount(); i++) if (c.getItemAt(i).getUri() != null) to.add(c.getItemAt(i).getUri());
    }

    @SuppressWarnings("deprecation")
    private void shared(Intent i) {
        if (i == null || i.getAction() == null || (i.getFlags() & Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) != 0) return;
        Set<Uri> u = new LinkedHashSet<>();
        if (Intent.ACTION_SEND.equals(i.getAction())) {
            Object o = i.getParcelableExtra(Intent.EXTRA_STREAM);
            if (o instanceof Uri) u.add((Uri) o);
        } else if (Intent.ACTION_SEND_MULTIPLE.equals(i.getAction())) {
            List<?> l = i.getParcelableArrayListExtra(Intent.EXTRA_STREAM);
            if (l != null) for (Object o : l) if (o instanceof Uri) u.add((Uri) o);
        } else return;
        CharSequence s = i.getCharSequenceExtra(Intent.EXTRA_TEXT);
        if (!u.isEmpty() || s != null) read(u, u.isEmpty() ? s.toString() : null, null);
    }

    private void read(Set<Uri> uris, String words, Engine.Peer to) {
        reading = true;
        hint();
        new Thread(() -> {
            List<Engine.Source> l = new ArrayList<>();
            int bad = 0;
            try { if (words != null) l.add(Outgoing.text(this, words)); } catch (IOException e) { bad++; }
            for (Uri u : uris) try { l.add(Outgoing.of(this, u)); } catch (IOException | RuntimeException e) { bad++; }
            int failed = bad;
            app.main.post(() -> {
                reading = false;
                if (failed > 0) toast(failed == 1 ? "One file couldn't be opened." : failed + " files couldn't be opened.");
                if (to != null && !l.isEmpty()) { send(to, l); hint(); } else if (to == null) stage(l);
                else hint();
            });
        }, "read").start();
    }

    private void stage(List<Engine.Source> l) {
        app.staged = l;
        stagedBar.setVisibility(l.isEmpty() ? View.GONE : View.VISIBLE);
        if (!l.isEmpty()) stagedText.setText(l.size() == 1 ? l.get(0).name() + " is ready to send" : l.size() + " files are ready to send");
        hint();
    }

    // ---- the list of transfers

    private final class Row {
        final LinearLayout box = new LinearLayout(MainActivity.this);
        final TextView title = text("", 16, R.color.ink, true), info = text("", 14, R.color.soft, false);
        final ProgressBar bar = new ProgressBar(MainActivity.this, null, android.R.attr.progressBarStyleHorizontal);
        final Button act = button("", false);
        long markTime, markDone;
        double rate;

        Row() {
            box.setGravity(Gravity.CENTER_VERTICAL);
            box.setPadding(px(20), px(10), px(12), px(10));
            LinearLayout l = new LinearLayout(MainActivity.this);
            l.setOrientation(LinearLayout.VERTICAL);
            title.setSingleLine();
            title.setEllipsize(TextUtils.TruncateAt.MIDDLE);
            bar.setMax(1000);
            bar.setProgressTintList(ColorStateList.valueOf(getColor(R.color.pull)));
            l.addView(title);
            l.addView(info);
            l.addView(bar, lp(FILL, WRAP, 0));
            LinearLayout.LayoutParams p = lp(0, WRAP, 1);
            p.setMarginEnd(px(12));
            box.addView(l, p);
            box.addView(act);
        }
    }

    private void row(Engine.Transfer t) {
        Row r = rows.get(t.id);
        if (r == null) {
            r = new Row();
            rows.put(t.id, r);
            log.addView(r.box, 0);
            while (log.getChildCount() > 30) log.removeViewAt(log.getChildCount() - 1);
        }
        boolean active = t.state.equals("active"), done = t.state.equals("done"), waiting = t.state.equals("waiting");
        r.title.setText(t.title);
        r.bar.setVisibility(active ? View.VISIBLE : View.GONE);
        r.bar.setProgress(t.total == 0 ? 1000 : (int) (t.done * 1000 / t.total));
        String who = (t.incoming ? "From " : "To ") + t.peer;
        String s;
        if (active) {
            long now = System.currentTimeMillis();
            if (r.markTime == 0) { r.markTime = now; r.markDone = t.done; }
            else if (now - r.markTime > 1000) {
                double v = (t.done - r.markDone) * 1000.0 / (now - r.markTime);
                r.rate = r.rate == 0 ? v : r.rate * .6 + v * .4;
                r.markTime = now;
                r.markDone = t.done;
            }
            s = who + ". " + Names.size(t.done) + " of " + Names.size(t.total) + (r.rate > 0 ? ", " + Names.size((long) r.rate) + "/s" : "");
        } else if (done) s = (t.incoming ? "Received from " : "Sent to ") + t.peer + ". " + Names.size(t.total);
        else if (waiting) s = t.incoming ? who + ". Waiting for your answer" : "Waiting for " + t.peer + " to accept. Number: " + t.code;
        else if (t.state.equals("connecting")) s = who + ". Connecting…";
        else s = who + ". " + t.error;
        r.info.setText(s);
        r.info.setTextColor(getColor(done ? R.color.good : t.state.equals("failed") ? R.color.pull : R.color.soft));
        boolean open = done && t.incoming && !t.saved.isEmpty(), cancel = !t.finished() && !(t.incoming && waiting);
        r.act.setVisibility(open || cancel ? View.VISIBLE : View.GONE);
        r.act.setText(open ? t.saved.size() == 1 ? "Open" : "Show" : "Cancel");
        r.act.setOnClickListener(v -> { if (open) open(t); else app.engine.cancel(t.id); });
    }

    private void open(Engine.Transfer t) {
        try {
            if (t.saved.size() == 1) {
                Uri u = (Uri) t.saved.get(0);
                startActivity(new Intent(Intent.ACTION_VIEW).setDataAndType(u, getContentResolver().getType(u)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION));
                return;
            }
        } catch (RuntimeException e) { toast("No app here opens this kind of file. It's in Downloads, Wifihole."); }
        try { startActivity(new Intent(DownloadManager.ACTION_VIEW_DOWNLOADS)); } catch (RuntimeException e) { toast("It's in Downloads, Wifihole."); }
    }

    // ---- "wants to send you"

    private void closeAsk() { asking = null; if (ask != null) { AlertDialog a = ask; ask = null; a.dismiss(); } }

    private void nextAsk() {
        if (asking != null || isFinishing()) return;
        Engine.Transfer t = null;
        for (Engine.Transfer j : app.jobs.values()) if (j.incoming && j.state.equals("waiting") && !answered.contains(j.id)) { t = j; break; }
        if (t == null) return;
        String id = t.id;
        asking = id;
        getSystemService(NotificationManager.class).cancel(id.hashCode() | 2);
        LinearLayout l = sheet();
        l.addView(text(t.peer + " wants to send you " + (t.count == 1 ? "a file" : t.count + " files"), 20, R.color.ink, true));
        l.addView(text(Names.size(t.total) + " in total", 15, R.color.soft, false));
        StringBuilder n = new StringBuilder();
        for (String x : t.names.subList(0, Math.min(6, t.names.size()))) n.append(n.length() == 0 ? "" : "\n").append(x);
        if (t.count > 6) n.append("\nand ").append(t.count - 6).append(" more");
        TextView names = text(n.toString(), 15, R.color.ink, false);
        names.setPadding(0, px(12), 0, px(12));
        l.addView(names);
        LinearLayout c = new LinearLayout(this);
        c.setGravity(Gravity.CENTER_VERTICAL);
        TextView code = text(t.code, 38, R.color.ink, true);
        code.setLetterSpacing(.06f);
        c.addView(code);
        TextView why = text("The sender's screen should show this same number.", 14, R.color.soft, false);
        why.setPadding(px(16), 0, 0, 0);
        c.addView(why, lp(0, WRAP, 1));
        l.addView(c);
        CheckBox always = new CheckBox(this);
        always.setText("Always accept from this device");
        always.setTextColor(getColor(R.color.ink));
        always.setTextSize(15);
        always.setMinHeight(px(48));
        l.addView(always);
        LinearLayout b = new LinearLayout(this);
        b.setPadding(0, px(8), 0, 0);
        Button no = button("Decline", false), yes = button("Accept", true);
        LinearLayout.LayoutParams left = lp(0, WRAP, 1);
        left.setMarginEnd(px(10));
        b.addView(no, left);
        b.addView(yes, lp(0, WRAP, 1));
        l.addView(b);
        ask = dialog(l);
        ask.setCancelable(false);
        no.setOnClickListener(v -> reply(id, false, false));
        yes.setOnClickListener(v -> reply(id, true, always.isChecked()));
        ask.show();
    }

    private void reply(String id, boolean yes, boolean always) {
        answered.add(id);
        closeAsk();
        app.engine.answer(id, yes, always);
        nextAsk();
    }

    private LinearLayout sheet() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        l.setPadding(px(22), px(22), px(22), px(20));
        return l;
    }

    private AlertDialog dialog(View v) {
        ScrollView s = new ScrollView(this);
        s.addView(v);
        AlertDialog d = new AlertDialog.Builder(this).setView(s).create();
        GradientDrawable g = new GradientDrawable();
        g.setColor(getColor(R.color.sheet));
        g.setCornerRadius(16 * dp);
        if (d.getWindow() != null) d.getWindow().setBackgroundDrawable(new android.graphics.drawable.InsetDrawable(g, px(18)));
        return d;
    }

    // ---- settings

    private Switch toggle(LinearLayout l, String title, String about, boolean on) {
        Switch s = new Switch(this);
        s.setText(title);
        s.setTextSize(16);
        s.setTextColor(getColor(R.color.ink));
        s.setChecked(on);
        s.setMinHeight(px(48));
        l.addView(s, lp(FILL, WRAP, 0));
        TextView t = text(about, 14, R.color.soft, false);
        t.setPadding(0, 0, px(60), px(10));
        l.addView(t);
        return s;
    }

    private void settings() {
        if (app.engine == null) return;
        LinearLayout l = sheet();
        l.addView(text("Settings", 20, R.color.ink, true));
        TextView nl = text("Name other devices see", 14, R.color.soft, false);
        nl.setPadding(0, px(14), 0, 0);
        l.addView(nl);
        EditText e = new EditText(this);
        e.setText(app.engine.name());
        e.setTextColor(getColor(R.color.ink));
        e.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_WORDS);
        e.setFilters(new InputFilter[]{new InputFilter.LengthFilter(40)});
        l.addView(e, lp(FILL, WRAP, 0));
        Switch vis = toggle(l, "Visible to devices on this Wi-Fi", "When off, nobody can find this phone or send to it.", app.engine.visible());
        vis.setOnCheckedChangeListener((v, on) -> { app.engine.setVisible(on); me(); });
        Switch back = toggle(l, "Receive in the background", "Files can reach you when the app is closed. Android shows a small notification while this is on.", app.background());
        back.setOnCheckedChangeListener((v, on) -> {
            if (on && Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, NOTIFY);
            app.setBackground(on);
        });
        TextView w = text("Received files go to Downloads, Wifihole.", 14, R.color.soft, false);
        l.addView(w);
        Map<String, Object> known = app.engine.trusted();
        if (!known.isEmpty()) {
            TextView h = text("Always accepted without asking", 16, R.color.ink, true);
            h.setPadding(0, px(16), 0, px(4));
            l.addView(h);
        }
        for (Map.Entry<String, Object> k : known.entrySet()) {
            LinearLayout r = new LinearLayout(this);
            r.setGravity(Gravity.CENTER_VERTICAL);
            r.addView(text(k.getValue().toString(), 15, R.color.soft, false), lp(0, WRAP, 1));
            Button b = button("Ask again", false);
            b.setOnClickListener(v -> { app.engine.untrust(k.getKey()); l.removeView(r); });
            r.addView(b);
            l.addView(r, lp(FILL, WRAP, 0));
        }
        Button ok = button("Done", true);
        LinearLayout.LayoutParams p = lp(FILL, WRAP, 0);
        p.topMargin = px(18);
        l.addView(ok, p);
        AlertDialog d = dialog(l);
        ok.setOnClickListener(v -> d.dismiss());
        d.setOnDismissListener(x -> { String n = e.getText().toString(); if (!n.equals(app.engine.name())) app.engine.setName(n); me(); });
        d.show();
    }

    @Override public void onRequestPermissionsResult(int code, String[] p, int[] r) {
        super.onRequestPermissionsResult(code, p, r);
        if (code == NOTIFY && (r.length == 0 || r[0] != PackageManager.PERMISSION_GRANTED))
            toast("Without notifications you'll only see requests when Wifihole is open.");
    }
}
