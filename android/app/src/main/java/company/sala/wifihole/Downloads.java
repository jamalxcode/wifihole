package company.sala.wifihole;

import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.net.Uri;
import android.os.Environment;
import android.os.ParcelFileDescriptor;
import android.os.StatFs;
import android.provider.MediaStore;
import android.webkit.MimeTypeMap;
import java.io.IOException;
import java.util.Locale;

/** Saves into Downloads/Wifihole. Android allows this without any storage permission. */
final class Downloads {
    private final ContentResolver r;

    Downloads(Context c) { r = c.getContentResolver(); }

    private static String mime(String name) {
        int dot = name.lastIndexOf('.');
        String m = dot < 0 ? null : MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substring(dot + 1).toLowerCase(Locale.ROOT));
        return m == null ? "application/octet-stream" : m;
    }

    long free() { return new StatFs(Environment.getExternalStorageDirectory().getPath()).getAvailableBytes(); }

    /** Makes a file that stays hidden from other apps until it is complete. */
    String create(String path) throws IOException {
        int cut = path.lastIndexOf('/');
        String name = path.substring(cut + 1), dir = Environment.DIRECTORY_DOWNLOADS + "/Wifihole" + (cut < 0 ? "" : "/" + path.substring(0, cut));
        try {
            return insert(name, dir);
        } catch (IOException | RuntimeException e) {
            // Android gives up after 32 files with the same name, so give this one a different name.
            int dot = name.lastIndexOf('.');
            String stem = dot > 0 ? name.substring(0, dot) : name, ext = dot > 0 ? name.substring(dot) : "";
            return insert(stem + " " + Long.toString(System.currentTimeMillis(), 36) + ext, dir);
        }
    }

    private String insert(String name, String dir) throws IOException {
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
        v.put(MediaStore.MediaColumns.MIME_TYPE, mime(name));
        v.put(MediaStore.MediaColumns.RELATIVE_PATH, dir);
        v.put(MediaStore.MediaColumns.IS_PENDING, 1);
        Uri u = r.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        if (u == null) throw new IOException("can't create the file");
        return u.toString();
    }

    int open(String token, boolean write) throws IOException {
        ParcelFileDescriptor f = r.openFileDescriptor(Uri.parse(token), write ? "rw" : "r");
        if (f == null) throw new IOException("can't open the file");
        return f.detachFd(); // Go closes it
    }

    void commit(String token) throws IOException {
        ContentValues d = new ContentValues();
        d.put(MediaStore.MediaColumns.IS_PENDING, 0);
        if (r.update(Uri.parse(token), d, null, null) == 0) throw new IOException("the file is gone");
    }

    void delete(String token) { try { r.delete(Uri.parse(token), null, null); } catch (RuntimeException e) { /* already gone */ } }
}
