package company.sala.wifihole;

import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageInstaller;
import android.os.Build;
import android.widget.Toast;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;

/** Hands a downloaded update to Android, which asks the person, checks that it is signed with the same key, and installs it. */
public final class Updated extends BroadcastReceiver {
    static void install(Context c, File apk) throws IOException {
        PackageInstaller p = c.getPackageManager().getPackageInstaller();
        for (PackageInstaller.SessionInfo old : p.getMySessions()) try { p.abandonSession(old.getSessionId()); } catch (RuntimeException e) { /* already over */ }
        PackageInstaller.SessionParams how = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        how.setAppPackageName(c.getPackageName());
        how.setSize(apk.length());
        int id = p.createSession(how);
        try (PackageInstaller.Session s = p.openSession(id)) {
            try (InputStream in = new FileInputStream(apk); OutputStream out = s.openWrite("app", 0, apk.length())) {
                byte[] b = new byte[131072];
                for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n);
                s.fsync(out);
            }
            // Android fills in its answer, so this one has to be changeable. It can only reach this class.
            Intent i = new Intent(c, Updated.class);
            s.commit(PendingIntent.getBroadcast(c, id, i, PendingIntent.FLAG_UPDATE_CURRENT | (Build.VERSION.SDK_INT >= 31 ? PendingIntent.FLAG_MUTABLE : 0)).getIntentSender());
        } catch (IOException | RuntimeException e) {
            try { p.abandonSession(id); } catch (RuntimeException x) { /* already over */ }
            throw e;
        }
    }

    @SuppressWarnings("deprecation")
    @Override public void onReceive(Context c, Intent i) {
        int is = i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        if (is == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            Intent ask = i.getParcelableExtra(Intent.EXTRA_INTENT);
            if (ask != null) try { c.startActivity(ask.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); return; } catch (RuntimeException e) { /* told below */ }
        } else if (is == PackageInstaller.STATUS_SUCCESS) return;
        Toast.makeText(c, Words.t("The update wasn't installed."), Toast.LENGTH_LONG).show();
    }
}
