package company.sala.wifihole;

import android.content.Context;
import android.view.View;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.Iterator;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import org.json.JSONException;
import org.json.JSONObject;

/** English is the key; ar.json, shared with the computers, holds the Arabic. */
final class Words {
    private static final Map<String, String> ar = new HashMap<>();
    private static final List<Object[]> patterns = new ArrayList<>();
    static boolean arabic;

    private Words() {}

    static void load(Context c) {
        String l = c.getSharedPreferences("app", Context.MODE_PRIVATE).getString("lang", "");
        arabic = l.isEmpty() ? Locale.getDefault().getLanguage().equals("ar") : l.equals("ar");
        if (!arabic || !ar.isEmpty()) return;
        try (InputStream in = c.getAssets().open("ar.json")) { read(in); } catch (IOException | JSONException e) { ar.clear(); }
    }

    static void read(InputStream in) throws IOException, JSONException {
        java.io.ByteArrayOutputStream b = new java.io.ByteArrayOutputStream();
        byte[] buf = new byte[8192];
        for (int n; (n = in.read(buf)) > 0; ) b.write(buf, 0, n);
        JSONObject o = new JSONObject(new String(b.toByteArray(), StandardCharsets.UTF_8));
        for (Iterator<String> i = o.keys(); i.hasNext(); ) { String k = i.next(); ar.put(k, o.getString(k)); }
        List<String> keys = new ArrayList<>();
        for (String k : ar.keySet()) if (k.contains("{0}") && k.replaceAll("\\{\\d\\}", "").length() > 11) keys.add(k);
        keys.sort((x, y) -> y.length() - x.length());
        for (String k : keys) {
            StringBuilder re = new StringBuilder();
            for (String part : dotless(k).split("\\{\\d\\}", -1)) re.append(Pattern.quote(part)).append("(.+)");
            re.setLength(re.length() - 4);
            patterns.add(new Object[]{Pattern.compile(re.toString()), dotless(ar.get(k))});
        }
    }

    private static String dotless(String s) { return s.endsWith(".") ? s.substring(0, s.length() - 1) : s; }

    /** Keeps an Arabic name in place inside English, and the reverse. */
    static String iso(String s) { return "\u2068" + s + "\u2069"; }

    static String t(String s, Object... a) {
        String r = arabic ? ar.getOrDefault(s, s) : s;
        for (int i = 0; i < a.length; i++) r = r.replace("{" + i + "}", String.valueOf(a[i]));
        return r;
    }

    /** The same for a message that comes from the engine, with names and sizes already filled in. */
    static String e(String s) {
        if (s == null || s.isEmpty()) return "";
        s = s.substring(0, 1).toUpperCase(Locale.ROOT) + s.substring(1);
        if (!arabic) return s;
        String d = dotless(s), w = ar.get(d);
        if (w == null) w = ar.get(d + ".");
        if (w != null) return dotless(w) + ".";
        for (Object[] p : patterns) {
            Matcher m = ((Pattern) p[0]).matcher(d);
            if (!m.matches()) continue;
            String r = (String) p[1];
            for (int i = 0; i < m.groupCount(); i++) r = r.replace("{" + i + "}", iso(m.group(i + 1)));
            return r + ".";
        }
        return s;
    }

    static String files(int n) { return n == 1 ? t("1 file") : t("{0} files", n); }

    static void turn(View v) { v.setLayoutDirection(arabic ? View.LAYOUT_DIRECTION_RTL : View.LAYOUT_DIRECTION_LTR); }
}
