import company.sala.wifihole.core.*;
import java.io.*;
import java.nio.channels.Channels;
import java.nio.channels.FileChannel;
import java.nio.file.*;
import java.util.*;
import java.util.concurrent.*;

/** The Android engine without a phone. Same arguments as whtest in desktop/cmd. */
public class JTest {
    static Engine e;
    static String stage = "";

    static class P implements Engine.Part {
        final Path f;
        P(Path f) { this.f = f; }
        Path part() { return Paths.get(f + ".part"); }
        public String token() { return f.toString(); }
        public long length() throws IOException { return Files.exists(part()) ? Files.size(part()) : 0; }
        public InputStream read(long from) throws IOException { InputStream i = Files.newInputStream(part()); i.skip(from); return i; }
        public OutputStream write(long from) throws IOException {
            FileChannel c = FileChannel.open(part(), StandardOpenOption.CREATE, StandardOpenOption.WRITE);
            c.truncate(from);
            c.position(from);
            return Channels.newOutputStream(c);
        }
        public Object commit() throws IOException { Files.move(part(), f, StandardCopyOption.REPLACE_EXISTING); return f; }
        public void delete() { try { Files.deleteIfExists(part()); } catch (IOException x) { } }
    }

    public static void main(String[] a) throws Exception {
        String cmd = a[4];
        Path in = Paths.get(a[0], "in");
        BlockingQueue<String> online = new LinkedBlockingQueue<>(), end = new LinkedBlockingQueue<>();
        Engine.Store store = new Engine.Store() {
            public long free() { return System.getenv("FREE") != null ? Long.parseLong(System.getenv("FREE")) : Long.MAX_VALUE / 2; }
            public Engine.Part create(List<String> parts) throws IOException {
                Path p = in;
                for (String s : parts) p = p.resolve(s);
                Files.createDirectories(p.getParent());
                return new P(p);
            }
            public Engine.Part reopen(String t) { return new P(Paths.get(t)); }
            public Object saved(String t) { return Paths.get(t); }
        };
        boolean[] picked = {false};
        e = new Engine(new File(a[0], "conf"), a[1], "android", store, null, new Engine.Events() {
            public void devices(List<Engine.Device> l) {
                for (Engine.Device d : l) {
                    System.out.println("DEVICE " + d.name + " " + d.os + " " + d.online);
                    if (d.online && a.length > 5 && d.name.equals(a[5])) online.add(d.id);
                }
            }
            public void notice(String s) { }
            public synchronized void pair(Engine.PairState p) {
                if (!p.stage.equals(stage)) {
                    stage = p.stage;
                    System.out.println("PAIR " + stage + " code=" + p.code + " " + p.peer + " " + p.error);
                    if (stage.equals("code")) new Thread(() -> e.pairConfirm(true)).start();
                    if (stage.equals("done") || stage.equals("error")) end.add(stage);
                }
                if (a.length > 5 && cmd.equals("pair") && !picked[0]) for (Engine.Device f : p.found) if (f.name.equals(a[5])) {
                    picked[0] = true;
                    new Thread(() -> e.pairPick(f.id)).start();
                }
            }
            public void transfer(Engine.Transfer t) {
                if (!t.state.equals("active") || t.done == t.resumed)
                    System.out.println("TRANSFER " + (t.incoming ? "in " : "out ") + t.state + " " + t.title + " " + t.done + "/" + t.total + " \"resumed\":" + t.resumed + " " + t.error);
                if (!t.incoming && t.finished()) end.add(t.state);
            }
        });
        e.testMode(Integer.parseInt(a[2]), Integer.parseInt(a[3]));
        e.start();
        if (cmd.equals("pair")) {
            e.pairStart();
            String s = end.poll(90, TimeUnit.SECONDS);
            Thread.sleep(2000);
            e.stop();
            Thread.sleep(300);
            System.exit("done".equals(s) ? 0 : 1);
        }
        if (cmd.equals("send")) {
            String p = online.poll(60, TimeUnit.SECONDS);
            if (p == null) { System.out.println("TIMEOUT"); System.exit(3); }
            List<Engine.Source> l = new ArrayList<>();
            for (String f : Arrays.copyOfRange(a, 6, a.length)) try (java.util.stream.Stream<Path> w = Files.walk(Paths.get(f))) {
                for (Path x : (Iterable<Path>) w.filter(Files::isRegularFile)::iterator) l.add(new Engine.Source() {
                    final long size = x.toFile().length(), time = x.toFile().lastModified();
                    public String name() { return Paths.get(f).getParent().relativize(x).toString(); }
                    public long size() { return size; }
                    public long time() { return time; }
                    public InputStream open(long from) throws IOException { FileInputStream i = new FileInputStream(x.toFile()); i.getChannel().position(from); return i; }
                });
            }
            String no = e.send(p, l);
            if (no != null) { System.out.println("ERR " + no); System.exit(2); }
            String s = end.take();
            e.stop();
            Thread.sleep(300);
            System.exit(s.equals("done") ? 0 : 1);
        }
        Thread.sleep(Long.MAX_VALUE);
    }
}
