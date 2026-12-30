package company.sala.wifihole.core;

import java.io.DataInputStream;
import java.io.EOFException;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.InterfaceAddress;
import java.net.NetworkInterface;
import java.net.ServerSocket;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.TimeUnit;
import javax.net.ssl.SSLSocket;

/**
 * Wifihole's engine for Android: the same protocol as the Go engine in desktop/core.
 * Plain Java with no Android classes, so the tests can run it against the desktop one.
 */
public final class Engine {
    public static final int PORT = 47810;
    static final int PROTO = 1, CHUNK = 256 << 10, MAX_FILES = 20000, MAX_FRAME = 8 << 20;
    static final int IDLE = 30_000, ASK = 120_000;
    static final long PEER_TTL = 13_000, GAP = 4_000;
    static final String STOPPED = "The transfer stopped. The other device cancelled it or left the Wi-Fi.";

    public static final class Peer {
        public String id, name, os, addr;
        public int port;
        long seen;
        int udp;
    }

    public static final class Transfer implements Cloneable {
        public String id, peer, peerOS, peerID, code = "", title, state, error = "";
        public boolean incoming;
        public List<String> names = new ArrayList<>();
        public int count;
        public long total, done, started;
        public List<Object> saved = new ArrayList<>();

        public boolean finished() { return Arrays.asList("done", "declined", "stopped", "failed").contains(state); }

        Transfer copy() {
            try {
                Transfer t = (Transfer) clone();
                t.names = new ArrayList<>(names);
                t.saved = new ArrayList<>(saved);
                return t;
            } catch (CloneNotSupportedException e) { throw new IllegalStateException(e); }
        }
    }

    public interface Events {
        void peers(List<Peer> p);
        void transfer(Transfer t);
        void notice(String s);
    }

    /** Something to send. */
    public interface Source {
        String name();
        long size();
        InputStream open() throws IOException;
    }

    /** Where received files go. */
    public interface Store {
        Sink create(List<String> path, String transferId) throws IOException;
    }

    public interface Sink {
        OutputStream out();
        Object commit() throws IOException; // returns something the UI can open
        void abort();
    }

    /** Lets Android tie sockets to the Wi-Fi network even when mobile data is the default. */
    public interface Binder {
        void bind(DatagramSocket s);
        void bind(Socket s);
    }

    private static final class Live {
        Transfer t = new Transfer();
        Socket raw;
        BlockingQueue<Integer> answer; // 1 yes, 0 no, 2 the sender went away
        boolean ended;
        long last;
    }

    private static final class Fail extends IOException {
        Fail(String s) { super(s); }
    }

    private final File dir;
    private final Events ev;
    private final Store store;
    private final Binder binder;
    private final String os;
    public final Identity id;
    private final SecureRandom rnd = new SecureRandom();

    private final Map<String, Peer> peers = new LinkedHashMap<>();
    private final Map<String, Live> live = new LinkedHashMap<>();
    private final Map<String, Object> trusted = new LinkedHashMap<>();
    private String name, notice = "";
    private boolean visible = true;
    private int pending;

    private volatile Run run;
    private volatile int[] testTargets;
    private volatile int udpPort = PORT;

    /** One period of being switched on. */
    private static final class Run {
        volatile boolean closed;
        volatile DatagramSocket udp;
        ServerSocket tcp;
    }

    public Engine(File dir, String defaultName, String os, Store store, Binder binder, Events ev) throws Exception {
        this.dir = dir;
        this.os = os;
        this.store = store;
        this.binder = binder;
        this.ev = ev;
        if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("can't create " + dir);
        id = new Identity(dir);
        name = Names.device(defaultName);
        try {
            Map<String, Object> m = Json.object(new String(Files.readAllBytes(new File(dir, "settings.json").toPath()), StandardCharsets.UTF_8));
            if (!Json.str(m, "name").isEmpty()) name = Json.str(m, "name");
            visible = !Boolean.FALSE.equals(m.get("visible"));
            Object t = m.get("trusted");
            if (t instanceof Map) for (Map.Entry<?, ?> e : ((Map<?, ?>) t).entrySet()) trusted.put(e.getKey().toString(), String.valueOf(e.getValue()));
        } catch (IOException | RuntimeException first) { /* first run */ }
    }

    public void testMode(int port, int... targets) { udpPort = port; testTargets = targets; }

    // ---- settings

    private synchronized void save() {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("name", name);
        m.put("visible", visible);
        m.put("trusted", trusted);
        try {
            File tmp = new File(dir, "settings.tmp");
            Files.write(tmp.toPath(), Json.write(m).getBytes(StandardCharsets.UTF_8));
            Files.move(tmp.toPath(), new File(dir, "settings.json").toPath(), StandardCopyOption.REPLACE_EXISTING);
        } catch (IOException e) { /* keeps working from memory */ }
    }

    public synchronized String name() { return name; }
    public synchronized boolean visible() { return visible; }
    public synchronized Map<String, Object> trusted() { return new LinkedHashMap<>(trusted); }
    public synchronized void untrust(String fp) { trusted.remove(fp); save(); }

    public void setName(String n) {
        if (n.trim().isEmpty()) return;
        synchronized (this) { name = Names.device(n); save(); }
        refresh();
    }

    public void setVisible(boolean v) {
        synchronized (this) { visible = v; save(); }
        Run r = run;
        if (r != null) go("visible", () -> shout(r, v ? "hello" : "bye", v));
    }

    // ---- life cycle

    public synchronized boolean running() { return run != null; }

    public synchronized boolean busy() { return !live.isEmpty(); }

    public synchronized void start() throws IOException {
        if (run != null) return;
        Run r = new Run();
        r.udp = openUdp();
        try {
            r.tcp = listen(udpPort);
        } catch (IOException e) {
            try { r.tcp = listen(0); } catch (IOException e2) { r.udp.close(); throw e2; }
        }
        run = r;
        go("listen-udp", () -> listenUdp(r));
        go("listen-tcp", () -> listenTcp(r));
        go("beat", () -> beat(r));
    }

    private static ServerSocket listen(int port) throws IOException {
        ServerSocket s = new ServerSocket();
        try {
            s.setReuseAddress(true);
            s.bind(new InetSocketAddress(InetAddress.getByAddress(new byte[4]), port));
            return s;
        } catch (IOException e) { s.close(); throw e; }
    }

    private DatagramSocket openUdp() throws IOException {
        DatagramSocket s = new DatagramSocket(null);
        try {
            s.setReuseAddress(true);
            s.setBroadcast(true);
            s.bind(new InetSocketAddress(InetAddress.getByAddress(new byte[4]), udpPort));
        } catch (IOException e) { s.close(); throw e; }
        if (binder != null) binder.bind(s);
        return s;
    }

    /** Call when the phone joins or leaves a Wi-Fi network. */
    public void networkChanged() {
        Run r = run;
        if (r == null) return;
        go("rebind", () -> {
            synchronized (r) {
                if (r.closed) return;
                r.udp.close();
                for (int i = 0; i < 10 && !r.closed; i++) {
                    try { r.udp = openUdp(); break; } catch (IOException e) { nap(300); }
                }
            }
            expire();
            if (visible()) shout(r, "hello", true);
        });
    }

    public void stop() {
        Run r;
        List<Socket> open = new ArrayList<>();
        boolean vis;
        synchronized (this) {
            r = run;
            run = null;
            vis = visible;
            for (Live l : live.values()) if (l.raw != null) open.add(l.raw);
            peers.clear();
        }
        if (r == null) return;
        go("stop", () -> {
            if (vis) shout(r, "bye", false);
            r.closed = true;
            for (Socket s : open) close(s);
            synchronized (r) { r.udp.close(); }
            try { r.tcp.close(); } catch (IOException e) { /* closing */ }
        });
    }

    private static void go(String n, Runnable r) {
        Thread t = new Thread(r, "wifihole-" + n);
        t.setDaemon(true);
        t.start();
    }

    private static void nap(long ms) { try { Thread.sleep(ms); } catch (InterruptedException e) { Thread.currentThread().interrupt(); } }

    private static void close(Socket s) { try { s.close(); } catch (IOException e) { /* closing */ } }

    // ---- the "same Wi-Fi only" rule

    private static final String[] SKIP = {"rmnet", "ccmni", "pdp", "dummy", "tun", "tap", "ppp", "wg", "ipsec", "v4-", "clat", "p2p-dev", "docker", "veth", "br-", "aware"};

    /** Networks this phone is directly attached to. Mobile data and VPNs never count. */
    private List<InterfaceAddress> nets() {
        List<InterfaceAddress> out = new ArrayList<>();
        try {
            next:
            for (NetworkInterface n : Collections.list(NetworkInterface.getNetworkInterfaces())) {
                if (!n.isUp() || n.isPointToPoint() || (n.isLoopback() && testTargets == null)) continue;
                String low = n.getName().toLowerCase(Locale.ROOT);
                for (String s : SKIP) if (low.startsWith(s)) continue next;
                for (InterfaceAddress a : n.getInterfaceAddresses())
                    if (a.getAddress() instanceof Inet4Address && a.getNetworkPrefixLength() >= 8 && a.getNetworkPrefixLength() <= 30) out.add(a);
            }
        } catch (IOException | RuntimeException e) { /* no network right now */ }
        return out;
    }

    private static int toInt(InetAddress a) {
        byte[] b = a.getAddress();
        return (b[0] & 255) << 24 | (b[1] & 255) << 16 | (b[2] & 255) << 8 | (b[3] & 255);
    }

    private static InetAddress toAddr(int v) throws IOException {
        return InetAddress.getByAddress(new byte[]{(byte) (v >> 24), (byte) (v >> 16), (byte) (v >> 8), (byte) v});
    }

    static boolean onLan(InetAddress a, List<InterfaceAddress> nets) {
        if (!(a instanceof Inet4Address)) return false;
        for (InterfaceAddress n : nets) {
            int mask = -1 << (32 - n.getNetworkPrefixLength());
            if ((toInt(a) & mask) == (toInt(n.getAddress()) & mask)) return true;
        }
        return false;
    }

    // ---- finding devices

    private byte[] packet(Run r, String type) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("app", "wifihole");
        m.put("v", PROTO);
        m.put("type", type);
        m.put("name", name());
        m.put("os", os);
        m.put("port", r.tcp.getLocalPort());
        m.put("fp", id.fingerprint);
        return Json.write(m).getBytes(StandardCharsets.UTF_8);
    }

    private static boolean tell(Run r, byte[] b, InetAddress to, int port) {
        try { r.udp.send(new DatagramPacket(b, b.length, to, port)); return true; } catch (IOException | RuntimeException e) { return false; }
    }

    private void shout(Run r, String type, boolean wide) {
        byte[] b = packet(r, type);
        List<InterfaceAddress> nets = nets();
        int[] tests = testTargets;
        if (tests != null) for (int p : tests) tell(r, b, InetAddress.getLoopbackAddress(), p);
        // Devices found by the wide search may never hear a broadcast, so keep talking to them directly.
        for (Peer p : peers()) {
            try {
                InetAddress a = InetAddress.getByName(p.addr);
                if (onLan(a, nets)) tell(r, b, a, p.udp);
            } catch (IOException e) { /* expires soon */ }
        }
        for (InterfaceAddress n : nets) {
            if (n.getAddress().isLoopbackAddress()) continue;
            int bits = 32 - n.getNetworkPrefixLength(), me = toInt(n.getAddress()), base = me & (-1 << bits);
            try {
                tell(r, b, toAddr(base | ~(-1 << bits)), PORT);
                if (!wide || bits > 10) continue;
                for (int k = 1; k < (1 << bits) - 1 && !r.closed; k++) {
                    if (base + k != me) tell(r, b, toAddr(base + k), PORT);
                    if (k % 32 == 0) nap(5);
                }
            } catch (IOException e) { /* try the next network */ }
        }
        notice(nets.isEmpty() ? "Not on Wi-Fi. Join your Wi-Fi to see other devices." : "");
    }

    private void notice(String s) {
        synchronized (this) { if (notice.equals(s)) return; notice = s; }
        ev.notice(s);
    }

    private void beat(Run r) {
        for (int i = 0; !r.closed; i++) {
            if (visible()) shout(r, "hello", i == 0);
            else notice(nets().isEmpty() ? "Not on Wi-Fi. Join your Wi-Fi to see other devices." : "");
            expire();
            nap(GAP);
        }
    }

    /** Asks every address directly, for routers that drop broadcasts. */
    public void refresh() {
        Run r = run;
        if (r != null && visible()) go("refresh", () -> shout(r, "hello", true));
    }

    private void expire() {
        List<InterfaceAddress> nets = nets();
        boolean changed;
        synchronized (this) {
            changed = peers.values().removeIf(p -> {
                try {
                    return System.currentTimeMillis() - p.seen > PEER_TTL || !onLan(InetAddress.getByName(p.addr), nets);
                } catch (IOException e) { return true; }
            });
        }
        if (changed) ev.peers(peers());
    }

    public synchronized List<Peer> peers() {
        List<Peer> l = new ArrayList<>(peers.values());
        l.sort((a, b) -> a.name.equals(b.name) ? a.id.compareTo(b.id) : a.name.compareToIgnoreCase(b.name));
        return l;
    }

    private void listenUdp(Run r) {
        byte[] buf = new byte[2048];
        while (!r.closed) {
            DatagramPacket p = new DatagramPacket(buf, buf.length);
            try { r.udp.receive(p); } catch (IOException e) { nap(100); continue; }
            try {
                hear(r, p, Json.object(new String(buf, 0, p.getLength(), StandardCharsets.UTF_8)));
            } catch (RuntimeException e) { /* not one of ours */ }
        }
    }

    private void hear(Run r, DatagramPacket p, Map<String, Object> m) {
        String fp = Json.str(m, "fp"), type = Json.str(m, "type");
        int port = (int) Json.num(m, "port");
        if (!Json.str(m, "app").equals("wifihole") || Json.num(m, "v") != PROTO || fp.length() != 64 || fp.equals(id.fingerprint)
                || port < 1 || port > 65535 || r.closed || !onLan(p.getAddress(), nets())) return;
        String addr = p.getAddress().getHostAddress();
        boolean changed, vis;
        synchronized (this) {
            Peer old = peers.get(fp);
            vis = visible;
            if (type.equals("bye")) {
                changed = old != null && old.addr.equals(addr) && peers.remove(fp) != null;
            } else {
                if (old == null && peers.size() >= 100) return;
                Peer n = new Peer();
                n.id = fp;
                n.name = Names.device(Json.str(m, "name"));
                n.os = osLabel(Json.str(m, "os"));
                n.addr = addr;
                n.port = port;
                n.udp = p.getPort();
                n.seen = System.currentTimeMillis();
                changed = old == null || !old.name.equals(n.name) || !old.addr.equals(addr) || old.port != port;
                peers.put(fp, n);
            }
        }
        if (changed) ev.peers(peers());
        if (type.equals("hello") && vis) tell(r, packet(r, "here"), p.getAddress(), p.getPort());
    }

    private static String osLabel(String s) { return Arrays.asList("mac", "windows", "android", "linux").contains(s) ? s : "other"; }

    // ---- frames

    private static void put(SSLSocket s, Object... kv) throws IOException {
        Map<String, Object> m = new LinkedHashMap<>();
        for (int i = 0; i < kv.length; i += 2) m.put((String) kv[i], kv[i + 1]);
        byte[] b = Json.write(m).getBytes(StandardCharsets.UTF_8);
        if (b.length > MAX_FRAME) throw new Fail("Too many files at once.");
        byte[] o = new byte[b.length + 4];
        o[0] = (byte) (b.length >> 24); o[1] = (byte) (b.length >> 16); o[2] = (byte) (b.length >> 8); o[3] = (byte) b.length;
        System.arraycopy(b, 0, o, 4, b.length);
        s.getOutputStream().write(o);
        s.getOutputStream().flush();
    }

    private static Map<String, Object> get(SSLSocket s, int limit) throws IOException {
        DataInputStream in = new DataInputStream(s.getInputStream());
        int n = in.readInt();
        if (n < 0 || n > limit) throw new IOException("message too large");
        java.io.ByteArrayOutputStream o = new java.io.ByteArrayOutputStream(); // grows with what really arrives
        byte[] b = new byte[Math.min(n, 65536)];
        for (int left = n; left > 0; ) {
            int k = in.read(b, 0, Math.min(left, b.length));
            if (k < 0) throw new EOFException();
            o.write(b, 0, k);
            left -= k;
        }
        try { return Json.object(new String(o.toByteArray(), StandardCharsets.UTF_8)); } catch (RuntimeException e) { throw new IOException(e); }
    }

    /** See matchCode in desktop/core/transfer.go for why both sides see the same number. */
    static String code(String sender, String receiver, byte[] ns, byte[] nr) {
        byte[] h = Identity.sha256(("wifihole-v1|" + sender + "|" + receiver + "|").getBytes(StandardCharsets.US_ASCII), ns, nr);
        long v = (h[0] & 255L) << 24 | (h[1] & 255) << 16 | (h[2] & 255) << 8 | (h[3] & 255);
        return String.format(Locale.US, "%04d", v % 10000);
    }

    private byte[] random(int n) { byte[] b = new byte[n]; rnd.nextBytes(b); return b; }

    // ---- transfers

    private interface Change { void on(Transfer t); }

    private void add(Live l) {
        l.t.id = Identity.hex(random(8));
        l.t.started = System.currentTimeMillis();
        synchronized (this) { live.put(l.t.id, l); }
        ev.transfer(l.t.copy());
    }

    private void update(Live l, Change c) {
        Transfer t;
        synchronized (this) {
            if (l.ended) return;
            c.on(l.t);
            if (l.t.finished()) { l.ended = true; live.remove(l.t.id); }
            t = l.t.copy();
        }
        ev.transfer(t);
    }

    private void end(Live l, String state, String error) { update(l, t -> { t.state = state; t.error = error; }); }

    private void progress(Live l, int n) {
        Transfer t = null;
        synchronized (this) {
            l.t.done += n;
            long now = System.currentTimeMillis();
            if (now - l.last > 150 && !l.ended) { l.last = now; t = l.t.copy(); }
        }
        if (t != null) ev.transfer(t);
    }

    public void cancel(String tid) {
        Live l;
        synchronized (this) { l = live.get(tid); }
        if (l == null) return;
        end(l, "stopped", "You cancelled it.");
        Socket s;
        synchronized (this) { s = l.raw; }
        if (s != null) go("cancel", () -> close(s));
    }

    public void answer(String tid, boolean accept, boolean always) {
        Live l;
        synchronized (this) {
            l = live.get(tid);
            if (l == null || l.answer == null) return;
            if (accept && always) { trusted.put(l.t.peerID, l.t.peer); save(); }
        }
        l.answer.offer(accept ? 1 : 0);
    }

    private static String title(List<String> names) {
        Set<String> top = new LinkedHashSet<>();
        for (String n : names) top.add(Names.path(n).get(0));
        return top.size() > 1 ? names.size() + " files" : top.iterator().next();
    }

    private static void describe(Transfer t, List<String> names, long total) {
        t.title = title(names);
        t.count = names.size();
        t.total = total;
        for (String n : names.subList(0, Math.min(20, names.size()))) t.names.add(String.join("/", Names.path(n)));
    }

    /** Sends to a device that was found earlier. Safe to call from the main thread. */
    public String send(Peer p, List<Source> items) {
        Live l = new Live();
        l.t.peer = p.name;
        l.t.peerOS = p.os;
        l.t.peerID = p.id;
        l.t.state = "connecting";
        List<String> names = new ArrayList<>();
        long total = 0;
        for (Source s : items) { names.add(s.name()); total += s.size(); }
        describe(l.t, names, total);
        add(l);
        go("send", () -> {
            try {
                runSend(l, p, items);
            } catch (Fail e) {
                end(l, "failed", e.getMessage());
            } catch (Exception e) {
                end(l, "failed", STOPPED);
            } finally {
                if (l.raw != null) close(l.raw);
            }
        });
        return l.t.id;
    }

    private void runSend(Live l, Peer p, List<Source> items) throws Exception {
        InetAddress to = InetAddress.getByName(p.addr);
        if (!onLan(to, nets())) throw new Fail("That device is not on this Wi-Fi.");
        Socket raw = new Socket();
        synchronized (this) { if (l.ended) return; l.raw = raw; }
        try {
            if (binder != null) binder.bind(raw);
            raw.connect(new InetSocketAddress(to, p.port), 8000);
        } catch (IOException e) {
            throw new Fail("Couldn't reach " + p.name + ". Check that Wifihole is open there and that a firewall isn't blocking it.");
        }
        SSLSocket s = id.wrap(raw, true);
        s.setSoTimeout(IDLE);
        try { s.startHandshake(); } catch (IOException e) { throw new Fail("Couldn't make a secure connection."); }
        if (!Identity.peer(s).equals(p.id)) throw new Fail("A different device answered, so nothing was sent.");
        byte[] ns = random(32);
        List<Object> files = new ArrayList<>();
        for (Source f : items) {
            Map<String, Object> m = new LinkedHashMap<>();
            m.put("name", f.name());
            m.put("size", f.size());
            files.add(m);
        }
        put(s, "v", PROTO, "name", name(), "os", os, "commit", Identity.hex(Identity.sha256(ns)), "files", files);
        Map<String, Object> m = get(s, 4096);
        if (!Json.str(m, "reason").isEmpty()) { end(l, "declined", reason(Json.str(m, "reason"), p.name)); return; }
        byte[] nr = Identity.unhex(Json.str(m, "nonce"));
        if (nr.length != 32) throw new IOException("bad nonce");
        put(s, "nonce", Identity.hex(ns));
        String code = code(id.fingerprint, p.id, ns, nr);
        update(l, t -> { t.state = "waiting"; t.code = code; });
        s.setSoTimeout(ASK + 15_000);
        m = get(s, 4096);
        if (!Json.yes(m, "accept")) { end(l, "declined", reason(Json.str(m, "reason"), p.name)); return; }
        s.setSoTimeout(IDLE);
        put(s, "go", true);
        update(l, t -> t.state = "active");
        OutputStream out = s.getOutputStream();
        byte[] buf = new byte[CHUNK];
        for (Source f : items) {
            InputStream in;
            try { in = f.open(); } catch (IOException | RuntimeException e) { throw new Fail("Couldn't open " + f.name() + "."); }
            if (in == null) throw new Fail("Couldn't open " + f.name() + ".");
            try {
                for (long left = f.size(); left > 0; ) {
                    int k;
                    try { k = in.read(buf, 0, (int) Math.min(left, buf.length)); } catch (IOException e) { throw new Fail("Couldn't read " + f.name() + "."); }
                    if (k < 0) throw new Fail(f.name() + " changed while it was being sent.");
                    out.write(buf, 0, k);
                    left -= k;
                    progress(l, k);
                }
            } finally { in.close(); }
        }
        out.flush();
        s.setSoTimeout(2 * IDLE);
        m = get(s, 4096);
        if (!Json.yes(m, "done")) throw new Fail(reason(Json.str(m, "reason"), p.name));
        update(l, t -> { t.state = "done"; t.done = t.total; });
        s.close();
    }

    private static String reason(String r, String name) {
        switch (r) {
            case "busy": return name + " has too many requests waiting.";
            case "timeout": return name + " didn't answer in time.";
            case "hidden": return name + " is hidden and isn't accepting files.";
            case "storage": return name + " couldn't save the files. Its storage may be full.";
            case "version": return name + " has a different version of Wifihole. Update both.";
            default: return name + " declined.";
        }
    }

    private void listenTcp(Run r) {
        while (!r.closed) {
            Socket c;
            try { c = r.tcp.accept(); } catch (IOException e) { nap(100); continue; }
            boolean ok = onLan(c.getInetAddress(), nets()); // refused before reading a byte
            synchronized (this) { ok = ok && pending < 6; if (ok) pending++; }
            if (!ok) { close(c); continue; }
            go("receive", () -> {
                boolean[] held = {true};
                try { receive(c, held); } catch (Exception e) { /* already reported */ } finally {
                    release(held);
                    close(c);
                }
            });
        }
    }

    private synchronized void release(boolean[] held) { if (held[0]) { held[0] = false; pending--; } }

    private void receive(Socket raw, boolean[] held) throws Exception {
        SSLSocket s = id.wrap(raw, false);
        s.setSoTimeout(10_000);
        s.startHandshake();
        String fp = Identity.peer(s);
        Map<String, Object> offer = get(s, MAX_FRAME);
        String refuse = "";
        boolean known;
        synchronized (this) {
            known = trusted.containsKey(fp);
            int asking = 0;
            for (Live o : live.values()) if (o.answer != null && o.t.state.equals("waiting")) asking += o.t.peerID.equals(fp) ? 99 : 1;
            if (Json.num(offer, "v") != PROTO) refuse = "version";
            else if (!visible) refuse = "hidden";
            else if (asking >= 3) refuse = "busy";
        }
        if (!refuse.isEmpty()) { put(s, "reason", refuse); s.close(); return; }
        Object fl = offer.get("files");
        if (!(fl instanceof List) || ((List<?>) fl).isEmpty() || ((List<?>) fl).size() > MAX_FILES) return;
        List<String> names = new ArrayList<>();
        List<Long> sizes = new ArrayList<>();
        long sum = 0;
        for (Object o : (List<?>) fl) {
            @SuppressWarnings("unchecked") Map<String, Object> f = (Map<String, Object>) o;
            long z = Json.num(f, "size");
            if (z < 0 || z > 1L << 50) return;
            names.add(Json.str(f, "name"));
            sizes.add(z);
            sum += z;
        }
        if (sum > 1L << 50) return;
        byte[] nr = random(32);
        put(s, "nonce", Identity.hex(nr));
        byte[] ns = Identity.unhex(Json.str(get(s, 4096), "nonce"));
        if (ns.length != 32 || !Identity.hex(Identity.sha256(ns)).equals(Json.str(offer, "commit"))) return;

        Live l = new Live();
        l.raw = raw;
        l.answer = new ArrayBlockingQueue<>(4);
        l.t.incoming = true;
        l.t.peer = Names.device(Json.str(offer, "name"));
        l.t.peerOS = osLabel(Json.str(offer, "os"));
        l.t.peerID = fp;
        l.t.code = code(fp, id.fingerprint, ns, nr);
        l.t.state = known ? "active" : "waiting";
        describe(l.t, names, sum);
        if (known) l.answer.offer(1);
        add(l);
        release(held);
        try {
            take(l, s, names, sizes);
        } catch (Fail e) {
            end(l, "failed", e.getMessage());
        } catch (IOException | RuntimeException e) {
            end(l, "failed", STOPPED);
        }
    }

    private void take(Live l, SSLSocket s, List<String> names, List<Long> sizes) throws Exception {
        // The sender says "go" only after we accept, so anything earlier means it gave up.
        s.setSoTimeout(ASK + 30_000);
        BlockingQueue<Boolean> start = new ArrayBlockingQueue<>(1);
        go("wait", () -> {
            boolean ok = false;
            try { ok = Json.yes(get(s, 4096), "go"); } catch (IOException e) { /* gone */ }
            start.offer(ok);
            if (!ok) l.answer.offer(2);
        });
        Integer a = l.answer.poll(ASK, TimeUnit.MILLISECONDS);
        if (a == null) { put(s, "reason", "timeout"); end(l, "stopped", "No answer in time."); s.close(); return; }
        if (a == 2) { end(l, "stopped", l.t.peer + " cancelled."); return; }
        if (a == 0) { put(s, "reason", "declined"); end(l, "declined", "You declined."); s.close(); return; }
        put(s, "accept", true);
        update(l, t -> t.state = "active");
        if (!Boolean.TRUE.equals(start.poll(IDLE, TimeUnit.MILLISECONDS))) throw new IOException("no start");
        s.setSoTimeout(IDLE);
        InputStream in = s.getInputStream();
        byte[] buf = new byte[CHUNK];
        List<Object> saved = new ArrayList<>();
        for (int i = 0; i < names.size(); i++) {
            Sink sink;
            try { sink = store.create(Names.path(names.get(i)), l.t.id); } catch (IOException | RuntimeException e) { throw new Fail("Couldn't save the file. Storage may be full."); }
            boolean ok = false;
            try {
                OutputStream out = sink.out();
                for (long left = sizes.get(i); left > 0; ) {
                    int k = in.read(buf, 0, (int) Math.min(left, buf.length));
                    if (k < 0) throw new EOFException();
                    try { out.write(buf, 0, k); } catch (IOException e) { throw new Fail("Couldn't save the file. Storage may be full."); }
                    left -= k;
                    progress(l, k);
                }
                try { saved.add(sink.commit()); } catch (IOException e) { throw new Fail("Couldn't save the file. Storage may be full."); }
                ok = true;
            } finally { if (!ok) sink.abort(); }
        }
        put(s, "done", true);
        update(l, t -> { t.state = "done"; t.done = t.total; t.saved = saved; });
        s.close();
    }
}
