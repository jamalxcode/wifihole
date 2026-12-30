package company.sala.wifihole.core;

import java.io.ByteArrayOutputStream;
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
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import javax.net.ssl.SSLSocket;

/**
 * Wifihole's engine for Android: the same protocol as the Go engine in desktop/core, where the
 * reasons behind it are written down. Plain Java with no Android classes, so the tests can run
 * it against the desktop one.
 */
public final class Engine {
    public static final int PORT = 47810;
    static final int PROTO = 2, CHUNK = 256 << 10, MAX_FILES = 20000, MAX_FRAME = 8 << 20, IDLE = 30_000;
    static final long PEER_TTL = 13_000, GAP = 4_000, FRESH = 600_000, WAIT_BACK = 600_000, PAIR_LIMIT = 300_000;

    /** One of my other devices. */
    public static final class Device {
        public final String id, name, os;
        public final boolean online;
        Device(String id, String name, String os, boolean online) { this.id = id; this.name = name; this.os = os; this.online = online; }
    }

    private static final class Peer {
        String id, name, os, addr, key;
        int port, udp;
        long seen, synced;
    }

    public static final class Transfer implements Cloneable {
        /** connecting, active, paused, done, stopped, failed */
        public String id, peer, peerID, title, state = "connecting", error = "";
        public boolean incoming;
        public int count;
        public long seq, total, done, resumed;
        public List<Object> saved = new ArrayList<>();

        public boolean finished() { return state.equals("done") || state.equals("stopped") || state.equals("failed"); }

        Transfer copy() {
            try { return (Transfer) clone(); } catch (CloneNotSupportedException e) { throw new IllegalStateException(e); }
        }
    }

    public static final class PairState {
        /** off, looking, code, waiting, done, error */
        public String stage = "off", peer = "", code = "", error = "";
        public List<Device> found = new ArrayList<>();
    }

    public interface Events {
        void devices(List<Device> d);
        void transfer(Transfer t);
        void pair(PairState p);
        void notice(String s);
    }

    public interface Opener { InputStream open(long from) throws IOException; }

    /** Something to send. */
    public interface Source extends Opener {
        String name();
        long size();
        long time();
    }

    /** Where received files go. */
    public interface Store {
        long free();
        Part create(List<String> path) throws IOException;
        Part reopen(String token) throws IOException;
        Object saved(String token);
    }

    /** A file that is still arriving. */
    public interface Part {
        String token();
        long length() throws IOException;
        InputStream read(long from) throws IOException;
        OutputStream write(long from) throws IOException;
        Object commit() throws IOException;
        void delete();
    }

    /** Lets Android tie sockets to the Wi-Fi network even when mobile data is the default. */
    public interface Binder {
        void bind(DatagramSocket s);
        void bind(Socket s);
    }

    private static final class Live {
        final Transfer t = new Transfer();
        final CountDownLatch over = new CountDownLatch(1);
        volatile Socket raw;
        volatile boolean stop;
        volatile long moved = System.currentTimeMillis();
        boolean ended;
        long last;
        String key = "";
    }

    private static final class Parked { Transfer t; String key; }

    private static final class Outbox { String peer; List<Source> items; }

    /** The connection broke; the transfer can continue later. */
    private static final class Lost extends IOException {
        private static final long serialVersionUID = 1;
        Lost(String s) { super(s); }
    }

    /** Something that trying again by itself won't fix. */
    private static final class Fail extends IOException {
        private static final long serialVersionUID = 1;
        Fail(String s) { super(s); }
    }

    /** A reason given by the other device, or to give to it. */
    private static final class Refusal extends IOException {
        private static final long serialVersionUID = 1;
        final long need;
        Refusal(String reason, long need) { super(reason); this.need = need; }
    }

    private final File dir;
    private final Events ev;
    private final Store store;
    private final Binder binder;
    private final String os;
    private volatile Identity id;

    private Circle circle;
    private final Map<String, Peer> peers = new HashMap<>();
    private final Map<String, Live> live = new HashMap<>();
    private final Map<String, Parked> parked = new HashMap<>();
    private final Map<String, Long> refused = new HashMap<>();
    private final Map<String, Outbox> sent = new HashMap<>();
    private Pairing pairing;
    private String name, notice = "";
    private int pending;
    private long seq;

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
        id = new Identity(dir, false);
        name = Names.device(defaultName);
        try {
            String n = Json.str(Json.object(read("settings.json")), "name");
            if (!n.isEmpty()) name = n;
        } catch (IOException | RuntimeException e) { /* first run */ }
        try { circle = Circle.parse(Json.parse(read("devices.json"))); } catch (IOException | RuntimeException e) { /* nothing paired */ }
    }

    public void testMode(int port, int... targets) { udpPort = port; testTargets = targets; }

    private String read(String f) throws IOException { return new String(Files.readAllBytes(new File(dir, f).toPath()), StandardCharsets.UTF_8); }

    private void write(String f, Object o) {
        try {
            File tmp = new File(dir, f + ".tmp");
            Files.write(tmp.toPath(), Json.write(o).getBytes(StandardCharsets.UTF_8));
            Files.move(tmp.toPath(), new File(dir, f).toPath(), StandardCopyOption.REPLACE_EXISTING);
        } catch (IOException e) { /* keeps working from memory */ }
    }

    private synchronized void saveCircle() { if (circle == null) new File(dir, "devices.json").delete(); else write("devices.json", circle.json()); }

    // ---- my devices

    public synchronized String name() { return name; }

    public void setName(String n) {
        if (n.trim().isEmpty()) return;
        synchronized (this) {
            name = Names.device(n);
            write("settings.json", map("name", name));
            if (circle != null) { circle.members.put(id.fingerprint, new Circle.Member(name, os)); saveCircle(); }
        }
        refresh();
    }

    public synchronized List<Device> devices() {
        List<Device> l = new ArrayList<>();
        if (circle != null) for (Map.Entry<String, Circle.Member> m : circle.members.entrySet())
            if (!m.getKey().equals(id.fingerprint)) l.add(new Device(m.getKey(), m.getValue().name, m.getValue().os, peers.containsKey(m.getKey())));
        l.sort((a, b) -> a.name.equalsIgnoreCase(b.name) ? a.id.compareTo(b.id) : a.name.compareToIgnoreCase(b.name));
        return l;
    }

    /** Drops a device and changes the key, so even a stolen one can't get back in. */
    public void remove(String fp) {
        List<Peer> tell;
        synchronized (this) {
            if (circle == null || fp.equals(id.fingerprint)) return;
            String old = circle.key;
            circle.epoch++;
            circle.key = Circle.newKey();
            circle.remember(old);
            circle.members.remove(fp);
            if (!circle.removed.contains(fp)) circle.removed.add(fp);
            peers.remove(fp);
            saveCircle();
            tell = new ArrayList<>(peers.values());
        }
        ev.devices(devices());
        for (Peer p : tell) go("sync", () -> sync(p));
    }

    /** Forgets every paired device and starts over with a new identity. */
    public void leave() {
        synchronized (this) {
            circle = null;
            saveCircle();
            peers.clear();
            try { id = new Identity(dir, true); } catch (Exception e) { notice("Couldn't start over: " + e.getMessage()); }
        }
        ev.devices(devices());
    }

    private void absorb(Circle o) {
        if (o == null) return;
        boolean changed, out;
        synchronized (this) {
            if (circle == null) return;
            changed = circle.merge(o);
            out = circle.removed.contains(id.fingerprint);
            if (changed && !out) saveCircle();
        }
        if (out) leave();
        else if (changed) ev.devices(devices());
    }

    private synchronized boolean admit(String fp, String key, Map<String, Object> m, String role, String client, String server) {
        byte[] want = Identity.hex(Identity.hmac(key, "member|" + role + "|" + client + "|" + server)).getBytes(StandardCharsets.US_ASCII);
        if (!MessageDigest.isEqual(want, Json.str(m, "proof").getBytes(StandardCharsets.US_ASCII))) return false;
        if (circle == null || circle.removed.contains(fp)) return false;
        if (circle.members.containsKey(fp)) return true;
        if (!key.equals(circle.key)) return false; // a retired key can't bring in new devices
        circle.members.put(fp, new Circle.Member(Names.device(Json.str(m, "name")), Names.os(Json.str(m, "os"))));
        saveCircle();
        return true;
    }

    private synchronized Map<String, Object> circleJson() { return circle == null ? null : circle.json(); }

    // ---- life cycle

    public synchronized boolean running() { return run != null; }

    /** A transfer is going, or waiting for the other device to come back. */
    public synchronized boolean busy() { return !live.isEmpty() || !parked.isEmpty(); }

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
        go("clean", () -> Job.clean(dir, store));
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
            shout(r, "hello", true);
        });
    }

    public void stop() {
        Run r;
        List<Socket> open = new ArrayList<>();
        synchronized (this) {
            r = run;
            run = null;
            for (Live l : live.values()) if (l.raw != null) open.add(l.raw);
        }
        if (r == null) return;
        pairStop();
        go("stop", () -> {
            shout(r, "bye", false);
            r.closed = true;
            synchronized (this) { if (run == null) peers.clear(); }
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

    private static void close(Socket s) { if (s != null) try { s.close(); } catch (IOException e) { /* closing */ } }

    private static long now() { return System.currentTimeMillis(); }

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
            if ((toInt(a) & mask) == (toInt(n.getAddress()) & mask) && (toInt(a) | mask) != -1) return true; // not the broadcast address
        }
        return false;
    }

    // ---- finding devices

    private byte[] packet(Run r, String type) {
        Map<String, Object> m;
        String key;
        synchronized (this) {
            if (circle == null) return null;
            key = circle.key;
            m = map("t", type, "fp", id.fingerprint, "name", name, "os", os, "port", r.tcp.getLocalPort(), "time", now(), "state", circle.digest());
        }
        return Circle.seal(key, Json.write(m).getBytes(StandardCharsets.UTF_8));
    }

    private static boolean tell(Run r, byte[] b, InetAddress to, int port) {
        try { r.udp.send(new DatagramPacket(b, b.length, to, port)); return true; } catch (IOException | RuntimeException e) { return false; }
    }

    private void spread(Run r, byte[] b, boolean wide) {
        List<InterfaceAddress> nets = nets();
        int[] tests = testTargets;
        if (tests != null) for (int p : tests) tell(r, b, InetAddress.getLoopbackAddress(), p);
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
    }

    private void shout(Run r, String type, boolean wide) {
        byte[] b = packet(r, type);
        if (b == null) return; // nothing paired yet: stay silent
        List<InterfaceAddress> nets = nets();
        List<Peer> direct;
        synchronized (this) { direct = new ArrayList<>(peers.values()); }
        for (Peer p : direct) {
            try {
                InetAddress a = InetAddress.getByName(p.addr);
                if (p.udp > 0 && onLan(a, nets)) tell(r, b, a, p.udp);
            } catch (IOException e) { /* expires soon */ }
        }
        spread(r, b, wide);
    }

    private void notice(String s) {
        synchronized (this) { if (notice.equals(s)) return; notice = s; }
        ev.notice(s);
    }

    private void beat(Run r) {
        for (int i = 0; !r.closed; i++) {
            boolean missing;
            List<Socket> stuck = new ArrayList<>();
            synchronized (this) {
                missing = circle != null && peers.size() < circle.members.size() - 1;
                // Java can't time out a write, so a transfer that has been stuck too long is cut off here.
                for (Live l : live.values()) if (l.t.state.equals("active") && now() - l.moved > IDLE + 5000 && l.raw != null) stuck.add(l.raw);
            }
            for (Socket s : stuck) close(s);
            shout(r, "hello", i == 0 || missing && i % 8 == 0);
            notice(nets().isEmpty() ? "Not on Wi-Fi. Join your Wi-Fi to reach your devices." : "");
            expire();
            nap(GAP);
        }
    }

    /** Looks for my devices again, asking every address directly. */
    public void refresh() {
        Run r = run;
        if (r != null) go("refresh", () -> shout(r, "hello", true));
    }

    private void expire() {
        List<InterfaceAddress> nets = nets();
        boolean changed;
        synchronized (this) {
            changed = peers.values().removeIf(p -> {
                try {
                    return now() - p.seen > PEER_TTL || !onLan(InetAddress.getByName(p.addr), nets);
                } catch (IOException e) { return true; }
            });
        }
        if (changed) ev.devices(devices());
    }

    private void listenUdp(Run r) {
        byte[] buf = new byte[4096];
        while (!r.closed) {
            DatagramPacket p = new DatagramPacket(buf, buf.length);
            try { r.udp.receive(p); } catch (IOException e) { nap(100); continue; }
            if (r.closed || !onLan(p.getAddress(), nets())) continue;
            if (buf[0] == '{') try {
                Map<String, Object> m = Json.object(new String(buf, 0, p.getLength(), StandardCharsets.UTF_8));
                if (Json.num(m, "wifihole") == PROTO) { hearPair(r, m, p); continue; }
            } catch (RuntimeException e) { /* a sealed announcement that happens to start like that */ }
            List<String> keys;
            synchronized (this) { keys = circle == null ? new ArrayList<>() : circle.keys(); }
            for (String k : keys) {
                byte[] plain = Circle.unseal(k, buf, p.getLength());
                if (plain == null) continue;
                try { hear(r, Json.object(new String(plain, StandardCharsets.UTF_8)), k, p); } catch (RuntimeException e) { /* damaged */ }
                break;
            }
        }
    }

    private void hear(Run r, Map<String, Object> b, String key, DatagramPacket from) {
        String fp = Json.str(b, "fp"), type = Json.str(b, "t"), addr = from.getAddress().getHostAddress();
        int port = (int) Json.num(b, "port");
        if (fp.length() != 64 || port < 1 || port > 65535) return;
        // An old recording played back must not make this device answer and give itself away.
        boolean fresh = Math.abs(now() - Json.num(b, "time")) < FRESH, changed, need = false;
        Peer p = new Peer();
        synchronized (this) {
            if (circle == null || fp.equals(id.fingerprint) || circle.removed.contains(fp)) return;
            Circle.Member m = circle.members.get(fp), n = new Circle.Member(Names.device(Json.str(b, "name")), Names.os(Json.str(b, "os")));
            if (m == null && !key.equals(circle.key)) return;
            Peer old = peers.get(fp);
            if (type.equals("bye")) {
                changed = old != null && old.addr.equals(addr) && peers.remove(fp) != null;
            } else {
                boolean renamed = m != null && !m.same(n);
                if (renamed) { circle.members.put(fp, n); saveCircle(); }
                p.id = fp;
                p.name = n.name;
                p.os = n.os;
                p.addr = addr;
                p.port = port;
                p.key = key;
                p.seen = now();
                if (fresh) p.udp = from.getPort();
                if (old != null) p.synced = old.synced;
                peers.put(fp, p);
                changed = old == null || renamed;
                need = fresh && now() - p.synced > 10_000 && (!key.equals(circle.key)
                        || !Json.str(b, "state").equals(circle.digest()) && (id.fingerprint.compareTo(fp) < 0 || m == null));
                if (need) p.synced = now();
            }
        }
        if (changed) ev.devices(devices());
        if (type.equals("hello") && fresh) {
            byte[] a = packet(r, "here");
            if (a != null) tell(r, a, from.getAddress(), from.getPort());
        }
        if (need) go("sync", () -> sync(p));
    }

    // ---- connections

    private static Map<String, Object> map(Object... kv) {
        Map<String, Object> m = new LinkedHashMap<>();
        for (int i = 0; i < kv.length; i += 2) if (kv[i + 1] != null) m.put((String) kv[i], kv[i + 1]);
        return m;
    }

    private static byte[] frame(Map<String, Object> m) throws IOException {
        byte[] b = Json.write(m).getBytes(StandardCharsets.UTF_8), o = new byte[b.length + 4];
        if (b.length > MAX_FRAME) throw new Fail("Too many files at once.");
        putInt(o, b.length);
        System.arraycopy(b, 0, o, 4, b.length);
        return o;
    }

    private static void putInt(byte[] o, int n) { o[0] = (byte) (n >> 24); o[1] = (byte) (n >> 16); o[2] = (byte) (n >> 8); o[3] = (byte) n; }

    private static void put(SSLSocket s, Object... kv) throws IOException { s.getOutputStream().write(frame(map(kv))); s.getOutputStream().flush(); }

    private static Map<String, Object> get(SSLSocket s, int limit) throws IOException {
        DataInputStream in = new DataInputStream(s.getInputStream());
        int n = in.readInt();
        if (n < 0 || n > limit) throw new IOException("message too large");
        ByteArrayOutputStream o = new ByteArrayOutputStream(); // grows with what really arrives
        byte[] b = new byte[Math.min(Math.max(n, 1), 65536)];
        for (int left = n; left > 0; ) {
            int k = in.read(b, 0, Math.min(left, b.length));
            if (k < 0) throw new EOFException();
            o.write(b, 0, k);
            left -= k;
        }
        try { return Json.object(new String(o.toByteArray(), StandardCharsets.UTF_8)); } catch (RuntimeException e) { throw new IOException(e); }
    }

    private Socket dial(String addr, int port) throws IOException {
        InetAddress to = InetAddress.getByName(addr);
        if (!onLan(to, nets())) throw new IOException("not on this network");
        // A phone that has just joined the Wi-Fi may not be able to use it yet, so try more than
        // once, and also without tying the connection to the Wi-Fi. The address was checked above.
        IOException why = null;
        for (int i = 0; i < 4; i++) {
            Socket s = new Socket();
            try {
                if (binder != null && i % 2 == 0) binder.bind(s);
                s.connect(new InetSocketAddress(to, port), 2500);
                s.setSoTimeout(10_000);
                return s;
            } catch (IOException e) { close(s); why = e; nap(300); }
        }
        throw why;
    }

    /** Answers the question every listener asks before it shows anything about itself. */
    private static void knock(Socket s, int kind, String key) throws IOException {
        byte[] q = new byte[16], a = new byte[33];
        new DataInputStream(s.getInputStream()).readFully(q);
        a[0] = (byte) kind;
        if (kind == 1) System.arraycopy(Identity.hmac(key, "gate|" + Identity.hex(q)), 0, a, 1, 32);
        s.getOutputStream().write(a);
        s.getOutputStream().flush();
    }

    private SSLSocket connect(Peer p, String kind, Live l) throws IOException {
        Socket raw;
        try { raw = dial(p.addr, p.port); } catch (IOException e) {
            throw new Lost("Couldn't reach " + p.name + ". Check that Wifihole is open there and that a firewall isn't blocking it.");
        }
        if (l != null) l.raw = raw;
        try {
            Identity me = id;
            knock(raw, 1, p.key);
            SSLSocket s = me.wrap(raw, true);
            s.setSoTimeout(10_000);
            s.startHandshake();
            String fp = peerOf(s);
            if (!fp.equals(p.id)) throw new Fail("A different device answered, so nothing was sent.");
            put(s, "v", PROTO, "kind", kind, "name", name(), "os", os, "state", circleJson(),
                    "proof", Identity.hex(Identity.hmac(p.key, "member|c|" + me.fingerprint + "|" + fp)));
            Map<String, Object> m = get(s, MAX_FRAME);
            if (!Json.str(m, "reason").isEmpty()) throw new Refusal(Json.str(m, "reason"), 0);
            if (!admit(fp, p.key, m, "s", me.fingerprint, fp)) throw new Refusal("unpaired", 0);
            absorb(Circle.parse(m.get("state")));
            return s;
        } catch (Fail | Refusal e) { close(raw); throw e; } catch (IOException | RuntimeException e) {
            close(raw);
            throw new Lost("Couldn't make a secure connection to " + p.name + ".");
        }
    }

    private static String peerOf(SSLSocket s) throws IOException {
        try { return Identity.peer(s); } catch (Exception e) { throw new IOException(e); }
    }

    private void sync(Peer p) { try { connect(p, "sync", null).close(); } catch (IOException e) { /* next time */ } }

    private void listenTcp(Run r) {
        while (!r.closed) {
            Socket c;
            try { c = r.tcp.accept(); } catch (IOException e) { nap(100); continue; }
            boolean ok = onLan(c.getInetAddress(), nets()); // refused before reading a byte
            synchronized (this) { ok = ok && pending < 8 && (circle != null || pairing != null); if (ok) pending++; }
            if (!ok) { close(c); continue; }
            go("greet", () -> {
                boolean[] held = {true};
                try { greet(c, held); } catch (IOException | RuntimeException e) { /* gone */ } finally { release(held); close(c); }
            });
        }
    }

    private synchronized void release(boolean[] held) { if (held[0]) { held[0] = false; pending--; } }

    private void greet(Socket raw, boolean[] held) throws IOException {
        raw.setSoTimeout(10_000);
        byte[] q = Circle.random(16), a = new byte[33];
        raw.getOutputStream().write(q);
        raw.getOutputStream().flush();
        new DataInputStream(raw.getInputStream()).readFully(a);
        if (a[0] == 2) {
            Pairing p;
            synchronized (this) { p = pairing; }
            if (p != null) { release(held); pairServe(p, raw); }
            return;
        }
        String key = null;
        List<String> keys;
        synchronized (this) { keys = circle == null ? new ArrayList<>() : circle.keys(); }
        for (String k : keys) if (MessageDigest.isEqual(Identity.hmac(k, "gate|" + Identity.hex(q)), Arrays.copyOfRange(a, 1, 33))) { key = k; break; }
        if (a[0] != 1 || key == null) return;
        Identity me = id;
        SSLSocket s = me.wrap(raw, false);
        s.setSoTimeout(10_000);
        s.startHandshake();
        String fp = peerOf(s);
        Map<String, Object> m = get(s, MAX_FRAME);
        if (Json.num(m, "v") != PROTO) { put(s, "reason", "version"); s.close(); return; }
        if (!admit(fp, key, m, "c", fp, me.fingerprint)) { put(s, "reason", "unpaired"); s.close(); return; }
        put(s, "v", PROTO, "name", name(), "os", os, "state", circleJson(), "proof", Identity.hex(Identity.hmac(key, "member|s|" + fp + "|" + me.fingerprint)));
        absorb(Circle.parse(m.get("state")));
        if (Json.str(m, "kind").equals("send")) { release(held); receive(s, raw, fp, Names.device(Json.str(m, "name"))); }
        s.close();
    }

    // ---- transfers

    private interface Change { void on(Transfer t); }

    private void begin(Live l) {
        Transfer t;
        synchronized (this) { l.t.seq = ++seq; live.put(l.t.id, l); t = l.t.copy(); }
        ev.transfer(t);
    }

    private void update(Live l, Change c) {
        Transfer t;
        synchronized (this) {
            if (l.ended) return;
            c.on(l.t);
            l.t.seq = ++seq;
            if (l.t.finished()) { l.ended = true; if (live.get(l.t.id) == l) live.remove(l.t.id); }
            t = l.t.copy();
        }
        ev.transfer(t);
    }

    private void end(Live l, String state, String error) { update(l, t -> { t.state = state; t.error = error; }); }

    private void progress(Live l, int n) {
        Transfer t = null;
        long now = now();
        l.moved = now;
        synchronized (this) {
            l.t.done += n;
            if (now - l.last > 150 && !l.ended) { l.last = now; l.t.seq = ++seq; t = l.t.copy(); }
        }
        if (t != null) ev.transfer(t);
    }

    private void explain(Live l, Refusal r) {
        String n = l.t.peer;
        switch (r.getMessage()) {
            case "cancelled": end(l, "stopped", n + " cancelled it."); break;
            case "space": end(l, "failed", n + " is short of storage. Free up " + Names.size(r.need) + " there, then retry."); break;
            case "storage": end(l, "failed", n + " couldn't save the files to its storage."); break;
            case "changed": end(l, "failed", "A file changed on " + n + " while it was being sent."); break;
            case "unreadable": end(l, "failed", n + " couldn't read one of the files."); break;
            case "unpaired": end(l, "failed", n + " is no longer paired with this device. Pair them again."); break;
            case "version": end(l, "failed", n + " has a different version of Wifihole. Update both."); break;
            default: end(l, "failed", n + " couldn't take the files.");
        }
    }

    public void cancel(String tid) {
        Live l;
        Parked p;
        synchronized (this) {
            l = live.get(tid);
            p = parked.remove(tid);
            if (p != null) { refused.put(p.key, now()); p.t.seq = ++seq; p.t.state = "stopped"; p.t.error = "You cancelled it."; }
            if (l != null) { l.stop = true; if (l.t.incoming) refused.put(l.key, now()); }
        }
        if (p != null) {
            go("drop", () -> Job.drop(Job.log(dir, p.key), store));
            ev.transfer(p.t.copy());
        }
        if (l == null) return;
        end(l, "stopped", "You cancelled it.");
        go("cancel", () -> { nap(2000); close(l.raw); });
    }

    private static String title(List<String> names) {
        Set<String> top = new LinkedHashSet<>();
        for (String n : names) top.add(Names.path(n).get(0));
        return top.size() > 1 ? names.size() + " files" : top.iterator().next();
    }

    /** Sends to one of my devices. Returns null, or what is wrong. Safe to call from the main thread. */
    public String send(String peer, List<Source> items) { return send(Identity.hex(Circle.random(8)), peer, items); }

    /** Sends the same things again. Whatever already arrived is not sent twice. */
    public String retry(String tid) {
        Outbox o;
        synchronized (this) { o = sent.get(tid); if (o == null || live.containsKey(tid)) return null; }
        return send(tid, o.peer, o.items);
    }

    public synchronized boolean canRetry(String tid) { return sent.containsKey(tid); }

    private String send(String tid, String peer, List<Source> items) {
        Live l = new Live();
        Peer p;
        synchronized (this) {
            p = peers.get(peer);
            if (p == null) {
                Circle.Member m = circle == null ? null : circle.members.get(peer);
                return (m == null ? "That device" : m.name) + " isn't on this Wi-Fi right now. Open Wifihole there first.";
            }
            if (items.size() > MAX_FILES) return "That is " + items.size() + " files. The limit is " + MAX_FILES + ".";
            Outbox o = new Outbox();
            o.peer = peer;
            o.items = items;
            sent.put(tid, o);
        }
        List<String> names = new ArrayList<>();
        for (Source s : items) { names.add(s.name()); l.t.total += s.size(); }
        l.t.id = tid;
        l.t.peer = p.name;
        l.t.peerID = p.id;
        l.t.title = title(names);
        l.t.count = names.size();
        begin(l);
        go("send", () -> { try { runSend(l, p, items); } finally { l.over.countDown(); } });
        return null;
    }

    /** Keeps at it: if the Wi-Fi drops, it waits for the device to return and carries on. */
    private void runSend(Live l, Peer p, List<Source> items) {
        boolean began = false;
        long since = now();
        for (int n = 0; ; n++) {
            boolean[] moved = {false};
            IOException why;
            try {
                attempt(l, p, items, n > 0, moved);
                update(l, t -> { t.state = "done"; t.done = t.total; });
                return;
            } catch (IOException e) { why = e; } catch (RuntimeException e) { why = new Fail("Something went wrong: " + e); } finally { close(l.raw); l.raw = null; }
            if (l.stop) return;
            if (why instanceof Refusal) { explain(l, (Refusal) why); return; }
            if (!(why instanceof Lost)) { end(l, "failed", why.getMessage()); return; }
            if (moved[0]) { began = true; since = now(); }
            if (!began && n >= 2) { end(l, "failed", why.getMessage()); return; }
            if (began) update(l, t -> t.state = "paused");
            long at = now();
            nap(1000);
            while (true) {
                if (l.stop) return;
                Peer q;
                synchronized (this) { q = peers.get(p.id); }
                boolean back = q != null && q.seen > at;
                if (back) p = q;
                if (back || !began && now() - at > 5000) break;
                if (now() - since > WAIT_BACK) { end(l, "failed", p.name + " didn't come back. Retry continues where it stopped."); return; }
                nap(300);
            }
        }
    }

    private void attempt(Live l, Peer p, List<Source> items, boolean again, boolean[] moved) throws IOException {
        SSLSocket s = connect(p, "send", l);
        int at;
        long off;
        try {
            s.setSoTimeout(IDLE);
            List<Object> files = new ArrayList<>();
            for (Source f : items) files.add(map("name", f.name(), "size", f.size(), "time", f.time()));
            put(s, "files", files, "again", again);
            Map<String, Object> m = get(s, 4096);
            if (!Json.str(m, "reason").isEmpty()) throw new Refusal(Json.str(m, "reason"), Json.num(m, "need"));
            at = (int) Json.num(m, "file");
            off = Json.num(m, "offset");
            if (at < 0 || at > items.size() || off < 0 || off > (at == items.size() ? 0 : items.get(at).size()))
                throw new Fail("The other device answered in a way that makes no sense.");
            if (off > 0) {
                boolean same = false;
                try { same = Job.tail(items.get(at), off).equals(Json.str(m, "tail")); } catch (IOException | RuntimeException e) { /* start this file over */ }
                if (!same) off = 0;
            }
            put(s, "go", true, "file", at, "offset", off);
        } catch (Fail | Refusal e) { throw e; } catch (IOException e) { throw new Lost("The connection to " + p.name + " was lost."); }
        long have = off;
        for (Source f : items.subList(0, at)) have += f.size();
        long h = have;
        l.moved = now();
        update(l, t -> { t.state = "active"; t.error = ""; t.done = h; t.resumed = h; });

        // The other device speaks only once more: when it's done, or to say why it stopped.
        BlockingQueue<Object> word = new ArrayBlockingQueue<>(1);
        s.setSoTimeout(0);
        Socket raw = l.raw;
        go("word", () -> {
            Object w;
            try {
                Map<String, Object> m = get(s, 4096);
                w = Json.yes(m, "done") ? "done" : new Refusal(Json.str(m, "reason"), Json.num(m, "need"));
            } catch (IOException e) { w = new Lost("The connection to " + p.name + " was lost."); }
            word.offer(w);
            if (!"done".equals(w)) close(raw); // wakes a sender that is stuck writing
        });
        OutputStream out = s.getOutputStream();
        byte[] buf = new byte[CHUNK + 4];
        for (int i = at; i < items.size(); i++) {
            Source f = items.get(i);
            try {
                sendFile(l, f, off, out, buf, moved);
            } catch (Refusal e) {
                // A length of zero means that a message follows.
                byte[] b = frame(map("reason", e.getMessage())), z = new byte[b.length + 4];
                System.arraycopy(b, 0, z, 4, b.length);
                try { out.write(z); out.flush(); s.close(); } catch (IOException x) { /* it will notice anyway */ }
                throw new Fail(e.getMessage().equals("changed") ? f.name() + " changed while it was being sent. Pick it again to send the new version." : "Couldn't read " + f.name() + ".");
            } catch (Lost e) { heard(word, 1000); throw e; }
            off = 0;
        }
        moved[0] = true;
        heard(word, 2 * IDLE);
    }

    private static void heard(BlockingQueue<Object> word, long wait) throws IOException {
        Object w;
        try { w = word.poll(wait, TimeUnit.MILLISECONDS); } catch (InterruptedException e) { w = null; }
        if ("done".equals(w)) return;
        throw w instanceof IOException ? (IOException) w : new Lost("The connection was lost.");
    }

    private void sendFile(Live l, Source f, long off, OutputStream out, byte[] buf, boolean[] moved) throws IOException {
        InputStream in;
        try { in = f.open(off); } catch (IOException | RuntimeException e) { throw new Refusal("unreadable", 0); }
        if (in == null) throw new Refusal("unreadable", 0);
        try {
            for (long left = f.size() - off; left > 0; ) {
                if (l.stop) throw new Refusal("cancelled", 0);
                int want = (int) Math.min(left, CHUNK), k = 0;
                try {
                    while (k < want) { int g = in.read(buf, 4 + k, want - k); if (g < 0) break; k += g; }
                } catch (IOException | RuntimeException e) { throw new Refusal("unreadable", 0); }
                if (k < want) throw new Refusal("changed", 0);
                putInt(buf, k);
                try { out.write(buf, 0, 4 + k); } catch (IOException e) { throw new Lost("The connection was lost."); }
                moved[0] = true;
                left -= k;
                progress(l, k);
            }
        } finally { try { in.close(); } catch (IOException e) { /* done with it */ } }
    }

    /** Gives the sender a reason, then listens briefly so that it isn't lost in a reset. */
    private static void say(SSLSocket s, String reason, long need) {
        try {
            put(s, "reason", reason, "need", need);
            s.setSoTimeout(3000);
            long end = now() + 3000;
            byte[] b = new byte[65536];
            while (now() < end && s.getInputStream().read(b) >= 0) { /* drain */ }
        } catch (IOException e) { /* it's gone */ }
    }

    private void receive(SSLSocket s, Socket raw, String fp, String peer) throws IOException {
        s.setSoTimeout(IDLE);
        Map<String, Object> offer = get(s, MAX_FRAME);
        Object fl = offer.get("files");
        if (!(fl instanceof List) || ((List<?>) fl).isEmpty() || ((List<?>) fl).size() > MAX_FILES) return;
        List<String> names = new ArrayList<>();
        List<Long> sizes = new ArrayList<>(), times = new ArrayList<>();
        long sum = 0;
        for (Object o : (List<?>) fl) {
            @SuppressWarnings("unchecked") Map<String, Object> f = (Map<String, Object>) o;
            long z = Json.num(f, "size");
            if (z < 0 || z > 1L << 50) return;
            names.add(Json.str(f, "name"));
            sizes.add(z);
            times.add(Json.num(f, "time"));
            sum += z;
            if (sum > 1L << 50) return;
        }
        String key = Job.key(fp, names, sizes, times), tid = "in" + key.substring(0, 16);
        boolean again = Json.yes(offer, "again");
        Live before;
        Long was;
        synchronized (this) {
            before = live.get(tid);
            was = refused.get(key);
            if (!again) refused.remove(key);
        }
        if (again && was != null && now() - was < WAIT_BACK + 60_000) { say(s, "cancelled", 0); return; }
        if (before != null) { // the same transfer over a connection that just died
            close(before.raw);
            try { if (!before.over.await(5, TimeUnit.SECONDS)) return; } catch (InterruptedException e) { return; }
        }
        Live l = new Live();
        synchronized (this) { parked.remove(tid); }
        l.raw = raw;
        l.key = key;
        l.t.id = tid;
        l.t.incoming = true;
        l.t.peer = peer;
        l.t.peerID = fp;
        l.t.title = title(names);
        l.t.count = names.size();
        l.t.total = sum;
        begin(l);
        Job j = null;
        try {
            j = new Job(dir, key, names, sizes, store);
            long off = j.offset(), need = sum - j.have - off + 50_000_000 - store.free();
            if (need > 0) {
                if (j.have + off == 0) j.end(true);
                say(s, "space", need);
                throw new Fail("Not enough storage here. Free up " + Names.size(need) + ", then send it again.");
            }
            String tail = off > 0 ? Job.tail(j.part::read, off) : "";
            try {
                put(s, "file", j.next, "offset", off, "tail", tail);
                Map<String, Object> g = get(s, 4096);
                long from = Json.num(g, "offset");
                if (!Json.yes(g, "go") || Json.num(g, "file") != j.next || from != 0 && from != off) throw new IOException("bad start");
                off = from;
            } catch (IOException e) { throw new Lost("lost"); }
            long h = j.have + off;
            l.moved = now();
            update(l, t -> { t.state = "active"; t.done = h; t.resumed = h; });
            take(l, s, j, off);
            put(s, "done", true);
            List<Object> saved = j.saved;
            j.end(false);
            update(l, t -> { t.state = "done"; t.done = t.total; t.saved = saved; });
        } catch (Refusal e) {
            j.end(true);
            explain(l, e);
        } catch (Lost e) {
            if (l.stop) { j.end(true); say(s, "cancelled", 0); } else park(l);
        } catch (Fail e) {
            end(l, "failed", e.getMessage());
        } catch (IOException | RuntimeException e) {
            say(s, "storage", 0);
            end(l, "failed", "Couldn't save to this device's storage.");
        } finally { l.over.countDown(); }
    }

    private void take(Live l, SSLSocket s, Job j, long off) throws IOException {
        DataInputStream in = new DataInputStream(s.getInputStream());
        byte[] buf = new byte[CHUNK];
        while (j.next < j.names.size()) {
            try (OutputStream out = j.open(off)) {
                for (long left = j.sizes.get(j.next) - off; left > 0; ) {
                    int n;
                    try {
                        n = in.readInt();
                        if (n == 0) {
                            String why = Json.str(get(s, 4096), "reason");
                            if (!why.isEmpty()) throw new Refusal(why, 0);
                        }
                        if (n < 1 || n > CHUNK || n > left) throw new IOException("bad piece");
                        in.readFully(buf, 0, n);
                    } catch (Refusal e) { throw e; } catch (IOException e) { throw new Lost("lost"); }
                    out.write(buf, 0, n);
                    left -= n;
                    progress(l, n);
                    if (l.stop) throw new Lost("stopped here");
                }
            }
            j.finish();
            off = 0;
        }
    }

    /** Keeps an unfinished transfer on show while its sender is away. */
    private void park(Live l) {
        Parked p = new Parked();
        synchronized (this) {
            if (l.ended) return;
            l.ended = true;
            if (live.get(l.t.id) == l) live.remove(l.t.id);
            l.t.seq = ++seq;
            l.t.state = "paused";
            p.t = l.t;
            p.key = l.key;
            parked.put(p.t.id, p);
        }
        ev.transfer(p.t.copy());
        go("parked", () -> {
            nap(WAIT_BACK);
            Transfer t;
            synchronized (this) {
                if (parked.get(p.t.id) != p) return;
                parked.remove(p.t.id);
                p.t.seq = ++seq;
                p.t.state = "failed";
                p.t.error = p.t.peer + " didn't come back. Send it again to continue where it stopped.";
                t = p.t.copy();
            }
            ev.transfer(t);
        });
    }

    // ---- pairing, once per device. See desktop/core/pair.go.

    private static final class Pairing {
        final String id = Identity.hex(Circle.random(8));
        final Map<String, Found> found = new HashMap<>();
        final PairState state = new PairState();
        Talk talk;
    }

    private static final class Found { String name, os, addr; int port, udp; long seen; }

    private static final class Talk {
        String peer;
        boolean mine, coded;
        volatile Socket raw;
        final BlockingQueue<Object> inbox = new ArrayBlockingQueue<>(8); // Boolean: my answer. Map: a message. "gone".
    }

    public void pairStart() {
        Pairing p = new Pairing(), old;
        p.state.stage = "looking";
        synchronized (this) { old = pairing; pairing = p; }
        if (old != null && old.talk != null) { Socket s = old.talk.raw; go("pair-stop", () -> close(s)); }
        pairShow(p, null);
        go("pair", () -> {
            long end = now() + PAIR_LIMIT;
            for (int i = 0; ; i++) {
                boolean on, drop, talking;
                List<Found> direct;
                synchronized (this) {
                    on = pairing == p;
                    drop = p.found.values().removeIf(f -> now() - f.seen > 9000);
                    talking = p.talk != null;
                    direct = new ArrayList<>(p.found.values());
                }
                if (!on) return;
                if (now() > end && !talking) { pairStop(); return; }
                if (drop) pairShow(p, null);
                Run r = run;
                if (r != null) {
                    byte[] look = pairPacket(r, p, "look");
                    for (Found f : direct) try { tell(r, look, InetAddress.getByName(f.addr), f.udp); } catch (IOException e) { /* expires soon */ }
                    spread(r, look, i % 5 == 0);
                }
                nap(2000);
            }
        });
    }

    public void pairStop() {
        Pairing p;
        synchronized (this) { p = pairing; pairing = null; }
        if (p == null) return;
        Talk t = p.talk;
        if (t != null) go("pair-stop", () -> close(t.raw));
        ev.pair(new PairState());
    }

    private byte[] pairPacket(Run r, Pairing p, String type) {
        return Json.write(map("wifihole", PROTO, "pair", type, "id", p.id, "name", name(), "os", os, "port", r.tcp.getLocalPort())).getBytes(StandardCharsets.UTF_8);
    }

    private interface PairChange { void on(PairState s); }

    private void pairShow(Pairing p, PairChange c) {
        PairState s = new PairState();
        synchronized (this) {
            if (pairing != p) return;
            if (c != null) c.on(p.state);
            s.stage = p.state.stage;
            s.peer = p.state.peer;
            s.code = p.state.code;
            s.error = p.state.error;
            for (Map.Entry<String, Found> f : p.found.entrySet()) s.found.add(new Device(f.getKey(), f.getValue().name, f.getValue().os, true));
        }
        s.found.sort((a, b) -> a.name.compareToIgnoreCase(b.name));
        ev.pair(s);
    }

    private void hearPair(Run r, Map<String, Object> m, DatagramPacket from) {
        Pairing p;
        String pid = Json.str(m, "id");
        int port = (int) Json.num(m, "port");
        boolean isNew;
        synchronized (this) {
            p = pairing;
            if (p == null || pid.equals(p.id) || pid.length() != 16 || port < 1 || port > 65535 || p.found.size() > 30) return;
            Found f = new Found();
            f.name = Names.device(Json.str(m, "name"));
            f.os = Names.os(Json.str(m, "os"));
            f.addr = from.getAddress().getHostAddress();
            f.port = port;
            f.udp = from.getPort();
            f.seen = now();
            isNew = p.found.put(pid, f) == null;
        }
        if (isNew) pairShow(p, null);
        if (Json.str(m, "pair").equals("look")) tell(r, pairPacket(r, p, "here"), from.getAddress(), from.getPort());
    }

    public void pairPick(String pid) {
        Pairing p;
        Found f;
        Talk t = new Talk();
        synchronized (this) {
            p = pairing;
            if (p == null || p.talk != null || !p.found.containsKey(pid)) return;
            f = p.found.get(pid);
            t.peer = pid;
            t.mine = true;
            p.talk = t;
        }
        go("pair-talk", () -> {
            String wrong;
            try {
                Socket raw = dial(f.addr, f.port);
                t.raw = raw;
                knock(raw, 2, "");
                wrong = pairTalk(p, t, id.wrap(raw, true), true, null);
            } catch (IOException | RuntimeException e) {
                wrong = t.raw == null ? "Couldn't reach " + f.name + "." : GONE;
            } finally { close(t.raw); }
            pairEnd(p, t, wrong);
        });
    }

    /** The person's answer to "is this the same number?". */
    public synchronized void pairConfirm(boolean yes) { if (pairing != null && pairing.talk != null && pairing.talk.coded) pairing.talk.inbox.offer(yes); }

    private static final String GONE = "The other device stopped pairing. Start again on both.";

    private void pairServe(Pairing p, Socket raw) throws IOException {
        SSLSocket s = id.wrap(raw, false);
        s.setSoTimeout(10_000);
        s.startHandshake();
        Map<String, Object> m = get(s, 4096);
        Talk t = new Talk(), old;
        t.peer = Json.str(m, "id");
        t.raw = raw;
        boolean ok;
        synchronized (this) {
            old = p.talk;
            // Both people may tap at the same moment. Then the lower id gives way.
            boolean giveWay = old != null && old.mine && !old.coded && old.peer.equals(t.peer) && p.id.compareTo(t.peer) < 0;
            ok = pairing == p && (old == null || giveWay);
            if (ok) p.talk = t;
        }
        if (!ok) { put(s, "reason", "busy"); s.close(); return; }
        if (old != null) close(old.raw);
        String wrong;
        try { wrong = pairTalk(p, t, s, false, m); } catch (IOException | RuntimeException e) { wrong = GONE; }
        pairEnd(p, t, wrong);
    }

    private void pairEnd(Pairing p, Talk t, String wrong) {
        synchronized (this) {
            if (pairing != p || p.talk != t) return;
            p.talk = null;
        }
        pairShow(p, s -> { s.stage = wrong == null ? "done" : "error"; s.error = wrong == null ? "" : wrong; s.code = ""; });
        if (wrong != null) return;
        synchronized (this) { if (pairing == p) pairing = null; }
        ev.devices(devices());
        refresh();
    }

    static String pairCode(String client, String server, byte[] nc, byte[] ns) {
        byte[] h = Identity.sha256(("wifihole-pair-2|" + client + "|" + server + "|").getBytes(StandardCharsets.US_ASCII), nc, ns);
        long v = (h[0] & 255L) << 24 | (h[1] & 255) << 16 | (h[2] & 255) << 8 | (h[3] & 255);
        return String.format(Locale.US, "%06d", v % 1000000);
    }

    /** Returns null when paired, or what went wrong. */
    @SuppressWarnings("unchecked")
    private String pairTalk(Pairing p, Talk t, SSLSocket s, boolean client, Map<String, Object> first) throws IOException {
        String me = id.fingerprint;
        boolean member;
        synchronized (this) { member = circle != null; }
        byte[] nonce = Circle.random(32), theirs;
        Map<String, Object> them;
        if (client) {
            s.setSoTimeout(10_000);
            s.startHandshake();
            put(s, "v", PROTO, "id", p.id, "name", name(), "os", os, "member", member, "commit", Identity.hex(Identity.sha256(nonce)));
            them = get(s, 4096);
            if (Json.str(them, "reason").equals("busy")) return "The other device is busy pairing. Try again.";
            put(s, "nonce", Identity.hex(nonce));
            theirs = Identity.unhex(Json.str(them, "nonce"));
        } else {
            them = first;
            put(s, "v", PROTO, "name", name(), "os", os, "member", member, "nonce", Identity.hex(nonce));
            theirs = Identity.unhex(Json.str(get(s, 4096), "nonce"));
            if (!Identity.hex(Identity.sha256(theirs)).equals(Json.str(them, "commit"))) return "Something on this network interfered. Pair on a Wi-Fi you trust.";
        }
        if (theirs.length != 32) return GONE;
        if (Json.num(them, "v") != PROTO) return "The other device has a different version of Wifihole. Update both.";
        String fp = peerOf(s);
        Circle.Member other = new Circle.Member(Names.device(Json.str(them, "name")), Names.os(Json.str(them, "os")));
        boolean theirMember = Json.yes(them, "member");
        if (member && theirMember) {
            synchronized (this) { if (circle != null && circle.members.containsKey(fp)) return other.name + " is already paired with this device."; }
            return "Both devices are already paired with others. On one of them, open Settings and choose Forget all devices, then pair again.";
        }
        String code = client ? pairCode(me, fp, nonce, theirs) : pairCode(fp, me, theirs, nonce);
        synchronized (this) { t.coded = true; }
        pairShow(p, x -> { x.stage = "code"; x.peer = other.name; x.code = code; x.error = ""; });
        s.setSoTimeout(120_000);
        go("pair-read", () -> {
            try { for (int i = 0; i < 2; i++) t.inbox.offer(get(s, MAX_FRAME)); } catch (IOException e) { t.inbox.offer("gone"); }
        });
        boolean mineOk = false, theirOk = false;
        long end = now() + 120_000;
        while (!mineOk || !theirOk) {
            Object o = next(t, end);
            if (o instanceof Boolean) {
                if (!(Boolean) o) { put(s, "reason", "declined"); s.close(); return "The numbers didn't match, so nothing was paired."; }
                put(s, "ok", true);
                mineOk = true;
                if (!theirOk) pairShow(p, x -> x.stage = "waiting");
            } else if (o instanceof Map) {
                Map<String, Object> m = (Map<String, Object>) o;
                if (!Json.str(m, "reason").isEmpty()) return other.name + " said the numbers don't match, so nothing was paired.";
                if (!Json.yes(m, "ok")) return GONE;
                theirOk = true;
            } else return GONE;
        }
        if (member || !theirMember && client) { // this side hands over the key
            Circle before;
            Map<String, Object> st;
            synchronized (this) {
                before = circle == null ? null : Circle.parse(circle.json());
                if (circle == null) circle = Circle.create();
                circle.members.put(me, new Circle.Member(name, os));
                circle.members.put(fp, other);
                saveCircle();
                st = circle.json();
            }
            Object o = null;
            try { put(s, "state", st); o = next(t, now() + 10_000); } catch (IOException e) { /* undone below */ }
            if (o instanceof Map && Json.yes((Map<String, Object>) o, "done")) return null;
            synchronized (this) { circle = before; saveCircle(); } // it never arrived
            return GONE;
        }
        Object o = next(t, now() + 10_000);
        Circle c = o instanceof Map ? Circle.parse(((Map<String, Object>) o).get("state")) : null;
        if (c == null || !c.members.containsKey(me)) return GONE;
        synchronized (this) { circle = c; saveCircle(); }
        put(s, "done", true);
        s.close();
        return null;
    }

    private static Object next(Talk t, long end) {
        try { return t.inbox.poll(Math.max(1, end - now()), TimeUnit.MILLISECONDS); } catch (InterruptedException e) { return null; }
    }
}
