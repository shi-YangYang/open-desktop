package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.text.Editable;
import android.text.InputFilter;
import android.text.InputType;
import android.text.TextWatcher;
import java.util.ArrayList;
import java.util.Locale;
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
    private final CheckBox remember;
    private final EditText name;
    private final LinearLayout rows,filters;
    private final EditText deviceSearch;
    private final CheckBox onlineOnly;
    private final TextView empty;
    private final Button clear;
    private final ArrayList<Choice> choices=new ArrayList<>();
    private static final class Choice {
        final View card;
        final String name,id;
        final boolean online;
        Choice(View card,String name,String id,boolean online){
            this.card=card;
            this.name=name.toLowerCase(Locale.ROOT);this.id=id.toLowerCase(Locale.ROOT);
            this.online=online;
        }
    }
    private final ClientStyle style;
    private final Runnable update=this::refresh;
    private int epoch;
    private boolean active,reading;
    private String last="";
    private Account account;
    private AlertDialog confirmation;

    DeviceList(Main host,ClientStyle style,LinearLayout panel){
        this.host=host;this.style=style;
        remember=new CheckBox(host);
        remember.setSaveEnabled(false);
        remember.setText("绑定这台手机，24 小时免验证码");
        remember.setTextColor(ClientStyle.INK);
        style.append(panel,remember,10);
        name=host.input("本机名称（选填，默认 Android 手机）");
        style.field(name);name.setVisibility(View.GONE);
        panel.addView(name);
        remember.setOnCheckedChangeListener((btn,on)->name.setVisibility(on?View.VISIBLE:View.GONE));
        remember.setChecked(true);
        rows=host.column();
        filters=host.column();filters.setVisibility(View.GONE);
        deviceSearch=host.input("搜索设备名或编号");
        deviceSearch.setFilters(new InputFilter[]{new InputFilter.LengthFilter(64)});
        style.field(deviceSearch);filters.addView(deviceSearch);
        LinearLayout tools=new LinearLayout(host);
        onlineOnly=new CheckBox(host);
        onlineOnly.setText("仅在线");onlineOnly.setTextColor(ClientStyle.INK);
        onlineOnly.setSaveEnabled(false);
        tools.addView(onlineOnly,new LinearLayout.LayoutParams(0,-2,1));
        clear=host.button("重置",v->resetFilter());
        style.button(clear,false);tools.addView(clear);
        style.append(filters,tools,6);
        empty=style.detail("没有匹配的设备");filters.addView(empty);
        onlineOnly.setOnCheckedChangeListener((btn,on)->filter());
        deviceSearch.addTextChangedListener(new TextWatcher(){
            public void beforeTextChanged(CharSequence s,int start,int before,int after){}
            public void onTextChanged(CharSequence s,int start,int before,int after){}
            public void afterTextChanged(Editable s){filter();}
        });
    }
    void attachList(LinearLayout panel){
        style.append(panel,style.title("已绑定电脑",17),14);
        style.append(panel,filters,8);
        panel.addView(rows);
    }
    private void resetFilter(){
        onlineOnly.setChecked(false);
        deviceSearch.setText("");
    }
    private void filter(){
        String query=deviceSearch.getText().toString().trim().toLowerCase(Locale.ROOT);
        int shown=0;
        for(Choice item:choices){
            boolean match=(!onlineOnly.isChecked()||item.online)&&
                (query.isEmpty()||item.name.contains(query)||item.id.contains(query));
            item.card.setVisibility(match?View.VISIBLE:View.GONE);
            if(match)shown++;
        }
        empty.setVisibility(shown==0?View.VISIBLE:View.GONE);
        filters.setVisibility(choices.isEmpty()?View.GONE:View.VISIBLE);
        clear.setEnabled(deviceSearch.length()!=0||onlineOnly.isChecked());
    }
    void resetChoice(){name.setText("");}
    String bindingName(){
        if(!remember.isChecked())return "";
        String value=name.getText().toString().trim();
        if(value.isEmpty())return "Android 手机";
        return value.codePointCount(0,value.length())>32?null:value;
    }
    void account(Account next){
        epoch++;account=next;reading=false;
        if(confirmation!=null)confirmation.dismiss();
        last="";rows.removeAllViews();choices.clear();resetFilter();resetChoice();refresh();
    }
    void foreground(boolean on){
        active=on;
        ui.removeCallbacks(update);
        if(active)refresh();
        else if(confirmation!=null)confirmation.dismiss();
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
                if(last.isEmpty()||!data.equals(last))render(data);
                ui.postDelayed(update,6000);
            });
        });
    }
    private void render(String data){
        rows.removeAllViews();choices.clear();last=data;
        try{
            JSONArray entries=new JSONArray(data);
            for(int i=0;i<entries.length();i++){
                JSONObject row=entries.getJSONObject(i);
                if(!"viewer".equals(row.optString("role")))continue;
                JSONObject rights=row.getJSONObject("rights");
                String label=row.getString("host"),id=row.getString("id");
                boolean enabled=rights.getBoolean("enabled"),online=row.getBoolean("hostOnline");
                LinearLayout item=host.column();
                style.append(item,style.title(label,15),10);
                boolean connected=row.optBoolean("connected"),renewing=row.optBoolean("canReturn");
                boolean needsCode=row.optBoolean("needsCode");
                String status=!enabled?"已停用":(connected?"已连接":online?"在线":"离线")+
                    (rights.getBoolean("control")?"":" · 仅查看")+(renewing?" · 心跳续期":"");
                item.addView(style.detail(status));
                LinearLayout tools=new LinearLayout(host);
                if(!connected){
                    Button join=host.button("连接",v->{
                        if(needsCode)verify(id,label);
                        else host.connectDevice(id,label,"");
                    });
                    join.setEnabled(enabled&&online);
                    tools.addView(join);
                }
                if(connected||renewing)tools.addView(host.button("断开连接",v->disconnect(id)));
                ImageButton forget=new ImageButton(host);
                forget.setContentDescription("解除绑定");
                forget.setImageResource(android.R.drawable.ic_menu_delete);
                forget.setColorFilter(ClientStyle.INK);
                forget.setBackgroundColor(android.graphics.Color.TRANSPARENT);
                forget.setOnClickListener(v->remove(id,label));
                tools.addView(forget,host.dp(44),host.dp(48));
                item.addView(tools);rows.addView(item);
                choices.add(new Choice(item,label,id,online&&enabled));
            }
            if(rows.getChildCount()==0)rows.addView(style.detail("暂无绑定设备"));
        }catch(JSONException bad){
            choices.clear();rows.removeAllViews();rows.addView(style.detail("暂时无法获取设备状态，将自动重试。"));
        }
        filter();
    }
    private void verify(String id,String label){
        int version=epoch;
        EditText field=host.input("8 位设备验证码");
        field.setInputType(InputType.TYPE_CLASS_NUMBER|InputType.TYPE_NUMBER_VARIATION_PASSWORD);
        field.setFilters(new InputFilter[]{new InputFilter.LengthFilter(8)});
        AlertDialog dialog=new AlertDialog.Builder(host).setTitle("连接「"+label+"」")
            .setMessage("请在被控电脑的设备列表中查看验证码。").setView(field)
            .setNegativeButton("取消",null).setPositiveButton("连接",null).create();
        confirmation=dialog;
        dialog.setOnDismissListener(d->field.setText(""));
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v->{
            if(version!=epoch||!active)return;
            if(field.length()!=8){field.setError("请输入 8 位验证码");return;}
            String code=field.getText().toString();
            dialog.dismiss();
            host.connectDevice(id,label,code);
        });
    }
    private void disconnect(String id){
        int version=epoch;
        Account current=account;
        if(current==null||!active)return;
        work.execute(()->{
            try{current.disconnectDevice(id);ui.post(()->{if(epoch==version)refresh();});}
            catch(Exception error){note(version,"未能断开连接，请检查网络后重试。");}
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
    }
    void bind(Link link,String name){
        Account current=account;
        if(current==null||name.isEmpty())return;
        int version=epoch;
        work.execute(()->{
            try{
                current.bindDevice(link,name);
                note(version,"绑定成功，可在设备列表中连接。");
                ui.post(()->{if(epoch==version)refresh();});
            }catch(Exception error){note(version,"本次未绑定，请在首次配对时选择绑定设备。");}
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
