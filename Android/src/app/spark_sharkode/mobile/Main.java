package app.spark_sharkode.mobile;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.app.KeyguardManager;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.os.Bundle;
import android.os.Handler;
import android.os.PowerManager;
import android.os.ResultReceiver;
import android.os.SystemClock;
import android.text.InputType;
import android.view.*;
import android.widget.*;
import java.util.ArrayList;

public final class Main extends Activity {
    private static final int SCAN=11,CAMERA=12,MAX_TABS=4;
    private static final int SESSION_FLAGS=WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON|WindowManager.LayoutParams.FLAG_SECURE;
    private final ArrayList<RemoteTab> tabs=new ArrayList<>();
    private LinearLayout root,lobby,strip;
    private HorizontalScrollView tabBar;
    private TextView notice;
    private EditText code;
    private Switch relay;
    private RemoteTab selected,editing;
    private AlertDialog tabEditor;
    private int serial;
    private boolean scanning,away;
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
    private Button update;
    private ClientWorkspace workspace;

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

    @Override public void onCreate(Bundle saved){
        super.onCreate(saved);
        root=column();
        root.setBackgroundColor(ClientStyle.CANVAS);
        getWindow().setStatusBarColor(ClientStyle.CANVAS);
        getWindow().setNavigationBarColor(ClientStyle.CANVAS);
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR|View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR);
        root.setOnApplyWindowInsetsListener((view,b)->{
            view.setPadding(b.getSystemWindowInsetLeft(),b.getSystemWindowInsetTop(),
                b.getSystemWindowInsetRight(),b.getSystemWindowInsetBottom());
            return b;
        });
        code=input("spark-sharkode://…");
        code.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_PASSWORD);
        relay=new Switch(this);
        update=button("检查更新",null);
        notice=label("",14);
        workspace=new ClientWorkspace(this,code,relay,notice,update,this::connect,this::scan,()->access.logout());
        tabBar=new HorizontalScrollView(this);
        strip=new LinearLayout(this);tabBar.addView(strip);
        strip.setPadding(dp(7),0,dp(7),0);
        tabBar.setVisibility(View.GONE);root.addView(tabBar);
        lobby=workspace.root;
        root.addView(lobby,new LinearLayout.LayoutParams(-1,0,1));

        lobby.setVisibility(View.GONE);
        access=new ClientAccess(this,root);
        setContentView(root);
    }

    void loginHealth(long expiresAt,boolean retrying){
        workspace.loginHealth(expiresAt,retrying);
    }

    void signedIn(boolean ready,String invitation){
        if(!ready)disconnectAll("");
        code.setText(ready?invitation:"");
        lobby.setVisibility(ready?View.VISIBLE:View.GONE);
        if(updates!=null)updates.close();
        workspace.account(access.server(),access.authenticated());
        workspace.devices.account(ready?access.account:null);
        updates=ready?new ClientUpdates(this,update,access):null;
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
        if(id==CAMERA&&result.length>0&&result[0]==PackageManager.PERMISSION_GRANTED) scan();
        else if(access.ready())notice.setText("未授权相机，可粘贴配对链接。");
        else access.error("未授权相机，可粘贴配对链接。");
    }
    @Override protected void onActivityResult(int request,int result,Intent data){
        super.onActivityResult(request,result,data);
        if(selected!=null&&selected.result(request,result,data))return;
        if(request==SCAN)scanning=false;
        if(request==SCAN&&result==RESULT_OK&&data!=null){
            if(access.ready())code.setText(data.getStringExtra("pair"));
            else access.scanned(data.getStringExtra("pair"));
        }
    }
    private void connect(){
        String text=code.getText().toString().trim();
        if(!text.startsWith("spark-sharkode://")){notice.setText("请填写完整配对链接。");return;}
        String bind=workspace.devices.bindingName();
        if(bind==null){notice.setText("请填写本机名称，最多 32 个字符。");return;}
        open(text,"",bind,"");
    }

    void connectDevice(String id,String title,String pin){
        for(RemoteTab tab:tabs)if(tab.device.equals(id)){select(tab);return;}
        open(pin,id,"",title);
    }
    private void open(String text,String device,String name,String title){
        if(selected!=null||!access.ready()||away)return;
        if(tabs.size()>=MAX_TABS){notice.setText("最多同时连接 4 台设备，请先断开一个标签。");return;}
        workspace.devices.resetChoice();
        String label=title.isEmpty()?"桌面 "+(++serial):title;
        RemoteTab tab=new RemoteTab(this,access,workspace,label,device);
        root.addView(tab.remote,new LinearLayout.LayoutParams(-1,0,1));
        tabs.add(tab);
        code.setText("");notice.setText("");
        getWindow().addFlags(SESSION_FLAGS);
        select(tab);
        tab.open(text,name,relay.isChecked());
    }
    private void select(RemoteTab next){
        if(selected==next)return;
        if(selected!=null)selected.foreground(false);
        selected=next;
        lobby.setVisibility(next==null&&access.ready()?View.VISIBLE:View.GONE);
        if(next!=null&&!away)next.foreground(true);
        renderTabs();
    }
    void focusChanged(RemoteTab tab){
        if(selected==tab)tabBar.setVisibility(tab.focused()?View.GONE:View.VISIBLE);
    }
    @Override public void onBackPressed(){
        if(selected!=null&&selected.leaveFocus())return;
        super.onBackPressed();
    }
    private void rename(RemoteTab tab){
        if(away||tabEditor!=null||!tabs.contains(tab))return;
        if(selected!=null)selected.releaseKeyboard();
        EditText value=input("如：办公室主机");
        value.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(32)});
        value.setText(tab.alias);value.selectAll();
        LinearLayout field=column();
        field.setPadding(dp(20),dp(8),dp(20),0);
        field.addView(value);
        editing=tab;
        tabEditor=new AlertDialog.Builder(this)
            .setTitle("标签备注")
            .setMessage("仅本次连接可见。留空恢复为「"+tab.title+"」。")
            .setView(field)
            .setNegativeButton("取消",null)
            .setPositiveButton("保存",(d,which)->{
                if(away||!tabs.contains(tab)||d!=tabEditor)return;
                tab.alias=value.getText().toString().trim();
                renderTabs();
            })
            .setOnDismissListener(d->{if(d==tabEditor){editing=null;tabEditor=null;}})
            .create();
        tabEditor.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        tabEditor.show();
        value.requestFocus();
    }
    private void renderTabs(){
        strip.removeAllViews();
        tabBar.setVisibility(tabs.isEmpty()||selected!=null&&selected.focused()?View.GONE:View.VISIBLE);
        workspace.sessions(!tabs.isEmpty());
        if(tabs.isEmpty()){
            cancelPause();
            getWindow().clearFlags(SESSION_FLAGS);
            return;
        }
        Button home=button(selected==null?"连接电脑":"＋ 连接",v->select(null));
        ClientStyle style=new ClientStyle(this);
        style.sessionButton(home,false);
        home.setEnabled(selected!=null);home.setSelected(selected==null);strip.addView(home);
        for(RemoteTab tab:tabs){
            Button item=button(tab.tabName(),v->{if(tab==selected)rename(tab);else select(tab);});
            item.setContentDescription(tab.tabDetail()+(tab==selected?"，点按备注":"，长按备注"));
            item.setTooltipText(tab.tabDetail()+" · 长按备注");
            item.setOnLongClickListener(v->{rename(tab);return true;});
            style.sessionButton(item,false);
            item.setMaxWidth(dp(146));
            item.setEllipsize(android.text.TextUtils.TruncateAt.END);
            if(tab==selected){
                item.setSelected(true);
                item.post(()->{if(selected==tab)tabBar.smoothScrollTo(Math.max(0,item.getRight()-tabBar.getWidth()),0);});
            }
            strip.addView(item);
        }
    }
    void ended(RemoteTab tab,String reason){
        if(!tabs.remove(tab))return;
        if(!tab.device.isEmpty())workspace.devices.refresh();
        if(editing==tab&&tabEditor!=null)tabEditor.dismiss();
        root.removeView(tab.remote);
        if(tab==selected){
            selected=null;
            lobby.setVisibility(access.ready()?View.VISIBLE:View.GONE);
            notice.setText(reason);
        }else if(!reason.isEmpty()){
            Toast.makeText(this,tab.tabDetail()+" · "+reason,Toast.LENGTH_SHORT).show();
        }
        renderTabs();
    }
    private void disconnectAll(String why){
        for(RemoteTab tab:new ArrayList<>(tabs))tab.disconnect("");
        notice.setText(why);
    }
    @Override public void onConfigurationChanged(android.content.res.Configuration next){
        super.onConfigurationChanged(next);
        if(workspace!=null)workspace.resize();
        for(RemoteTab tab:tabs)tab.adjustKeyboard(next);
    }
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
                if(away&&returnBy==deadline)disconnectAll("远程连接已断开。");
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
        if(access!=null)access.resume();
        workspace.devices.foreground(true);
        // Handler delays exclude deep sleep. Never revive an expired tab after wake.
        if(returnBy!=0&&(SystemClock.elapsedRealtime()>=returnBy||locked()))timeout.run();
        cancelPause();
        away=false;
        if(selected!=null)selected.foreground(true);
    }
    @Override public void onWindowFocusChanged(boolean focused){
        super.onWindowFocusChanged(focused);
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
        cancelPause();
        disconnectAll("");
        workspace.devices.close();
        if(access!=null)access.close();
        if(updates!=null)updates.close();
        super.onDestroy();
    }
}
