import company.sala.wifihole.core.*;
import java.io.*;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.*;

/** The Android engine without a phone. Same arguments as whtest in desktop/cmd. */
public class JTest {
    static Engine e;
    public static void main(String[] a) throws Exception {
        String mode = a[4];
        Path in = Paths.get(a[0], "in");
        BlockingQueue<Engine.Peer> seen = new LinkedBlockingQueue<>();
        BlockingQueue<String> end = new LinkedBlockingQueue<>();
        Engine.Store store = (parts, tid) -> {
            Path p = in;
            for (String s : parts) p = p.resolve(s);
            Files.createDirectories(p.getParent());
            Path f = p, part = Paths.get(p + ".part");
            OutputStream o = Files.newOutputStream(part);
            return new Engine.Sink() {
                public OutputStream out() { return o; }
                public Object commit() throws IOException { o.close(); Files.move(part, f, StandardCopyOption.REPLACE_EXISTING); return f; }
                public void abort() { try { o.close(); Files.delete(part); } catch (IOException x) { } }
            };
        };
        e = new Engine(new File(a[0], "conf"), a[1], "android", store, null, new Engine.Events() {
            public void peers(List<Engine.Peer> l) { for (Engine.Peer p : l) if (a.length > 6 && p.name.equals(a[6])) seen.add(p); }
            public void notice(String s) { }
            public void transfer(Engine.Transfer t) {
                if (!t.state.equals("active") || t.done == 0)
                    System.out.println("TRANSFER " + t.incoming + " " + t.state + " code=" + t.code + " " + t.title + " " + t.done + "/" + t.total + " " + t.error);
                if (t.incoming && t.state.equals("waiting") && !mode.equals("ask"))
                    new Thread(() -> e.answer(t.id, !mode.equals("decline"), mode.equals("always"))).start();
                if (!t.incoming && t.finished()) end.add(t.state);
            }
        });
        e.testMode(Integer.parseInt(a[2]), Integer.parseInt(a[3]));
        e.setVisible(!mode.equals("hidden"));
        e.start();
        if (a.length > 5 && a[5].equals("send")) {
            Engine.Peer p = seen.poll(15, TimeUnit.SECONDS);
            if (p == null) { System.out.println("ERR no peer"); System.exit(3); }
            List<Engine.Source> l = new ArrayList<>();
            for (String f : Arrays.copyOfRange(a, 7, a.length)) l.add(new Engine.Source() {
                public String name() { return new File(f).getName(); }
                public long size() { return new File(f).length(); }
                public InputStream open() throws IOException { return new FileInputStream(f); }
            });
            e.send(p, l);
            String s = end.take();
            e.stop();
            Thread.sleep(300);
            System.exit(s.equals("done") ? 0 : 1);
        }
        Thread.sleep(Long.MAX_VALUE);
    }
}
