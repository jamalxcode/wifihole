package company.sala.wifihole;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.DownloadManager;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.res.ColorStateList;
import android.graphics.Bitmap;
import android.graphics.Outline;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.provider.DocumentsContract;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Build;
import android.os.Bundle;
import android.text.InputFilter;
import android.text.InputType;
import android.text.TextUtils;
import android.util.Size;
import android.view.Gravity;
import android.view.HapticFeedbackConstants;
import android.view.View;
import android.view.ViewGroup;
import android.view.ViewOutlineProvider;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.RadioButton;
import android.widget.RadioGroup;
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
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

public final class MainActivity extends Activity implements App.Screen {
    private static final int PICK = 1, NOTIFY = 2, FOLDER = 3;

    private App app;
    private TextView name, seen, notice, hint, stagedText, stagedSize;
    private LinearLayout log, stagedBar, stagedPics;
    private WellView well;
    private float dp;

    private List<Engine.Device> devices = new ArrayList<>();
    private LinearLayout first;
    private Button paste;
    private TextView clear;
    private boolean reading;
    private AlertDialog pairing;
    private LinearLayout pairBox;
    /** All paired devices, also the ones that nobody has approved here yet. */
    private List<Engine.Device> everyone = new ArrayList<>();
    private final Set<String> later = new LinkedHashSet<>();
    private AlertDialog asking;
    private View cover;
    private boolean proving;
    private final List<AlertDialog> open = new ArrayList<>();
    private final Map<String, Row> rows = new HashMap<>();
    /** Makes the small pictures. They are never saved. */
    private final ExecutorService art = Executors.newSingleThreadExecutor();
    /** Cancelled, but Undo still works for a few seconds. */
    private final Map<String, Runnable> stopping = new HashMap<>();

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        app = App.of(this);
        if (Build.VERSION.SDK_INT >= 33) setRecentsScreenshotEnabled(false); // no file names in the app switcher
        dp = getResources().getDisplayMetrics().density;
        build();
        Words.turn(getWindow().getDecorView());
        if (b == null) shared(getIntent());
    }

    @Override protected void onNewIntent(Intent i) { super.onNewIntent(i); setIntent(i); shared(i); }

    @Override protected void onStart() {
        super.onStart();
        boolean locked = app.locked(); // before the app counts as open
        app.show(this);
        if (app.engine == null) { notice(app.fatal); return; }
        for (Row r : rows.values()) { r.markTime = 0; r.rate = 0; }
        if (locked) lock();
        devices(app.engine.devices());
        notice(app.notice);
        me();
        stage(app.staged);
        for (Engine.Transfer t : new ArrayList<>(app.jobs.values())) row(t);
        well.setJobs(app.jobs.values());
        pair(app.pair);
    }

    @Override protected void onStop() {
        for (Map.Entry<String, Runnable> e : new ArrayList<>(stopping.entrySet())) { app.main.removeCallbacks(e.getValue()); e.getValue().run(); }
        app.leftAt = android.os.SystemClock.elapsedRealtime();
        app.hide();
        super.onStop();
    }

    @Override public void onWindowFocusChanged(boolean has) { super.onWindowFocusChanged(has); if (has) hint(); } // the clipboard can only be seen now

    @Override protected void onDestroy() { if (pairing != null) pairing.dismiss(); art.shutdownNow(); super.onDestroy(); }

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
        b.setTextSize(16);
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
        name = text("", 22, R.color.ink, true);
        name.setSingleLine();
        name.setEllipsize(TextUtils.TruncateAt.END);
        seen = text("", 15, R.color.soft, false);
        me.addView(name);
        me.addView(seen);
        LinearLayout.LayoutParams wide = lp(0, WRAP, 1);
        wide.setMarginEnd(px(12));
        head.addView(me, wide);
        Button prefs = button(Words.t("Settings"), false);
        prefs.setOnClickListener(v -> settings());
        head.addView(prefs);
        root.addView(head);

        notice = text("", 15, R.color.ink, false);
        notice.setBackgroundColor(getColor(R.color.sheet));
        notice.setPadding(px(20), px(12), px(20), px(12));
        notice.setVisibility(View.GONE);
        root.addView(notice, lp(FILL, WRAP, 0));

        FrameLayout middle = new FrameLayout(this);
        well = new WellView(this, this::choose, this::chooseFolder);
        middle.addView(well);
        first = new LinearLayout(this);
        first.setOrientation(LinearLayout.VERTICAL);
        first.setGravity(Gravity.CENTER);
        first.setPadding(px(40), 0, px(40), 0);
        ImageView worm = new ImageView(this);
        worm.setImageResource(R.mipmap.icon);
        first.addView(worm, lp(px(140), px(140), 0));
        TextView t1 = text(Words.t("Pair your first device"), 22, R.color.ink, true);
        t1.setGravity(Gravity.CENTER);
        t1.setPadding(0, px(18), 0, px(6));
        first.addView(t1);
        TextView t2 = text(Words.t(app.engine != null && app.engine.renewed() ? "Every pair of devices now has a key of its own, so your devices need pairing once more. Update Wifihole on all of them first." : "Open Wifihole on your computer or other phone, on this same Wi-Fi. You only do this once."), 16, R.color.soft, false);
        t2.setGravity(Gravity.CENTER);
        t2.setPadding(0, 0, 0, px(20));
        first.addView(t2);
        Button go = button(Words.t("Pair a device"), true);
        go.setOnClickListener(v -> startPairing());
        first.addView(go);
        middle.addView(first);
        root.addView(middle, lp(FILL, 0, 1));

        hint = text("", 16, R.color.soft, false);
        hint.setGravity(Gravity.CENTER);
        hint.setPadding(px(28), px(2), px(28), px(8));
        root.addView(hint, lp(FILL, WRAP, 0));
        paste = button(Words.t("Paste"), false);
        paste.setOnClickListener(v -> paste());
        LinearLayout.LayoutParams pp = lp(WRAP, WRAP, 0);
        pp.gravity = Gravity.CENTER_HORIZONTAL;
        pp.bottomMargin = px(12);
        root.addView(paste, pp);

        stagedBar = new LinearLayout(this);
        stagedBar.setGravity(Gravity.CENTER_VERTICAL);
        GradientDrawable bar = new GradientDrawable();
        bar.setColor(getColor(R.color.ink));
        bar.setCornerRadius(12 * dp);
        stagedBar.setBackground(bar);
        stagedBar.setPadding(px(12), px(10), px(12), px(10));
        stagedPics = new LinearLayout(this);
        stagedBar.addView(stagedPics);
        LinearLayout words = new LinearLayout(this);
        words.setOrientation(LinearLayout.VERTICAL);
        stagedText = text("", 16, R.color.paper, true);
        stagedText.setSingleLine();
        stagedText.setEllipsize(TextUtils.TruncateAt.MIDDLE);
        stagedSize = text("", 15, R.color.paper, false);
        words.addView(stagedText);
        words.addView(stagedSize);
        LinearLayout.LayoutParams wp = lp(0, WRAP, 1);
        wp.setMarginStart(px(12));
        wp.setMarginEnd(px(8));
        stagedBar.addView(words, wp);
        Button unstage = button(Words.t("Clear"), true);
        GradientDrawable edge = new GradientDrawable();
        edge.setCornerRadius(8 * dp);
        edge.setStroke(px(1.5f), getColor(R.color.paper));
        unstage.setBackground(edge);
        unstage.setOnClickListener(v -> stage(new ArrayList<>()));
        stagedBar.addView(unstage);
        stagedBar.setVisibility(View.GONE);
        LinearLayout.LayoutParams sp = lp(FILL, WRAP, 0);
        sp.setMargins(px(12), 0, px(12), px(12));
        root.addView(stagedBar, sp);

        log = new LinearLayout(this);
        log.setOrientation(LinearLayout.VERTICAL);
        LinearLayout list = new LinearLayout(this);
        list.setOrientation(LinearLayout.VERTICAL);
        clear = text(Words.t("Clear list"), 15, R.color.soft, true);
        clear.setGravity(Gravity.CENTER);
        clear.setMinHeight(px(48));
        clear.setOnClickListener(v -> clearList());
        clear.setVisibility(View.GONE);
        ScrollView s = new ScrollView(this) {
            @Override protected void onMeasure(int w, int h) {
                super.onMeasure(w, MeasureSpec.makeMeasureSpec((int) (getResources().getDisplayMetrics().heightPixels * .38f), MeasureSpec.AT_MOST));
            }
        };
        s.setBackgroundColor(getColor(R.color.sheet));
        list.addView(log);
        list.addView(clear, lp(FILL, WRAP, 0));
        s.addView(list);
        root.addView(s, lp(FILL, WRAP, 0));
        FrameLayout all = new FrameLayout(this);
        all.addView(root);
        cover = cover();
        cover.setVisibility(View.GONE);
        all.addView(cover);
        setContentView(all);
    }

    private void me() { name.setText(app.engine.name()); hint(); }

    private void hint() {
        if (app.engine == null) return;
        int on = 0;
        for (Engine.Device d : devices) if (d.online) on++;
        seen.setText(devices.isEmpty() ? Words.t("Not paired yet") : on == 1 ? Words.t("1 device ready") : Words.t("{0} devices ready", on));
        String s = reading ? Words.t("Getting your files ready…")
                : on == 0 ? Words.t("Your devices aren't on this Wi-Fi right now. Open Wifihole on them.")
                : !app.staged.isEmpty() ? Words.t("Tap the device to send to.")
                : app.prefs().getInt("hints", 3) > 0 ? Words.t("Tap a device to choose files.") : "";
        hint.setText(s);
        hint.setVisibility(devices.isEmpty() || s.isEmpty() ? View.GONE : View.VISIBLE);
        paste.setVisibility(on > 0 && !reading && app.staged.isEmpty() && getSystemService(ClipboardManager.class).hasPrimaryClip() ? View.VISIBLE : View.GONE);
    }

    // ---- from the engine

    @Override public void devices(List<Engine.Device> all) {
        everyone = all;
        List<Engine.Device> d = new ArrayList<>();
        for (Engine.Device x : all) if (!x.ask) d.add(x);
        devices = d;
        well.setDevices(d);
        first.setVisibility(d.isEmpty() ? View.VISIBLE : View.GONE);
        hint();
        askNext();
    }

    @Override public void notice(String s) { notice.setText(Words.e(s)); notice.setVisibility(s.isEmpty() ? View.GONE : View.VISIBLE); }

    @Override public void transfer(Engine.Transfer t, String before) {
        row(t);
        well.setJobs(app.jobs.values());
        if (before.equals(t.state)) return;
        if (t.state.equals("active") && !t.incoming && (before.isEmpty() || before.equals("connecting"))) well.worm(false);
        if (!t.state.equals("done")) return;
        well.ok(t.peerID);
        if (Build.VERSION.SDK_INT >= 30) well.performHapticFeedback(HapticFeedbackConstants.CONFIRM);
        if (t.incoming) { well.worm(true); app.chime(); }
    }

    // ---- the lock

    private View cover() {
        LinearLayout l = new LinearLayout(this);
        l.setOrientation(LinearLayout.VERTICAL);
        l.setGravity(Gravity.CENTER);
        l.setBackgroundColor(getColor(R.color.paper));
        l.setClickable(true); // nothing behind it can be touched
        ImageView worm = new ImageView(this);
        worm.setImageResource(R.mipmap.icon);
        l.addView(worm, lp(px(120), px(120), 0));
        TextView t = text(Words.t("Wifihole is locked"), 20, R.color.ink, true);
        t.setPadding(0, px(16), 0, px(16));
        l.addView(t);
        Button b = button(Words.t("Unlock"), true);
        b.setOnClickListener(v -> unlock());
        l.addView(b);
        return l;
    }

    private void lock() {
        for (AlertDialog d : new ArrayList<>(open)) d.dismiss();
        pairing = null; // comes back after unlocking
        cover.setVisibility(View.VISIBLE);
        cover.setAccessibilityPaneTitle(Words.t("Wifihole is locked"));
        if (!proving) cover.post(this::unlock);
    }

    private void unlock() {
        prove(() -> {
            app.unlocked = true;
            cover.setVisibility(View.GONE);
            pair(app.pair);
            askNext();
        });
    }

    /** Asks for a fingerprint, a face or the phone's own PIN. */
    @SuppressWarnings("deprecation")
    private void prove(Runnable then) {
        if (proving || isFinishing()) return;
        if (!getSystemService(android.app.KeyguardManager.class).isDeviceSecure()) {
            if (app.prefs().getBoolean("lock", false)) { app.prefs().edit().putBoolean("lock", false).apply(); then.run(); } // the phone has no lock any more, so there is nothing to ask for
            else toast(Words.t("Set up a fingerprint or a screen lock on this phone first."));
            return;
        }
        BiometricPrompt.Builder b = new BiometricPrompt.Builder(this).setTitle(Words.t("Unlock Wifihole"));
        if (Build.VERSION.SDK_INT >= 30) b.setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_WEAK | BiometricManager.Authenticators.DEVICE_CREDENTIAL);
        else b.setDeviceCredentialAllowed(true);
        proving = true;
        try {
            b.build().authenticate(new android.os.CancellationSignal(), getMainExecutor(), new BiometricPrompt.AuthenticationCallback() {
                @Override public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult r) { proving = false; then.run(); }
                @Override public void onAuthenticationError(int code, CharSequence s) { proving = false; }
            });
        } catch (RuntimeException e) { proving = false; }
    }

    // ---- a device that another one brought in waits for a yes on this one

    private void askNext() {
        if (asking != null || app.locked() || pairing != null) return;
        Engine.Device found = null;
        for (Engine.Device x : everyone) if (x.ask && !later.contains(x.id)) { found = x; break; }
        if (found == null) return;
        Engine.Device d = found;
        LinearLayout l = sheet();
        String by = d.by.isEmpty() ? Words.t("One of your devices") : Words.iso(d.by);
        l.addView(text(Words.t(d.out ? "Remove “{0}” here too?" : "Is “{0}” yours?", Words.iso(d.name)), 20, R.color.ink, true));
        TextView a = text(d.out ? Words.t("{0} removed it. It's paused until you decide. If you didn't do that yourself, keep it, and remove {0} instead.", by)
                : d.by.isEmpty() ? Words.t("One of your devices added it. Approve it only if it's yours.")
                : Words.t("{0} added it. Approve it only if it's yours. If you don't know it, remove it, and {0} too.", Words.iso(d.by)), 16, R.color.soft, false);
        a.setPadding(0, px(6), 0, px(16));
        l.addView(a);
        AlertDialog x = dialog(l);
        asking = x;
        later.add(d.id); // closing it means later
        buttons(l, Words.t("Remove"), v -> { x.dismiss(); app.engine.remove(d.id); }, Words.t(d.out ? "Keep" : "Approve"), v -> { x.dismiss(); app.engine.approve(d.id); });
        x.setOnDismissListener(v -> { open.remove(x); asking = null; askNext(); });
        x.show();
    }

    // ---- pairing

    private void startPairing() { if (app.engine != null) app.engine.pairStart(); }

    @Override public void pair(Engine.PairState p) {
        if (app.locked()) return;
        if (p.stage.equals("off")) { if (pairing != null) pairing.dismiss(); pairing = null; askNext(); return; }
        if (pairing == null) {
            pairBox = sheet();
            pairing = dialog(pairBox);
            pairing.setCancelable(false);
            pairing.show();
        }
        LinearLayout l = pairBox;
        l.removeAllViews();
        String title, about, who = Words.iso(p.peer);
        switch (p.stage) {
            case "looking": title = Words.t("Pair a device"); about = p.found.isEmpty() ? Words.t("On your other device, open Wifihole and choose Pair a device too. It will show up here.") : Words.t("Choose your other device. Its name shows once you're connected."); break;
            case "code": title = Words.t("Is this the number on {0} too?", who); about = Words.t("If both screens show the same number, they are talking straight to each other."); break;
            case "waiting": title = Words.t("Now confirm on {0}", who); about = Words.t("Choose Yes, pair there as well."); break;
            case "done": title = Words.t("Paired with {0}", who); about = Words.t("That's it. From now on, files between them arrive without asking."); break;
            default: title = Words.t("Not paired"); about = Words.e(p.error);
        }
        l.addView(text(title, 20, R.color.ink, true));
        TextView a = text(about, 16, R.color.soft, false);
        a.setPadding(0, px(4), 0, px(14));
        l.addView(a);
        if (p.stage.equals("looking")) for (Engine.Device d : p.found) {
            Button b = button(Words.t(d.name), false);
            b.setOnClickListener(v -> { b.setEnabled(false); app.engine.pairPick(d.id); });
            LinearLayout.LayoutParams q = lp(FILL, WRAP, 0);
            q.bottomMargin = px(10);
            l.addView(b, q);
        }
        if (p.stage.equals("code") || p.stage.equals("waiting")) {
            TextView c = text(p.code.substring(0, 3) + " " + p.code.substring(3), 46, R.color.ink, true);
            c.setGravity(Gravity.CENTER);
            c.setTextDirection(View.TEXT_DIRECTION_LTR);
            c.setLetterSpacing(.05f);
            c.setPadding(0, px(8), 0, px(20));
            l.addView(c, lp(FILL, WRAP, 0));
        }
        View.OnClickListener stop = v -> { app.engine.pairStop(); app.pair = new Engine.PairState(); pair(app.pair); };
        View.OnClickListener start = v -> startPairing();
        switch (p.stage) {
            case "code": buttons(l, Words.t("No"), v -> app.engine.pairConfirm(false), Words.t("Yes, pair"), v -> app.engine.pairConfirm(true)); break;
            case "done": buttons(l, Words.t("Pair another"), start, Words.t("Done"), stop); break;
            case "error": buttons(l, Words.t("Close"), stop, Words.t("Try again"), start); break;
            default: buttons(l, Words.t("Cancel"), stop, null, null);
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
        if (!p.online) { toast(Words.t("{0} isn't on this Wi-Fi right now. Open Wifihole there first.", Words.iso(p.name))); app.engine.refresh(); return; }
        if (!app.staged.isEmpty()) { if (send(p.id, app.staged)) stage(new ArrayList<>()); return; }
        app.target = p.id;
        open(new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), PICK);
    }

    private void chooseFolder(Engine.Device p) {
        if (reading) return;
        app.target = p.id;
        open(new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE).putExtra(DocumentsContract.EXTRA_INITIAL_URI,
                DocumentsContract.buildDocumentUri("com.android.externalstorage.documents", "primary:Documents")), FOLDER);
    }

    /** What was copied: files, a picture, a link or text. Read only when the button is pressed. */
    private void paste() {
        ClipData c = getSystemService(ClipboardManager.class).getPrimaryClip();
        if (c == null || c.getItemCount() == 0) return;
        Set<Uri> u = new LinkedHashSet<>();
        clip(c, u);
        if (!u.isEmpty()) { read(() -> files(u), null); return; }
        CharSequence s = c.getItemAt(0).coerceToText(this);
        if (s == null || s.toString().trim().isEmpty()) toast(Words.t("There is nothing to paste"));
        else read(() -> new ArrayList<>(List.of(Outgoing.text(this, s.toString()))), null);
    }

    private void open(Intent i, int code) {
        try { startActivityForResult(i, code); } catch (RuntimeException e) { toast(Words.t("This phone has no file picker. Share files to Wifihole from another app.")); }
    }

    private boolean send(String device, List<Outgoing> l) {
        String wrong = app.engine.send(device, l);
        if (wrong != null) toast(wrong);
        else { // the hint goes away after a few sends
            int left = app.prefs().getInt("hints", 3);
            if (left > 0) app.prefs().edit().putInt("hints", left - 1).apply();
        }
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
        if (bad > 0) app.main.post(() -> toast(bad == 1 ? Words.t("One file couldn't be opened.") : Words.t("Files that couldn't be opened: {0}", bad)));
        return l;
    }

    private void read(Reader r, String to) {
        reading = true;
        hint();
        new Thread(() -> {
            List<Outgoing> l = new ArrayList<>();
            String wrong = null;
            try { l = r.read(); } catch (IOException | RuntimeException e) { wrong = Words.t("Couldn't open that.") + " " + Words.e(e.getMessage()); }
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
        stagedPics.removeAllViews();
        if (!l.isEmpty()) {
            long total = 0;
            for (Outgoing o : l) total += o.size;
            stagedText.setText(l.size() == 1 ? l.get(0).name : Words.files(l.size()));
            stagedSize.setText(Engine.size(total));
            for (int i = 0; i < Math.min(3, l.size()); i++) {
                Outgoing o = l.get(i);
                ImageView v = picture(48, R.color.paper);
                v.setImageResource(icon(o.name, 1));
                LinearLayout.LayoutParams p = lp(px(48), px(48), 0);
                if (i > 0) p.setMarginStart(px(-22));
                v.setElevation(i * dp);
                stagedPics.addView(v, p);
                if (!art.isShutdown()) art.execute(() -> show(v, o.picture(px(48)))); // the screen may have closed while the files were read
            }
        }
        hint();
    }

    // ---- small pictures

    private ImageView picture(int size, int back) {
        ImageView v = new ImageView(this);
        GradientDrawable g = new GradientDrawable();
        g.setColor(getColor(back));
        g.setCornerRadius(8 * dp);
        v.setBackground(g);
        v.setPadding(px(size / 4.5f), px(size / 4.5f), px(size / 4.5f), px(size / 4.5f));
        v.setImageTintList(ColorStateList.valueOf(getColor(back == R.color.paper && size == 48 ? R.color.ink : R.color.soft)));
        v.setOutlineProvider(new ViewOutlineProvider() {
            @Override public void getOutline(View w, Outline o) { o.setRoundRect(0, 0, w.getWidth(), w.getHeight(), 8 * dp); }
        });
        v.setClipToOutline(true);
        return v;
    }

    /** Puts the picture in place of the icon. Called from another thread. */
    private void show(ImageView v, Bitmap b) {
        if (b != null) app.main.post(() -> {
            v.setImageTintList(null);
            v.setPadding(0, 0, 0, 0);
            v.setScaleType(ImageView.ScaleType.CENTER_CROP);
            v.setImageBitmap(b);
        });
    }

    private static int icon(String name, int count) {
        if (count > 1) return R.drawable.ic_files;
        String x = name.substring(name.lastIndexOf('.') + 1).toLowerCase(java.util.Locale.ROOT), type = android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(x);
        if (List.of("zip", "rar", "7z", "tar", "gz", "dmg", "iso").contains(x)) return R.drawable.ic_zip;
        if (type == null || name.indexOf('.') < 0) return R.drawable.ic_file;
        if (type.startsWith("image/")) return R.drawable.ic_photo;
        if (type.startsWith("video/")) return R.drawable.ic_film;
        if (type.startsWith("audio/")) return R.drawable.ic_music;
        return type.startsWith("text/") || type.contains("pdf") || type.contains("document") || type.contains("msword") || type.contains("sheet") || type.contains("presentation") ? R.drawable.ic_text : R.drawable.ic_file;
    }

    // ---- the list of transfers

    private final class Row {
        final LinearLayout box = new LinearLayout(MainActivity.this), acts = new LinearLayout(MainActivity.this);
        final TextView title = text("", 16, R.color.ink, true), info = text("", 15, R.color.soft, false);
        final ProgressBar bar = new ProgressBar(MainActivity.this, null, android.R.attr.progressBarStyleHorizontal);
        final ImageView pic = picture(44, R.color.paper);
        String now = "";
        boolean drawn;
        long markTime, markDone;
        double rate;

        Row() {
            box.setGravity(Gravity.CENTER_VERTICAL);
            box.setPadding(px(14), px(6), px(10), px(6));
            LinearLayout.LayoutParams q = lp(px(44), px(44), 0);
            q.setMarginEnd(px(12));
            pic.setImageTintList(ColorStateList.valueOf(getColor(R.color.soft)));
            box.addView(pic, q);
            LinearLayout l = new LinearLayout(MainActivity.this);
            l.setOrientation(LinearLayout.VERTICAL);
            title.setSingleLine();
            title.setEllipsize(TextUtils.TruncateAt.MIDDLE);
            title.setTextAlignment(View.TEXT_ALIGNMENT_VIEW_START);
            info.setTextAlignment(View.TEXT_ALIGNMENT_VIEW_START);
            bar.setMax(1000);
            bar.setProgressTintList(ColorStateList.valueOf(getColor(R.color.go)));
            l.addView(title);
            l.addView(info);
            l.addView(bar, lp(FILL, WRAP, 0));
            LinearLayout.LayoutParams p = lp(0, WRAP, 1);
            p.setMarginEnd(px(10));
            box.addView(l, p);
            box.addView(acts);
        }
    }

    private static String left(double s) {
        if (s < 5) return Words.t("A few seconds left");
        if (s < 55) return Words.t("{0} s left", (int) Math.ceil(s / 5) * 5);
        if (s < 90) return Words.t("About a minute left");
        if (s < 3300) return Words.t("{0} min left", Math.round(s / 60));
        return s < 5400 ? Words.t("About an hour left") : Words.t("{0} h left", Math.round(s / 3600));
    }

    private void row(Engine.Transfer t) {
        if (t == null) return;
        Row r = rows.get(t.id);
        if (r == null) {
            r = new Row();
            r.pic.setImageResource(icon(t.title, t.count));
            rows.put(t.id, r);
            log.addView(r.box, 0);
            while (log.getChildCount() > 30) log.removeViewAt(log.getChildCount() - 1);
        }
        boolean active = t.state.equals("active"), done = t.state.equals("done"), paused = t.state.equals("paused");
        if (!r.drawn && t.count == 1 && t.saved.size() == 1 && (done || !t.incoming)) {
            r.drawn = true;
            ImageView v = r.pic;
            String at = t.saved.get(0);
            Outgoing o = t.incoming ? null : app.engine.picked(at);
            art.execute(() -> {
                if (o != null) { show(v, o.picture(px(44))); return; }
                if (t.incoming) try { show(v, getContentResolver().loadThumbnail(Uri.parse(at), new Size(px(44), px(44)), null)); } catch (IOException | RuntimeException e) { /* it has no picture */ }
            });
        }
        if (t.finished()) { Runnable x = stopping.remove(t.id); if (x != null) app.main.removeCallbacks(x); }
        boolean going = stopping.containsKey(t.id);
        r.title.setText(t.count > 1 && t.title.matches("\\d+ files") ? Words.files(t.count) : t.title);
        r.bar.setVisibility(active || paused ? View.VISIBLE : View.GONE);
        r.bar.setProgress(t.total == 0 ? 1000 : (int) (t.done * 1000 / t.total));
        r.bar.setAlpha(paused ? .5f : 1);
        String peer = Words.iso(t.peer), who = Words.t(t.incoming ? "From {0}" : "To {0}", peer), s;
        if (active) {
            long now = System.currentTimeMillis();
            if (r.markTime == 0) { r.markTime = now; r.markDone = t.done; }
            else if (now - r.markTime > 1000) {
                double v = (t.done - r.markDone) * 1000.0 / (now - r.markTime);
                r.rate = r.rate == 0 ? v : r.rate * .6 + v * .4;
                r.markTime = now;
                r.markDone = t.done;
            }
        }
        double secs = active && r.rate > 0 ? (t.total - t.done) / r.rate : -1;
        if (going) s = Words.t("Stopping…");
        else if (active) s = Words.t("{0} of {1}", Engine.size(t.done), Engine.size(t.total)) + (Words.arabic ? "، " : ", ") + (secs < 0 ? who : left(secs));
        else if (done) s = Words.t(t.incoming ? "{0} from {1}" : "{0} sent to {1}", Engine.size(t.total), peer);
        else if (paused) s = Words.t("Paused at {0}. It continues when {1} is back on the Wi-Fi.", Engine.size(t.done), peer);
        else if (t.state.equals("connecting")) s = who + ". " + Words.t("Connecting…");
        else s = t.error.contains(t.peer) ? Words.e(t.error) : who + ". " + Words.e(t.error);
        r.info.setText(s);
        r.info.setTextColor(getColor(done ? R.color.good : t.state.equals("failed") ? R.color.pull : R.color.soft));
        boolean over = false;
        for (Engine.Transfer j : app.jobs.values()) over |= j.finished();
        clear.setVisibility(over ? View.VISIBLE : View.GONE);
        String want = going ? "Undo" : !t.finished() ? "Cancel" : done ? !t.incoming || t.saved.isEmpty() ? "" : t.saved.size() == 1 ? "Open,Show" : "Show" : app.engine.canRetry(t.id) ? "Retry" : "";
        if (want.equals(r.now)) return; // keep the same buttons while progress ticks, so a tap always lands
        r.now = want;
        r.acts.removeAllViews();
        if (!want.isEmpty()) for (String w : want.split(",")) {
            Button b = button(Words.t(w), false);
            b.setOnClickListener(v -> act(w, t.id));
            b.setTextSize(15);
            b.setPadding(px(11), 0, px(11), 0);
            LinearLayout.LayoutParams p = lp(WRAP, WRAP, 0);
            if (r.acts.getChildCount() > 0) p.setMarginStart(px(6));
            r.acts.addView(b, p);
        }
    }

    private void act(String what, String id) {
        Engine.Transfer t = app.jobs.get(id);
        if (t == null) return;
        switch (what) {
            case "Open": open(t); break;
            case "Show": downloads(); break;
            case "Retry": { String wrong = app.engine.retry(id); if (wrong != null) toast(wrong); break; }
            case "Undo": app.main.removeCallbacks(stopping.remove(id)); row(t); break;
            default:
                Row r = rows.get(id);
                boolean soon = r != null && r.rate > 0 && (t.total - t.done) / r.rate < 10;
                if (t.state.equals("connecting") || t.state.equals("active") && soon) { app.engine.cancel(id); break; } // no time to change your mind
                Runnable x = () -> { stopping.remove(id); app.engine.cancel(id); };
                stopping.put(id, x);
                app.main.postDelayed(x, 5000);
                row(t);
        }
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
            Uri u = Uri.parse(t.saved.get(0));
            startActivity(new Intent(Intent.ACTION_VIEW).setDataAndType(u, getContentResolver().getType(u)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION));
        } catch (RuntimeException e) { toast(Words.t("No app here opens this kind of file. It's in Downloads, Wifihole.")); }
    }

    private void downloads() {
        try { startActivity(new Intent(DownloadManager.ACTION_VIEW_DOWNLOADS)); } catch (RuntimeException e) { toast(Words.t("It's in Downloads, Wifihole.")); }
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
        Words.turn(s);
        AlertDialog d = new AlertDialog.Builder(this).setView(s).create();
        GradientDrawable g = new GradientDrawable();
        g.setColor(getColor(R.color.sheet));
        g.setCornerRadius(16 * dp);
        if (d.getWindow() != null) d.getWindow().setBackgroundDrawable(new android.graphics.drawable.InsetDrawable(g, px(18)));
        open.add(d);
        d.setOnDismissListener(x -> open.remove(d));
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
        TextView t = text(about, 15, R.color.soft, false);
        t.setPadding(0, 0, px(60), px(10));
        l.addView(t);
        return s;
    }

    private void settings() {
        if (app.engine == null) return;
        LinearLayout l = sheet();
        l.addView(text(Words.t("Settings"), 21, R.color.ink, true));
        AlertDialog[] self = {null};
        if (!everyone.isEmpty()) {
            Button m = button(Words.t("My devices") + "  (" + everyone.size() + ")", false);
            m.setOnClickListener(v -> { self[0].dismiss(); mine(); });
            LinearLayout.LayoutParams q = lp(FILL, WRAP, 0);
            q.topMargin = px(14);
            l.addView(m, q);
        }
        TextView nl = text(Words.t("Name of this phone"), 15, R.color.soft, false);
        nl.setPadding(0, px(16), 0, 0);
        l.addView(nl);
        EditText e = new EditText(this);
        e.setText(app.engine.name());
        e.setTextColor(getColor(R.color.ink));
        e.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_WORDS);
        e.setFilters(new InputFilter[]{new InputFilter.LengthFilter(40)});
        l.addView(e, lp(FILL, WRAP, 0));
        Switch back = toggle(l, Words.t("Receive in the background"), Words.t("Files can reach you when the app is closed. Android shows a small notification while this is on."), app.background());
        back.setOnCheckedChangeListener((v, on) -> {
            if (on && Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
                requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, NOTIFY);
            app.setBackground(on);
        });
        Switch lock = toggle(l, Words.t("Lock with fingerprint"), Words.t("Asks for your fingerprint, face or phone PIN to open the app. Files still arrive while it's locked."), app.prefs().getBoolean("lock", false));
        lock.setOnClickListener(v -> { // changing it needs the fingerprint too
            boolean on = lock.isChecked();
            lock.setChecked(!on);
            prove(() -> { app.unlocked = true; app.prefs().edit().putBoolean("lock", on).apply(); lock.setChecked(on); });
        });
        Switch sound = toggle(l, Words.t("Play a soft sound when files arrive"), Words.t("Received files go to Downloads, Wifihole."), !app.prefs().getBoolean("quiet", false));
        sound.setOnCheckedChangeListener((v, on) -> { app.prefs().edit().putBoolean("quiet", !on).apply(); app.chime(); });
        l.addView(text(Words.t("Language"), 16, R.color.ink, true));
        String lang = app.prefs().getString("lang", "");
        RadioGroup g = new RadioGroup(this);
        String[][] all = {{"", Words.t("Same as this phone")}, {"en", "English"}, {"ar", "العربية"}};
        for (String[] a : all) {
            RadioButton b = new RadioButton(this);
            b.setId(View.generateViewId());
            b.setText(a[1]);
            b.setTextSize(16);
            b.setTextColor(getColor(R.color.ink));
            b.setMinHeight(px(48));
            g.addView(b, new RadioGroup.LayoutParams(FILL, WRAP));
            if (a[0].equals(lang)) b.setChecked(true);
            b.setOnClickListener(v -> {
                if (a[0].equals(app.prefs().getString("lang", ""))) return;
                app.prefs().edit().putString("lang", a[0]).apply();
                app.speak();
                self[0].dismiss();
                recreate();
            });
        }
        l.addView(g);
        TextView ut = text(Words.t("Updates"), 16, R.color.ink, true);
        ut.setPadding(0, px(8), 0, px(2));
        l.addView(ut);
        TextView us = text(Words.t("Version {0}", app.engine.version()) + "\n" + Words.t("Wifihole uses the internet only when you press this button, to ask GitHub."), 15, R.color.soft, false);
        us.setPadding(0, 0, 0, px(8));
        l.addView(us);
        Button ub = button(Words.t("Check for updates"), false);
        ub.setOnClickListener(v -> checkUpdate(us, ub));
        l.addView(ub, lp(FILL, WRAP, 0));
        Button ok = button(Words.t("Done"), true);
        LinearLayout.LayoutParams p = lp(FILL, WRAP, 0);
        p.topMargin = px(12);
        l.addView(ok, p);
        AlertDialog d = dialog(l);
        self[0] = d;
        ok.setOnClickListener(v -> d.dismiss());
        d.setOnDismissListener(x -> { open.remove(d); String n = e.getText().toString(); if (!n.equals(app.engine.name())) app.engine.setName(n); me(); });
        d.show();
    }

    private void checkUpdate(TextView say, Button b) {
        b.setEnabled(false);
        say.setTextColor(getColor(R.color.soft));
        say.setText(Words.t("Checking…"));
        art.execute(() -> {
            org.json.JSONObject n = null;
            String wrong = null;
            try { n = app.engine.checkUpdate(); } catch (Exception e) { wrong = Words.e(String.valueOf(e.getMessage())); }
            org.json.JSONObject found = n;
            String w = wrong;
            app.main.post(() -> {
                b.setEnabled(true);
                if (w != null) { say.setText(w); say.setTextColor(getColor(R.color.pull)); return; }
                if (found == null) { say.setText(Words.t("Version {0} is the newest.", app.engine.version())); return; }
                String notes = found.optString(Words.arabic ? "notesAr" : "notes");
                say.setText(Words.t("Version {0} is available.", found.optString("version")) + (notes.isEmpty() ? "" : "\n" + notes));
                b.setText(Words.t("Update now"));
                b.setOnClickListener(v -> update(say, b));
            });
        });
    }

    private void update(TextView say, Button b) {
        if (app.engine.busy()) { say.setText(Words.e("Wait until the transfers have finished, then update")); return; }
        b.setEnabled(false);
        say.setTextColor(getColor(R.color.soft));
        art.execute(() -> {
            java.io.File f = new java.io.File(getCacheDir(), "update.apk");
            String wrong = null;
            try {
                app.engine.downloadUpdate(f.getPath(), p -> app.main.post(() -> say.setText(Words.t("Downloading {0}%", p))));
                Updated.install(app, f);
            } catch (Exception e) { wrong = Words.e(String.valueOf(e.getMessage())); }
            f.delete();
            String w = wrong;
            app.main.post(() -> {
                b.setEnabled(true);
                say.setText(w == null ? Words.t("Follow Android's question to finish.") : w);
                if (w != null) say.setTextColor(getColor(R.color.pull));
            });
        });
    }

    /** Pairing and removing, apart from the everyday settings. */
    private void mine() {
        LinearLayout l = sheet();
        TextView h = text(Words.t("My devices"), 21, R.color.ink, true);
        h.setPadding(0, 0, 0, px(8));
        l.addView(h);
        AlertDialog[] self = {null};
        for (Engine.Device k : everyone) {
            LinearLayout r = new LinearLayout(this);
            r.setGravity(Gravity.CENTER_VERTICAL);
            ImageView i = new ImageView(this);
            i.setImageResource(WellView.icon(k));
            i.setImageTintList(ColorStateList.valueOf(getColor(R.color.ink)));
            LinearLayout.LayoutParams z = lp(px(28), px(28), 0);
            z.setMarginEnd(px(12));
            r.addView(i, z);
            TextView n = text(Words.iso(k.name) + "\n" + (k.out ? Words.t("Paused. Removed by {0}", k.by.isEmpty() ? Words.t("One of your devices") : Words.iso(k.by)) : k.ask ? k.by.isEmpty() ? Words.t("Not approved") : Words.t("Not approved. Added by {0}", Words.iso(k.by)) : Words.t(k.online ? "Ready" : "Away")), 16, R.color.ink, false);
            LinearLayout.LayoutParams w = lp(0, WRAP, 1);
            w.setMarginEnd(px(8));
            r.addView(n, w);
            if (k.ask) {
                Button y = button(Words.t(k.out ? "Keep" : "Approve"), true);
                y.setOnClickListener(v -> { app.engine.approve(k.id); self[0].dismiss(); });
                LinearLayout.LayoutParams yp = lp(WRAP, WRAP, 0);
                yp.setMarginEnd(px(6));
                r.addView(y, yp);
            }
            Button b = button(Words.t("Remove"), false);
            b.setContentDescription(Words.t("Remove {0}", k.name));
            b.setOnClickListener(v -> sure(Words.t("Remove {0}?", Words.iso(k.name)), Words.t("It can no longer send to or receive from any of your devices."), Words.t("Remove"), () -> { l.removeView(r); app.engine.remove(k.id); }));
            r.addView(b);
            LinearLayout.LayoutParams q = lp(FILL, WRAP, 0);
            q.bottomMargin = px(10);
            l.addView(r, q);
        }
        LinearLayout.LayoutParams q = lp(FILL, WRAP, 0);
        q.topMargin = px(8);
        Button more = button(Words.t("Pair another device"), false);
        more.setOnClickListener(v -> { self[0].dismiss(); startPairing(); });
        l.addView(more, q);
        Button f = button(Words.t("Forget all devices"), false);
        f.setTextColor(getColor(R.color.pull));
        f.setOnClickListener(v -> sure(Words.t("Forget all devices?"), Words.t("This phone leaves your other devices and must be paired again."), Words.t("Forget all"), () -> { self[0].dismiss(); app.engine.leave(); }));
        l.addView(f, q);
        Button ok = button(Words.t("Done"), true);
        ok.setOnClickListener(v -> self[0].dismiss());
        l.addView(ok, q);
        self[0] = dialog(l);
        self[0].show();
    }

    private void sure(String title, String about, String yes, Runnable f) {
        LinearLayout l = sheet();
        l.addView(text(title, 20, R.color.ink, true));
        TextView a = text(about, 15, R.color.soft, false);
        a.setPadding(0, px(6), 0, px(16));
        l.addView(a);
        AlertDialog d = dialog(l);
        buttons(l, Words.t("Keep"), v -> d.dismiss(), yes, v -> { d.dismiss(); f.run(); });
        d.show();
    }

    @Override public void onRequestPermissionsResult(int code, String[] p, int[] r) {
        super.onRequestPermissionsResult(code, p, r);
        if (code == NOTIFY && (r.length == 0 || r[0] != PackageManager.PERMISSION_GRANTED))
            toast(Words.t("Files still arrive, but without notifications you'll only see them when you open Wifihole."));
    }
}
