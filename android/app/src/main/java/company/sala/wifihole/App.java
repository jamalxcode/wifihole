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
        void peers(List<Engine.Peer> p);
        void transfer(Engine.Transfer t);
        void notice(String s);
    }

    static final String KEEP = "keep", ASK = "ask", DONE = "done";

    final Handler main = new Handler(Looper.getMainLooper());
    final ExecutorService work = Executors.newSingleThreadExecutor();
    /** Main thread only. Newest last. */
    final Map<String, Engine.Transfer> jobs = new LinkedHashMap<>();
    Engine engine;
    /** Files waiting for the user to choose a device. */
    List<Engine.Source> staged = new ArrayList<>();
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
        n.createNotificationChannel(new NotificationChannel(ASK, "Incoming files", NotificationManager.IMPORTANCE_HIGH));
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

    @Override public void peers(List<Engine.Peer> p) { main.post(() -> { if (screen != null) screen.peers(p); }); }

    @Override public void notice(String s) { main.post(() -> { notice = s; if (screen != null) screen.notice(s); }); }

    @Override public void transfer(Engine.Transfer t) {
        main.post(() -> {
            Engine.Transfer old = jobs.get(t.id);
            if (old != null && old.finished()) return;
            jobs.put(t.id, t);
            List<String> gone = new ArrayList<>();
            for (Engine.Transfer j : jobs.values()) if (j.finished() && jobs.size() - gone.size() > 30) gone.add(j.id);
            for (String g : gone) jobs.remove(g);
            boolean change = old == null || !old.state.equals(t.state);
            if (change) {
                keepAlive();
                boolean moving = false;
                for (Engine.Transfer j : jobs.values()) moving |= j.state.equals("active");
                if (moving) { fast.acquire(); awake.acquire(3_600_000); } else { fast.release(); if (awake.isHeld()) awake.release(); }
                if (screen == null && t.incoming) tell(t);
                if (t.finished() && screen == null) { main.removeCallbacks(rest); main.postDelayed(rest, 5_000); }
            }
            if (screen != null) screen.transfer(t);
        });
    }

    private void tell(Engine.Transfer t) {
        NotificationManager n = getSystemService(NotificationManager.class);
        int id = t.id.hashCode() | 2;
        if (t.state.equals("waiting")) {
            n.notify(id, note(ASK).setContentTitle(t.peer + " wants to send you a file").setContentText(t.title + ", " + Names.size(t.total) + ". Tap to answer.")
                    .setCategory(Notification.CATEGORY_CALL).setTimeoutAfter(120_000).build());
        } else if (t.state.equals("done")) {
            n.notify(id, note(DONE).setContentTitle("Received " + t.title).setContentText("From " + t.peer + ". Saved in Downloads, Wifihole.").build());
        } else n.cancel(id);
    }

    Notification.Builder note(String channel) {
        Intent i = new Intent(this, MainActivity.class).setAction(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        return new Notification.Builder(this, channel).setSmallIcon(R.drawable.ic_note).setColor(getColor(R.color.pull)).setAutoCancel(true)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentIntent(PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
    }

    static App of(Context c) { return (App) c.getApplicationContext(); }
}
