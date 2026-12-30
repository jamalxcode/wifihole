package company.sala.wifihole;

import android.app.Application;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.provider.Settings;
import android.util.Log;
import company.sala.wifihole.core.Engine;
import company.sala.wifihole.core.Names;
import java.io.File;
import java.io.IOException;
import java.net.DatagramSocket;
import java.net.Socket;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/** Owns the engine, and decides when it runs. */
public final class App extends Application implements Engine.Events, Engine.Binder {
    interface Screen {
        void devices(List<Engine.Device> d);
        void transfer(Engine.Transfer t);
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
    List<Engine.Source> staged = new ArrayList<>();
    /** The device that a file picker was opened for. */
    String target;
    Engine.PairState pair = new Engine.PairState();
    String notice = "", fatal = "";
    private Screen screen;
    private volatile Network wifi;
    private WifiManager.MulticastLock hear;
    private WifiManager.WifiLock fast;
    private PowerManager.WakeLock awake;
    private final Runnable rest = this::maybeRest;

    @Override public void onCreate() {
        super.onCreate();
        NotificationManager n = getSystemService(NotificationManager.class);
        n.createNotificationChannel(new NotificationChannel(KEEP, "Ready to receive", NotificationManager.IMPORTANCE_MIN));
        n.deleteNotificationChannel("ask"); // from version 1
        n.createNotificationChannel(new NotificationChannel(DONE, "Received files", NotificationManager.IMPORTANCE_DEFAULT));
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
            engine = new Engine(new File(getFilesDir(), "wifihole"), name, "android", new Downloads(this), this, this);
        } catch (Exception e) {
            Log.e("Wifihole", "start", e);
            fatal = "Wifihole couldn't start: " + e.getMessage();
            return;
        }
        Outgoing.clearCache(this);
        getSystemService(ConnectivityManager.class).registerNetworkCallback(
                new NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).addTransportType(NetworkCapabilities.TRANSPORT_ETHERNET).build(),
                new ConnectivityManager.NetworkCallback() {
                    @Override public void onAvailable(Network net) { wifi = net; engine.networkChanged(); }
                    @Override public void onLost(Network net) { if (net.equals(wifi)) { wifi = null; engine.networkChanged(); } }
                });
    }

    // ---- when to run: while open, while a transfer is going, or always if the user chose that

    boolean background() { return getSharedPreferences("app", MODE_PRIVATE).getBoolean("background", false); }

    void setBackground(boolean on) {
        getSharedPreferences("app", MODE_PRIVATE).edit().putBoolean("background", on).apply();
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
            try { engine.start(); } catch (IOException e) { main.post(() -> notice("Couldn't use the network: " + e.getMessage())); }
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
                Log.w("Wifihole", "can't keep running", e);
            }
        }
    }

    // ---- sockets stay on the Wi-Fi, even when mobile data is the phone's default

    @Override public void bind(DatagramSocket s) {
        Network n = wifi;
        if (n != null) try { n.bindSocket(s); } catch (IOException e) { Log.w("Wifihole", "bind", e); }
    }

    @Override public void bind(Socket s) {
        Network n = wifi;
        if (n != null) try { n.bindSocket(s); } catch (IOException e) { Log.w("Wifihole", "bind", e); }
    }

    // ---- news from the engine, moved to the main thread

    @Override public void devices(List<Engine.Device> d) { main.post(() -> { if (screen != null) screen.devices(engine.devices()); }); }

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
            if (screen != null) screen.transfer(t);
        });
    }

    private void tell(Engine.Transfer t) {
        if (t.state.equals("stopped")) return;
        boolean done = t.state.equals("done");
        getSystemService(NotificationManager.class).notify(t.id.hashCode() | 2, note(DONE)
                .setContentTitle(done ? (t.incoming ? "Received " : "Sent ") + t.title : t.title + " didn't finish")
                .setContentText(!done ? t.error : t.incoming ? "From " + t.peer + ". Saved in Downloads, Wifihole." : "To " + t.peer + ".").build());
    }

    Notification.Builder note(String channel) {
        Intent i = new Intent(this, MainActivity.class).setAction(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        return new Notification.Builder(this, channel).setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.pull)).setAutoCancel(true)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentIntent(PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
    }

    static App of(Context c) { return (App) c.getApplicationContext(); }
}
