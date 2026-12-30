package company.sala.wifihole.core;

import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

/** Makes file names from another device safe to show and to use on disk. */
public final class Names {
    private Names() {}

    public static String clean(String s) {
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < s.length(); ) {
            int r = s.codePointAt(i);
            i += Character.charCount(r);
            // text-direction tricks that can disguise "apk" as "jpg"
            if ((r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F) continue;
            boolean loneSurrogate = r >= 0xD800 && r <= 0xDFFF;
            if (Character.isISOControl(r) || loneSurrogate || "<>:\"/\\|?*".indexOf(r) >= 0) b.append('_');
            else b.appendCodePoint(r);
        }
        String o = b.toString().trim();
        while (o.endsWith(".") || o.endsWith(" ")) o = o.substring(0, o.length() - 1);
        if (o.getBytes(StandardCharsets.UTF_8).length > 180) {
            int dot = o.lastIndexOf('.');
            String ext = dot > 0 && o.length() - dot <= 12 ? o.substring(dot) : "";
            int max = 180 - ext.getBytes(StandardCharsets.UTF_8).length;
            StringBuilder c = new StringBuilder();
            int used = 0;
            for (int i = 0; i < o.length(); ) {
                int r = o.codePointAt(i);
                i += Character.charCount(r);
                used += r < 0x80 ? 1 : r < 0x800 ? 2 : r < 0x10000 ? 3 : 4;
                if (used > max) break;
                c.appendCodePoint(r);
            }
            o = c + ext;
        }
        return o.isEmpty() ? "file" : o;
    }

    /** Safe path parts. ".." and absolute paths cannot survive this. */
    public static List<String> path(String name) {
        List<String> out = new ArrayList<>();
        for (String p : name.split("[/\\\\]+"))
            if (!p.isEmpty() && !p.equals(".") && !p.equals("..") && out.size() < 32) out.add(clean(p));
        if (out.isEmpty()) out.add("file");
        return out;
    }

    public static String device(String s) {
        s = clean(s).replace('_', ' ');
        return s.codePointCount(0, s.length()) > 40 ? s.substring(0, s.offsetByCodePoints(0, 40)) : s;
    }

    static String os(String s) { return s.equals("mac") || s.equals("windows") || s.equals("android") || s.equals("linux") ? s : "other"; }

    public static String size(long n) {
        if (n < 1000) return n + " B";
        String[] u = {"kB", "MB", "GB", "TB"};
        double v = n;
        int i = -1;
        while (v >= 1000 && i < 3) { v /= 1000; i++; }
        return String.format(Locale.US, v < 10 ? "%.1f %s" : "%.0f %s", v, u[i]);
    }
}
