package company.sala.wifihole.core;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** A very small JSON reader and writer, so the engine has no dependencies at all. */
public final class Json {
    private final String s;
    private int i;

    private Json(String s) { this.s = s; }

    public static Object parse(String s) {
        Json j = new Json(s);
        Object v = j.value(0);
        j.space();
        if (j.i != s.length()) throw j.bad();
        return v;
    }

    @SuppressWarnings("unchecked")
    public static Map<String, Object> object(String s) {
        Object o = parse(s);
        if (!(o instanceof Map)) throw new IllegalArgumentException("not an object");
        return (Map<String, Object>) o;
    }

    public static String str(Map<String, Object> m, String k) {
        Object v = m.get(k);
        return v instanceof String ? (String) v : "";
    }

    public static long num(Map<String, Object> m, String k) {
        Object v = m.get(k);
        return v instanceof Number ? ((Number) v).longValue() : 0;
    }

    public static boolean yes(Map<String, Object> m, String k) { return Boolean.TRUE.equals(m.get(k)); }

    private IllegalArgumentException bad() { return new IllegalArgumentException("bad JSON at " + i); }

    private void space() { while (i < s.length() && s.charAt(i) <= ' ') i++; }

    private char next() { if (i >= s.length()) throw bad(); return s.charAt(i++); }

    private Object value(int depth) {
        if (depth > 20) throw bad();
        space();
        char c = next();
        if (c == '{') {
            Map<String, Object> m = new LinkedHashMap<>();
            space();
            if (i < s.length() && s.charAt(i) == '}') { i++; return m; }
            while (true) {
                space();
                if (next() != '"') throw bad();
                String k = string();
                space();
                if (next() != ':') throw bad();
                m.put(k, value(depth + 1));
                space();
                c = next();
                if (c == '}') return m;
                if (c != ',') throw bad();
            }
        }
        if (c == '[') {
            List<Object> l = new ArrayList<>();
            space();
            if (i < s.length() && s.charAt(i) == ']') { i++; return l; }
            while (true) {
                l.add(value(depth + 1));
                space();
                c = next();
                if (c == ']') return l;
                if (c != ',') throw bad();
            }
        }
        if (c == '"') return string();
        int from = i - 1;
        while (i < s.length() && "+-.0123456789abcdefghijklmnopqrstuvwxyzE".indexOf(s.charAt(i)) >= 0) i++;
        String w = s.substring(from, i);
        switch (w) {
            case "true": return true;
            case "false": return false;
            case "null": return null;
            default:
        }
        try { return Long.parseLong(w); } catch (NumberFormatException e) { return Double.parseDouble(w); }
    }

    private String string() {
        StringBuilder b = new StringBuilder();
        while (true) {
            char c = next();
            if (c == '"') return b.toString();
            if (c != '\\') { b.append(c); continue; }
            c = next();
            switch (c) {
                case 'n': b.append('\n'); break;
                case 't': b.append('\t'); break;
                case 'r': b.append('\r'); break;
                case 'b': b.append('\b'); break;
                case 'f': b.append('\f'); break;
                case 'u':
                    if (i + 4 > s.length()) throw bad();
                    b.append((char) Integer.parseInt(s.substring(i, i + 4), 16));
                    i += 4;
                    break;
                default: b.append(c);
            }
        }
    }

    public static String write(Object o) { StringBuilder b = new StringBuilder(); write(b, o); return b.toString(); }

    private static void write(StringBuilder b, Object o) {
        if (o instanceof Map) {
            b.append('{');
            boolean first = true;
            for (Map.Entry<?, ?> e : ((Map<?, ?>) o).entrySet()) {
                if (!first) b.append(',');
                first = false;
                write(b, e.getKey().toString());
                b.append(':');
                write(b, e.getValue());
            }
            b.append('}');
        } else if (o instanceof List) {
            b.append('[');
            boolean first = true;
            for (Object x : (List<?>) o) { if (!first) b.append(','); first = false; write(b, x); }
            b.append(']');
        } else if (o instanceof String) {
            b.append('"');
            for (char c : ((String) o).toCharArray()) {
                if (c == '"' || c == '\\') b.append('\\').append(c);
                else if (c < ' ') b.append(String.format("\\u%04x", (int) c));
                else b.append(c);
            }
            b.append('"');
        } else b.append(o);
    }
}
