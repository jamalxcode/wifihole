package company.sala.wifihole;

import android.content.ContentResolver;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import android.webkit.MimeTypeMap;
import company.sala.wifihole.core.Engine;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;

/** A file picked or shared by the user. The app sees only what was picked, never the rest of the storage. */
final class Outgoing implements Engine.Source {
    private final ContentResolver r;
    private final Uri uri;
    private final File copy;
    private final String name;
    private final long size;

    private Outgoing(ContentResolver r, Uri uri, File copy, String name, long size) { this.r = r; this.uri = uri; this.copy = copy; this.name = name; this.size = size; }

    @Override public String name() { return name; }
    @Override public long size() { return size; }
    @Override public InputStream open() throws IOException { return copy != null ? new FileInputStream(copy) : r.openInputStream(uri); }

    /** Slow for files that don't report their size, so call it off the main thread. */
    static Outgoing of(Context c, Uri u) throws IOException {
        // Only content links: a file:// link from another app could point at Wifihole's own private files.
        if (!ContentResolver.SCHEME_CONTENT.equals(u.getScheme())) throw new IOException("unsupported link");
        ContentResolver r = c.getContentResolver();
        String name = null;
        try (Cursor q = r.query(u, new String[]{OpenableColumns.DISPLAY_NAME}, null, null, null)) {
            if (q != null && q.moveToFirst()) name = q.getString(0);
        } catch (RuntimeException e) { /* some apps don't answer */ }
        String type = r.getType(u);
        if (name == null || name.isEmpty()) name = "File";
        if (name.lastIndexOf('.') <= 0 && type != null) {
            String ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(type);
            if (ext != null) name += "." + ext;
        }
        try (ParcelFileDescriptor f = r.openFileDescriptor(u, "r")) {
            if (f != null && f.getStatSize() >= 0) return new Outgoing(r, u, null, name, f.getStatSize());
        } catch (IOException | RuntimeException e) { /* streamed files are copied below */ }
        File t = temp(c);
        try (InputStream in = r.openInputStream(u); OutputStream out = new FileOutputStream(t)) {
            if (in == null) throw new IOException("can't open " + name);
            byte[] b = new byte[65536];
            for (int k; (k = in.read(b)) > 0; ) out.write(b, 0, k);
        }
        return new Outgoing(r, u, t, name, t.length());
    }

    static Outgoing text(Context c, String s) throws IOException {
        File t = temp(c);
        try (OutputStream o = new FileOutputStream(t)) { o.write(s.getBytes(StandardCharsets.UTF_8)); }
        return new Outgoing(c.getContentResolver(), null, t, "Shared text.txt", t.length());
    }

    private static File temp(Context c) throws IOException {
        File d = new File(c.getCacheDir(), "sending");
        d.mkdirs();
        return File.createTempFile("send", null, d);
    }

    static void clearCache(Context c) {
        File[] l = new File(c.getCacheDir(), "sending").listFiles();
        if (l != null) for (File f : l) f.delete();
    }
}
