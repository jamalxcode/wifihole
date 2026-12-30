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
import company.sala.wifihole.core.Engine;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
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

    @Override public long free() { return new StatFs(Environment.getExternalStorageDirectory().getPath()).getAvailableBytes(); }

    @Override public Engine.Part create(List<String> path) throws IOException {
        String name = path.get(path.size() - 1);
        StringBuilder dir = new StringBuilder(Environment.DIRECTORY_DOWNLOADS + "/Wifihole");
        for (String p : path.subList(0, path.size() - 1)) dir.append('/').append(p);
        ContentValues v = new ContentValues();
        v.put(MediaStore.MediaColumns.DISPLAY_NAME, name);
        v.put(MediaStore.MediaColumns.MIME_TYPE, mime(name));
        v.put(MediaStore.MediaColumns.RELATIVE_PATH, dir.toString());
        v.put(MediaStore.MediaColumns.IS_PENDING, 1); // hidden from other apps until it is complete
        Uri u = r.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        if (u == null) throw new IOException("can't create the file");
        return new Pending(u);
    }

    @Override public Engine.Part reopen(String token) throws IOException {
        Pending p = new Pending(Uri.parse(token));
        p.length(); // fails if the user or the system has removed it
        return p;
    }

    @Override public Object saved(String token) { return Uri.parse(token); }

    private final class Pending implements Engine.Part {
        private final Uri u;

        Pending(Uri u) { this.u = u; }

        private ParcelFileDescriptor file(String mode) throws IOException {
            ParcelFileDescriptor f = r.openFileDescriptor(u, mode);
            if (f == null) throw new IOException("can't open the file");
            return f;
        }

        @Override public String token() { return u.toString(); }

        @Override public long length() throws IOException { try (ParcelFileDescriptor f = file("r")) { return Math.max(0, f.getStatSize()); } }

        @Override public InputStream read(long from) throws IOException {
            FileInputStream i = new ParcelFileDescriptor.AutoCloseInputStream(file("r"));
            i.getChannel().position(from);
            return i;
        }

        @Override public OutputStream write(long from) throws IOException {
            FileOutputStream o = new ParcelFileDescriptor.AutoCloseOutputStream(file("rw"));
            o.getChannel().truncate(from);
            o.getChannel().position(from);
            return o;
        }

        @Override public Object commit() throws IOException {
            ContentValues d = new ContentValues();
            d.put(MediaStore.MediaColumns.IS_PENDING, 0);
            if (r.update(u, d, null, null) == 0) throw new IOException("the file is gone");
            return u;
        }

        @Override public void delete() { r.delete(u, null, null); }
    }
}
