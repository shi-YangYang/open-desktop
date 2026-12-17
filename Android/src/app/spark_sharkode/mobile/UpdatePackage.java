package app.spark_sharkode.mobile;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.File;
import java.io.FileNotFoundException;

/** Never resolve caller-controlled paths. The installer can read only the verified APK. */
public final class UpdatePackage extends ContentProvider {
    static final String TYPE="application/vnd.android.package-archive";
    static File file(Context c){return new File(c.getCacheDir(),"verified-update.apk");}
    static Uri uri(Context c){return Uri.parse("content://"+c.getPackageName()+".update/client.apk");}
    @Override public boolean onCreate(){return true;}
    @Override public String getType(Uri u){return uri(getContext()).equals(u)?TYPE:null;}
    @Override public ParcelFileDescriptor openFile(Uri u,String mode)throws FileNotFoundException{
        if(!uri(getContext()).equals(u)||!"r".equals(mode))throw new FileNotFoundException();
        return ParcelFileDescriptor.open(file(getContext()),ParcelFileDescriptor.MODE_READ_ONLY);
    }
    @Override public Cursor query(Uri u,String[] fields,String where,String[] args,String order){
        if(!uri(getContext()).equals(u))return null;
        if(fields==null)fields=new String[]{OpenableColumns.DISPLAY_NAME,OpenableColumns.SIZE};
        MatrixCursor cursor=new MatrixCursor(fields);
        Object[] row=new Object[fields.length];
        for(int i=0;i<fields.length;i++){
            if(OpenableColumns.DISPLAY_NAME.equals(fields[i]))row[i]="spark-sharkode.apk";
            if(OpenableColumns.SIZE.equals(fields[i]))row[i]=file(getContext()).length();
        }
        cursor.addRow(row);return cursor;
    }
    @Override public Uri insert(Uri u,ContentValues v){throw new UnsupportedOperationException();}
    @Override public int delete(Uri u,String w,String[] a){throw new UnsupportedOperationException();}
    @Override public int update(Uri u,ContentValues v,String w,String[] a){throw new UnsupportedOperationException();}
}
