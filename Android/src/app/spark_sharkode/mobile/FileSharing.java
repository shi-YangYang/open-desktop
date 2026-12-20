package app.spark_sharkode.mobile;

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

/** User-selected documents only. No storage permission or shared inbox. */
final class FileSharing {
    private static final int OPEN=43,CREATE=44;
    private final Main host;
    private final android.os.Handler ui=new android.os.Handler(android.os.Looper.getMainLooper());
    private JSONObject transfer;
    private final ThreadPoolExecutor work=new ThreadPoolExecutor(1,1,0L,TimeUnit.MILLISECONDS,
        new ArrayBlockingQueue<>(32));
    private volatile FileTransfer exchange;
    private String selected="",last="";
    private int picker;
    private long length;
    private final Runnable poll=()->run(FileTransfer::status);

    FileSharing(Main host){this.host=host;}

    void describe(JSONObject state) throws JSONException {
        state.put("files",exchange!=null);
        if(transfer!=null)state.put("transfer",transfer);
    }
    void command(String op,String id){
        if(exchange==null||picking())return;
        if(transfer==null){
            if("file".equals(op))choose(OPEN,"","",0);
            return;
        }
        // A delayed tap may not accept or discard the next incoming file.
        if(!id.equals(transfer.optString("id")))return;
        String phase=transfer.optString("state");
        if("accept".equals(op)&&"invited".equals(phase))run(f->f.accept(id));
        if("save".equals(op)&&"verified".equals(phase))
            choose(CREATE,id,transfer.optString("name"),transfer.optLong("size"));
        if("cancel".equals(op))run(f->f.cancel(id));
    }
    void configure(Link link,boolean enabled){
        if(!enabled||link==null){reset();return;}
        if(exchange!=null)return;
        exchange=link.newFileTransfer(host.getCacheDir().getAbsolutePath());
        host.changed();
    }
    boolean picking(){return picker!=0;}
    private void choose(int request,String id,String name,long size){
        if(exchange==null||picking())return;
        Intent intent=new Intent(request==OPEN?Intent.ACTION_OPEN_DOCUMENT:Intent.ACTION_CREATE_DOCUMENT);
        intent.addCategory(Intent.CATEGORY_OPENABLE);
        intent.setType("*/*");
        if(request==CREATE)intent.putExtra(Intent.EXTRA_TITLE,name);
        selected=id;picker=request;length=size;
        try{host.startActivityForResult(intent,request);}
        catch(RuntimeException missing){
            picker=0;note("无法打开系统文件选择器。");
        }
    }
    private void note(String text){Toast.makeText(host,text,Toast.LENGTH_LONG).show();}
    boolean result(int request,int result,Intent data){
        if(request!=OPEN&&request!=CREATE)return false;
        if(request!=picker)return true;
        picker=0;
        if(result!=Activity.RESULT_OK||data==null||exchange==null)return true;
        Uri uri=data.getData();
        if(uri==null||!"content".equals(uri.getScheme())||
                (host.getPackageName()+".update").equals(uri.getAuthority())){
            note("请选择系统文档提供的文件。");return true;
        }
        String id=selected;long size=length;
        if(request==OPEN)run(f->offer(f,uri));
        else run(f->export(f,uri,id,size));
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
    private void export(FileTransfer f,Uri uri,String id,long size)throws Exception{
        // Ensure this dialog still belongs to the verified job before opening
        // the destination. Never pass a remote path to a filesystem API.
        JSONObject check=new JSONObject(f.status());
        if(!id.equals(check.getString("id"))||!"verified".equals(check.getString("state")))return;
        try(OutputStream out=host.getContentResolver().openOutputStream(uri,"wt")){
            if(out==null)throw new IOException("无法写入文件。");
            for(long pos=0;pos<size;){
                byte[] b=f.readBytes(id,pos);
                if(b==null||b.length==0)throw new IOException("保存中断。");
                out.write(b);pos+=b.length;
            }
        }
        f.saved(id);
    }
    void receive(String packet){run(f->f.receive(packet));}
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
            if(!state.isEmpty()&&!state.equals("verified"))ui.postDelayed(poll,1100);
            if(raw.equals(last))return;
            last=raw;
            transfer=state.isEmpty()?null:new JSONObject(status,new String[]{"state","id","name","size","done"});
            host.changed();
            if(transfer==null&&!status.optString("message").isEmpty())note(status.optString("message"));
        }catch(JSONException invalid){reset();}
    }
    void reset(){
        picker=0;selected="";last="";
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
