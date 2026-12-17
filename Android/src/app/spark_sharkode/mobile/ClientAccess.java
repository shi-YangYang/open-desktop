package app.spark_sharkode.mobile;

import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.text.InputFilter;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.widget.*;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONObject;
import session.Account;
import session.Session;

/** The Go account validates the login; the UI only receives its display state. */
final class ClientAccess {
    final Account account=new Account();
    private final String bundled=Session.bundledRelay();
    private final boolean fixed=!bundled.isEmpty();
    final ScrollView page;
    private final Main host;
    private final SharedPreferences settings;
    private final ExecutorService work=Executors.newSingleThreadExecutor();
    private final Handler ui=new Handler(Looper.getMainLooper());
    private final TextView heading,detail,message;
    private final EditText field;
    private final Button submit,retry,switchServer,scan;
    private String phase="server",invitation="",server="";
    private boolean busy,closed,authenticated,paused,retrying;
    private long expiresAt,confirmExpiresAt;
    private final Runnable poll=()->run("status","");

    ClientAccess(Main host,LinearLayout root){
        this.host=host;
        account.setLoginStore(new LoginVault(host));
        settings=host.getSharedPreferences("login",Main.MODE_PRIVATE);
        page=new ScrollView(host);
        page.setFillViewport(true);
        LinearLayout form=host.column();
        int pad=host.dp(18);
        form.setPadding(pad,pad,pad,pad);
        form.setGravity(Gravity.CENTER_VERTICAL);
        ClientStyle style=new ClientStyle(host);
        form.addView(style.brand());
        LinearLayout card=style.card();
        style.append(form,card,24);
        heading=style.title("连接服务",25);
        card.addView(heading);
        detail=style.detail("");
        card.addView(detail);
        field=host.input("https://desk.example.org");
        field.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
        style.field(field);
        style.append(card,field,12);
        submit=host.button("继续",v->submit());
        style.button(submit,true);
        style.append(card,submit,18);
        scan=host.button("扫描配对码",v->host.scan());
        style.button(scan,false);
        style.append(card,scan,10);
        retry=host.button("重新授权",v->run("cancel",""));
        style.button(retry,false);
        style.append(card,retry,10);
        switchServer=host.button("切换服务器",v->logout());
        style.button(switchServer,false);
        style.append(card,switchServer,10);
        message=host.label("",14);
        message.setTextColor(0xffb12c40);
        message.setVisibility(View.GONE);
        card.addView(message);
        page.addView(form);
        root.addView(page,new LinearLayout.LayoutParams(-1,0,1));
        server=fixed?bundled:settings.getString("server","");
        show();
        if(!server.isEmpty())run("connect",server);
    }

    boolean ready(){return "ready".equals(phase);}
    String server(){return server;}
    boolean authenticated(){return authenticated;}
    void logout(){run("logout","");}
    void scanned(String value){
        if(fixed||!"server".equals(phase)||busy||value==null)return;
        field.setText(value);
        submit();
    }
    void error(String reason){
        message.setText(reason);
        message.setVisibility(reason.isEmpty()?View.GONE:View.VISIBLE);
    }

    private void show(){
        boolean first=phase.equals("server"),code=phase.equals("confirm");
        heading.setText(first?"连接服务":code?"确认登录":"钉钉登录");
        detail.setText(first?(fixed?bundled:"请输入中转地址，或扫描电脑端的配对码。"):
            code?"完成钉钉授权后，输入浏览器显示的 8 位确认码。":"使用所属企业的钉钉账号登录。\n"+server);
        if(code&&confirmExpiresAt>0){
            detail.append("\n请在 "+android.text.format.DateFormat.format("HH:mm:ss",confirmExpiresAt*1000)+" 前确认。");
        }
        field.setVisibility((first&&!fixed)||code?View.VISIBLE:View.GONE);
        field.setInputType(code?InputType.TYPE_CLASS_NUMBER:InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_URI);
        field.setFilters(new InputFilter[]{new InputFilter.LengthFilter(code?8:2048)});
        field.setHint(code?"8 位确认码":"https://desk.example.org");
        field.setText(first?server:"");
        submit.setText(first?(fixed?"重新连接":"继续"):code?"确认登录":"使用钉钉登录");
        scan.setVisibility(first&&!fixed?View.VISIBLE:View.GONE);
        switchServer.setVisibility(first||fixed?View.GONE:View.VISIBLE);
        retry.setVisibility(code?View.VISIBLE:View.GONE);
    }

    private void submit(){
        if(closed||busy)return;
        String text=field.getText().toString().trim();
        if(phase.equals("server")){
            invitation=text.startsWith("spark-sharkode://")?text:"";
            if(!invitation.isEmpty())field.setText("");
            run("connect",fixed?bundled:text);
        } else if(phase.equals("confirm")){
            field.setText("");
            run("confirm",text);
        } else run("login","");
    }

    private void run(String action,String input){
        if(closed||busy)return;
        busy=true;
        ui.removeCallbacks(poll);
        if(!action.equals("status")){
            error("正在处理…");
            for(View v:new View[]{field,submit,retry,switchServer,scan})v.setEnabled(false);
        }
        work.execute(()->{
            String raw=account.action(action,input);
            ui.post(()->apply(action,raw));
        });
    }

    private void apply(String action,String raw){
        if(closed)return;
        busy=false;
        for(View v:new View[]{field,submit,retry,switchServer,scan})v.setEnabled(true);
        boolean wasReady=ready();
        try{
            JSONObject state=new JSONObject(raw);
            authenticated=state.optBoolean("authenticated");
            long expiry=state.optLong("expiresAt");
            boolean pending=state.optBoolean("retrying");
            if(!wasReady||expiresAt!=expiry||retrying!=pending){
                expiresAt=expiry;
                retrying=pending;
                host.loginHealth(expiresAt,retrying);
            }
            confirmExpiresAt=state.optLong("confirmExpiresAt");
            phase=state.getString("phase");
            server=state.getString("server");
            error(state.optString("error"));
            if(action.equals("logout")){
                settings.edit().remove("server").apply();
                invitation="";
            }else if(!fixed&&action.equals("connect")&&!phase.equals("server")){
                settings.edit().putString("server",server).apply();
            }
            if(!ready()){
                if(wasReady)invitation="";
                String previous=field.getText().toString();
                // A status refresh while returning from the browser must
                // not clear digits already typed into a still-valid form.
                if(!action.equals("status")||!phase.equals("confirm"))show();
                if(action.equals("connect") && phase.equals("server") && invitation.isEmpty())field.setText(previous);
                String url=state.optString("url");
                if(!url.isEmpty()){
                    try{host.startActivity(new Intent(Intent.ACTION_VIEW,Uri.parse(url)));}
                    catch(ActivityNotFoundException missing){error("未找到浏览器，请安装浏览器后重新授权。");}
                }
            }
        }catch(Exception e){
            phase="server";show();error("无法读取登录状态，请重新连接。");
        }
        page.setVisibility(ready()?View.GONE:View.VISIBLE);
        if(wasReady!=ready()){
            host.signedIn(ready(),invitation);
            invitation="";
        }
        scheduleStatus();
    }

    private void scheduleStatus(){
        ui.removeCallbacks(poll);
        if(paused||closed||busy)return;
        if(ready())ui.postDelayed(poll,2000);
        else if(phase.equals("confirm")&&confirmExpiresAt>0){
            // Seconds in the display snapshot are truncated. Refresh on
            // the following second instead of polling an active text field.
            long left=(confirmExpiresAt+1)*1000-System.currentTimeMillis();
            ui.postDelayed(poll,Math.max(500,Math.min(300000,left)));
        }
    }

    void pause(){
        paused=true;
        ui.removeCallbacks(poll);
    }

    void resume(){
        paused=false;
        if(ready()&&!busy)run("status","");
        else scheduleStatus();
    }

    void close(){
        closed=true;
        ui.removeCallbacksAndMessages(null);
        work.execute(account::close);
        work.shutdown();
    }
}
