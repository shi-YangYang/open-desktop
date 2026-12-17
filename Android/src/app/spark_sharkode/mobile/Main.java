package app.spark_sharkode.mobile;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.*;
import android.os.Bundle;
import android.text.InputType;
import android.view.*;
import android.widget.*;
import java.io.IOException;
import java.util.UUID;
import java.util.concurrent.*;
import org.json.*;
import session.Event;
import session.Link;

public final class Main extends Activity implements TextureView.SurfaceTextureListener {
    private static final String MAIN = "$main-display";
    private static final int SCAN=11, CAMERA=12;
    private final ExecutorService reader = Executors.newSingleThreadExecutor();
    private final ThreadPoolExecutor writer = new ThreadPoolExecutor(1,1,0L,TimeUnit.MILLISECONDS,
        new ArrayBlockingQueue<>(32));
    private volatile Link link;
    private volatile Surface surface;
    private volatile int generation;
    private volatile String target=MAIN;
    private volatile int revision;
    private FrameLayout stage;
    private TextureView video;
    private ImageView still;
    private TextView status,notice;
    private EditText code,keyboard;
    private Switch relay;
    private LinearLayout lobby,remote;
    private JSONArray choices=new JSONArray();
    private JSONObject current;
    private int mode;
    private final RectF picture=new RectF();
    private float startX,startY;
    private String touchInstance;
    private int imageWidth,imageHeight;
    private boolean connecting;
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
        LinearLayout root=column();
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
        lobby=workspace.root;
        root.addView(lobby,new LinearLayout.LayoutParams(-1,0,1));

        remote=column();remote.setVisibility(View.GONE);
        remote.setPadding(dp(10),dp(8),dp(10),dp(8));
        LinearLayout bar=new LinearLayout(this);
        bar.addView(button("画面",v->choose()));
        status=label("",13);status.setMaxLines(2);
        bar.addView(status,new LinearLayout.LayoutParams(0,-2,1));
        bar.addView(button("断开",v->disconnect("已断开")));
        remote.addView(bar);
        stage=new FrameLayout(this);
        stage.setBackgroundColor(Color.BLACK);
        video=new TextureView(this);video.setSurfaceTextureListener(this);
        still=new ImageView(this);still.setScaleType(ImageView.ScaleType.FIT_CENTER);
        stage.addView(video);stage.addView(still);
        stage.setOnTouchListener(this::touch);
        stage.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob)->fit());
        remote.addView(stage,new LinearLayout.LayoutParams(-1,0,1));
        HorizontalScrollView keys=new HorizontalScrollView(this);
        LinearLayout row=new LinearLayout(this);
        String[] modes={"点按","右键","双击","拖动","滚动","指针"};
        Button mouse=button("点按 ▾",null);
        mouse.setOnClickListener(v->new AlertDialog.Builder(this).setTitle("鼠标模式")
            .setSingleChoiceItems(modes,mode,(d,i)->{mode=i;mouse.setText(modes[i]+" ▾");d.dismiss();}).show());
        row.addView(mouse);
        for(String key:new String[]{"Esc","Tab","←","↑","↓","→","⌫","↩","space","⌘|c","⌘|v","⌘|z","⌘|a"}){
            row.addView(button(key.equals("space")?"空格":key.replace('|','+'),v->action("manualKey",key)));
        }
        keys.addView(row);remote.addView(keys);
        LinearLayout text=new LinearLayout(this);
        keyboard=input("在当前焦点输入文字");
        text.addView(keyboard,new LinearLayout.LayoutParams(0,-2,1));
        text.addView(button("输入",v->{
            String value=keyboard.getText().toString();
            if(!value.isEmpty()&&action("manualText",value))keyboard.setText("");
        }));
        remote.addView(text);
        root.addView(remote,new LinearLayout.LayoutParams(-1,0,1));
        lobby.setVisibility(View.GONE);
        access=new ClientAccess(this,root);
        setContentView(root);
    }

    void loginHealth(long expiresAt,boolean retrying){
        workspace.loginHealth(expiresAt,retrying);
    }

    void signedIn(boolean ready,String invitation){
        if(!ready)disconnect("");
        code.setText(ready?invitation:"");
        lobby.setVisibility(ready?View.VISIBLE:View.GONE);
        if(updates!=null)updates.close();
        workspace.account(access.server(),access.authenticated());
        updates=ready?new ClientUpdates(this,update,access.server()):null;
    }

    void scan(){
        if(checkSelfPermission(Manifest.permission.CAMERA)!=PackageManager.PERMISSION_GRANTED){
            requestPermissions(new String[]{Manifest.permission.CAMERA},CAMERA);
        }else startActivityForResult(new Intent(this,PairScanner.class),SCAN);
    }
    @Override public void onRequestPermissionsResult(int id,String[] names,int[] result){
        super.onRequestPermissionsResult(id,names,result);
        if(id==CAMERA&&result.length>0&&result[0]==PackageManager.PERMISSION_GRANTED) scan();
        else if(access.ready())notice.setText("未授权相机，可粘贴配对链接。");
        else access.error("未授权相机，可粘贴配对链接。");
    }
    @Override protected void onActivityResult(int request,int result,Intent data){
        super.onActivityResult(request,result,data);
        if(request==SCAN&&result==RESULT_OK&&data!=null){
            if(access.ready())code.setText(data.getStringExtra("pair"));
            else access.scanned(data.getStringExtra("pair"));
        }
    }
    private void connect(){
        String text=code.getText().toString().trim();
        if(!text.startsWith("spark-sharkode://")){notice.setText("请填写完整配对链接。");return;}
        if(connecting)return;
        connecting=true;
        int epoch=++generation;
        boolean only=relay.isChecked();
        code.setText("");
        status.setText("正在配对…");
        lobby.setVisibility(View.GONE);remote.setVisibility(View.VISIBLE);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON|WindowManager.LayoutParams.FLAG_SECURE);
        reader.execute(()->read(epoch,text,only));
    }
    private void ui(int epoch,Runnable r){
        runOnUiThread(()->{if(generation==epoch)r.run();});
    }
    private void read(int epoch,String code,boolean only){
        StreamMeter meter=new StreamMeter();
        AvcViewer decoder=new AvcViewer(meter);
        ConcurrentSkipListMap<Long,Picture> pending=new ConcurrentSkipListMap<>();
        Link channel=null;
        String ending="连接已结束";
        try{
            channel=access.account.openViewer(code,only);
            synchronized(this){if(epoch!=generation)return;link=channel;}
            meter.reset();
            meter.presentation=(stamp,rendered)->{
                if(rendered)return;
                Picture shown=pending.get(stamp);
                pending.headMap(stamp,true).clear();
                if(shown==null)return;
                int w=decoder.width(),h=decoder.height();
                ui(epoch,()->present(shown,w,h,null));
            };
            while(epoch==generation){
                Event e=channel.next();
                if(e==null||epoch!=generation)break;
                String body=e.getBody(),kind=e.getKind();
                if(kind.equals("ended")){ending=body;break;}
                if(kind.equals("connected")){
                    ui(epoch,()->status.setText("正在获取画面…"));
                    channel.send("select",target,null);
                    channel.send("list","",null);
                }else if(kind.equals("offline")){
                    decoder.close();pending.clear();
                    ui(epoch,()->{clearFrame();status.setText(body);});
                }else if(kind.equals("targets")){
                    JSONArray items=new JSONArray(body);
                    ui(epoch,()->choices=items);
                }else if(kind.equals("problem")||kind.equals("receipt")){
                    String reason=kind.equals("problem")?body:new JSONObject(body).optString("reason");
                    if(!reason.isEmpty())ui(epoch,()->message(reason));
                }else if(kind.equals("frame")||kind.equals("directFrame")){
                    JSONObject frame=new JSONObject(body);
                    if(!target.equals(frame.optString("source"))){
                        channel.send("seen",frame.getString("id"),null);continue;
                    }
                    Picture next=new Picture(frame,revision,kind.equals("directFrame"));
                    byte[] payload=e.getData();
                    if("jpeg".equals(frame.getString("codec"))){
                        decoder.close();pending.clear();
                        BitmapFactory.Options options=new BitmapFactory.Options();
                        options.inJustDecodeBounds=true;
                        BitmapFactory.decodeByteArray(payload,0,payload.length,options);
                        if(options.outWidth<=0||options.outHeight<=0||Math.max(options.outWidth,options.outHeight)>4096)
                            throw new IOException("无效 JPEG 尺寸");
                        Bitmap image=BitmapFactory.decodeByteArray(payload,0,payload.length);
                        if(image==null)throw new IOException("画面解码失败");
                        ui(epoch,()->present(next,image.getWidth(),image.getHeight(),image));
                    }else{
                        Surface active=surface;
                        if(active==null||!active.isValid())continue;
                        long stamp=System.nanoTime()/1000;
                        meter.received(stamp,frame.has("avcParameterSets"));
                        pending.put(stamp,next);
                        while(pending.size()>32)pending.pollFirstEntry();
                        JSONObject sample = new JSONObject(body).put("_arrivalUs",stamp).put("avcPayload",payload);
                        try{
                            if(!decoder.render(sample,active))channel.send("refresh","",null);
                        }catch(Exception failure){
                            decoder.close();pending.clear();
                            ui(epoch,()->status.setText("正在恢复解码…"));
                            channel.send("refresh","",null);
                        }
                    }
                }
            }
        }catch(Exception failure){
            ending=failure.getMessage()==null?"连接失败":failure.getMessage();
        }finally{
            if(channel!=null)channel.close();
            meter.presentation=null;
            decoder.close();
            String reason=ending;
            ui(epoch,()->disconnect(reason));
        }
    }

    static final class Picture{
        final JSONObject frame;final int revision;final boolean direct;
        Picture(JSONObject f,int r,boolean d){frame=f;revision=r;direct=d;}
    }
    private void present(Picture next,int w,int h,Bitmap image){
        if(next.revision!=revision||!target.equals(next.frame.optString("source"))||w<=0||h<=0)return;
        if(image!=null){
            still.setImageBitmap(image);still.setVisibility(View.VISIBLE);video.setAlpha(0f);
        }else{
            still.setVisibility(View.GONE);video.setAlpha(1f);
        }
        current=next.frame;imageWidth=w;imageHeight=h;
        fit();
        String label=(next.direct?"直连":"中转")+" · "+w+" × "+h;
        if(!label.contentEquals(status.getText()))status.setText(label);
        send("seen",current.optString("id"));
    }
    private void fit(){
        int w=stage.getWidth(),h=stage.getHeight();
        if(w==0||h==0||imageHeight==0||imageWidth==0)return;
        float s=Math.min((float)w/imageWidth,(float)h/imageHeight);
        int rw=Math.max(1,Math.round(imageWidth*s)),rh=Math.max(1,Math.round(imageHeight*s));
        int x=(w-rw)/2,y=(h-rh)/2;
        picture.set(x,y,x+rw,y+rh);
        ViewGroup.LayoutParams lp=video.getLayoutParams();
        if(lp.width!=rw||lp.height!=rh)video.setLayoutParams(new FrameLayout.LayoutParams(rw,rh,Gravity.CENTER));
    }
    private void choose(){
        int n=choices.length();
        String[] names=new String[n+2],ids=new String[n+1];
        ids[0]=MAIN;names[0]="主显示器";
        for(int i=0;i<n;i++){
            JSONObject item=choices.optJSONObject(i);
            if(item==null)return;
            names[i+1]=item.optString("app")+" · "+item.optString("title");
            ids[i+1]=item.optString("id");
        }
        names[n+1]="刷新列表";
        new AlertDialog.Builder(this).setTitle("显示器和窗口").setItems(names,(d,i)->{
            if(i==n+1){send("list","");return;}
            clearFrame();target=ids[i];status.setText("正在切换…");send("select",target);
        }).show();
    }
    private boolean send(String kind,String body){
        Link active=link;
        if(active==null)return false;
        int epoch=generation,r=revision;
        try{
            writer.execute(()->{
                if(active!=link||generation!=epoch||r!=revision)return;
                try{active.send(kind,body,null);}
                catch(Exception error){if("action".equals(kind))ui(epoch,()->message("未确认操作，请查看画面后再试。"));}
            });
            return true;
        }catch(RejectedExecutionException full){
            if("action".equals(kind))message("网络繁忙，请稍后操作。");
            return false;
        }
    }
    private boolean action(String name,Object... values){
        if(current==null)return false;
        try{
            JSONObject args=new JSONObject();
            for(int i=0;i<values.length;i++)args.put("_"+i,values[i]);
            JSONObject action=new JSONObject().put("id",UUID.randomUUID().toString())
                .put("frame",current.getString("id")).put("instance",current.getString("instance"))
                .put("gesture",new JSONObject().put(name,args));
            return send("action",action.toString());
        }catch(JSONException e){return false;}
    }

    private boolean touch(View v,MotionEvent e){
        if(current==null||picture.isEmpty())return false;
        float x=Math.max(0,Math.min(1,(e.getX()-picture.left)/picture.width()));
        float y=Math.max(0,Math.min(1,(e.getY()-picture.top)/picture.height()));
        if(e.getActionMasked()==MotionEvent.ACTION_DOWN){
            if(!picture.contains(e.getX(),e.getY()))return false;
            startX=x;startY=y;touchInstance=current.optString("instance");return true;
        }
        if(e.getActionMasked()==MotionEvent.ACTION_CANCEL){touchInstance=null;return true;}
        if(!current.optString("instance").equals(touchInstance))return true;
        if(mode==5&&e.getActionMasked()==MotionEvent.ACTION_MOVE)action("pointerMove",x,y);
        if(e.getActionMasked()==MotionEvent.ACTION_UP){
            switch(mode){
            case 0:action("click",x,y);break;
            case 1:action("secondaryClick",x,y);break;
            case 2:action("padDouble",x,y);break;
            case 3:action("padDrag",startX,startY,x,y);break;
            case 4:action("scrollPixels",startX,startY,Math.round((y-startY)*10000));break;
            case 5:action("pointerMove",x,y);break;
            }
            touchInstance=null;
        }
        return true;
    }

    private void message(String note){Toast.makeText(this,note,Toast.LENGTH_SHORT).show();}
    private void clearFrame(){
        revision++;current=null;picture.setEmpty();touchInstance=null;
        still.setImageBitmap(null);video.setAlpha(0f);imageWidth=imageHeight=0;
        writer.getQueue().clear();
    }
    private synchronized void disconnect(String why){
        generation++;connecting=false;
        Link old=link;link=null;if(old!=null)old.close();
        clearFrame();target=MAIN;choices=new JSONArray();
        keyboard.setText("");notice.setText(why);
        remote.setVisibility(View.GONE);lobby.setVisibility(access.ready()?View.VISIBLE:View.GONE);
        getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON|WindowManager.LayoutParams.FLAG_SECURE);
    }
    @Override public void onSurfaceTextureAvailable(SurfaceTexture t,int w,int h){surface=new Surface(t);send("refresh","");}
    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture t){
        Surface old=surface;surface=null;if(old!=null)old.release();return true;
    }
    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture t,int w,int h){}
    @Override public void onSurfaceTextureUpdated(SurfaceTexture t){}
    @Override public void onConfigurationChanged(android.content.res.Configuration next){
        super.onConfigurationChanged(next);
        if(workspace!=null)workspace.resize();
    }
    @Override protected void onResume(){super.onResume();if(access!=null)access.resume();}
    @Override protected void onStop(){if(access!=null)access.pause();if(connecting)disconnect("已断开，请重新配对。");super.onStop();}
    @Override protected void onDestroy(){if(access!=null)access.close();if(updates!=null)updates.close();writer.shutdownNow();reader.shutdownNow();super.onDestroy();}
}
