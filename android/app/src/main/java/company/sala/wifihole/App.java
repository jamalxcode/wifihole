package company.sala.wifihole;

import android.app.Application;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.media.Ringtone;
import android.media.RingtoneManager;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.ParcelFileDescriptor;
import android.os.PowerManager;
import android.provider.Settings;
import java.io.File;
import java.io.IOException;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** Owns the engine, and decides when it runs. */
public final class App extends Application implements Engine.Listener {
    interface Screen {
        void devices(List<Engine.Device> d);
        void transfer(Engine.Transfer t, String before);
        void pair(Engine.PairState p);
        void notice(String s);
    }

    static final String KEEP = "keep", DONE = "done";

    final Handler main = new Handler(Looper.getMainLooper());
    final ExecutorService work = Executors.newSingleThreadExecutor();
    /** Main thread only. Newest last. */
    final Map<String, Engine.Transfer> jobs = new LinkedHashMap<>();
    Engine engine;
    /** Files waiting for the user to choose a device. */
    List<Outgoing> staged = new ArrayList<>();
    /** The device that a file picker was opened for. */
    String target;
    Engine.PairState pair = new Engine.PairState();
    String notice = "", fatal = "";
    /** For the optional lock: whether the person has shown who they are, and when they last left. */
    boolean unlocked;
    long leftAt;
    private Screen screen;
    private volatile Network wifi;
    private long awakeAt;
    private WifiManager.MulticastLock hear;
    private WifiManager.WifiLock fast;
    private PowerManager.WakeLock awake;
    private final Runnable rest = this::maybeRest;

    @Override public void onCreate() {
        super.onCreate();
        speak();
        getSystemService(NotificationManager.class).deleteNotificationChannel("ask"); // from version 1
        WifiManager w = getSystemService(WifiManager.class);
        hear = w.createMulticastLock("wifihole");
        hear.setReferenceCounted(false);
        fast = w.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "wifihole");
        fast.setReferenceCounted(false);
        awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "wifihole:transfer");
        awake.setReferenceCounted(false);
        String name = Settings.Global.getString(getContentResolver(), Settings.Global.DEVICE_NAME);
        if (name == null || name.trim().isEmpty()) name = Build.MODEL;
        try {
            engine = new Engine(this, new File(getFilesDir(), "wifihole").getPath(), name, getResources().getConfiguration().smallestScreenWidthDp >= 600 ? "tablet" : "phone", this);
        } catch (Exception e) {
            fatal = Words.t("Wifihole couldn't start: {0}", e.getMessage());
            return;
        }
        Outgoing.clearCache(this);
        getSystemService(ConnectivityManager.class).registerNetworkCallback(
                new NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).addTransportType(NetworkCapabilities.TRANSPORT_ETHERNET).build(),
                new ConnectivityManager.NetworkCallback() {
                    @Override public void onAvailable(Network net) { wifi = net; work.execute(engine::networkChanged); }
                    @Override public void onLost(Network net) { if (net.equals(wifi)) { wifi = null; work.execute(engine::networkChanged); } }
                });
    }

    /** Uses the chosen language, also for the names that Android's own settings show. */
    void speak() {
        Words.load(this);
        NotificationManager n = getSystemService(NotificationManager.class);
        n.createNotificationChannel(new NotificationChannel(KEEP, Words.t("Ready to receive"), NotificationManager.IMPORTANCE_MIN));
        n.createNotificationChannel(new NotificationChannel(DONE, Words.t("Received files"), NotificationManager.IMPORTANCE_DEFAULT));
    }

    SharedPreferences prefs() { return getSharedPreferences("app", MODE_PRIVATE); }

    /** The phone's own notification sound, so it follows silent mode. */
    void chime() {
        if (prefs().getBoolean("quiet", false)) return;
        try {
            Ringtone r = RingtoneManager.getRingtone(this, RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION));
            if (r != null) r.play();
        } catch (RuntimeException e) { /* no sound chosen */ }
    }

    /** Asks again after half a minute away, which is long enough to pick files. */
    boolean locked() {
        if (!prefs().getBoolean("lock", false)) return false;
        if (unlocked && leftAt > 0 && screen == null && android.os.SystemClock.elapsedRealtime() - leftAt > 30_000) unlocked = false;
        return !unlocked;
    }

    // ---- when to run: while open, while a transfer is going, or always if the user chose that

    boolean background() { return prefs().getBoolean("background", false); }

    void setBackground(boolean on) {
        prefs().edit().putBoolean("background", on).apply();
        keepAlive();
    }

    void show(Screen s) {
        screen = s;
        main.removeCallbacks(rest);
        wake();
        keepAlive();
    }

    void wake() {
        if (engine == null) return;
        hear.acquire();
        work.execute(() -> {
            try { engine.start(); } catch (Exception e) { main.post(() -> notice(Words.t("Couldn't use the network: {0}", Words.e(e.getMessage())))); }
        });
    }

    void hide() {
        screen = null;
        main.postDelayed(rest, 60_000); // long enough to pick files
    }

    boolean onScreen() { return screen != null; }

    private void maybeRest() {
        if (screen != null || engine == null || background() || engine.busy()) return;
        work.execute(engine::stop);
        hear.release();
        keepAlive();
    }

    private void keepAlive() {
        boolean want = engine != null && (background() || engine.busy());
        if (KeepAlive.now != null) KeepAlive.now.refresh();
        else if (want && !KeepAlive.starting) {
            KeepAlive.starting = true;
            try { startForegroundService(new Intent(this, KeepAlive.class)); } catch (RuntimeException e) {
                KeepAlive.starting = false;
            }
        }
    }

    // ---- sockets stay on the Wi-Fi, even when mobile data is the phone's default

    @Override public void bind(int fd) {
        Network n = wifi;
        if (n != null) try (ParcelFileDescriptor f = ParcelFileDescriptor.fromFd(fd)) { n.bindSocket(f.getFileDescriptor()); } catch (IOException e) { /* the engine tries without it too */ }
    }

    // ---- news from the engine, moved to the main thread

    @Override public void devices() { main.post(() -> { if (screen != null) screen.devices(engine.devices()); }); }

    @Override public void notice(String s) { main.post(() -> { notice = s; if (screen != null) screen.notice(s); }); }

    @Override public void pair(Engine.PairState p) { main.post(() -> { pair = p; if (screen != null) screen.pair(p); }); }

    @Override public void transfer(Engine.Transfer t) {
        main.post(() -> {
            Engine.Transfer old = jobs.get(t.id);
            if (old != null && old.seq >= t.seq) return;
            jobs.put(t.id, t);
            List<String> gone = new ArrayList<>();
            for (Engine.Transfer j : jobs.values()) if (j.finished() && jobs.size() - gone.size() > 30) gone.add(j.id);
            for (String g : gone) jobs.remove(g);
            if (old == null || !old.state.equals(t.state)) {
                keepAlive();
                boolean moving = false;
                for (Engine.Transfer j : jobs.values()) moving |= !j.finished();
                if (moving) { fast.acquire(); awake.acquire(3_600_000); } else { fast.release(); if (awake.isHeld()) awake.release(); }
                if (screen == null && t.finished()) {
                    tell(t);
                    main.removeCallbacks(rest);
                    main.postDelayed(rest, 5_000);
                }
            }
            if (t.state.equals("active") && System.currentTimeMillis() - awakeAt > 300_000) { awakeAt = System.currentTimeMillis(); awake.acquire(3_600_000); } // renew for very long transfers
            if (screen != null) screen.transfer(t, old == null ? "" : old.state);
        });
    }

    private void tell(Engine.Transfer t) {
        if (t.state.equals("stopped")) return;
        // Android keeps a history of notifications, so they name neither the file nor the device.
        boolean done = t.state.equals("done");
        getSystemService(NotificationManager.class).notify(t.incoming ? 2 : 3, note(DONE)
                .setContentTitle(Words.t(done ? t.incoming ? "Files received" : "Files sent" : "A transfer didn't finish"))
                .setContentText(Words.t("Open Wifihole to see.")).build());
    }

    Notification.Builder note(String channel) {
        Intent i = new Intent(this, MainActivity.class).setAction(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        return new Notification.Builder(this, channel).setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.go)).setAutoCancel(true)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentIntent(PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
    }

    static App of(Context c) { return (App) c.getApplicationContext(); }
}
