package app.opendesktop.mobile;

import android.app.AlertDialog;
import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.view.WindowManager;
import android.view.inputmethod.EditorInfo;
import android.text.InputFilter;
import android.text.InputType;
import android.widget.*;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.*;
import session.Account;
import session.Link;

/** All vault and network work is serialized off the main thread. Each
 * callback is tied to the visible account, never a previous login. */
final class DeviceList {
    private final Main host;
    private final Handler ui=new Handler(Looper.getMainLooper());
    private final ExecutorService work=Executors.newSingleThreadExecutor();
    private final Runnable update=this::refresh;
    private JSONArray rows=new JSONArray();
    private int epoch;
    private boolean active, reading, showing=true, stale;
    private String last;
    private Account account;
    private AlertDialog confirmation;

    DeviceList(Main host) { this.host=host; }

    void describe(JSONObject state) throws JSONException {
        state.put("devices", rows).put("stale", stale);
    }

    void account(Account next){
        epoch++;account=next;reading=false;
        if(confirmation!=null)confirmation.dismiss();
        last=null;rows=new JSONArray();stale=false;refresh();
    }
    void foreground(boolean on){
        active=on;
        ui.removeCallbacks(update);
        if(active)refresh();
        else{
            if(confirmation!=null)confirmation.dismiss();
        }
    }
    void showing(boolean visible){
        if(showing==visible)return;
        showing=visible;
        if(showing)refresh();
    }
    void sessionEnded(){
        // Closing a link posts its stop asynchronously, including a just-paired link.
        if(!active||account==null)return;
        ui.removeCallbacks(update);
        ui.postDelayed(update,600);
    }
    void refresh(){
        ui.removeCallbacks(update);
        Account current=account;
        if(!active||current==null||reading)return;
        reading=true;
        int version=epoch;
        work.execute(()->{
            String result;
            try{result=current.devices();}catch(Exception failure){result="";}
            String data=result;
            ui.post(()->{
                if(version!=epoch)return;
                reading=false;
                if(!active)return;
                if(showing&&!data.equals(last))render(data);
                // The directory also reports presence (35 s window). Keep that alive
                // without rebuilding hidden rows or polling at the interactive rate.
                ui.postDelayed(update,showing?6000:15000);
            });
        });
    }
    // Expose display data only. Native code resolves the selected id and its
    // current flags, rather than trusting a name or permission provided by JS.
    private void render(String data) {
        try {
            JSONArray entries=new JSONArray(data);
            JSONArray fresh=new JSONArray();
            for(int i=0;i<entries.length();i++) {
                JSONObject row=entries.getJSONObject(i);
                boolean unbound="share".equals(row.optString("role"));
                if(!unbound&&!"viewer".equals(row.optString("role"))) continue;
                JSONObject rights=row.getJSONObject("rights");
                fresh.put(new JSONObject().put("id", row.getString("id"))
                    .put("number", row.optString("number"))
                    .put("sharing", row.optBoolean("sharing")).put("unbound", unbound)
                    .put("accountJoin",row.optBoolean("accountJoin")).put("needsPassword",row.optBoolean("needsPassword"))
                    .put("onlineSince",row.optLong("onlineSince"))
                    .put("name", row.getString("host")).put("enabled", rights.getBoolean("enabled"))
                    .put("control", rights.getBoolean("control")).put("online", row.getBoolean("hostOnline"))
                    .put("connected", row.optBoolean("connected")).put("canReturn", row.optBoolean("canReturn"))
                    .put("hostLocked", row.optBoolean("hostLocked")).put("needsCode", row.optBoolean("needsCode")));
            }
            rows=fresh;
            stale=false;
        } catch(JSONException missing) { stale=true; }
        last=data;
        host.changed();
    }

    void action(String action,String id,String password) {
        if(!active || account==null || confirmation!=null) return;
        for(int i=0;i<rows.length();i++) {
            JSONObject row=rows.optJSONObject(i);
            if(!id.equals(row.optString("id")) || row.optBoolean("unbound")) continue;
            String name=row.optString("name");
            if("forget".equals(action)) remove(id,name);
            else if("disconnect".equals(action)) disconnect(id);
            else if("join".equals(action) && !stale && row.optBoolean("online")
                && row.optBoolean("enabled") && !row.optBoolean("connected") && !row.optBoolean("hostLocked")) {
                if(row.optBoolean("needsPassword")) host.connectDevice(id,name,password);
                else if(row.optBoolean("needsCode")) verify(id,name);
                else host.connectDevice(id,name,"");
            }
            return;
        }
    }

    private void verify(String id,String label){
        int version=epoch;
        EditText field=host.input("8 位设备验证码");
        field.setInputType(InputType.TYPE_CLASS_NUMBER|InputType.TYPE_NUMBER_VARIATION_PASSWORD);
        field.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
        field.setImeOptions(EditorInfo.IME_ACTION_GO);
        field.setFilters(new InputFilter[]{new InputFilter.LengthFilter(8)});
        new ClientStyle(host).field(field);
        LinearLayout body=host.column();
        body.setPadding(host.dp(20),host.dp(10),host.dp(20),0);
        body.addView(field);
        AlertDialog dialog=new AlertDialog.Builder(host).setTitle("连接「"+label+"」")
            .setMessage("在电脑的设备列表中查看验证码").setView(body)
            .setNegativeButton("取消",null).setPositiveButton("连接",null).create();
        confirmation=dialog;
        dialog.setOnDismissListener(d->{
            field.setText("");
            if(confirmation==d)confirmation=null;
        });
        dialog.getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_VISIBLE);
        field.requestFocus();
        dialog.show();
        Button connect=dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        connect.setEnabled(false);
        ClientStyle.whenEdited(field,()->connect.setEnabled(field.length()==8));
        field.setOnEditorActionListener((v,action,event)->{
            if(action!=EditorInfo.IME_ACTION_GO)return false;
            if(connect.isEnabled())connect.performClick();
            return true;
        });
        connect.setOnClickListener(v->{
            if(version!=epoch||!active||field.length()!=8)return;
            String code=field.getText().toString();
            dialog.dismiss();
            host.connectDevice(id,label,code);
        });
    }
    private void disconnect(String id){
        int version=epoch;
        Account current=account;
        if(current==null||!active)return;
        RemoteTab tab=host.tabForRow(id);
        if(tab!=null){
            if(tab.disconnectRequested)return;
            tab.disconnectRequested=true;
        }
        work.execute(()->{
            try{current.disconnectDevice(id);ui.post(()->{if(epoch==version)refresh();});}
            catch(Exception error){
                if(tab!=null)ui.post(()->tab.disconnectRequested=false);
                note(version,"未能断开连接，请检查网络后重试。");
            }
        });
    }
    private void remove(String id,String label){
        int version=epoch;
        Account current=account;
        if(current==null)return;
        confirmation=new AlertDialog.Builder(host).setTitle("解除绑定？")
            .setMessage("将撤销与「"+label+"」的绑定，需要重新配对才能连接。")
            .setNegativeButton("取消",null).setPositiveButton("确认解除",(d,which)->{
                if(version!=epoch||!active)return;
                work.execute(()->{
                    try{current.forgetDevice(id);ui.post(()->{if(epoch==version)refresh();});}
                    catch(Exception error){note(version,"解除失败，请检查网络。");}
                });
            }).show();
        confirmation.setOnDismissListener(d->{if(confirmation==d)confirmation=null;});
    }
    void bind(Link link,String name){
        Account current=account;
        if(current==null||name.isEmpty())return;
        int version=epoch;
        work.execute(()->{
            try{
                current.bindDevice(link,name);
                ui.post(()->{if(epoch==version)refresh();});
            }catch(Exception error){note(version,"本次未绑定，请检查网络后重新配对。");}
        });
    }
    private void note(int version,String message){
        ui.post(()->{if(active&&version==epoch)Toast.makeText(host,message,Toast.LENGTH_LONG).show();});
    }
    void close(){
        active=false;epoch++;account=null;
        ui.removeCallbacksAndMessages(null);
        if(confirmation!=null)confirmation.dismiss();
        work.shutdownNow();
    }
}
