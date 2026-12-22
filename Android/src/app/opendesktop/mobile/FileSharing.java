package app.opendesktop.mobile;

import android.app.Activity;
import android.content.ContentResolver;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.provider.OpenableColumns;
import android.widget.Toast;
import java.io.*;
import java.util.Arrays;
import java.util.concurrent.*;
import org.json.*;
import session.FileTransfer;
import session.Link;

/** Only user-picked documents are sent. Incoming files go to a dedicated downloads folder. */
final class FileSharing {
    private static final int OPEN=43;
    private final Main host;
    private final android.os.Handler ui=new android.os.Handler(android.os.Looper.getMainLooper());
    private JSONObject transfer;
    private final ThreadPoolExecutor work=new ThreadPoolExecutor(1,1,0L,TimeUnit.MILLISECONDS,
        new ArrayBlockingQueue<>(32));
    private volatile FileTransfer exchange;
    private String last="";
    private boolean picker;
    private final Runnable poll=()->run(FileTransfer::status);

    FileSharing(Main host){this.host=host;}

    void describe(JSONObject state) throws JSONException {
        state.put("files",exchange!=null);
        if(transfer!=null)state.put("transfer",transfer);
    }
    void command(String op,String id){
        if(exchange==null||picking())return;
        if(transfer==null&&"file".equals(op))choose();
        else if("cancel".equals(op)&&transfer!=null&&id.equals(transfer.optString("id")))
            run(f->f.cancel(id));
    }
    void configure(Link link,boolean enabled){
        if(!enabled||link==null){reset();return;}
        if(exchange!=null)return;
        exchange=link.newFileTransfer(host.getCacheDir().getAbsolutePath());
        if(exchange!=null)exchange.autoReceive();
        host.changed();
    }
    boolean picking(){return picker;}
    private void choose(){
        Intent intent=new Intent(Intent.ACTION_OPEN_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType("*/*");
        picker=true;
        try{host.startActivityForResult(intent,OPEN);}
        catch(RuntimeException missing){
            picker=false;note("无法打开系统文件选择器。");
        }
    }
    private void note(String text){Toast.makeText(host,text,Toast.LENGTH_LONG).show();}
    boolean result(int request,int result,Intent data){
        if(request!=OPEN)return false;
        if(!picker)return true;
        picker=false;
        if(result!=Activity.RESULT_OK||data==null||exchange==null)return true;
        Uri uri=data.getData();
        if(uri==null||!"content".equals(uri.getScheme())||
                (host.getPackageName()+".update").equals(uri.getAuthority())){
            note("请选择系统文档提供的文件。");return true;
        }
        run(f->offer(f,uri));
        return true;
    }
    private void offer(FileTransfer f,Uri uri)throws Exception{
        ContentResolver resolver=host.getContentResolver();
        String name=null;
        try(Cursor c=resolver.query(uri,new String[]{OpenableColumns.DISPLAY_NAME},null,null,null)){
            if(c!=null&&c.moveToFirst())name=c.getString(0);
        }
        if(name==null||name.isEmpty())throw new IOException("文件名不可用。");
        String id=f.begin(name);
        try(InputStream source=resolver.openInputStream(uri)){
            if(source==null)throw new IOException("无法读取文件。");
            byte[] b=new byte[65536];
            int n;
            while((n=source.read(b))!=-1){
                if(f!=exchange){f.cancel(id);return;}
                if(n>0)f.appendBytes(id,n==b.length?b:Arrays.copyOf(b,n));
            }
            f.offer(id);
        }catch(Exception failed){f.cancel(id);throw failed;}
    }
    void receive(String packet,boolean end){
        run(f->{
            f.receive(packet);
            if(!end||f!=exchange)return;
            JSONObject completed=new JSONObject(f.status());
            if(!"verified".equals(completed.optString("state")))return;
            String id=completed.getString("id");
            try{
                ReceivedFiles.save(host,completed.getString("name"),out->{
                    long size=completed.getLong("size");
                    for(long pos=0;pos<size;){
                        if(f!=exchange)throw new InterruptedIOException();
                        byte[] b=f.readBytes(id,pos);
                        if(b==null||b.length==0)throw new EOFException();
                        out.write(b);
                        pos+=b.length;
                    }
                    if(f!=exchange)throw new InterruptedIOException();
                });
                f.saved(id);
            }catch(Exception e){
                f.saveFailed(id);
            }
        });
    }
    private interface Operation {void apply(FileTransfer f)throws Exception;}
    private void run(Operation operation){
        FileTransfer f=exchange;
        if(f==null)return;
        try{
            work.execute(()->{
                try{operation.apply(f);}
                catch(Exception e){host.runOnUiThread(()->{
                    if(f==exchange)note("文件操作未完成，请检查文件名、读写权限和可用空间。");
                });}
                String status=f.status();
                host.runOnUiThread(()->{if(f==exchange)show(status);});
            });
        }catch(RejectedExecutionException overflow){
            reset();note("文件通道繁忙，传输已取消。");
        }
    }
    private void show(String raw){
        ui.removeCallbacks(poll);
        try{
            JSONObject status=new JSONObject(raw);
            String state=status.getString("state");
            if(!state.isEmpty())ui.postDelayed(poll,1100);
            if(raw.equals(last))return;
            last=raw;
            transfer=state.isEmpty()?null:new JSONObject(status,new String[]{"state","id","name","size","done"});
            host.changed();
            if(transfer==null&&!status.optString("message").isEmpty())note(status.optString("message"));
        }catch(JSONException invalid){reset();}
    }
    void reset(){
        picker=false;last="";
        ui.removeCallbacks(poll);
        transfer=null;
        host.changed();
        FileTransfer previous=exchange;exchange=null;
        if(previous!=null){
            work.getQueue().clear();
            work.execute(previous::close);
        }
    }
    void close(){reset();work.shutdown();}
}
