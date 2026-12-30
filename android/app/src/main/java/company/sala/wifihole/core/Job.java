package company.sala.wifihole.core;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardOpenOption;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** One incoming transfer, written down so that it can continue after a break or a restart. */
final class Job {
    static final int TAIL = 1 << 20;
    static final long KEEP = 3L * 24 * 3600 * 1000;

    final List<String> names;
    final List<Long> sizes;
    final List<Object> saved = new ArrayList<>();
    private final Engine.Store store;
    private final File log;
    int next;
    long have;
    Engine.Part part;

    static String key(String sender, List<String> names, List<Long> sizes, List<Long> times) {
        StringBuilder b = new StringBuilder(sender);
        for (int i = 0; i < names.size(); i++) b.append('\n').append(sizes.get(i)).append(' ').append(times.get(i)).append(' ').append(names.get(i));
        return Identity.hex(Identity.sha256(b.toString().getBytes(StandardCharsets.UTF_8)));
    }

    static File log(File dir, String key) { return new File(new File(dir, "incoming"), key.substring(0, 24)); }

    Job(File dir, String key, List<String> names, List<Long> sizes, Engine.Store store) throws IOException {
        this.names = names;
        this.sizes = sizes;
        this.store = store;
        log = log(dir, key);
        log.getParentFile().mkdirs();
        if (!log.exists()) return;
        for (Map<String, Object> l : lines(log)) {
            int i = (int) Json.num(l, "i");
            if (i != next || i >= names.size()) continue;
            if (!Json.str(l, "saved").isEmpty()) {
                saved.add(store.saved(Json.str(l, "saved")));
                have += sizes.get(i);
                next++;
                part = null;
            } else if (!Json.str(l, "part").isEmpty()) {
                try { part = store.reopen(Json.str(l, "part")); } catch (IOException | RuntimeException e) { part = null; }
            }
        }
        if (part != null && (next >= sizes.size() || part.length() > sizes.get(next))) { part.delete(); part = null; }
    }

    private static List<Map<String, Object>> lines(File f) {
        List<Map<String, Object>> l = new ArrayList<>();
        try {
            for (String s : Files.readAllLines(f.toPath(), StandardCharsets.UTF_8)) l.add(Json.object(s));
        } catch (IOException | RuntimeException e) { /* a half-written last line */ }
        return l;
    }

    private void write(String k, String v) throws IOException {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("i", next);
        m.put(k, v);
        Files.write(log.toPath(), (Json.write(m) + "\n").getBytes(StandardCharsets.UTF_8), StandardOpenOption.CREATE, StandardOpenOption.APPEND);
    }

    long offset() throws IOException { return part == null ? 0 : part.length(); }

    /** A fingerprint of the last megabyte before end, to confirm that it is still the same file. */
    static String tail(Engine.Opener o, long end) throws IOException {
        long from = Math.max(0, end - TAIL);
        try (InputStream in = o.open(from)) {
            MessageDigest d = MessageDigest.getInstance("SHA-256");
            byte[] b = new byte[65536];
            for (long left = end - from; left > 0; ) {
                int k = in.read(b, 0, (int) Math.min(left, b.length));
                if (k < 0) throw new IOException("short");
                d.update(b, 0, k);
                left -= k;
            }
            return Identity.hex(d.digest());
        } catch (NoSuchAlgorithmException e) { throw new IOException(e); }
    }

    OutputStream open(long offset) throws IOException {
        if (part == null) {
            part = store.create(Names.path(names.get(next)));
            write("part", part.token());
        }
        return part.write(offset);
    }

    void finish() throws IOException {
        Object o = part.commit();
        write("saved", part.token());
        saved.add(o);
        part = null;
        next++;
    }

    /** Forgets the notes, and with drop also the unfinished file. */
    void end(boolean drop) {
        if (drop && part != null) part.delete();
        log.delete();
    }

    static void drop(File log, Engine.Store store) {
        String p = "";
        for (Map<String, Object> l : lines(log)) p = Json.str(l, "saved").isEmpty() ? Json.str(l, "part") : "";
        if (!p.isEmpty()) try { store.reopen(p).delete(); } catch (IOException | RuntimeException e) { /* already gone */ }
        log.delete();
    }

    static void clean(File dir, Engine.Store store) {
        File[] l = new File(dir, "incoming").listFiles();
        if (l != null) for (File f : l) if (System.currentTimeMillis() - f.lastModified() > KEEP) drop(f, store);
    }
}
