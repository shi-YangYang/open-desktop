package app.opendesktop.mobile;

import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.MediaStore;
import android.webkit.MimeTypeMap;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.util.Locale;

/** Publish a new download only after the file channel has checked its length and SHA-256. */
final class ReceivedFiles {
    private static final String FOLDER = "Open Desktop";
    interface Copy { void write(OutputStream out) throws Exception; }

    static void save(Context context, String name, Copy copy) throws Exception {
        if (Build.VERSION.SDK_INT < 29) {
            savePrivate(context, name, copy);
            return;
        }
        ContentValues values = new ContentValues();
        values.put(MediaStore.Downloads.DISPLAY_NAME, name);
        values.put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/" + FOLDER);
        String ext = name.substring(name.lastIndexOf('.') + 1).toLowerCase(Locale.ROOT);
        String mime = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext);
        values.put(MediaStore.Downloads.MIME_TYPE, mime == null ? "application/octet-stream" : mime);
        values.put(MediaStore.Downloads.IS_PENDING, 1);
        ContentResolver resolver = context.getContentResolver();
        Uri item = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values);
        if (item == null) throw new IOException();
        boolean published = false;
        try {
            try (OutputStream out = resolver.openOutputStream(item, "w")) {
                if (out == null) throw new IOException();
                copy.write(out);
            }
            values.clear();
            values.put(MediaStore.Downloads.IS_PENDING, 0);
            if (resolver.update(item, values, null, null) != 1) throw new IOException();
            published = true;
        } finally {
            if (!published) resolver.delete(item, null, null);
        }
    }

    // Android 9 has no scoped Downloads collection. Avoid broad storage permissions.
    private static void savePrivate(Context context, String name, Copy copy) throws Exception {
        File downloads = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS);
        if (downloads == null) throw new IOException();
        File folder = new File(downloads, FOLDER);
        if (!folder.mkdirs() && !folder.isDirectory()) throw new IOException();
        int dot = name.lastIndexOf('.');
        if (dot <= 0) dot = name.length();
        File dest = new File(folder, name);
        for (int n = 1; !dest.createNewFile(); n++) {
            dest = new File(folder, name.substring(0, dot) + " (" + n + ")" + name.substring(dot));
        }
        try (OutputStream out = new FileOutputStream(dest)) {
            copy.write(out);
        } catch (Exception error) {
            dest.delete();
            throw error;
        }
    }
}
