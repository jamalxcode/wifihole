package company.sala.wifihole;

import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.net.Uri;
import android.os.Environment;
import android.provider.MediaStore;
import android.webkit.MimeTypeMap;
import company.sala.wifihole.core.Engine;
import java.io.IOException;
import java.io.OutputStream;
import java.util.List;
import java.util.Locale;

/** Saves into Downloads/Wifihole. Android allows this without any storage permission. */
final class Downloads implements Engine.Store {
    private final ContentResolver r;

    Downloads(Context c) { r = c.getContentResolver(); }

    static String mime(String name) {
        int dot = name.lastIndexOf('.');
        String m = dot < 0 ? null : MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substring(dot + 1).toLowerCase(Locale.ROOT));
        return m == null ? "application/octet-stream" : m;
    }

    @Override public Engine.Sink create(List<String> path, String transferId) throws IOException {
        String name = path.get(path.size() - 1);
        StringBuilder dir = new StringBuilder(Environment.DIRECTORY_DOWNLOADS + "/Wifihole");
        for (String p : path.subList(0, path.size() - 1)) dir.append('/').append(p);
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
        v.put(MediaStore.MediaColumns.MIME_TYPE, mime(name));
        v.put(MediaStore.MediaColumns.RELATIVE_PATH, dir.toString());
        v.put(MediaStore.MediaColumns.IS_PENDING, 1);
        Uri u = r.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        if (u == null) throw new IOException("can't create the file");
        OutputStream o;
        try {
            o = r.openOutputStream(u);
            if (o == null) throw new IOException("can't open the file");
        } catch (IOException | RuntimeException e) { r.delete(u, null, null); throw e; }
        return new Engine.Sink() {
            @Override public OutputStream out() { return o; }
            @Override public Object commit() throws IOException {
                o.close();
                ContentValues d = new ContentValues();
                d.put(MediaStore.MediaColumns.IS_PENDING, 0);
                r.update(u, d, null, null);
                return u;
            }
            @Override public void abort() {
                try { o.close(); } catch (IOException e) { /* deleting it anyway */ }
                r.delete(u, null, null);
            }
        };
    }
}
