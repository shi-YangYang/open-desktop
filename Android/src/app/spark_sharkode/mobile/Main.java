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
import session.DeviceCall;
import session.Event;
import session.Link;

public final class Main extends Activity implements TextureView.SurfaceTextureListener {
    private static final int SCAN=11, CAMERA=12;
    private final ExecutorService reader = Executors.newSingleThreadExecutor();
    private final ThreadPoolExecutor writer = new ThreadPoolExecutor(1,1,0L,TimeUnit.MILLISECONDS,
        new ArrayBlockingQueue<>(32));
    private volatile Link link;
    private volatile DeviceCall request;
    private boolean readOnly;
    private HorizontalScrollView keys;
    private LinearLayout text;
    private volatile Surface surface;
    private volatile int generation;
    private volatile PictureSource target=PictureSource.MAIN;
    private volatile boolean acceptingFrames;
    private volatile int revision;
    private FrameLayout stage;
    private TextureView video;
    private ImageView still;
    private TextView status,notice,statistics;
    private EditText code,keyboard;
    private Switch relay;
    private LinearLayout lobby,remote;
    private PictureSource[] choices={PictureSource.MAIN};
    private boolean online,resumeAfterList;
    private LinearLayout problem;
    private TextView reason;
    private Button retry,source,quality,sound;
    private final RemoteAudio audio=new RemoteAudio();
    private ClipboardSync clipboard;
    private FileSharing files;
    private boolean pickerPaused;
    private final Runnable pickerTimeout=()->{if(pickerPaused)disconnect("文件选择超时，请重新连接。");};
    private final PictureSettings settings=new PictureSettings();
    private AlertDialog chooser;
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
        LinearLayout fixed=new LinearLayout(this);
        HorizontalScrollView actions=new HorizontalScrollView(this);
        LinearLayout bar=new LinearLayout(this);
        actions.addView(bar);
        fixed.addView(actions,new LinearLayout.LayoutParams(0,-2,1));
        source=button("画面",v->choose());
        source.setEnabled(false);
        bar.addView(source);
        quality=button("画质",v->settings.show(this,()->send("aux",settings.encode())));
        quality.setVisibility(View.GONE);
        bar.addView(quality);
        sound=button("声音",v->toggleSound());
        sound.setVisibility(View.GONE);bar.addView(sound);
        clipboard=new ClipboardSync(this,bar);
        fixed.addView(button("断开",v->disconnect("已断开")));
        remote.addView(fixed);
        LinearLayout metrics=new LinearLayout(this);
        status=label("",12);status.setMaxLines(2);
        metrics.addView(status,new LinearLayout.LayoutParams(0,-2,1));
        statistics=label("",12);statistics.setVisibility(View.GONE);
        metrics.addView(statistics);
        remote.addView(metrics);
        files=new FileSharing(this,bar,remote);
        stage=new FrameLayout(this);
        stage.setBackgroundColor(Color.BLACK);
        video=new TextureView(this);video.setSurfaceTextureListener(this);
        still=new ImageView(this);still.setScaleType(ImageView.ScaleType.FIT_CENTER);
        stage.addView(video);stage.addView(still);
        problem=column();
        problem.setPadding(dp(14),dp(8),dp(14),dp(8));
        problem.setGravity(Gravity.CENTER);
        reason=label("",15);
        reason.setTextColor(Color.WHITE);
        reason.setMaxLines(4);
        reason.setGravity(Gravity.CENTER);
        problem.addView(reason);
        LinearLayout recovery=new LinearLayout(this);
        retry=button("重试画面",v->select(target));
        recovery.addView(retry);
        recovery.addView(button("选择画面",v->choose()));
        problem.addView(recovery);
        problem.setVisibility(View.GONE);
        stage.addView(problem,new FrameLayout.LayoutParams(-1,-2,Gravity.CENTER));
        stage.setOnTouchListener(this::touch);
        stage.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob)->fit());
        remote.addView(stage,new LinearLayout.LayoutParams(-1,0,1));
        keys=new HorizontalScrollView(this);
        LinearLayout row=new LinearLayout(this);
        String[] modes={"点按","右键","双击","拖动","滚动","指针"};
        Button mouse=button("点按 ▾",null);
        mouse.setOnClickListener(v->new AlertDialog.Builder(this).setTitle("鼠标模式")
            .setSingleChoiceItems(modes,mode,(d,i)->{mode=i;mouse.setText(modes[i]+" ▾");d.dismiss();}).show());
        row.addView(mouse);
        for(String key:new String[]{"Esc","Tab","←","↑","↓","→","⌫","↩","space","⌘|c","⌘|v","⌘|z","⌘|a","⌘|x","⌘|s","⌘|f","⌘|⇧|z","Home","End","PageUp","PageDown","Del","Insert","⌥|Tab","⌃|⇧|Esc","inputSource","F1","F2","F3","F4","F5","F6","F7","F8","F9","F10","F11","F12"}){
            row.addView(button(key.equals("space")?"空格":key.replace('|','+'),v->action("manualKey",key)));
        }
        keys.addView(row);remote.addView(keys);
        text=new LinearLayout(this);
        keyboard=input("在当前焦点输入文字");
        keyboard.setEnabled(false);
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
        workspace.devices.account(ready?access.account:null);
        updates=ready?new ClientUpdates(this,update,access):null;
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
        if(files.result(request,result,data))return;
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
        open(text,"",bind);
    }
    void connectDevice(String id){open("",id,"");}
    private void open(String text,String device,String name){
        if(connecting||!access.ready())return;
        workspace.devices.resetChoice();
        connecting=true;
        int epoch=++generation;
        boolean only=relay.isChecked();
        code.setText("");
        status.setText(device.isEmpty()?"正在配对…":"等待对方同意，45 秒内有效…");
        lobby.setVisibility(View.GONE);remote.setVisibility(View.VISIBLE);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON|WindowManager.LayoutParams.FLAG_SECURE);
        reader.execute(()->read(epoch,text,only,device,name));
    }
    private void ui(int epoch,Runnable r){
        runOnUiThread(()->{if(generation==epoch)r.run();});
    }
    private void read(int epoch,String code,boolean only,String device,String name){
        StreamMeter meter=new StreamMeter();
        AvcViewer decoder=new AvcViewer(meter);
        ConcurrentSkipListMap<Long,Picture> pending=new ConcurrentSkipListMap<>();
        Link channel=null;
        String ending="连接已结束";
        try{
            if(device.isEmpty())channel=access.account.openViewer(code,only);
            else{
                DeviceCall pendingCall=access.account.requestDevice(device,only);
                synchronized(this){
                    if(generation!=epoch){pendingCall.cancel();return;}
                    request=pendingCall;
                }
                try{channel=pendingCall.awaitConnection();}
                finally{synchronized(this){if(request==pendingCall)request=null;}}
            }
            boolean restricted=!channel.allows("control");
            boolean audioAllowed=channel.allows("sound");
            boolean clipAllowed=channel.allows("clipboard");
            boolean filesAllowed=channel.allows("files");
            boolean binding=!name.isEmpty()&&device.isEmpty();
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
                    final Link currentLink=channel;
                    boolean remember=binding;
                    binding=false;
                    ui(epoch,()->{
                        readOnly=restricted;
                        keys.setVisibility(readOnly?View.GONE:View.VISIBLE);
                        text.setVisibility(readOnly?View.GONE:View.VISIBLE);
                        connected();
                        if(remember)workspace.devices.bind(currentLink,name);
                    });
                }else if(kind.equals("offline")){
                    decoder.close();pending.clear();
                    ui(epoch,()->{offline();status.setText(body);});
                }else if(kind.equals("stats")){
                    JSONObject sample=new JSONObject(body);
                    int ms=sample.optInt("rtt",-1);
                    String stats=(ms<0?"—":ms+" ms")+" · "+sample.optInt("fps")+" FPS · ↓ "+sample.optInt("kbps")+" kbps";
                    ui(epoch,()->{statistics.setText(stats);statistics.setVisibility(View.VISIBLE);});
                }else if(kind.equals("aux")){
                    JSONObject ext=new JSONObject(body);
                    String op=ext.optString("type");
                    if(filesAllowed&&"share".equals(op))ui(epoch,()->files.configure(link,ext.optBoolean("files")));
                    if(filesAllowed&&"file".equals(op))ui(epoch,()->files.receive(body));
                    if(clipAllowed&&("hello".equals(op)||"clipState".equals(op)||"clipText".equals(op)))
                        ui(epoch,()->clipboard.receive(ext));
                    if(audioAllowed&&"hello".equals(op)&&ext.optBoolean("sound"))ui(epoch,()->sound.setVisibility(View.VISIBLE));
                    if("audio".equals(op))audio.play(ext.optString("data"));
                    if("sound".equals(op)&&!ext.optBoolean("enabled"))ui(epoch,()->{
                        audio.stop();sound.setText("声音");
                        if(ext.optBoolean("revoked"))sound.setVisibility(View.GONE);
                        if(ext.has("error"))message(ext.optString("error"));
                    });
                    if("hello".equals(op)&&ext.optBoolean("tune"))ui(epoch,()->{
                        quality.setVisibility(View.VISIBLE);
                        if(settings.changed)send("aux",settings.encode());
                    });
                    if("tuned".equals(op))ui(epoch,()->select(target));
                }else if(kind.equals("targets")){
                    PictureSource[] items=PictureSource.parse(new JSONArray(body));
                    ui(epoch,()->listed(items));
                }else if(kind.equals("problem")){
                    decoder.close();pending.clear();
                    ui(epoch,()->pausePicture(body));
                }else if(kind.equals("receipt")){
                    String note=new JSONObject(body).optString("reason");
                    if(!note.isEmpty())ui(epoch,()->message(note));
                }else if(kind.equals("frame")||kind.equals("directFrame")){
                    JSONObject frame=new JSONObject(body);
                    int version=revision;
                    if(!acceptingFrames||!target.id.equals(frame.optString("source"))){
                        send("seen",frame.getString("id"));continue;
                    }
                    Picture next=new Picture(frame,version,kind.equals("directFrame"));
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
                            ui(epoch,()->{
                                if(version!=revision)return;
                                clearFrame();
                                acceptingFrames=true;
                                status.setText("正在恢复解码…");
                            });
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
        if(!acceptingFrames||next.revision!=revision||!target.id.equals(next.frame.optString("source"))||w<=0||h<=0)return;
        if(image!=null){
            still.setImageBitmap(image);still.setVisibility(View.VISIBLE);video.setAlpha(0f);
        }else{
            still.setVisibility(View.GONE);video.setAlpha(1f);
        }
        current=next.frame;imageWidth=w;imageHeight=h;
        if(!readOnly&&!keyboard.isEnabled())keyboard.setEnabled(true);
        fit();
        String label=(readOnly?"仅查看 · ":"")+(next.direct?"直连":"中转")+" · "+w+" × "+h;
        if(!label.contentEquals(status.getText()))status.setText(label);
        send("shown",current.optString("id"));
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
    private void connected(){
        online=true;
        source.setEnabled(true);
        resumeAfterList=target!=PictureSource.MAIN;
        if(resumeAfterList)status.setText("正在确认原画面…");
        else select(PictureSource.MAIN);
        send("list","spark-desktop/2");
    }
    private void toggleSound(){
        if(!online)return;
        boolean enable=!audio.enabled();
        if(enable&&!audio.start()){message("无法播放系统声音");return;}
        if(!enable)audio.stop();
        if(!send("aux","{\"type\":\"sound\",\"enabled\":"+enable+"}"))audio.stop();
        sound.setText(audio.enabled()?"静音":"声音");
    }
    private void offline(){
        pickerPaused=false;
        remote.removeCallbacks(pickerTimeout);
        files.reset();
        clipboard.reset();
        audio.stop();sound.setText("声音");sound.setVisibility(View.GONE);
        statistics.setVisibility(View.GONE);
        quality.setVisibility(View.GONE);
        if(chooser!=null){chooser.dismiss();chooser=null;}
        online=false;resumeAfterList=false;
        source.setEnabled(false);
        problem.setVisibility(View.GONE);
        choices=new PictureSource[]{PictureSource.MAIN};
        clearFrame();
    }
    private void listed(PictureSource[] items){
        if(!online)return;
        choices=items;
        if(resumeAfterList){
            if(target.in(choices))select(target);
            else pausePicture("原窗口已关闭或发生变化，请重新选择画面。");
        }else if(problem.getVisibility()==View.VISIBLE){
            retry.setVisibility(target.in(choices)?View.VISIBLE:View.GONE);
        }
    }
    private void pausePicture(String detail){
        clearFrame();
        resumeAfterList=false;
        status.setText("画面已暂停");
        reason.setText(detail.isEmpty()?"请选择可用的显示器或窗口。":detail);
        retry.setVisibility(target.in(choices)?View.VISIBLE:View.GONE);
        problem.setVisibility(View.VISIBLE);
    }
    private void select(PictureSource next){
        if(!online)return;
        if(!next.in(choices)){pausePicture("画面列表已变更，请重新选择。");return;}
        clearFrame();
        target=next;
        resumeAfterList=false;
        acceptingFrames=true;
        problem.setVisibility(View.GONE);
        status.setText("正在获取画面…");
        if(!send("select",target.id))pausePicture("网络繁忙，请稍后重试。");
    }
    private void choose(){
        if(!online)return;
        final PictureSource[] list=choices;
        String[] names=new String[list.length+1];
        for(int i=0;i<list.length;i++)names[i]=list[i].label();
        names[list.length]="刷新列表";
        chooser=new AlertDialog.Builder(this).setTitle("显示器和窗口").setItems(names,(d,i)->{
            if(i==list.length){send("list","");return;}
            select(list[i]);
        }).show();
    }
    boolean auxiliary(String body){return online&&send("aux",body);}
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
        if(readOnly||current==null)return false;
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
        acceptingFrames=false;
        revision++;current=null;picture.setEmpty();touchInstance=null;
        keyboard.setEnabled(false);
        still.setImageBitmap(null);video.setAlpha(0f);imageWidth=imageHeight=0;
        writer.getQueue().clear();
    }
    private synchronized void disconnect(String why){
        generation++;connecting=false;
        DeviceCall pending=request;request=null;if(pending!=null)pending.cancel();
        Link old=link;link=null;if(old!=null)old.close();
        offline();target=PictureSource.MAIN;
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
    @Override protected void onResume(){
        super.onResume();
        if(access!=null)access.resume();
        workspace.devices.foreground(true);
        if(pickerPaused){
            remote.removeCallbacks(pickerTimeout);
            pickerPaused=false;
            if(online)select(target);
        }
    }
    @Override protected void onStop(){
        workspace.devices.foreground(false);
        if(access!=null)access.pause();
        if(connecting){
            // Only the explicit OS document picker gets a short grace period.
            // Suspend the remote display, audio and clipboard during the handoff.
            if(online&&files.picking()){
                pickerPaused=true;
                clearFrame();
                clipboard.pause();
                if(audio.enabled())toggleSound();
                if(!send("suspend",""))disconnect("无法暂停画面，已断开。");
                else remote.postDelayed(pickerTimeout,60000);
            }else disconnect("已断开，请重新配对。");
        }
        super.onStop();
    }
    @Override protected void onDestroy(){if(connecting)disconnect("");files.close();workspace.devices.close();if(access!=null)access.close();if(updates!=null)updates.close();writer.shutdownNow();reader.shutdownNow();super.onDestroy();}
}
