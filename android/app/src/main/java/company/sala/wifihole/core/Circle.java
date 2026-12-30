package company.sala.wifihole.core;

import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.TreeSet;
import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;

/** The set of devices one person owns. The same as desktop/core/circle.go; see there for the reasons. */
final class Circle {
    static final int MAX_OLD = 8;

    static final class Member {
        final String name, os;
        Member(String name, String os) { this.name = name; this.os = os; }
        boolean same(Member o) { return o != null && name.equals(o.name) && os.equals(o.os); }
    }

    int epoch = 1;
    String key;
    final List<String> old = new ArrayList<>(), removed = new ArrayList<>();
    final Map<String, Member> members = new TreeMap<>();

    static Circle create() { Circle c = new Circle(); c.key = newKey(); return c; }

    static String newKey() { return Identity.hex(random(32)); }

    static byte[] random(int n) { byte[] b = new byte[n]; new SecureRandom().nextBytes(b); return b; }

    List<String> keys() { List<String> l = new ArrayList<>(); l.add(key); l.addAll(old); return l; }

    String digest() {
        String s = epoch + "|" + key + "|" + String.join(",", members.keySet()) + "|" + String.join(",", new TreeSet<>(removed));
        return Identity.hex(Arrays.copyOf(Identity.sha256(s.getBytes(StandardCharsets.US_ASCII)), 8));
    }

    void remember(String k) {
        if (k.equals(key) || old.contains(k) || k.length() != 64) return;
        old.add(0, k);
        if (old.size() > MAX_OLD) old.remove(old.size() - 1);
    }

    boolean merge(Circle o) {
        String before = digest();
        if (o.epoch > epoch || o.epoch == epoch && o.key.compareTo(key) > 0) {
            String was = key;
            epoch = o.epoch;
            key = o.key;
            remember(was);
        } else remember(o.key);
        for (int i = o.old.size() - 1; i >= 0; i--) remember(o.old.get(i));
        for (String r : o.removed) if (!removed.contains(r)) removed.add(r);
        for (Map.Entry<String, Member> m : o.members.entrySet())
            if (!members.containsKey(m.getKey()) && m.getKey().length() == 64) members.put(m.getKey(), m.getValue());
        members.keySet().removeAll(removed);
        return !before.equals(digest());
    }

    Map<String, Object> json() {
        Map<String, Object> m = new LinkedHashMap<>(), l = new LinkedHashMap<>();
        for (Map.Entry<String, Member> e : members.entrySet()) {
            Map<String, Object> x = new LinkedHashMap<>();
            x.put("name", e.getValue().name);
            x.put("os", e.getValue().os);
            l.put(e.getKey(), x);
        }
        m.put("epoch", epoch);
        m.put("key", key);
        m.put("old", new ArrayList<>(old));
        m.put("members", l);
        m.put("removed", new ArrayList<>(removed));
        return m;
    }

    @SuppressWarnings("unchecked")
    static Circle parse(Object o) {
        if (!(o instanceof Map)) return null;
        Map<String, Object> m = (Map<String, Object>) o;
        Circle c = new Circle();
        c.epoch = (int) Json.num(m, "epoch");
        c.key = Json.str(m, "key");
        if (c.key.length() != 64) return null;
        if (m.get("old") instanceof List) for (Object x : (List<Object>) m.get("old")) c.old.add(String.valueOf(x));
        if (m.get("removed") instanceof List) for (Object x : (List<Object>) m.get("removed")) c.removed.add(String.valueOf(x));
        if (m.get("members") instanceof Map) for (Map.Entry<String, Object> e : ((Map<String, Object>) m.get("members")).entrySet()) {
            Map<String, Object> x = (Map<String, Object>) e.getValue();
            c.members.put(e.getKey(), new Member(Names.device(Json.str(x, "name")), Names.os(Json.str(x, "os"))));
        }
        return c.old.size() > MAX_OLD || c.members.size() > 200 || c.removed.size() > 1000 ? null : c;
    }

    // ---- announcements that only my devices can read

    static byte[] seal(String key, byte[] plain) {
        int n = Math.max(512, (plain.length + 127) / 128 * 128);
        byte[] p = Arrays.copyOf(plain, n);
        Arrays.fill(p, plain.length, n, (byte) ' ');
        byte[] iv = random(12);
        try {
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            c.init(Cipher.ENCRYPT_MODE, new SecretKeySpec(Identity.hmac(key, "beacon"), "AES"), new GCMParameterSpec(128, iv));
            byte[] e = c.doFinal(p), o = Arrays.copyOf(iv, 12 + e.length);
            System.arraycopy(e, 0, o, 12, e.length);
            return o;
        } catch (GeneralSecurityException e) { throw new IllegalStateException(e); }
    }

    static byte[] unseal(String key, byte[] b, int n) {
        if (n < 28) return null;
        try {
            Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
            c.init(Cipher.DECRYPT_MODE, new SecretKeySpec(Identity.hmac(key, "beacon"), "AES"), new GCMParameterSpec(128, b, 0, 12));
            return c.doFinal(b, 12, n - 12);
        } catch (GeneralSecurityException e) { return null; }
    }
}
