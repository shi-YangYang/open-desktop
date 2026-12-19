package app.spark_sharkode.mobile;

import android.content.res.ColorStateList;
import android.graphics.*;
import android.view.*;
import android.widget.*;

final class ClientWorkspace {
    final LinearLayout root;
    final DeviceList devices;
    private final Main host;
    private final ClientStyle ui;
    private final LinearLayout rail,brand,control,settings,connectTab,settingsTab;
    private final TextView title,identity,endpoint,health;
    private final Button logout;
    private final Switch keep;
    private final ScrollView scroll;

    ClientWorkspace(Main host,EditText code,Switch relay,TextView notice,Button update,
                    Runnable connect,Runnable scan,Runnable switchAccount) {
        this.host=host;
        ui=new ClientStyle(host);
        root=new LinearLayout(host);
        rail=host.column();
        rail.setBackgroundColor(Color.WHITE);
        rail.setGravity(Gravity.CENTER_HORIZONTAL);
        root.addView(rail,host.dp(64),-1);
        brand=ui.brand();
        rail.addView(brand);
        connectTab=tab(false);
        ui.append(rail,connectTab,22);
        rail.addView(new Space(host),new LinearLayout.LayoutParams(-1,0,1));
        settingsTab=tab(true);
        ui.append(rail,settingsTab,4);
        scroll=new ScrollView(host);
        root.addView(scroll,new LinearLayout.LayoutParams(0,-1,1));
        LinearLayout column=host.column();
        int pad=host.dp(14);
        column.setPadding(pad,pad,pad,pad);
        scroll.addView(column);
        title=ui.title("远程控制",23);
        column.addView(title);

        control=ui.card();
        ui.append(column,control,16);
        control.addView(ui.title("连接电脑",19));
        control.addView(ui.detail("使用电脑生成的一次性配对链接。"));
        ui.append(control,ui.title("配对链接",14),12);
        ui.field(code);
        ui.append(control,code,4);
        relay.setText("仅使用中转");
        relay.setTextSize(14);
        relay.setTextColor(ClientStyle.INK);
        int[][] states={{android.R.attr.state_checked},{}};
        relay.setTrackTintList(new ColorStateList(states,new int[]{ClientStyle.BLUE,ClientStyle.LINE}));
        relay.setThumbTintList(ColorStateList.valueOf(Color.WHITE));
        relay.setMinHeight(host.dp(42));
        ui.append(control,relay,12);
        String auto="优先 P2P 直连，必要时中转。";
        TextView path=ui.detail(auto);
        control.addView(path);
        relay.setOnCheckedChangeListener((v,only)->path.setText(only?"画面和操作通过中转服务传输。":auto));
        devices=new DeviceList(host,ui,control);
        Button start=host.button("开始远控",v->connect.run());
        Button scanButton=host.button("扫描二维码",v->scan.run());
        ui.button(start,true);ui.button(scanButton,false);
        ui.append(control,start,18);
        ui.append(control,scanButton,10);
        notice.setTextColor(0xffb6313e);
        control.addView(notice);
        devices.attachList(control);

        settings=host.column();
        ui.append(column,settings,16);
        LinearLayout login=ui.card();
        settings.addView(login);
        login.addView(ui.title("登录与服务",18));
        identity=ui.detail("");
        login.addView(identity);
        health=ui.detail("");
        health.setVisibility(View.GONE);
        login.addView(health);
        endpoint=ui.detail("");
        endpoint.setTextIsSelectable(true);
        login.addView(endpoint);
        logout=host.button("切换服务器",v->switchAccount.run());
        ui.button(logout,false);
        ui.append(login,logout,14);
        LinearLayout background=ui.card();
        ui.append(settings,background,14);
        keep=new Switch(host);
        keep.setText("切到后台保留连接");
        keep.setMinHeight(host.dp(48));
        android.content.SharedPreferences prefs=host.getSharedPreferences("session",Main.MODE_PRIVATE);
        keep.setChecked(prefs.getBoolean("keep",true));
        keep.setOnCheckedChangeListener((v,on)->prefs.edit().putBoolean("keep",on).apply());
        background.addView(keep);
        background.addView(ui.detail("暂停画面、键鼠、声音和剪贴板，2 分钟内可返回。锁屏即断开。扫码和选择文件最多等待 60 秒。"));
        Button notifications=host.button("管理暂停通知",v->{
            android.content.Intent intent=new android.content.Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE,host.getPackageName());
            try{host.startActivity(intent);}
            catch(android.content.ActivityNotFoundException missing){
                Toast.makeText(host,"请在系统设置中管理通知。",Toast.LENGTH_SHORT).show();
            }
        });
        ui.button(notifications,false);
        ui.append(background,notifications,12);
        LinearLayout version=ui.card();
        ui.append(settings,version,14);
        version.addView(ui.title("客户端更新",18));
        ui.button(update,false);
        ui.append(version,update,14);
        resize();
        select(false);
    }

    boolean keepSessions(){return keep.isChecked();}

    private LinearLayout tab(boolean gear) {
        LinearLayout item=new LinearLayout(host);
        item.setGravity(Gravity.CENTER);
        item.setMinimumHeight(host.dp(60));
        item.setClickable(true);
        item.setFocusable(true);
        item.setOnClickListener(v->select(gear));
        View glyph=new View(host){
            final Paint pen=new Paint(Paint.ANTI_ALIAS_FLAG);
            @Override protected void onDraw(Canvas canvas){
                canvas.scale(getWidth()/24f,getHeight()/24f);
                pen.setStyle(Paint.Style.STROKE);
                pen.setStrokeWidth(1.85f);
                pen.setStrokeCap(Paint.Cap.ROUND);
                pen.setColor(item.isSelected()?ClientStyle.BLUE:ClientStyle.MUTED);
                if(gear){
                    canvas.drawCircle(12,12,7.7f,pen);canvas.drawCircle(12,12,3,pen);
                    for(int i=0;i<8;i++){
                        canvas.drawLine(12,2,12,4,pen);
                        canvas.rotate(45,12,12);
                    }
                }else{
                    canvas.drawRoundRect(2,4,22,17,3,3,pen);
                    canvas.drawLine(12,17,12,21,pen);
                    canvas.drawLine(7,21,17,21,pen);
                }
            }
        };
        item.addView(glyph,host.dp(23),host.dp(23));
        item.addView(host.label(gear?"设置":"控制",12));
        return item;
    }

    void resize(){
        boolean wide=host.getResources().getConfiguration().screenWidthDp>=700;
        int pad=host.dp(wide?14:6);
        rail.setPadding(pad,host.dp(18),pad,host.dp(16));
        rail.getLayoutParams().width=host.dp(wide?204:66);
        brand.getChildAt(1).setVisibility(wide?View.VISIBLE:View.GONE);
        for(LinearLayout tab:new LinearLayout[]{connectTab,settingsTab}){
            tab.setOrientation(wide?LinearLayout.HORIZONTAL:LinearLayout.VERTICAL);
            tab.setGravity(wide?Gravity.START|Gravity.CENTER_VERTICAL:Gravity.CENTER);
            tab.setPadding(wide?host.dp(14):0,0,0,0);
            TextView text=(TextView)tab.getChildAt(1);
            text.setTextSize(wide?15:12);
            if(tab==connectTab)text.setText(wide?"远程控制":"控制");
        }
        rail.requestLayout();
    }

    private void select(boolean configure){
        title.setText(configure?"设置":"远程控制");
        settings.setVisibility(configure?View.VISIBLE:View.GONE);
        control.setVisibility(configure?View.GONE:View.VISIBLE);
        for(LinearLayout tab:new LinearLayout[]{connectTab,settingsTab}){
            boolean active=configure==(tab==settingsTab);
            tab.setSelected(active);
            tab.setBackground(ui.rounded(active?ClientStyle.TINT:Color.WHITE,12,false));
            tab.getChildAt(0).invalidate();
            ((TextView)tab.getChildAt(1)).setTextColor(active?ClientStyle.BLUE:ClientStyle.MUTED);
        }
        scroll.scrollTo(0,0);
    }

    void loginHealth(long expiresAt,boolean retrying){
        String message="";
        if(expiresAt>0){
            message="登录有效至 "+android.text.format.DateFormat.format("M月d日 HH:mm",expiresAt*1000L);
        }
        if(retrying)message=expiresAt>0?"续期暂未成功，正在重试\n"+message:"连接服务中断，正在重试";
        health.setVisibility(message.isEmpty()?View.GONE:View.VISIBLE);
        health.setTextColor(retrying?0xff9c5900:ClientStyle.MUTED);
        health.setText(message);
    }

    void sessions(boolean open){
        settingsTab.setEnabled(!open);
        settingsTab.setAlpha(open?0.45f:1f);
        if(open&&settingsTab.isSelected())select(false);
    }

    void account(String server,boolean signed){
        endpoint.setText(server);
        identity.setText(signed?"已通过钉钉验证":"未要求企业登录");
        logout.setVisibility(signed||session.Session.bundledRelay().isEmpty()?View.VISIBLE:View.GONE);
        logout.setText(signed?"退出登录":"切换服务器");
        select(false);
    }
}
