package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.graphics.*;
import android.view.*;
import android.widget.*;
import java.io.IOException;
import java.util.UUID;
import java.util.concurrent.*;
import org.json.*;
import session.DeviceCall;
import session.Event;
import session.Link;

/** One independent network, media and UI lifetime per tab. Only the
 * selected foreground tab may publish input or display received frames. */
final class RemoteTab implements TextureView.SurfaceTextureListener {
    private final Main host;
    private final ClientAccess access;
    private final ClientWorkspace workspace;
    final String title;
    String alias="";
    String tabName(){return alias.isEmpty()?title:alias;}
    String tabDetail(){return alias.isEmpty()?title:alias+" · "+title;}
    final String device;
    private final ExecutorService reader = Executors.newSingleThreadExecutor();
    private final ThreadPoolExecutor writer = new ThreadPoolExecutor(1,1,0L,TimeUnit.MILLISECONDS,
        new ArrayBlockingQueue<>(32));
    private volatile Link link;
    private volatile DeviceCall request;
    private boolean readOnly,inputPaused;
    // Separate from the picture revision: a pause must not stop frame ACKs.
    private volatile int inputRevision;
    private String pictureLabel="";
    private HorizontalScrollView keys,actions;
    private LinearLayout text,metrics;
    private Button focus,focusMode,mouse,keyDrawer;
    private boolean focused,compact,keysExpanded;
    private static final String[] MODES={"点按","右键","双击","拖动","滚动","指针"};
    private volatile Surface surface;
    private volatile int generation;
    private volatile PictureSource target=PictureSource.MAIN;
    private volatile boolean acceptingFrames;
    private volatile int revision;
    private FrameLayout stage;
    private TextureView video;
    private ImageView still;
    private boolean newStill;
    private long lastTextureTime;
    private TextView status;
    private final TrendPanel trend;
    private EditText keyboard;
    final LinearLayout remote;
    private PictureSource[] choices={PictureSource.MAIN};
    private boolean online,resumeAfterList;
    private LinearLayout problem;
    private TextView reason;
    private Button retry,source,quality,sound,external,pauseInput,zoom;
    private final RemoteAudio audio=new RemoteAudio();
    private ClipboardSync clipboard;
    private FileSharing files;
    private final PictureSettings settings=new PictureSettings();
    private AlertDialog chooser,sourcePicker;
    private JSONObject current;
    private int mode;
    private final LocalViewport viewport=new LocalViewport();
    private final RectF picture=viewport.picture;
    private final Matrix transform=new Matrix();
    private float startX,startY;
    private String touchInstance;
    private int imageWidth,imageHeight;
    private boolean closed,visible,canSuspend;

    private int dp(int size){return host.dp(size);}
    private LinearLayout column(){return host.column();}
    private TextView label(String value,int size){return host.label(value,size);}
    private Button button(String value,View.OnClickListener click){return host.button(value,click);}

    RemoteTab(Main host,ClientAccess access,ClientWorkspace workspace,String title,String device){
        this.host=host;this.access=access;this.workspace=workspace;
        this.title=title;this.device=device;
        remote=column();remote.setVisibility(View.GONE);
        remote.setPadding(dp(10),dp(8),dp(10),dp(8));
        LinearLayout fixed=new LinearLayout(host);
        actions=new HorizontalScrollView(host);
        LinearLayout bar=new LinearLayout(host);
        actions.addView(bar);
        fixed.addView(actions,new LinearLayout.LayoutParams(0,-2,1));
        focusMode=button("点按 ▾",v->chooseMouse());
        bar.addView(focusMode);
        keyDrawer=button("键盘",v->{
            if(!compact||!visible||!online||readOnly||inputPaused||focused)return;
            keysExpanded=!keysExpanded;
            syncKeyboardLayout();
        });
        bar.addView(keyDrawer);
        source=button("画面",v->choose());
        source.setEnabled(false);
        bar.addView(source);
        quality=button("画质",v->settings.show(host,()->send("aux",settings.encode())));
        quality.setVisibility(View.GONE);
        bar.addView(quality);
        pauseInput=button("暂停键鼠",v->toggleInputPause());
        bar.addView(pauseInput);
        zoom=button("缩放",v->chooseZoom());
        zoom.setEnabled(false);bar.addView(zoom);
        sound=button("声音",v->toggleSound());
        sound.setVisibility(View.GONE);bar.addView(sound);
        clipboard=new ClipboardSync(host,bar,this::auxiliary);
        focus=button("专注",v->setFocus(!focused));
        focus.setContentDescription("专注画面，收起设备标签和键盘");
        fixed.addView(focus);
        Button end=button("断开",v->disconnect("已断开"));
        fixed.addView(end);
        remote.addView(fixed);
        metrics=new LinearLayout(host);
        status=label("",12);status.setMaxLines(2);
        metrics.addView(status,new LinearLayout.LayoutParams(0,-2,1));
        trend=new TrendPanel(host);
        metrics.addView(trend.button);
        remote.addView(metrics);
        files=new FileSharing(host,bar,remote);
        stage=new FrameLayout(host);
        stage.setBackgroundColor(Color.BLACK);
        stage.setContentDescription("远程画面，双指捏合缩放、滑动平移");
        video=new TextureView(host);video.setOpaque(false);video.setSurfaceTextureListener(this);
        still=new ImageView(host){
            @Override protected void onDraw(Canvas canvas){
                super.onDraw(canvas);
                if(newStill){newStill=false;trend.drawn();}
            }
        };
        still.setScaleType(ImageView.ScaleType.MATRIX);
        stage.addView(video);stage.addView(still);
        problem=column();
        problem.setPadding(dp(14),dp(8),dp(14),dp(8));
        problem.setGravity(Gravity.CENTER);
        reason=label("",15);
        reason.setTextColor(Color.WHITE);
        reason.setMaxLines(4);
        reason.setGravity(Gravity.CENTER);
        problem.addView(reason);
        LinearLayout recovery=new LinearLayout(host);
        retry=button("重试画面",v->select(target));
        recovery.addView(retry);
        recovery.addView(button("选择画面",v->choose()));
        problem.addView(recovery);
        problem.setVisibility(View.GONE);
        stage.addView(problem,new FrameLayout.LayoutParams(-1,-2,Gravity.CENTER));
        stage.setOnTouchListener(this::touch);
        stage.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob)->{
            if(r-l==or-ol&&b-t==ob-ot)return;
            viewport.cancel();touchInstance=null;
            fit();
        });
        remote.addView(stage,new LinearLayout.LayoutParams(-1,0,1));
        keys=new HorizontalScrollView(host);
        LinearLayout row=new LinearLayout(host);
        mouse=button("点按 ▾",v->chooseMouse());
        row.addView(mouse);
        external=button("外接键盘",v->{
            if(stage.hasFocus()){releaseKeyboard();return;}
            if(!canInput())return;
            keyboard.clearFocus();
            host.getSystemService(android.view.inputmethod.InputMethodManager.class)
                    .hideSoftInputFromWindow(stage.getWindowToken(),0);
            stage.setFocusableInTouchMode(true);
            stage.requestFocus();
        });
        stage.setFocusable(false);
        stage.setOnFocusChangeListener((v,on)->{
            external.setText(on?"停止转发":"外接键盘");
            external.setSelected(on);
            if(!on)releaseKeyboard();
        });
        stage.setOnKeyListener((v,code,event)->{
            if(!canInput()||!host.hasWindowFocus())return false;
            String chord=HardwareKeys.chord(event);
            if(chord==null)return false;
            if(event.getAction()==KeyEvent.ACTION_DOWN)action("manualKey",chord);
            return true;
        });
        row.addView(external);
        for(String key:new String[]{"Esc","Tab","←","↑","↓","→","⌫","↩","space","⌘|c","⌘|v","⌘|z","⌘|a","⌘|x","⌘|s","⌘|f","⌘|⇧|z","Home","End","PageUp","PageDown","Del","Insert","⌥|Tab","⌃|⇧|Esc","inputSource","F1","F2","F3","F4","F5","F6","F7","F8","F9","F10","F11","F12","⌥|F4","Win|d","F13","F14","F15","F16","F17","F18","F19","F20","F21","F22","F23","F24"}){
            row.addView(button(key.equals("space")?"空格":key.replace('|','+'),v->action("manualKey",key)));
        }
        keys.addView(row);remote.addView(keys);
        text=new LinearLayout(host);
        keyboard=host.input("在当前焦点输入文字");
        keyboard.setEnabled(false);
        text.addView(keyboard,new LinearLayout.LayoutParams(0,-2,1));
        text.addView(button("输入",v->{
            String value=keyboard.getText().toString();
            if(value.getBytes(java.nio.charset.StandardCharsets.UTF_8).length>4096){
                message("请将文字分段输入。");return;
            }
            if(!value.isEmpty()&&action("manualText",value))keyboard.setText("");
        }));
        remote.addView(text);
        ClientStyle style=new ClientStyle(host);
        for(LinearLayout tools:new LinearLayout[]{bar,fixed,row,recovery,text}){
            for(int n=0;n<tools.getChildCount();n++){
                View child=tools.getChildAt(n);
                if(child instanceof Button)style.sessionButton((Button)child,child==end);
            }
        }
        style.field(keyboard);
        keyboard.setHintTextColor(ClientStyle.MUTED);
        adjustKeyboard(host.getResources().getConfiguration());
        updateInput();
    }

    private void chooseMouse(){
        if(!canInput())return;
        chooser=new AlertDialog.Builder(host).setTitle("鼠标模式")
            .setSingleChoiceItems(MODES,mode,(d,i)->{
                mode=i;mouse.setText(MODES[i]+" ▾");focusMode.setText(mouse.getText());d.dismiss();
            }).show();
    }

    // Avoid spending two 48dp rows on shortcuts on a short landscape screen.
    void adjustKeyboard(android.content.res.Configuration layout){
        boolean next=layout.screenWidthDp>layout.screenHeightDp&&layout.screenHeightDp<480;
        if(compact==next)return;
        compact=next;
        keysExpanded=false;
        syncKeyboardLayout();
    }
    private boolean showKeyboard(){return !focused&&(!compact||keysExpanded);}
    private void closeIme(){
        keyboard.clearFocus();
        host.getSystemService(android.view.inputmethod.InputMethodManager.class)
            .hideSoftInputFromWindow(stage.getWindowToken(),0);
    }
    private void syncKeyboardLayout(){
        touchInstance=null;
        viewport.cancel();
        releaseKeyboard();
        if(!showKeyboard()&&keyboard.hasFocus())closeIme();
        actions.scrollTo(0,0);
        updateInput();
    }
    boolean focused(){return focused;}
    boolean leaveFocus(){
        if(!focused)return false;
        setFocus(false);
        return true;
    }
    private void setFocus(boolean value){
        if(focused==value||(value&&(!online||!visible)))return;
        focused=value;
        touchInstance=null;viewport.cancel();
        releaseKeyboard();
        if(focused)closeIme();
        remote.setPadding(focused?0:dp(10),focused?0:dp(8),focused?0:dp(10),focused?0:dp(8));
        metrics.setVisibility(focused?View.GONE:View.VISIBLE);
        focus.setText(focused?"还原":"专注");
        focus.setSelected(focused);
        focus.setContentDescription(focused?"退出专注画面":"专注画面，收起设备标签和键盘");
        actions.scrollTo(0,0);
        updateInput();
        host.focusChanged(this);
    }

    private boolean canInput(){
        return visible&&online&&!closed&&!readOnly&&!inputPaused&&current!=null;
    }
    private void toggleInputPause(){
        if(!visible||!online||closed||readOnly)return;
        inputRevision++;
        inputPaused=!inputPaused;
        touchInstance=null;
        viewport.cancel();
        releaseKeyboard();
        if(inputPaused){
            keyboard.setText("");
            closeIme();
        }
        updateInput();
    }
    private void updateInput(){
        pauseInput.setVisibility(online&&!readOnly?View.VISIBLE:View.GONE);
        pauseInput.setText(inputPaused?"恢复键鼠":"暂停键鼠");
        pauseInput.setSelected(inputPaused);
        focus.setEnabled(online);
        boolean control=online&&!readOnly&&!inputPaused;
        keyDrawer.setVisibility(compact&&!focused&&control?View.VISIBLE:View.GONE);
        keyDrawer.setText(keysExpanded?"收起键盘":"键盘");
        keyDrawer.setSelected(keysExpanded);
        focusMode.setVisibility(focused||compact&&!keysExpanded&&control?View.VISIBLE:View.GONE);
        focusMode.setEnabled(!readOnly&&!inputPaused);
        focusMode.setText(readOnly?"仅查看":inputPaused?"已暂停":mouse.getText());
        int show=control&&showKeyboard()?View.VISIBLE:View.GONE;
        keys.setVisibility(show);
        text.setVisibility(show);
        keyboard.setEnabled(canInput()&&showKeyboard());
        if(current!=null)showPictureStatus();
    }
    private void showPictureStatus(){
        String label=(readOnly?"仅查看 · ":inputPaused?"键鼠已暂停 · ":"")+pictureLabel
            +(viewport.scale()>1?" · "+Math.round(viewport.scale()*100)+"%":"");
        if(!label.contentEquals(status.getText()))status.setText(label);
    }

    void open(String text,String name,boolean only){
        int epoch=++generation;
        status.setText(device.isEmpty()?"正在配对…":"等待对方同意，45 秒内有效…");
        reader.execute(()->read(epoch,text,only,device,name));
    }
    void foreground(boolean show){
        if(closed||show==visible)return;
        visible=show;
        if(!show){
            leaveFocus();
            clearFrame();
            keyboard.setText("");
            settings.dismiss();
            clipboard.pause();
            if(audio.enabled())toggleSound();
            if(chooser!=null){chooser.dismiss();chooser=null;}
            closePicker();
            resumeAfterList=false;
            if(online&&canSuspend&&!send("suspend",""))
                remote.post(()->disconnect("无法暂停画面，已断开。"));
        }
        remote.setVisibility(show?View.VISIBLE:View.GONE);
        if(show&&online){
            status.setText("正在确认原画面…");
            resumeAfterList=true;
            if(!send("list",""))pausePicture("网络繁忙，请稍后重试。");
        }
    }
    boolean picking(){return files.picking();}
    boolean result(int id,int result,android.content.Intent data){return files.result(id,result,data);}

    private void ui(int epoch,Runnable r){
        host.runOnUiThread(()->{if(generation==epoch)r.run();});
    }
    private void read(int epoch,String code,boolean only,String device,String name){
        ConcurrentSkipListMap<Long,Picture> pending=new ConcurrentSkipListMap<>();
        AvcViewer decoder=new AvcViewer((stamp,w,h)->{
            Picture shown=pending.get(stamp);
            pending.headMap(stamp,true).clear();
            if(shown!=null)ui(epoch,()->present(shown,w,h,null));
        });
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
            while(epoch==generation){
                Event e=channel.next();
                if(e==null||epoch!=generation)break;
                String body=e.getBody(),kind=e.getKind();
                if(kind.equals("ended")){ending=body;break;}
                if(!acceptingFrames&&decoder.active()){decoder.close();pending.clear();}
                if(kind.equals("connected")){
                    final Link currentLink=channel;
                    boolean remember=binding;
                    binding=false;
                    ui(epoch,()->{
                        readOnly=restricted;
                        connected();
                        updateInput();
                        if(remember)workspace.devices.bind(currentLink,name);
                    });
                }else if(kind.equals("offline")){
                    decoder.close();pending.clear();
                    ui(epoch,()->{offline();status.setText(body);});
                }else if(kind.equals("stats")){
                    JSONObject sample=new JSONObject(body);
                    ui(epoch,()->{
                        if(visible&&online&&current!=null)trend.record(sample);
                    });
                }else if(kind.equals("aux")){
                    JSONObject ext=new JSONObject(body);
                    String op=ext.optString("type");
                    if("hello".equals(op))ui(epoch,()->{
                        canSuspend=ext.optBoolean("suspend");
                        if(canSuspend&&!visible)send("suspend","");
                    });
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
                    if("tuned".equals(op))ui(epoch,()->{
                        if(!resumeAfterList&&acceptingFrames)select(target);
                    });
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
                        pending.put(stamp,next);
                        while(pending.size()>32)pending.pollFirstEntry();
                        try{
                            if(!decoder.render(frame,payload,stamp,active))channel.send("refresh","",null);
                        }catch(Exception failure){
                            decoder.close();pending.clear();
                            ui(epoch,()->{
                                if(version!=revision||!visible)return;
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
        newStill=image!=null;
        if(newStill){
            still.setImageBitmap(image);still.setVisibility(View.VISIBLE);video.setAlpha(0f);
        }else{
            still.setVisibility(View.GONE);video.setAlpha(1f);
        }
        boolean resize=w!=imageWidth||h!=imageHeight;
        current=next.frame;imageWidth=w;imageHeight=h;
        if(showKeyboard()&&canInput()&&!keyboard.isEnabled())keyboard.setEnabled(true);
        if(resize){touchInstance=null;viewport.cancel();fit();zoom.setEnabled(true);}
        pictureLabel=(next.direct?"直连":"中转")+" · "+w+" × "+h;
        showPictureStatus();
        send("shown",current.optString("id"));
    }
    private void fit(){
        int w=stage.getWidth(),h=stage.getHeight();
        if(w==0||h==0||imageHeight==0||imageWidth==0)return;
        viewport.layout(w,h,imageWidth,imageHeight);
        // Keep the decoder surface fixed. Transform its content, not the
        // TextureView layout; JPEG and video share precisely the same crop.
        transform.setScale(picture.width()/w,picture.height()/h);
        transform.postTranslate(picture.left,picture.top);
        video.setTransform(transform);
        transform.setScale(picture.width()/imageWidth,picture.height()/imageHeight);
        transform.postTranslate(picture.left,picture.top);
        still.setImageMatrix(transform);
    }
    private void chooseZoom(){
        if(current==null||!visible)return;
        float[] levels={1,1.25f,1.5f,2,3,4};
        String[] titles={"适应窗口","1.25×","1.5×","2×","3×","4×"};
        chooser=new AlertDialog.Builder(host).setTitle("本地缩放 · 双指缩放或平移").setItems(titles,(d,i)->{
            if(current==null||!visible)return;
            viewport.zoom(levels[i]);
            touchInstance=null;
            fit();showPictureStatus();
        }).show();
    }
    private void connected(){
        online=true;
        source.setEnabled(true);
        if(!visible){send("list","spark-desktop/2");return;}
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
        canSuspend=false;
        files.reset();
        clipboard.reset();
        audio.stop();sound.setText("声音");sound.setVisibility(View.GONE);
        quality.setVisibility(View.GONE);
        settings.dismiss();
        if(chooser!=null){chooser.dismiss();chooser=null;}
        closePicker();
        online=false;resumeAfterList=false;
        keyboard.setText("");
        leaveFocus();
        source.setEnabled(false);
        problem.setVisibility(View.GONE);
        choices=new PictureSource[]{PictureSource.MAIN};
        clearFrame();
        updateInput();
    }
    private void listed(PictureSource[] items){
        if(!online)return;
        closePicker();
        choices=items;
        if(!target.in(choices))pausePicture("原窗口已关闭或发生变化，请重新选择画面。");
        else if(resumeAfterList)select(target);
        else if(problem.getVisibility()==View.VISIBLE)retry.setVisibility(View.VISIBLE);
    }
    private void pausePicture(String detail){
        keyboard.setText("");
        clearFrame();
        resumeAfterList=false;
        status.setText("画面已暂停");
        reason.setText(detail.isEmpty()?"请选择可用的显示器或窗口。":detail);
        retry.setVisibility(target.in(choices)?View.VISIBLE:View.GONE);
        problem.setVisibility(View.VISIBLE);
    }
    private void select(PictureSource next){
        if(!online||!visible)return;
        if(!next.in(choices)){pausePicture("画面列表已变更，请重新选择。");return;}
        clearFrame();
        if(!next.same(target)){
            viewport.zoom(1);
            keyboard.setText("");
        }
        target=next;
        resumeAfterList=false;
        acceptingFrames=true;
        problem.setVisibility(View.GONE);
        status.setText("正在获取画面…");
        if(!send("select",target.id))pausePicture("网络繁忙，请稍后重试。");
    }
    private void closePicker(){
        if(sourcePicker!=null){sourcePicker.dismiss();sourcePicker=null;}
    }
    private void choose(){
        if(!online||!visible||sourcePicker!=null)return;
        releaseKeyboard();
        sourcePicker=PicturePicker.show(host,choices,target,this::select,()->send("list",""));
        sourcePicker.setOnDismissListener(d->{if(d==sourcePicker)sourcePicker=null;});
    }
    private boolean auxiliary(String body){return online&&send("aux",body);}
    private boolean send(String kind,String body){
        Link active=link;
        if(active==null)return false;
        int epoch=generation,r=revision,keysAtSend=inputRevision;
        boolean persistent="suspend".equals(kind)||("list".equals(kind)&&!body.isEmpty())||
            ("aux".equals(kind)&&(body.equals("{\"type\":\"clipState\",\"enabled\":false}")||
                                  body.equals("{\"type\":\"sound\",\"enabled\":false}")));
        try{
            writer.execute(()->{
                if(active!=link||generation!=epoch)return;
                // Keep permission revocations ordered across fast tab changes.
                if(r!=revision&&!persistent)return;
                if("action".equals(kind)&&keysAtSend!=inputRevision)return;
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
        if(!canInput())return false;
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
        if(current==null||!visible||picture.isEmpty())return false;
        if(viewport.local(e,readOnly||inputPaused)){
            touchInstance=null;
            if(e.getActionMasked()==MotionEvent.ACTION_MOVE){fit();showPictureStatus();}
            return true;
        }
        if(!canInput())return false;
        float x=Math.max(0,Math.min(1,(e.getX()-picture.left)/picture.width()));
        float y=Math.max(0,Math.min(1,(e.getY()-picture.top)/picture.height()));
        if(e.getActionMasked()==MotionEvent.ACTION_DOWN){
            touchInstance=null;
            // A second finger can still start a local pinch from a black bar.
            if(!picture.contains(e.getX(),e.getY()))return true;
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

    private void message(String note){if(visible)Toast.makeText(host,note,Toast.LENGTH_SHORT).show();}
    void releaseKeyboard(){
        stage.setFocusableInTouchMode(false);
        stage.setFocusable(false);
    }
    private void clearFrame(){
        releaseKeyboard();
        trend.reset();
        newStill=false;
        lastTextureTime=0;
        acceptingFrames=false;
        revision++;current=null;picture.setEmpty();touchInstance=null;
        viewport.cancel();zoom.setEnabled(false);
        keyboard.setEnabled(false);
        still.setImageBitmap(null);video.setAlpha(0f);imageWidth=imageHeight=0;
    }
    synchronized void disconnect(String why){
        if(closed)return;
        closed=true;
        generation++;
        DeviceCall pending=request;request=null;if(pending!=null)pending.cancel();
        Link old=link;link=null;if(old!=null)old.close();
        offline();files.close();
        writer.shutdownNow();reader.shutdownNow();
        host.ended(this,why);
    }
    @Override public void onSurfaceTextureAvailable(SurfaceTexture t,int w,int h){surface=new Surface(t);if(visible&&acceptingFrames)send("refresh","");}
    @Override public boolean onSurfaceTextureDestroyed(SurfaceTexture t){
        Surface old=surface;surface=null;if(old!=null)old.release();return true;
    }
    @Override public void onSurfaceTextureSizeChanged(SurfaceTexture t,int w,int h){}
    @Override public void onSurfaceTextureUpdated(SurfaceTexture t){
        long timestamp=t.getTimestamp();
        if(visible&&acceptingFrames&&video.getAlpha()>0&&timestamp!=lastTextureTime){
            lastTextureTime=timestamp;
            trend.drawn();
        }
    }
}
