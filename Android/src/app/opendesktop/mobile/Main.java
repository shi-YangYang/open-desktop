package app.opendesktop.mobile;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.KeyguardManager;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ActivityInfo;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.PowerManager;
import android.os.ResultReceiver;
import android.os.SystemClock;
import android.text.TextUtils;
import android.view.*;
import android.widget.*;
import java.util.ArrayList;

import com.facebook.react.ReactHost;
import com.facebook.react.interfaces.fabric.ReactSurface;
import com.facebook.react.modules.core.DefaultHardwareBackBtnHandler;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

public final class Main extends Activity implements DefaultHardwareBackBtnHandler {
    private static final int SCAN=11,CAMERA=12,MAX_TABS=4;
    private static final int SESSION_FLAGS=WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON;
    private final ArrayList<RemoteTab> tabs=new ArrayList<>();
    private RemoteLayout root;
    private ReactHost react;
    private ReactSurface surface;
    private SparkPackage.Module module;
    private String pendingLink="",previousState="";
    private boolean scheduled;
    private RemoteTab selected,editing,returnTab;
    private AlertDialog tabEditor;
    private int serial;
    private boolean scanning,away=true;
    private long returnBy;
    private final Runnable timeout=()->{if(returnBy!=0)disconnectAll("返回超时，已断开远程连接。");};
    private final BroadcastReceiver screenOff=new BroadcastReceiver(){
        @Override public void onReceive(Context context,Intent intent){
            if(returnBy!=0&&Intent.ACTION_SCREEN_OFF.equals(intent.getAction()))
                disconnectAll("屏幕已关闭，远程连接已断开。");
        }
    };
    private ClientUpdates updates;
    private ClientAccess access;
    private ClientWorkspace workspace;
    boolean canScan;

    int dp(int n){return Math.round(n*getResources().getDisplayMetrics().density);}
    LinearLayout column(){
        LinearLayout v=new LinearLayout(this);v.setOrientation(LinearLayout.VERTICAL);return v;
    }
    TextView label(String text,int size){
        TextView v=new TextView(this);v.setText(text);v.setTextSize(size);v.setTextColor(0xff16253b);
        v.setPadding(dp(6),dp(5),dp(6),dp(5));return v;
    }
    Button button(String text,View.OnClickListener click){
        Button v=new Button(this);v.setAllCaps(false);v.setText(text);v.setOnClickListener(click);
        v.setMinWidth(0);v.setMinimumWidth(dp(46));return v;
    }
    EditText input(String hint){
        EditText v=new EditText(this);v.setHint(hint);v.setSingleLine();v.setSaveEnabled(false);return v;
    }

    // The SDK alias resumes this singleTask. Browser links only restore focus;
    // their one-use ticket has already been handled on the device.
    @Override protected void onNewIntent(Intent intent){
        super.onNewIntent(intent);
        if(access!=null)access.loginReturn(intent);
    }

    @Override public void onCreate(Bundle saved){
        super.onCreate(saved);
        // A process restart has no matching in-memory request. Never retain
        // an orphaned code or pass it through the React navigation state.
        getIntent().setData(null).replaceExtras((Bundle)null);
        canScan=PairScanner.available();
        getWindow().setStatusBarColor(ClientStyle.CANVAS);
        getWindow().setNavigationBarColor(ClientStyle.CANVAS);
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR|View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR);
        workspace=new ClientWorkspace(this);
        access=new ClientAccess(this);
        react=((MainApplication)getApplication()).getReactHost();
        surface=react.createSurface(this,"OpenDesktop",null);
        root=new RemoteLayout(this,surface.getView());
        setContentView(root);
        surface.start();
    }

    // Collapse related UI changes into a single event. Never stream frames or
    // touch samples through the bridge, even when the remote is drawing at 60 Hz.
    void changed(){
        if(scheduled||module==null||away||isDestroyed())return;
        scheduled=true;
        root.postOnAnimation(()->{
            scheduled=false;
            if(module==null||away||isDestroyed())return;
            try{
                JSONObject state=new JSONObject().put("canScan",canScan);
                access.describe(state);
                if(access.ready()){
                    workspace.describe(state);
                    if(updates!=null)state.put("updates",updates.snapshot());
                    JSONArray sessions=new JSONArray();
                    for(RemoteTab tab:tabs){
                        JSONObject item=tab.summary();
                        if(selected==null)item.put("device",tab.binding()).put("resume",tab==returnTab);
                        sessions.put(item);
                    }
                    state.put("tabs",sessions);
                    if(selected!=null)state.put("session",selected.snapshot());
                }
                String raw=state.toString();
                if(!raw.equals(previousState)){
                    previousState=raw;
                    module.publish(raw);
                }
            }catch(JSONException invalid){throw new IllegalStateException(invalid);}
        });
    }

    void dispatch(SparkPackage.Module sender,String op,JSONObject data){
        if(op.equals("ready")){
            module=sender;
            previousState="";
            changed();
            return;
        }
        if(away||sender!=module||locked())return;
        String id=data.optString("id"),value=data.optString("value");
        boolean on=data.optBoolean("enabled");
        if(op.equals("scan")){
            if(canScan&&!scanning&&selected==null)scan();
            return;
        }
        if(op.equals("logout")){
            if(tabs.isEmpty())access.logout();
            return;
        }
        if(!access.ready()){
            if(op.equals("login"))access.submit(value);
            if(op.equals("browserLogin"))access.browserLogin();
            if(op.equals("cancelLogin"))access.cancelLogin();
            return;
        }
        if(op.equals("tab")||op.equals("rename")){
            for(RemoteTab tab:tabs)if(tab.id.equals(id)){
                if(op.equals("tab"))select(tab);
                else rename(tab);
                break;
            }
            return;
        }
        if(selected!=null){
            if(op.equals("home"))select(null);
            else if(op.equals("remote")&&selected.id.equals(id))
                selected.command(data.optString("tool"),value);
            return;
        }
        switch(op){
        case "refreshDevices":workspace.devices.pullToRefresh();break;
        case "name":workspace.setName(value);break;
        case "connect":
            workspace.setName(data.optString("name"));
            String number=data.optString("number");
            if(number.isEmpty())connect(data.optString("link"));
            else open(data.optString("password"),"",workspace.bindingName(),number,number);
            break;
        case "join":case "disconnect":case "forget":case "edit":case "group":
            workspace.devices.action(op,id,data);break;
        case "dismiss":workspace.message="";break;
        case "keep":workspace.setKeep(on);break;
        case "autoUpdate":if(updates!=null)updates.automatic(on);break;
        case "update":if(updates!=null&&tabs.isEmpty())updates.checkOrShow();break;
        case "notifications":
            Intent intent=new Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE,getPackageName());
            try{startActivity(intent);}
            catch(android.content.ActivityNotFoundException missing){notice("请在系统设置中管理通知。");}
            break;
        }
        changed();
    }

    void signedIn(boolean ready,String invitation){
        if(!ready)disconnectAll("");
        notice("");
        if(updates!=null)updates.close();
        workspace.devices.account(ready?access.account:null);
        updates=ready?new ClientUpdates(this,access):null;
        pendingLink=ready?invitation:"";
        consumeScan();
        changed();
    }
    private void consumeScan(){
        if(pendingLink.isEmpty()||away)return;
        String link=pendingLink;
        pendingLink="";
        if(selected==null&&access.ready()&&!locked())connect(link);
    }
    void notice(String message){
        workspace.message=message==null?"":message;
        changed();
    }

    void scan(){
        if(checkSelfPermission(Manifest.permission.CAMERA)!=PackageManager.PERMISSION_GRANTED){
            requestPermissions(new String[]{Manifest.permission.CAMERA},CAMERA);
        }else {
            scanning=true;
            startActivityForResult(new Intent(this,PairScanner.class),SCAN);
        }
    }
    @Override public void onRequestPermissionsResult(int id,String[] names,int[] result){
        super.onRequestPermissionsResult(id,names,result);
        if(id!=CAMERA)return;
        if(result.length>0&&result[0]==PackageManager.PERMISSION_GRANTED)scan();
        else scanError("未授权相机，可粘贴配对链接。");
    }
    private void scanError(String message){
        if(access.ready())notice(message);
        else access.error(message);
    }
    @Override protected void onActivityResult(int request,int result,Intent data){
        super.onActivityResult(request,result,data);
        react.onActivityResult(this,request,result,data);
        if(request==ClientUpdates.INSTALL_PERMISSION){
            if(updates!=null)updates.permissionReturned();
            return;
        }
        if(selected!=null&&selected.result(request,result,data))return;
        if(request!=SCAN)return;
        scanning=false;
        if(result==PairScanner.UNAVAILABLE)scanError("相机暂不可用，可粘贴配对链接。");
        if(result==RESULT_OK&&data!=null){
            String pair=data.getStringExtra("pair");
            if(access.ready()){
                pendingLink=pair==null?"":pair;
            }else access.scanned(pair);
        }
    }
    static boolean pairingLink(String value){
        // Catch incomplete links in the form. The session layer still validates the invitation.
        if(value==null||!value.startsWith("spark-sharkode://"))return false;
        Uri link=Uri.parse(value);
        return !TextUtils.isEmpty(link.getHost())&&!TextUtils.isEmpty(link.getFragment())
            &&!TextUtils.isEmpty(link.getQueryParameter("device"))
            &&!TextUtils.isEmpty(link.getQueryParameter("claim"));
    }
    private void connect(String input){
        String text=input.trim();
        if(text.isEmpty())return;
        if(!pairingLink(text)){notice("请填写完整配对链接。");return;}
        open(text,"",workspace.bindingName(),"","");
    }
    void connectDevice(String id,String title,String pin){
        RemoteTab tab=tabForRow(id);
        if(tab!=null){select(tab);return;}
        open(pin,id,"",title,"");
    }
    RemoteTab tabForRow(String id){
        for(RemoteTab tab:tabs)if(id.equals(tab.binding()))return tab;
        return null;
    }
    private void open(String text,String device,String name,String title,String number){
        if(selected!=null||!access.ready()||away)return;
        if(tabs.size()>=MAX_TABS){notice("最多同时连接 4 台设备，请先断开一个标签。");return;}
        getSystemService(android.view.inputmethod.InputMethodManager.class)
            .hideSoftInputFromWindow(root.getWindowToken(),0);
        if(getCurrentFocus()!=null)getCurrentFocus().clearFocus();
        String label=title.isEmpty()?"桌面 "+(++serial):title;
        RemoteTab tab=new RemoteTab(this,access,workspace,label,device,number);
        root.addView(tab.remote,0);
        tabs.add(tab);
        notice("");
        getWindow().addFlags(SESSION_FLAGS);
        select(tab);
        tab.open(text,name,number);
    }
    private void select(RemoteTab next){
        if(selected==next)return;
        // The add-computer picker temporarily has no selected tab. Preserve
        // manual rotation across it, without undoing an explicit tab choice.
        RemoteTab previous=selected!=null?selected:returnTab;
        returnTab=next==null?selected:null;
        if(previous!=null&&next!=null&&next.orientation==ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED)
            next.orientation=previous.orientation;
        if(selected!=null)selected.foreground(false);
        selected=next;
        if(next!=null&&!away)next.foreground(true);
        renderTabs();
    }
    @Override public void onBackPressed(){
        if(!react.onBackPressed())invokeDefaultOnBackPressed();
    }
    @Override public void invokeDefaultOnBackPressed(){
        if(selected!=null)select(null);
        else if(returnTab!=null)select(returnTab);
        else super.onBackPressed();
    }
    private void rename(RemoteTab tab){
        if(away||tabEditor!=null||!tabs.contains(tab))return;
        if(selected!=null)selected.releaseKeyboard();
        EditText value=input(tab.originalName());
        value.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(32)});
        value.setText(tab.alias);value.selectAll();
        LinearLayout field=column();
        field.setPadding(dp(20),dp(8),dp(20),0);
        field.addView(value);
        editing=tab;
        tabEditor=new AlertDialog.Builder(this)
            .setTitle("本次连接备注")
            .setView(field)
            .setNegativeButton("取消",null)
            .setPositiveButton("保存",(d,which)->{
                if(away||!tabs.contains(tab)||d!=tabEditor)return;
                tab.alias=value.getText().toString().trim();
                renderTabs();
            })
            .setOnDismissListener(d->{if(d==tabEditor){editing=null;tabEditor=null;}})
            .create();
        tabEditor.show();
        value.requestFocus();
    }
    void arrangeControls(){
        root.select(selected);
        int orientation=selected==null?ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED:selected.orientation;
        if(getRequestedOrientation()!=orientation)setRequestedOrientation(orientation);
    }
    private void renderTabs(){
        arrangeControls();
        workspace.devices.showing(selected==null);
        if(tabs.isEmpty()){
            cancelPause();
            getWindow().clearFlags(SESSION_FLAGS);
        }
        changed();
    }
    void ended(RemoteTab tab,String reason){
        if(!tabs.remove(tab))return;
        if(tab==returnTab)returnTab=null;
        if(editing==tab&&tabEditor!=null)tabEditor.dismiss();
        root.removeView(tab.remote);
        if(tab==selected){
            selected=null;
            notice(reason);
        }else if(!reason.isEmpty()){
            Toast.makeText(this,tab.tabDetail()+" · "+reason,Toast.LENGTH_SHORT).show();
        }
        renderTabs();
        // Showing the picker refreshes immediately and clears its poll timer.
        // Schedule the post-disconnect check after that first refresh.
        workspace.devices.sessionEnded();
    }
    private void disconnectAll(String why){
        for(RemoteTab tab:new ArrayList<>(tabs))tab.disconnect("");
        notice(why);
    }
    @Override public void onConfigurationChanged(android.content.res.Configuration next){
        super.onConfigurationChanged(next);
        react.onConfigurationChanged(this);
        for(RemoteTab tab:tabs)tab.configure(next);
        arrangeControls();
    }
    boolean canInstallUpdate(){return tabs.isEmpty()&&!locked();}
    private boolean locked(){
        return !getSystemService(PowerManager.class).isInteractive()
            ||getSystemService(KeyguardManager.class).isKeyguardLocked();
    }
    private void pauseSessions(){
        if(tabs.isEmpty()||returnBy!=0)return;
        boolean picker=scanning||(selected!=null&&selected.picking());
        if(isFinishing()||isChangingConfigurations()||locked()||(!picker&&!workspace.keepSessions())){
            disconnectAll("已结束本次远控。");
            return;
        }
        if(selected!=null)selected.foreground(false);
        long delay=picker?60000:120000;
        long deadline=SystemClock.elapsedRealtime()+delay;
        returnBy=deadline;
        registerReceiver(screenOff,new IntentFilter(Intent.ACTION_SCREEN_OFF));
        root.postDelayed(timeout,delay);
        PausedSession.start(this,deadline,new ResultReceiver(new Handler(getMainLooper())){
            @Override protected void onReceiveResult(int code,Bundle data){
                // A late action from an old notification cannot end a new session.
                if(away&&returnBy==deadline)disconnectAll("");
            }
        });
    }
    private void cancelPause(){
        if(returnBy==0)return;
        returnBy=0;
        root.removeCallbacks(timeout);
        unregisterReceiver(screenOff);
        stopService(new Intent(this,PausedSession.class));
    }
    @Override protected void onResume(){
        super.onResume();
        react.onHostResume(this,this);
        if(access!=null)access.resume();
        workspace.devices.foreground(true);
        // Handler delays exclude deep sleep. Never revive an expired tab after wake.
        if(returnBy!=0&&(SystemClock.elapsedRealtime()>=returnBy||locked()))timeout.run();
        cancelPause();
        away=false;
        if(selected!=null)selected.foreground(true);
        consumeScan();
        changed();
    }
    @Override protected void onPause(){
        react.onHostPause(this);
        super.onPause();
    }
    @Override public void onWindowFocusChanged(boolean focused){
        super.onWindowFocusChanged(focused);
        if(react!=null)react.onWindowFocusChange(focused);
        if(!focused&&selected!=null)selected.releaseKeyboard();
    }
    @Override protected void onStop(){
        if(tabEditor!=null)tabEditor.dismiss();
        workspace.devices.foreground(false);
        if(access!=null)access.pause();
        away=true;
        pauseSessions();
        super.onStop();
    }
    @Override protected void onDestroy(){
        module=null;
        pendingLink="";
        cancelPause();
        disconnectAll("");
        workspace.devices.close();
        if(access!=null)access.close();
        if(updates!=null)updates.close();
        surface.stop();
        react.onHostDestroy(this);
        super.onDestroy();
    }
}
