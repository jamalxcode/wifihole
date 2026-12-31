package company.sala.wifihole;

import android.content.Context;
import company.sala.wifihole.mobile.Events;
import company.sala.wifihole.mobile.Phone;
import company.sala.wifihole.mobile.Wifihole;
import java.net.Inet4Address;
import java.net.InterfaceAddress;
import java.net.NetworkInterface;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicLong;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** The shared Go engine (desktop/core), dressed for Android. Everything that matters happens there. */
final class Engine implements Events, Phone {
    static final class Device {
        final String id, name, os, kind;
        final boolean online, ask, out;
        /** Who brought it in, if that is known. */
        final String by;
        Device(JSONObject o) { id = o.optString("id"); name = o.optString("name"); os = o.optString("os"); kind = o.optString("kind"); online = o.optBoolean("online"); ask = o.optBoolean("ask"); by = o.optString("by"); out = o.optBoolean("out"); }
    }

    static final class Transfer {
        final String id, peer, peerID, title, state, error;
        final boolean incoming;
        final long seq, total, done;
        final int count;
        /** Where a received file is, or the number of one that is being sent. */
        final List<String> saved = new ArrayList<>();

        Transfer(JSONObject o) {
            id = o.optString("id");
            peer = o.optString("peer");
            peerID = o.optString("peerID");
            title = o.optString("title");
            state = o.optString("state");
            error = o.optString("error");
            incoming = o.optString("dir").equals("in");
            seq = o.optLong("seq");
            count = o.optInt("count", 1);
            total = o.optLong("total");
            done = o.optLong("done");
            JSONArray p = o.optJSONArray("paths");
            if (p != null) for (int i = 0; i < p.length(); i++) saved.add(p.optString(i));
        }

        boolean finished() { return state.equals("done") || state.equals("stopped") || state.equals("failed"); }
    }

    static final class PairState {
        String stage = "off", peer = "", code = "", error = "";
        final List<Device> found = new ArrayList<>();
    }

    interface Listener {
        void devices();
        void transfer(Transfer t);
        void pair(PairState p);
        void notice(String s);
        void bind(int fd);
    }

    private final Listener to;
    private final Downloads store;
    private final Wifihole go;
    /** What was picked or shared, by number, for sending and for Retry. */
    private final Map<String, Outgoing> picked = new ConcurrentHashMap<>();
    private final AtomicLong next = new AtomicLong();

    Engine(Context c, String dir, String name, String kind, Listener to) throws Exception {
        this.to = to;
        store = new Downloads(c);
        go = new Wifihole(dir, name, kind, this, new Keys(), this);
    }

    void start() throws Exception { go.start(); }
    void stop() { go.stop(); }
    void networkChanged() { go.networkChanged(); }
    void refresh() { go.refresh(); }
    boolean busy() { return go.busy(); }
    String name() { return go.name(); }
    void setName(String n) { try { go.setName(n); } catch (Exception e) { /* an empty name: keep the old one */ } }
    void cancel(String id) { go.cancel(id); }
    boolean canRetry(String id) { return go.canRetry(id); }
    void pairStart() { go.pairStart(); }
    void pairStop() { go.pairStop(); }
    void pairPick(String id) { go.pairPick(id); }
    void pairConfirm(boolean yes) { go.pairConfirm(yes); }
    boolean renewed() { return go.renewed(); }
    void approve(String id) { try { go.approve(id); } catch (Exception e) { to.notice(say(e)); } }
    void remove(String id) { try { go.remove(id); } catch (Exception e) { to.notice(say(e)); } }
    void leave() { try { go.forgetAll(); } catch (Exception e) { to.notice(say(e)); } }

    List<Device> devices() { return parse(go.devices()); }

    private static List<Device> parse(String json) {
        List<Device> l = new ArrayList<>();
        try {
            JSONArray a = new JSONArray(json);
            for (int i = 0; i < a.length(); i++) l.add(new Device(a.getJSONObject(i)));
        } catch (JSONException e) { /* never: Go wrote it */ }
        return l;
    }

    /** Returns null, or what is wrong. */
    String send(String device, List<Outgoing> items) {
        JSONArray a = new JSONArray();
        try {
            for (Outgoing o : items) {
                String token = "f" + next.incrementAndGet();
                picked.put(token, o);
                a.put(new JSONObject().put("token", token).put("name", o.name).put("size", o.size).put("time", o.time));
            }
            go.send(device, a.toString());
            return null;
        } catch (Exception e) { return say(e); }
    }

    Outgoing picked(String token) { return picked.get(token); }

    String version() { return go.version(); }

    /** Asks GitHub. Null if this is the newest version. Call it off the main thread. */
    JSONObject checkUpdate() throws Exception { String s = go.checkUpdate(); return s.isEmpty() ? null : new JSONObject(s); }

    void downloadUpdate(String to, java.util.function.IntConsumer percent) throws Exception { go.downloadUpdate(to, p -> percent.accept((int) p)); }

    String retry(String id) { try { go.retry(id); return null; } catch (Exception e) { return say(e); } }

    private static String say(Exception e) {
        String s = e.getMessage();
        return s == null || s.isEmpty() ? Words.t("Something went wrong.") : Words.e(s);
    }

    static String size(long n) {
        if (n < 1000) return "\u2066" + n + " B\u2069";
        String[] u = {"kB", "MB", "GB", "TB"};
        double v = n;
        int i = -1;
        while (v >= 1000 && i < 3) { v /= 1000; i++; }
        return "\u2066" + String.format(Locale.US, v < 10 ? "%.1f %s" : "%.0f %s", v, u[i]) + "\u2069"; // keeps the unit behind the number in Arabic
    }

    // ---- called by Go, on its own threads

    @Override public void devices(String json) { to.devices(); }
    @Override public void notice(String s) { to.notice(s); }
    @Override public void transfer(String json) { try { to.transfer(new Transfer(new JSONObject(json))); } catch (JSONException e) { /* never */ } }

    @Override public void pair(String json) {
        PairState p = new PairState();
        try {
            JSONObject o = new JSONObject(json);
            p.stage = o.optString("stage");
            p.peer = o.optString("peer");
            p.code = o.optString("code");
            p.error = o.optString("error");
            p.found.addAll(parse(o.optString("found", "[]")));
        } catch (JSONException e) { /* never */ }
        to.pair(p);
    }

    @Override public long free() { return store.free(); }
    @Override public String create(String path) throws Exception { return store.create(path); }
    @Override public long open(String token, boolean write) throws Exception { return store.open(token, write); }
    @Override public void commit(String token) throws Exception { store.commit(token); }
    @Override public void delete(String token) { store.delete(token); }

    @Override public long openSource(String token) throws Exception {
        Outgoing o = picked.get(token);
        if (o == null) throw new java.io.IOException("no longer available");
        return o.open();
    }

    @Override public void bind(long fd) { to.bind((int) fd); }

    private static final String[] SKIP = {"rmnet", "ccmni", "pdp", "dummy", "tun", "tap", "ppp", "wg", "ipsec", "v4-", "clat", "p2p-dev", "aware"};

    /** The networks this phone is directly attached to. Mobile data and VPNs never count. */
    @Override public String networks() {
        StringBuilder b = new StringBuilder();
        try {
            next:
            for (NetworkInterface n : Collections.list(NetworkInterface.getNetworkInterfaces())) {
                if (!n.isUp() || n.isPointToPoint() || n.isLoopback()) continue;
                String low = n.getName().toLowerCase(Locale.ROOT);
                for (String s : SKIP) if (low.startsWith(s)) continue next;
                for (InterfaceAddress a : n.getInterfaceAddresses())
                    if (a.getAddress() instanceof Inet4Address) b.append(a.getAddress().getHostAddress()).append('/').append(a.getNetworkPrefixLength()).append(' ');
            }
        } catch (java.io.IOException | RuntimeException e) { /* no network right now */ }
        return b.toString();
    }
}
