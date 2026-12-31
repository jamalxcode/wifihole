package company.sala.wifihole;

import android.app.Service;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.IBinder;

/** Keeps the app running during a transfer, or all the time if the user switched that on. */
public final class KeepAlive extends Service {
    static KeepAlive now;
    static boolean starting;

    @Override public int onStartCommand(Intent i, int flags, int id) {
        // Android insists that this shows its notification first, even if the work is already over.
        now = this;
        starting = false;
        App app = App.of(this);
        try {
            startForeground(1, app.note(App.KEEP).setAutoCancel(false).setOngoing(true)
                    .setContentTitle(Words.t(app.background() ? "Ready to receive on this Wi-Fi" : "Sending or receiving files")).build(),
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE);
        } catch (RuntimeException e) { stopSelf(); return START_NOT_STICKY; } // Android refuses this at some moments
        if (app.engine == null || !app.background() && !app.engine.busy()) { stopSelf(); return START_NOT_STICKY; }
        app.wake();
        return app.background() ? START_STICKY : START_NOT_STICKY;
    }

    /** Stops when there is nothing left to do. */
    void refresh() {
        App app = App.of(this);
        if (app.engine == null || !app.background() && !app.engine.busy()) { now = null; stopSelf(); }
    }

    @Override public void onDestroy() { if (now == this) now = null; }

    @Override public IBinder onBind(Intent i) { return null; }
}
