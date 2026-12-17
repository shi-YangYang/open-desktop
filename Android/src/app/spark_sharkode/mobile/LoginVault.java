package app.spark_sharkode.mobile;

import android.content.Context;
import android.content.SharedPreferences;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.Base64;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;
import session.LoginStore;

/** The Go account calls this only on its login worker, never the UI thread. */
final class LoginVault implements LoginStore {
    private static final String ALIAS="spark-sharkode.login";
    private static final int IV_SIZE=12;
    private final SharedPreferences logins;

    LoginVault(Context context){
        logins=context.getSharedPreferences("login-vault",Context.MODE_PRIVATE);
    }

    private static SecretKey key(boolean create) throws Exception {
        KeyStore store=KeyStore.getInstance("AndroidKeyStore");
        store.load(null);
        SecretKey previous=(SecretKey)store.getKey(ALIAS,null);
        if(previous!=null||!create)return previous;
        KeyGenerator generator=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");
        generator.init(new KeyGenParameterSpec.Builder(ALIAS,
                KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT)
            .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
        return generator.generateKey();
    }

    @Override public String readLogin(String id){
        String saved=logins.getString(id,"");
        if(saved.isEmpty())return "";
        try{
            byte[] raw=Base64.decode(saved,Base64.NO_WRAP);
            if(raw.length<=IV_SIZE)return "";
            Cipher cipher=Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.DECRYPT_MODE,key(false),new GCMParameterSpec(128,raw,0,IV_SIZE));
            cipher.updateAAD(id.getBytes(StandardCharsets.UTF_8));
            return new String(cipher.doFinal(raw,IV_SIZE,raw.length-IV_SIZE),StandardCharsets.UTF_8);
        }catch(Exception unavailable){return "";}
    }

    @Override public void writeLogin(String id,String value){
        if(value.isEmpty()){
            logins.edit().remove(id).commit();
            return;
        }
        try{
            Cipher cipher=Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.ENCRYPT_MODE,key(true));
            cipher.updateAAD(id.getBytes(StandardCharsets.UTF_8));
            byte[] iv=cipher.getIV();
            if(iv.length!=IV_SIZE)return;
            byte[] encrypted=cipher.doFinal(value.getBytes(StandardCharsets.UTF_8));
            byte[] raw=ByteBuffer.allocate(iv.length+encrypted.length).put(iv).put(encrypted).array();
            logins.edit().putString(id,Base64.encodeToString(raw,Base64.NO_WRAP)).commit();
        }catch(Exception unavailable){/* Keep this login in memory only. */}
    }
}
