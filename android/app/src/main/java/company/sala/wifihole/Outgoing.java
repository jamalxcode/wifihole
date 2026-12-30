package company.sala.wifihole;

import android.content.ContentResolver;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.DocumentsContract;
import android.provider.DocumentsContract.Document;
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
import java.util.ArrayList;
import java.util.List;

/** A file picked or shared by the user. The app sees only what was picked, never the rest of the storage. */
final class Outgoing implements Engine.Source {
    private final ContentResolver r;
    private final Uri uri;
    private final File copy;
    private final String name;
    private final long size, time;

    private Outgoing(ContentResolver r, Uri uri, File copy, String name, long size, long time) {
        this.r = r;
        this.uri = uri;
        this.copy = copy;
        this.name = name;
        this.size = size;
        this.time = time;
    }

    @Override public String name() { return name; }
    @Override public long size() { return size; }
    @Override public long time() { return time; }

    @Override public InputStream open(long from) throws IOException {
        FileInputStream i;
        if (copy != null) i = new FileInputStream(copy);
        else {
            ParcelFileDescriptor f = r.openFileDescriptor(uri, "r");
            if (f == null) throw new IOException("can't open " + name);
            i = new ParcelFileDescriptor.AutoCloseInputStream(f);
        }
        if (from > 0) i.getChannel().position(from);
        return i;
    }

    /** Slow for files that don't report their size, so call it off the main thread. */
    static Outgoing of(Context c, Uri u) throws IOException {
        // Only content links: a file:// link from another app could point at Wifihole's own private files.
        if (!ContentResolver.SCHEME_CONTENT.equals(u.getScheme())) throw new IOException("unsupported link");
        ContentResolver r = c.getContentResolver();
        String name = null;
        long time = 0;
        try (Cursor q = r.query(u, null, null, null, null)) {
            if (q != null && q.moveToFirst()) {
                int n = q.getColumnIndex(OpenableColumns.DISPLAY_NAME), t = q.getColumnIndex(Document.COLUMN_LAST_MODIFIED);
                if (n >= 0) name = q.getString(n);
                if (t >= 0 && !q.isNull(t)) time = q.getLong(t);
            }
        } catch (RuntimeException e) { /* some apps don't answer */ }
        String type = r.getType(u);
        if (name == null || name.isEmpty()) name = "File";
        if (name.lastIndexOf('.') <= 0 && type != null) {
            String ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(type);
            if (ext != null) name += "." + ext;
        }
        long size = stat(r, u);
        if (size >= 0) return new Outgoing(r, u, null, name, size, time);
        File t = temp(c);
        try (InputStream in = r.openInputStream(u); OutputStream out = new FileOutputStream(t)) {
            if (in == null) throw new IOException("can't open " + name);
            byte[] b = new byte[65536];
            for (int k; (k = in.read(b)) > 0; ) out.write(b, 0, k);
        }
        return new Outgoing(r, u, t, name, t.length(), time);
    }

    private static long stat(ContentResolver r, Uri u) {
        try (ParcelFileDescriptor f = r.openFileDescriptor(u, "r")) { return f == null ? -1 : f.getStatSize(); } catch (IOException | RuntimeException e) { return -1; }
    }

    /** Everything inside a folder the user picked. */
    static List<Engine.Source> folder(Context c, Uri tree) throws IOException {
        ContentResolver r = c.getContentResolver();
        String id = DocumentsContract.getTreeDocumentId(tree), top = "Folder";
        try (Cursor q = r.query(DocumentsContract.buildDocumentUriUsingTree(tree, id), new String[]{Document.COLUMN_DISPLAY_NAME}, null, null, null)) {
            if (q != null && q.moveToFirst() && q.getString(0) != null) top = q.getString(0);
        }
        List<Engine.Source> l = new ArrayList<>();
        walk(r, tree, id, top, l, 0);
        if (l.isEmpty()) throw new IOException("There are no files in that folder.");
        return l;
    }

    private static void walk(ContentResolver r, Uri tree, String id, String path, List<Engine.Source> to, int depth) throws IOException {
        if (depth > 30) return;
        List<String[]> inside = new ArrayList<>();
        try (Cursor q = r.query(DocumentsContract.buildChildDocumentsUriUsingTree(tree, id),
                new String[]{Document.COLUMN_DOCUMENT_ID, Document.COLUMN_DISPLAY_NAME, Document.COLUMN_MIME_TYPE, Document.COLUMN_LAST_MODIFIED}, null, null, null)) {
            if (q == null) throw new IOException("The folder can't be read.");
            while (q.moveToNext()) {
                String name = path + "/" + q.getString(1);
                if (Document.MIME_TYPE_DIR.equals(q.getString(2))) { inside.add(new String[]{q.getString(0), name}); continue; }
                Uri u = DocumentsContract.buildDocumentUriUsingTree(tree, q.getString(0));
                long size = stat(r, u);
                if (size < 0) throw new IOException(name + " can't be read.");
                to.add(new Outgoing(r, u, null, name, size, q.isNull(3) ? 0 : q.getLong(3)));
                if (to.size() > 20000) throw new IOException("It has more than 20000 files.");
            }
        }
        for (String[] d : inside) walk(r, tree, d[0], d[1], to, depth + 1);
    }

    static Outgoing text(Context c, String s) throws IOException {
        File t = temp(c);
        try (OutputStream o = new FileOutputStream(t)) { o.write(s.getBytes(StandardCharsets.UTF_8)); }
        return new Outgoing(c.getContentResolver(), null, t, "Shared text.txt", t.length(), t.lastModified());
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
