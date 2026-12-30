package company.sala.wifihole.core;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.math.BigInteger;
import java.net.Socket;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.StandardCopyOption;
import java.security.KeyFactory;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.security.PrivateKey;
import java.security.SecureRandom;
import java.security.Signature;
import java.security.cert.Certificate;
import java.security.cert.CertificateException;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.security.spec.ECGenParameterSpec;
import java.security.spec.PKCS8EncodedKeySpec;
import java.util.Base64;
import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import javax.net.ssl.KeyManagerFactory;
import javax.net.ssl.SSLContext;
import javax.net.ssl.SSLEngine;
import javax.net.ssl.SSLSocket;
import javax.net.ssl.TrustManager;
import javax.net.ssl.X509ExtendedTrustManager;

/** This device's self-made certificate. It holds no personal information. */
public final class Identity {
    public final String fingerprint;
    private final SSLContext tls;

    public Identity(File dir, boolean startOver) throws Exception {
        File f = new File(dir, "identity.txt");
        if (startOver) Files.deleteIfExists(f.toPath());
        byte[] cert = null, key = null;
        if (f.exists()) {
            try {
                String[] p = new String(Files.readAllBytes(f.toPath()), StandardCharsets.US_ASCII).trim().split("\n");
                cert = Base64.getDecoder().decode(p[0]);
                key = Base64.getDecoder().decode(p[1]);
            } catch (RuntimeException e) { cert = null; }
        }
        if (cert == null) {
            KeyPairGenerator g = KeyPairGenerator.getInstance("EC");
            g.initialize(new ECGenParameterSpec("secp256r1"));
            KeyPair kp = g.generateKeyPair();
            cert = selfSigned(kp);
            key = kp.getPrivate().getEncoded();
            File tmp = new File(dir, "identity.tmp");
            Base64.Encoder b = Base64.getEncoder();
            Files.write(tmp.toPath(), (b.encodeToString(cert) + "\n" + b.encodeToString(key) + "\n").getBytes(StandardCharsets.US_ASCII));
            Files.move(tmp.toPath(), f.toPath(), StandardCopyOption.REPLACE_EXISTING);
        }
        PrivateKey pk = KeyFactory.getInstance("EC").generatePrivate(new PKCS8EncodedKeySpec(key));
        Certificate c = CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(cert));
        KeyStore ks = KeyStore.getInstance("PKCS12");
        ks.load(null, null);
        char[] none = new char[0];
        ks.setKeyEntry("wifihole", pk, none, new Certificate[]{c});
        KeyManagerFactory kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm());
        kmf.init(ks, none);
        tls = SSLContext.getInstance("TLSv1.3");
        tls.init(kmf.getKeyManagers(), new TrustManager[]{new PinLater()}, new SecureRandom());
        fingerprint = hex(sha256(cert));
    }

    /** Wraps a connection in TLS 1.3 where both sides must prove who they are. */
    SSLSocket wrap(Socket raw, boolean client) throws IOException {
        SSLSocket s = (SSLSocket) tls.getSocketFactory().createSocket(raw, raw.getInetAddress().getHostAddress(), raw.getPort(), true);
        s.setUseClientMode(client);
        if (!client) s.setNeedClientAuth(true);
        s.setEnabledProtocols(new String[]{"TLSv1.3"});
        return s;
    }

    static String peer(SSLSocket s) throws Exception {
        return hex(sha256(s.getSession().getPeerCertificates()[0].getEncoded()));
    }

    /**
     * A home network has no certificate authority, so there is no chain to check here. The TLS
     * handshake still proves the peer owns its certificate, and Engine compares the fingerprint.
     */
    private static final class PinLater extends X509ExtendedTrustManager {
        private void check(X509Certificate[] c) throws CertificateException {
            if (c == null || c.length == 0) throw new CertificateException("no certificate");
        }
        @Override public void checkClientTrusted(X509Certificate[] c, String a) throws CertificateException { check(c); }
        @Override public void checkServerTrusted(X509Certificate[] c, String a) throws CertificateException { check(c); }
        @Override public void checkClientTrusted(X509Certificate[] c, String a, Socket s) throws CertificateException { check(c); }
        @Override public void checkServerTrusted(X509Certificate[] c, String a, Socket s) throws CertificateException { check(c); }
        @Override public void checkClientTrusted(X509Certificate[] c, String a, SSLEngine e) throws CertificateException { check(c); }
        @Override public void checkServerTrusted(X509Certificate[] c, String a, SSLEngine e) throws CertificateException { check(c); }
        @Override public X509Certificate[] getAcceptedIssuers() { return new X509Certificate[0]; }
    }

    // ---- a minimal X.509 v3 certificate, written by hand because Android has no public API for it

    private static byte[] der(int tag, byte[]... parts) {
        ByteArrayOutputStream body = new ByteArrayOutputStream();
        for (byte[] p : parts) body.write(p, 0, p.length);
        ByteArrayOutputStream o = new ByteArrayOutputStream();
        o.write(tag);
        int n = body.size();
        if (n < 128) o.write(n);
        else if (n < 256) { o.write(0x81); o.write(n); }
        else { o.write(0x82); o.write(n >> 8); o.write(n); }
        o.write(body.toByteArray(), 0, n);
        return o.toByteArray();
    }

    private static byte[] selfSigned(KeyPair kp) throws Exception {
        byte[] alg = der(0x30, der(0x06, new byte[]{0x2a, (byte) 0x86, 0x48, (byte) 0xce, 0x3d, 0x04, 0x03, 0x02})); // ecdsa-with-SHA256
        byte[] name = der(0x30, der(0x31, der(0x30, der(0x06, new byte[]{0x55, 0x04, 0x03}), der(0x0c, "wifihole".getBytes(StandardCharsets.US_ASCII)))));
        byte[] dates = der(0x30, der(0x17, "200101000000Z".getBytes(StandardCharsets.US_ASCII)), der(0x17, "490101000000Z".getBytes(StandardCharsets.US_ASCII)));
        BigInteger serial = new BigInteger(120, new SecureRandom()).add(BigInteger.ONE);
        byte[] tbs = der(0x30, der(0xa0, der(0x02, new byte[]{2})), der(0x02, serial.toByteArray()), alg, name, dates, name, kp.getPublic().getEncoded());
        Signature s = Signature.getInstance("SHA256withECDSA");
        s.initSign(kp.getPrivate());
        s.update(tbs);
        byte[] sig = s.sign();
        byte[] bits = new byte[sig.length + 1];
        System.arraycopy(sig, 0, bits, 1, sig.length);
        return der(0x30, tbs, alg, der(0x03, bits));
    }

    static byte[] sha256(byte[]... parts) {
        try {
            MessageDigest d = MessageDigest.getInstance("SHA-256");
            for (byte[] p : parts) d.update(p);
            return d.digest();
        } catch (Exception e) { throw new IllegalStateException(e); }
    }

    static byte[] hmac(String key, String text) {
        try {
            Mac m = Mac.getInstance("HmacSHA256");
            m.init(new SecretKeySpec(unhex(key), "HmacSHA256"));
            return m.doFinal(text.getBytes(StandardCharsets.US_ASCII));
        } catch (Exception e) { throw new IllegalStateException(e); }
    }

    static String hex(byte[] b) {
        StringBuilder s = new StringBuilder();
        for (byte x : b) s.append(String.format("%02x", x));
        return s.toString();
    }

    static byte[] unhex(String s) {
        if (s.length() % 2 != 0) return new byte[0];
        byte[] b = new byte[s.length() / 2];
        try {
            for (int i = 0; i < b.length; i++) b[i] = (byte) Integer.parseInt(s.substring(2 * i, 2 * i + 2), 16);
        } catch (NumberFormatException e) { return new byte[0]; }
        return b;
    }
}
