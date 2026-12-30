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

/** Serialize directory changes without making edits, binds or disconnects
 * wait for a slow presence poll. Callbacks belong to one visible account. */
final class DeviceList {
    private final Main host;
    private final Handler ui=new Handler(Looper.getMainLooper());
    private final ExecutorService work=Executors.newSingleThreadExecutor();
    private final ExecutorService presence=Executors.newSingleThreadExecutor();
    private final Runnable update=this::refresh;
    private JSONArray rows=new JSONArray();
    private int epoch;
    private boolean active, reading, refreshAgain, showing=true, stale;
    private String last;
    private Account account;
    private AlertDialog confirmation;

    DeviceList(Main host) { this.host=host; }

    void describe(JSONObject state) throws JSONException {
        // Statistics update throughout a session. The viewer only needs
        // tab names, not another copy of the entire directory each time.
        state.put("devices", showing ? rows : new JSONArray()).put("stale", stale);
    }

    String title(String id,String fallback){
        if(id==null||id.isEmpty())return fallback;
        for(int i=0;i<rows.length();i++){
            JSONObject row=rows.optJSONObject(i);
            if(!id.equals(row.optString("id"))||row.optBoolean("unbound"))continue;
            String alias=row.optString("alias");
            return alias.isEmpty()?row.optString("name",fallback):alias;
        }
        return fallback;
    }

    // A freshly discovered computer has no binding ID until both sides join.
    // Keep the name the user selected while video is hiding the directory.
    String sharingTitle(String number){
        if(!stale)for(int i=0;i<rows.length();i++){
            JSONObject row=rows.optJSONObject(i);
            if(!row.optBoolean("sharing")||!number.equals(row.optString("number")))continue;
            String alias=row.optString("alias");
            return alias.isEmpty()?row.optString("name",number):alias;
        }
        return number;
    }

    void account(Account next){
        epoch++;account=next;reading=false;refreshAgain=false;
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
        if(!active||current==null)return;
        // A resume, just-finished bind or disconnect may arrive while the
        // previous snapshot is in flight. Coalesce these into one fresh read.
        if(reading){refreshAgain=true;return;}
        refreshAgain=false;
        reading=true;
        int version=epoch;
        presence.execute(()->{
            String result;
            try{result=current.devices();}catch(Exception failure){result="";}
            String data=result;
            ui.post(()->{
                if(version!=epoch)return;
                reading=false;
                if(!active)return;
                if(refreshAgain){refresh();return;}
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
                String role=row.optString("role");
                boolean unbound=!"viewer".equals(role);
                if(unbound&&!"share".equals(role)&&!"saved".equals(role)&&!"self".equals(role)) continue;
                JSONObject rights=row.getJSONObject("rights");
                fresh.put(new JSONObject().put("id", row.getString("id"))
                    .put("number", row.optString("number"))
                    .put("bookKey",row.optString("bookKey")).put("saved","saved".equals(role)).put("self","self".equals(role))
                    .put("canImport",row.optBoolean("canImport"))
                    .put("alias",row.optString("alias")).put("group",row.optString("group"))
                    .put("favorite",row.optBoolean("favorite")).put("lastConnected",row.optLong("lastConnected"))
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

    void action(String action,String id,JSONObject data) {
        if(!active || account==null || confirmation!=null) return;
        for(int i=0;i<rows.length();i++) {
            JSONObject row=rows.optJSONObject(i);
            if(!id.equals(row.optString("id"))) continue;
            if(row.optBoolean("unbound") && (!"edit".equals(action) || row.optString("bookKey").isEmpty())) continue;
            String alias=row.optString("alias");
            String name=alias.isEmpty()?row.optString("name"):alias;
            if("edit".equals(action)) edit(id,data.toString());
            else if("forget".equals(action)) remove(id,name);
            else if("disconnect".equals(action)) disconnect(id);
            else if("join".equals(action) && !stale && row.optBoolean("online")
                && row.optBoolean("enabled") && !row.optBoolean("connected") && !row.optBoolean("hostLocked")) {
                if(row.optBoolean("needsPassword")) host.connectDevice(id,name,data.optString("password"));
                else if(row.optBoolean("needsCode")) verify(id,name);
                else host.connectDevice(id,name,"");
            }
            return;
        }
    }

    private void edit(String id,String changes){
        int version=epoch;
        Account current=account;
        work.execute(()->{
            try{current.editDeviceNote(id,changes);}
            catch(Exception error){note(version,"设备设置未保存，请刷新后重试。");}
            // Use the merged server value, not a local copy of a stale form.
            ui.post(()->{if(version==epoch)refresh();});
        });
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
        presence.shutdownNow();
        work.shutdownNow();
    }
}
