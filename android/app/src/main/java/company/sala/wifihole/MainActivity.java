package company.sala.wifihole;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.DownloadManager;
import android.content.ClipData;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.provider.DocumentsContract;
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
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.ScrollView;
import android.widget.Switch;
import android.widget.TextView;
import android.widget.Toast;
import java.io.IOException;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

public final class MainActivity extends Activity implements App.Screen {
    private static final int PICK = 1, NOTIFY = 2, FOLDER = 3;

    private App app;
    private TextView name, seen, notice, hint, stagedText;
    private LinearLayout log, stagedBar;
    private WellView well;
    private float dp;

    private List<Engine.Device> devices = new ArrayList<>();
    private LinearLayout first;
    private Button add;
    private TextView clear;
    private boolean reading;
    private AlertDialog pairing;
    private LinearLayout pairBox;
    private final Map<String, Row> rows = new HashMap<>();

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        app = App.of(this);
        if (Build.VERSION.SDK_INT >= 33) setRecentsScreenshotEnabled(false); // no file names in the app switcher
        dp = getResources().getDisplayMetrics().density;
        build();
        if (b == null) shared(getIntent());
    }

    @Override protected void onNewIntent(Intent i) { super.onNewIntent(i); setIntent(i); shared(i); }

    @Override protected void onStart() {
        super.onStart();
        app.show(this);
        if (app.engine == null) { notice(app.fatal); return; }
        devices(app.engine.devices());
        notice(app.notice);
        me();
        stage(app.staged);
        for (Engine.Transfer t : new ArrayList<>(app.jobs.values())) row(t);
        well.setJobs(app.jobs.values());
        pair(app.pair);
    }

    @Override protected void onStop() { app.hide(); super.onStop(); }

    @Override protected void onDestroy() { if (pairing != null) pairing.dismiss(); super.onDestroy(); }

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
        add = button("Pair", false);
        add.setContentDescription("Pair a device");
        Button prefs = button("Settings", false);
        add.setOnClickListener(v -> startPairing());
        prefs.setOnClickListener(v -> settings());
        LinearLayout.LayoutParams gap = lp(WRAP, WRAP, 0);
        gap.setMarginEnd(px(8));
        head.addView(add, gap);
        head.addView(prefs);
        root.addView(head);

        notice = text("", 15, R.color.ink, false);
        notice.setBackgroundColor(getColor(R.color.sheet));
        notice.setPadding(px(20), px(12), px(20), px(12));
        notice.setVisibility(View.GONE);
        root.addView(notice, lp(FILL, WRAP, 0));

        FrameLayout middle = new FrameLayout(this);
        well = new WellView(this, this::choose);
        middle.addView(well);
        first = new LinearLayout(this);
        first.setOrientation(LinearLayout.VERTICAL);
        first.setGravity(Gravity.CENTER);
        first.setPadding(px(40), 0, px(40), 0);
        ImageView worm = new ImageView(this);
        worm.setImageResource(R.mipmap.icon);
        first.addView(worm, lp(px(120), px(120), 0));
        TextView t1 = text("Pair your first device", 22, R.color.ink, true);
        t1.setGravity(Gravity.CENTER);
        t1.setPadding(0, px(18), 0, px(6));
        first.addView(t1);
        TextView t2 = text("Open Wifihole on your computer or other phone, on this same Wi-Fi. You only do this once.", 16, R.color.soft, false);
        t2.setGravity(Gravity.CENTER);
        t2.setPadding(0, 0, 0, px(20));
        first.addView(t2);
        Button go = button("Pair a device", true);
        go.setOnClickListener(v -> startPairing());
        first.addView(go);
        middle.addView(first);
        root.addView(middle, lp(FILL, 0, 1));

        hint = text("", 15, R.color.soft, false);
        hint.setGravity(Gravity.CENTER);
        hint.setPadding(px(28), px(4), px(28), px(14));
        root.addView(hint, lp(FILL, WRAP, 0));

        stagedBar = new LinearLayout(this);
        stagedBar.setGravity(Gravity.CENTER_VERTICAL);
        stagedBar.setBackgroundColor(getColor(R.color.ink));
        stagedBar.setPadding(px(20), px(4), px(8), px(4));
        stagedText = text("", 15, R.color.paper, true);
        Button unstage = button("Clear", true);
        unstage.setOnClickListener(v -> stage(new ArrayList<>()));
        stagedBar.addView(stagedText, lp(0, WRAP, 1));
        stagedBar.addView(unstage);
        stagedBar.setVisibility(View.GONE);
        root.addView(stagedBar, lp(FILL, WRAP, 0));

        log = new LinearLayout(this);
        log.setOrientation(LinearLayout.VERTICAL);
        LinearLayout list = new LinearLayout(this);
        list.setOrientation(LinearLayout.VERTICAL);
        clear = text("Clear list", 14, R.color.soft, true);
        clear.setGravity(Gravity.CENTER);
        clear.setMinHeight(px(48));
        clear.setOnClickListener(v -> clearList());
        clear.setVisibility(View.GONE);
        ScrollView s = new ScrollView(this) {
            @Override protected void onMeasure(int w, int h) {
                super.onMeasure(w, MeasureSpec.makeMeasureSpec((int) (getResources().getDisplayMetrics().heightPixels * .34f), MeasureSpec.AT_MOST));
            }
        };
        s.setBackgroundColor(getColor(R.color.sheet));
        list.addView(log);
        list.addView(clear, lp(FILL, WRAP, 0));
        s.addView(list);
        root.addView(s, lp(FILL, WRAP, 0));
        setContentView(root);
    }

    private void me() { name.setText(app.engine.name()); hint(); }

    private void hint() {
        if (app.engine == null) return;
        int on = 0;
        for (Engine.Device d : devices) if (d.online) on++;
        seen.setText(devices.isEmpty() ? "Not paired yet" : on == 1 ? "1 device ready" : on + " devices ready");
        hint.setVisibility(devices.isEmpty() ? View.GONE : View.VISIBLE);
        hint.setText(reading ? "Getting your files ready…"
                : on == 0 ? "Your devices aren't on this Wi-Fi right now. Open Wifihole on them."
                : app.staged.isEmpty() ? "Tap a device to send it files." : "Tap the device to send to.");
    }

    // ---- from the engine

    @Override public void devices(List<Engine.Device> d) {
        devices = d;
        well.setDevices(d);
        first.setVisibility(d.isEmpty() ? View.VISIBLE : View.GONE);
        add.setVisibility(d.isEmpty() ? View.GONE : View.VISIBLE);
        hint();
    }

    @Override public void notice(String s) { notice.setText(s); notice.setVisibility(s.isEmpty() ? View.GONE : View.VISIBLE); }

    @Override public void transfer(Engine.Transfer t) { row(t); well.setJobs(app.jobs.values()); }

    // ---- pairing

    private void startPairing() { if (app.engine != null) app.engine.pairStart(); }

    @Override public void pair(Engine.PairState p) {
        if (p.stage.equals("off")) { if (pairing != null) pairing.dismiss(); pairing = null; return; }
        if (pairing == null) {
            pairBox = sheet();
            pairing = dialog(pairBox);
            pairing.setCancelable(false);
            pairing.show();
        }
        LinearLayout l = pairBox;
        l.removeAllViews();
        String title, about;
        switch (p.stage) {
            case "looking": title = "Pair a device"; about = p.found.isEmpty() ? "On your other device, open Wifihole and choose Pair a device too. It will show up here." : "Choose your other device. Its name shows once you're connected."; break;
            case "code": title = "Is this the number on " + p.peer + " too?"; about = "If both screens show the same number, they are talking straight to each other."; break;
            case "waiting": title = "Now confirm on " + p.peer; about = "Choose Yes, pair there as well."; break;
            case "done": title = "Paired with " + p.peer; about = "That's it. From now on, files between them arrive without asking."; break;
            default: title = "Not paired"; about = p.error;
        }
        l.addView(text(title, 20, R.color.ink, true));
        TextView a = text(about, 15, R.color.soft, false);
        a.setPadding(0, px(4), 0, px(14));
        l.addView(a);
        if (p.stage.equals("looking")) for (Engine.Device d : p.found) {
            Button b = button(d.name, false);
            b.setOnClickListener(v -> { b.setEnabled(false); app.engine.pairPick(d.id); });
            LinearLayout.LayoutParams q = lp(FILL, WRAP, 0);
            q.bottomMargin = px(10);
            l.addView(b, q);
        }
        if (p.stage.equals("code") || p.stage.equals("waiting")) {
            TextView c = text(p.code.substring(0, 3) + " " + p.code.substring(3), 46, R.color.ink, true);
            c.setGravity(Gravity.CENTER);
            c.setLetterSpacing(.05f);
            c.setPadding(0, px(8), 0, px(20));
            l.addView(c, lp(FILL, WRAP, 0));
        }
        View.OnClickListener stop = v -> { app.engine.pairStop(); app.pair = new Engine.PairState(); pair(app.pair); };
        View.OnClickListener start = v -> startPairing();
        switch (p.stage) {
            case "code": buttons(l, "No", v -> app.engine.pairConfirm(false), "Yes, pair", v -> app.engine.pairConfirm(true)); break;
            case "done": buttons(l, "Pair another", start, "Done", stop); break;
            case "error": buttons(l, "Close", stop, "Try again", start); break;
            default: buttons(l, "Cancel", stop, null, null);
        }
    }

    private void buttons(LinearLayout l, String a, View.OnClickListener fa, String b, View.OnClickListener fb) {
        LinearLayout r = new LinearLayout(this);
        Button x = button(a, false);
        x.setOnClickListener(fa);
        LinearLayout.LayoutParams p = lp(0, WRAP, 1);
        if (b != null) p.setMarginEnd(px(10));
        r.addView(x, p);
        if (b != null) {
            Button y = button(b, true);
            y.setOnClickListener(fb);
            r.addView(y, lp(0, WRAP, 1));
        }
        l.addView(r, lp(FILL, WRAP, 0));
    }

    // ---- sending

    private void choose(Engine.Device p) {
        if (reading) return;
        if (!p.online) { toast(p.name + " isn't on this Wi-Fi right now. Open Wifihole there first."); app.engine.refresh(); return; }
        if (!app.staged.isEmpty()) { if (send(p.id, app.staged)) stage(new ArrayList<>()); return; }
        app.target = p.id;
        LinearLayout l = sheet();
        TextView t = text("Send to " + p.name, 20, R.color.ink, true);
        t.setPadding(0, 0, 0, px(14));
        l.addView(t);
        Button files = button("Choose files", true), folder = button("Choose a folder", false), close = button("Close", false);
        LinearLayout.LayoutParams gap = lp(FILL, WRAP, 0);
        gap.bottomMargin = px(10);
        l.addView(files, gap);
        l.addView(folder, gap);
        l.addView(close, lp(FILL, WRAP, 0));
        AlertDialog d = dialog(l);
        files.setOnClickListener(v -> {
            d.dismiss();
            open(new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), PICK);
        });
        folder.setOnClickListener(v -> {
            d.dismiss();
            open(new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).putExtra(DocumentsContract.EXTRA_INITIAL_URI,
                    DocumentsContract.buildDocumentUri("com.android.externalstorage.documents", "primary:Documents")), FOLDER);
        });
        close.setOnClickListener(v -> d.dismiss());
        d.show();
    }

    private void open(Intent i, int code) {
        try { startActivityForResult(i, code); } catch (RuntimeException e) { toast("This phone has no file picker. Share files to Wifihole from another app."); }
    }

    private boolean send(String device, List<Outgoing> l) {
        String wrong = app.engine.send(device, l);
        if (wrong != null) toast(wrong);
        app.wake();
        return wrong == null;
    }

    private void toast(String s) { Toast.makeText(this, s, Toast.LENGTH_LONG).show(); }

    @Override protected void onActivityResult(int code, int result, Intent d) {
        super.onActivityResult(code, result, d);
        if (result != RESULT_OK || d == null) return;
        if (code == FOLDER && d.getData() != null) {
            Uri tree = d.getData();
            read(() -> Outgoing.folder(this, tree), app.target);
            return;
        }
        if (code != PICK) return;
        Set<Uri> u = new LinkedHashSet<>();
        clip(d.getClipData(), u);
        if (d.getData() != null) u.add(d.getData());
        read(() -> files(u), app.target);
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
        if (!u.isEmpty()) read(() -> files(u), null);
        else if (s != null) read(() -> new ArrayList<>(List.of(Outgoing.text(this, s.toString()))), null);
    }

    private interface Reader { List<Outgoing> read() throws IOException; }

    private List<Outgoing> files(Set<Uri> uris) {
        List<Outgoing> l = new ArrayList<>();
        for (Uri u : uris) try { l.add(Outgoing.of(this, u)); } catch (IOException | RuntimeException e) { /* counted below */ }
        int bad = uris.size() - l.size();
        if (bad > 0) app.main.post(() -> toast(bad == 1 ? "One file couldn't be opened." : bad + " files couldn't be opened."));
        return l;
    }

    private void read(Reader r, String to) {
        reading = true;
        hint();
        new Thread(() -> {
            List<Outgoing> l = new ArrayList<>();
            String wrong = null;
            try { l = r.read(); } catch (IOException | RuntimeException e) { wrong = "Couldn't open that. " + e.getMessage(); }
            List<Outgoing> got = l;
            String w = wrong;
            app.main.post(() -> {
                reading = false;
                if (w != null) toast(w);
                if (got.isEmpty()) hint();
                else if (to == null || !send(to, got)) stage(got); // keep them ready if the device just left
                hint();
            });
        }, "read").start();
    }

    private void stage(List<Outgoing> l) {
        app.staged = l;
        stagedBar.setVisibility(l.isEmpty() ? View.GONE : View.VISIBLE);
        if (!l.isEmpty()) stagedText.setText(l.size() == 1 ? l.get(0).name + " is ready to send" : l.size() + " files are ready to send");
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
        boolean active = t.state.equals("active"), done = t.state.equals("done"), paused = t.state.equals("paused");
        r.title.setText(t.title);
        r.bar.setVisibility(active || paused ? View.VISIBLE : View.GONE);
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
            s = who + ". " + Engine.size(t.done) + " of " + Engine.size(t.total) + (r.rate > 0 ? ", " + Engine.size((long) r.rate) + "/s" : "");
        } else if (done) s = (t.incoming ? "Received from " : "Sent to ") + t.peer + ". " + Engine.size(t.total);
        else if (paused) s = "Paused at " + Engine.size(t.done) + ". It continues when " + t.peer + " is back on the Wi-Fi.";
        else if (t.state.equals("connecting")) s = who + ". Connecting…";
        else s = t.error.contains(t.peer) ? t.error : who + ". " + t.error;
        r.info.setText(s);
        r.info.setTextColor(getColor(done ? R.color.good : t.state.equals("failed") ? R.color.pull : R.color.soft));
        boolean over = false;
        for (Engine.Transfer j : app.jobs.values()) over |= j.finished();
        clear.setVisibility(over ? View.VISIBLE : View.GONE);
        boolean open = done && t.incoming && !t.saved.isEmpty(), retry = t.finished() && !done && app.engine.canRetry(t.id);
        r.act.setVisibility(open || retry || !t.finished() ? View.VISIBLE : View.GONE);
        r.act.setText(open ? t.saved.size() == 1 ? "Open" : "Show" : retry ? "Retry" : "Cancel");
        r.act.setOnClickListener(v -> {
            if (open) open(t);
            else if (!retry) app.engine.cancel(t.id);
            else { String wrong = app.engine.retry(t.id); if (wrong != null) toast(wrong); }
        });
    }

    /** The list lives in memory only, and this empties it early. */
    private void clearList() {
        for (Engine.Transfer t : new ArrayList<>(app.jobs.values())) if (t.finished()) {
            app.jobs.remove(t.id);
            Row r = rows.remove(t.id);
            if (r != null) log.removeView(r.box);
        }
        clear.setVisibility(View.GONE);
    }

    private void open(Engine.Transfer t) {
        try {
            if (t.saved.size() == 1) {
                Uri u = Uri.parse(t.saved.get(0));
                startActivity(new Intent(Intent.ACTION_VIEW).setDataAndType(u, getContentResolver().getType(u)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION));
                return;
            }
        } catch (RuntimeException e) { toast("No app here opens this kind of file. It's in Downloads, Wifihole."); }
        try { startActivity(new Intent(DownloadManager.ACTION_VIEW_DOWNLOADS)); } catch (RuntimeException e) { toast("It's in Downloads, Wifihole."); }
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
        TextView nl = text("Name of this phone", 14, R.color.soft, false);
        nl.setPadding(0, px(14), 0, 0);
        l.addView(nl);
        EditText e = new EditText(this);
        e.setText(app.engine.name());
        e.setTextColor(getColor(R.color.ink));
        e.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_WORDS);
        e.setFilters(new InputFilter[]{new InputFilter.LengthFilter(40)});
        l.addView(e, lp(FILL, WRAP, 0));
        Switch back = toggle(l, "Receive in the background", "Files can reach you when the app is closed. Android shows a small notification while this is on.", app.background());
        back.setOnCheckedChangeListener((v, on) -> {
            if (on && Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, NOTIFY);
            app.setBackground(on);
        });
        TextView w = text("Received files go to Downloads, Wifihole.", 14, R.color.soft, false);
        l.addView(w);
        AlertDialog[] self = {null};
        if (!devices.isEmpty()) {
            TextView h = text("My devices", 16, R.color.ink, true);
            h.setPadding(0, px(16), 0, px(4));
            l.addView(h);
        }
        for (Engine.Device k : devices) {
            LinearLayout r = new LinearLayout(this);
            r.setGravity(Gravity.CENTER_VERTICAL);
            r.addView(text(k.name, 15, R.color.ink, false), lp(0, WRAP, 1));
            Button b = button("Remove", false);
            b.setOnClickListener(v -> sure("Remove " + k.name + "?", "It can no longer send to or receive from any of your devices.", "Remove", () -> { l.removeView(r); app.engine.remove(k.id); }));
            r.addView(b);
            LinearLayout.LayoutParams q = lp(FILL, WRAP, 0);
            q.bottomMargin = px(6);
            l.addView(r, q);
        }
        if (!devices.isEmpty()) {
            Button f = button("Forget all devices", false);
            f.setOnClickListener(v -> sure("Forget all devices?", "This phone leaves your other devices and must be paired again.", "Forget all", () -> { self[0].dismiss(); app.engine.leave(); }));
            l.addView(f, lp(FILL, WRAP, 0));
        }
        Button ok = button("Done", true);
        LinearLayout.LayoutParams p = lp(FILL, WRAP, 0);
        p.topMargin = px(18);
        l.addView(ok, p);
        AlertDialog d = dialog(l);
        self[0] = d;
        ok.setOnClickListener(v -> d.dismiss());
        d.setOnDismissListener(x -> { String n = e.getText().toString(); if (!n.equals(app.engine.name())) app.engine.setName(n); me(); });
        d.show();
    }

    private void sure(String title, String about, String yes, Runnable f) {
        LinearLayout l = sheet();
        l.addView(text(title, 20, R.color.ink, true));
        TextView a = text(about, 15, R.color.soft, false);
        a.setPadding(0, px(6), 0, px(16));
        l.addView(a);
        AlertDialog d = dialog(l);
        buttons(l, "Keep", v -> d.dismiss(), yes, v -> { d.dismiss(); f.run(); });
        d.show();
    }

    @Override public void onRequestPermissionsResult(int code, String[] p, int[] r) {
        super.onRequestPermissionsResult(code, p, r);
        if (code == NOTIFY && (r.length == 0 || r[0] != PackageManager.PERMISSION_GRANTED))
            toast("Files still arrive, but without notifications you'll only see them when you open Wifihole.");
    }
}
