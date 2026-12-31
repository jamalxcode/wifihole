package company.sala.wifihole;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import company.sala.wifihole.mobile.Vault;
import java.security.KeyStore;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** Encrypts this device's keys with one that Android keeps in the phone's secure hardware and never hands out. */
final class Keys implements Vault {
    private static final String STORE = "AndroidKeyStore", NAME = "wifihole";

    private static synchronized SecretKey key() throws Exception {
        KeyStore s = KeyStore.getInstance(STORE);
        s.load(null);
        SecretKey k = (SecretKey) s.getKey(NAME, null);
        if (k != null) return k;
        KeyGenerator g = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, STORE);
        // a separate security chip if the phone has one, or else the secure part of its processor
        for (boolean chip : new boolean[]{true, false}) try {
            g.init(new KeyGenParameterSpec.Builder(NAME, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).setKeySize(256).setIsStrongBoxBacked(chip).build());
            return g.generateKey();
        } catch (java.security.ProviderException e) { if (!chip) throw e; }
        throw new IllegalStateException();
    }

    @Override public byte[] seal(byte[] b) throws Exception {
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.ENCRYPT_MODE, key());
        byte[] iv = c.getIV(), body = c.doFinal(b), out = Arrays.copyOf(iv, iv.length + body.length);
        if (iv.length != 12) throw new IllegalStateException("unexpected");
        System.arraycopy(body, 0, out, 12, body.length);
        return out;
    }

    @Override public byte[] open(byte[] b) throws Exception {
        Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
        c.init(Cipher.DECRYPT_MODE, key(), new GCMParameterSpec(128, b, 0, 12));
        return c.doFinal(b, 12, b.length - 12);
    }
}
