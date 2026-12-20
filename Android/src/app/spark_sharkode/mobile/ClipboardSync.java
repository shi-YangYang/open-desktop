package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.os.PersistableBundle;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import org.json.JSONObject;
import org.json.JSONException;

/** No background clipboard service: listen only during bilateral consent.
 * Do not send clipboard history or load data from another app's URI. */
final class ClipboardSync {
    private final Main host;
    private final java.util.function.Predicate<String> send;
    private final ClipboardManager board;
    private final ClipboardManager.OnPrimaryClipChangedListener watcher=this::changed;
    private boolean available,requested,enabled;
    private String last;
    private AlertDialog confirm;

    ClipboardSync(Main host,java.util.function.Predicate<String> send) {
        this.send=send;
        this.host=host;
        board=host.getSystemService(ClipboardManager.class);
    }
    String title(){
        return !available?"":enabled?"关闭同步":requested?"取消同步":"剪贴板";
    }
    void toggle(){
        if(enabled||requested){
            stop();
            send.test("{\"type\":\"clipState\",\"enabled\":false}");
            return;
        }
        if(!available)return;
        confirm=new AlertDialog.Builder(host).setTitle("开启剪贴板同步？")
            .setMessage("仅在当前会话中同步双方新复制的文本，可能包含敏感信息。")
            .setNegativeButton("取消",null)
            .setPositiveButton("开启",(d,id)->{
                if(available&&send.test("{\"type\":\"clipState\",\"enabled\":true}")){
                    requested=true;
                    host.changed();
                }
            }).show();
    }
    private void stop(){
        if(enabled)board.removePrimaryClipChangedListener(watcher);
        enabled=false;requested=false;last=null;
        host.changed();
        if(confirm!=null){confirm.dismiss();confirm=null;}
    }
    void pause(){
        if(requested||enabled)send.test("{\"type\":\"clipState\",\"enabled\":false}");
        stop();
    }
    void reset(){
        stop();available=false;
    }
    private static boolean valid(String s){
        return s!=null&&!s.isEmpty()&&s.indexOf(0)<0&&s.getBytes(StandardCharsets.UTF_8).length<=16384
            &&!s.toLowerCase(Locale.ROOT).contains("spark-sharkode://");
    }
    void receive(JSONObject msg){
        String op=msg.optString("type");
        if(op.equals("hello")){
            available=board!=null&&msg.optBoolean("clipboard");
            if(available)host.changed();
            else reset();
        }else if(available&&op.equals("clipState")){
            if(msg.optBoolean("revoked")){reset();return;}
            if(!requested||!msg.optBoolean("enabled")){stop();return;}
            if(!enabled){
                enabled=true;host.changed();
                board.addPrimaryClipChangedListener(watcher);
            }
        }else if(enabled&&host.hasWindowFocus()&&op.equals("clipText")){
            String text=msg.optString("text","");
            if(valid(text)){
                try{
                    last=text;
                    board.setPrimaryClip(ClipData.newPlainText("Open Desktop",text));
                }catch(SecurityException denied){stop();}
            }
        }
    }
    private void changed(){
        if(!enabled||!host.hasWindowFocus())return;
        try{
            ClipDescription desc=board.getPrimaryClipDescription();
            if(desc==null||!desc.hasMimeType(ClipDescription.MIMETYPE_TEXT_PLAIN))return;
            PersistableBundle extras=desc.getExtras();
            if(extras!=null&&extras.getBoolean("android.content.extra.IS_SENSITIVE",false))return;
            ClipData data=board.getPrimaryClip();
            if(data==null||data.getItemCount()!=1||data.getItemAt(0).getText()==null)return;
            String text=data.getItemAt(0).getText().toString();
            if(!valid(text)||text.equals(last))return;
            String msg=new JSONObject().put("type","clipText").put("text",text).toString();
            if(msg.getBytes(StandardCharsets.UTF_8).length<65000&&send.test(msg))last=text;
        }catch(JSONException|SecurityException ignored){}
    }
}
