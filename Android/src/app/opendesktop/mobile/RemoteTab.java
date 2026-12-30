package app.opendesktop.mobile;

import android.app.AlertDialog;
import android.content.pm.ActivityInfo;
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
final class RemoteTab {
    private final Main host;
    private final ClientAccess access;
    private final ClientWorkspace workspace;
    private final String title,initialGroup,initialSuffix;
    String alias="";
    String originalName(){return DeviceList.title(workspace.devices.bound(binding()),title);}
    String tabName(){return alias.isEmpty()?originalName():alias;}
    String tabDetail(){return alias.isEmpty()?tabName():alias+" · "+title;}
    private static String suffix(String number){return number.length()==9?number.substring(5):"";}
    JSONObject summary() throws JSONException {
        JSONObject row=workspace.devices.bound(binding());
        String group=row==null?initialGroup:row.optString("group");
        String tail=row==null?initialSuffix:suffix(row.optString("number"));
        JSONObject item=new JSONObject().put("id",id).put("title",tabName());
        if(!group.isEmpty())item.put("group",group);
        if(!tail.isEmpty())item.put("suffix",tail);
        return item;
    }
    final String device;
    private String pairedRow;
    boolean disconnectRequested;
    private final ExecutorService reader = Executors.newSingleThreadExecutor();
    private final ThreadPoolExecutor writer = new ThreadPoolExecutor(1,1,0L,TimeUnit.MILLISECONDS,
        new ArrayBlockingQueue<>(32));
    private volatile Link link;
    private volatile DeviceCall request;
    private boolean readOnly,inputPaused;
    // Separate from the picture revision: a pause must not stop frame ACKs.
    private volatile int inputRevision;
    private String pictureLabel="";
    final String id=UUID.randomUUID().toString();
    private boolean focused,canSound,canTune;
    boolean landscape,toolsOpen;
    int orientation=ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED;
    private String status="";
    private volatile int generation;
    private volatile PictureSource target=PictureSource.MAIN;
    private volatile boolean acceptingFrames;
    private volatile int revision;
    private int decodeFailures;
    private boolean switchingCodec;
    private PictureStage stage;
    private final TrendPanel trend;
    final LinearLayout remote;
    private PictureSource[] choices={PictureSource.MAIN};
    private boolean online,resumeAfterList,desktopLocked;
    private LinearLayout problem,recovery;
    private TextView reason;
    private Button retry;
    private final RemoteAudio audio=new RemoteAudio();
    private ClipboardSync clipboard;
    private FileSharing files;
    private final PictureSettings settings=new PictureSettings();
    private AlertDialog chooser;
    private PicturePicker sourcePicker;
    private JSONObject current;
    private final ScreenTouch fingers;
    private final LocalViewport viewport=new LocalViewport();
    private final RectF picture=viewport.picture;
    private int imageWidth,imageHeight;
    private boolean closed,visible,canSuspend;

    private int dp(int size){return host.dp(size);}
    private LinearLayout column(){return host.column();}
    private TextView label(String value,int size){return host.label(value,size);}
    private Button button(String value,View.OnClickListener click){return host.button(value,click);}

    RemoteTab(Main host,ClientAccess access,ClientWorkspace workspace,String title,String device,String number){
        this.host=host;this.access=access;this.workspace=workspace;
        this.device=device;
        JSONObject row=device.isEmpty()?workspace.devices.sharing(number):workspace.devices.bound(device);
        this.title=DeviceList.title(row,title);
        initialGroup=row==null?"":row.optString("group");
        initialSuffix=suffix(row==null?number:row.optString("number"));
        remote=column();remote.setVisibility(View.GONE);
        trend=new TrendPanel(host);
        clipboard=new ClipboardSync(host,this::auxiliary);
        files=new FileSharing(host);
        stage=new PictureStage(host,()->{
            if(visible&&acceptingFrames)send("refresh","");
        });
        problem=column();
        problem.setPadding(dp(14),dp(8),dp(14),dp(8));
        problem.setGravity(Gravity.CENTER);
        reason=label("",15);
        reason.setTextColor(Color.WHITE);
        reason.setMaxLines(4);
        reason.setGravity(Gravity.CENTER);
        problem.addView(reason);
        recovery=new LinearLayout(host);
        retry=button("重试画面",v->select(target));
        recovery.addView(retry);
        recovery.addView(button("选择画面",v->choose()));
        problem.addView(recovery);
        problem.setVisibility(View.GONE);
        stage.addView(problem,new FrameLayout.LayoutParams(-1,-2,Gravity.CENTER));
        fingers=new ScreenTouch(stage,viewport,this::action,host::changed);
        stage.setOnTouchListener(this::touch);
        stage.addOnLayoutChangeListener((v,l,t,r,b,ol,ot,or,ob)->{
            if(r-l==or-ol&&b-t==ob-ot)return;
            fingers.reset();
            fit();
        });
        LinearLayout.LayoutParams screen=new LinearLayout.LayoutParams(-2,-2);
        screen.gravity=Gravity.CENTER_HORIZONTAL;
        remote.addView(stage,screen);
        stage.setFocusable(false);
        stage.setOnFocusChangeListener((v,on)->host.changed());
        stage.setOnKeyListener((v,code,event)->{
            if(!canInput()||!host.hasWindowFocus())return false;
            String chord=HardwareKeys.chord(event);
            if(chord==null)return false;
            if(event.getAction()==KeyEvent.ACTION_DOWN)action("manualKey",chord);
            return true;
        });
        configure(host.getResources().getConfiguration());
    }

    JSONObject snapshot() throws JSONException {
        JSONObject state=new JSONObject()
            .put("id",id).put("title",tabName()).put("status",status)
            .put("online",online).put("locked",desktopLocked).put("frame",current!=null).put("readOnly",readOnly)
            .put("paused",inputPaused).put("focused",focused).put("rightClick",fingers.rightClick())
            .put("metrics",trend.metrics).put("detail",true).put("warning",trend.warning)
            .put("sound",canSound).put("playing",audio.enabled()).put("quality",canTune)
            .put("landscape",landscape).put("toolsOpen",toolsOpen).put("fill",viewport.filling())
            .put("zoom",viewport.scale()).put("clipboard",clipboard.title())
            .put("hardware",stage.hasFocus());
        files.describe(state);
        return state;
    }

    void command(String tool,String value){
        if(closed||!visible)return;
        if(tool.equals("tools")){
            toolsOpen=landscape&&value.equals("open");
            host.arrangeControls();
            host.changed();
            return;
        }
        if(!tool.equals("rightClick")&&fingers.rightClick())fingers.reset();
        switch(tool){
        case "end":disconnect("");return;
        case "focus":setFocus(!focused);break;
        case "orientation":
            releaseKeyboard();
            orientation="landscape".equals(value)?ActivityInfo.SCREEN_ORIENTATION_USER_LANDSCAPE
                :ActivityInfo.SCREEN_ORIENTATION_PORTRAIT;
            host.arrangeControls();
            break;
        case "stats":if(!trend.metrics.isEmpty())trend.show();break;
        case "pause":toggleInputPause();break;
        case "rightClick":
            fingers.setRightClick(canInput()&&"on".equals(value));
            break;
        case "source":choose();break;
        case "zoom":chooseZoom();break;
        case "fit":
            if(current!=null){
                fingers.reset();
                viewport.reset(landscape&&"fill".equals(value));
                fit();
            }
            break;
        case "quality":
            if(online&&canTune)settings.show(host,()->send("aux",settings.encode()));
            break;
        case "sound":if(canSound)toggleSound();break;
        case "clipboard":if(online)clipboard.toggle();break;
        case "file":case "cancel":
            if(online)files.command(tool,value);
            break;
        case "hardware":
            if(stage.hasFocus())releaseKeyboard();
            else if(canInput()){
                host.getSystemService(android.view.inputmethod.InputMethodManager.class)
                    .hideSoftInputFromWindow(stage.getWindowToken(),0);
                stage.setFocusableInTouchMode(true);
                stage.requestFocus();
            }
            break;
        case "key":if(!value.isEmpty()&&value.length()<=32)action("manualKey",value);break;
        case "text":
            if(value.getBytes(java.nio.charset.StandardCharsets.UTF_8).length>4096)
                message("请将文字分段输入。");
            else if(!value.isEmpty())action("manualText",value);
            break;
        }
        host.changed();
    }

    void configure(android.content.res.Configuration layout){
        boolean wide=layout.orientation==android.content.res.Configuration.ORIENTATION_LANDSCAPE;
        if(landscape!=wide){
            landscape=wide;
            toolsOpen=false;
            fingers.reset();
            viewport.reset(wide);
        }
        updateInput();
    }
    private void leaveFocus(){setFocus(false);}
    private void setFocus(boolean value){
        if(focused==value||(value&&(!online||!visible)))return;
        focused=value;
        releaseKeyboard();
        updateInput();
    }
    private boolean canInput(){
        return visible&&online&&!closed&&!readOnly&&!inputPaused&&current!=null;
    }
    private void toggleInputPause(){
        if(!visible||!online||closed||readOnly)return;
        inputRevision++;
        inputPaused=!inputPaused;
        releaseKeyboard();
        updateInput();
    }
    private void updateInput(){
        stage.reserveControls(landscape?0:dp(focused?61:250));
        if(current!=null)showPictureStatus();
        host.changed();
    }
    private void status(String label){
        if(label.equals(status))return;
        status=label;
        host.changed();
    }
    private void showPictureStatus(){
        status((readOnly?"仅查看 · ":inputPaused?"键鼠已暂停 · ":"")+pictureLabel
            +(viewport.scale()>1?" · "+Math.round(viewport.scale()*100)+"%":""));
    }

    String binding(){
        return device.isEmpty()?pairedRow:device;
    }
    void open(String text,String name,String number){
        int epoch=++generation;
        status(device.isEmpty()?"正在配对…":"正在等待电脑响应，最多 45 秒…");
        reader.execute(()->read(epoch,text,device,name,number));
    }
    void foreground(boolean show){
        if(closed||show==visible)return;
        visible=show;
        if(!show){
            toolsOpen=false;
            leaveFocus();
            clearFrame();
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
            status("正在确认原画面…");
            resumeAfterList=true;
            if(!send("list",""))pausePicture("网络繁忙，请稍后重试。");
        }
    }
    boolean picking(){return files.picking();}
    boolean result(int id,int result,android.content.Intent data){return files.result(id,result,data);}

    private void ui(int epoch,Runnable r){
        host.runOnUiThread(()->{if(generation==epoch)r.run();});
    }
    private void read(int epoch,String code,String device,String name,String number){
        ConcurrentSkipListMap<Long,Picture> pending=new ConcurrentSkipListMap<>();
        AvcViewer decoder=new AvcViewer((stamp,w,h)->{
            Picture shown=pending.get(stamp);
            pending.headMap(stamp,true).clear();
            if(shown!=null)ui(epoch,()->present(shown,w,h,null));
        });
        Link channel=null;
        String ending="连接已结束";
        try{
            if(device.isEmpty()){
                channel=number.isEmpty()?access.account.openViewer(code):access.account.openNumber(number,code);
                // Use the actual binding ID for both QR and number pairings.
                String row=channel.pairingID();
                ui(epoch,()->pairedRow=row);
            }else{
                DeviceCall pendingCall=access.account.requestDeviceWithCode(device,code);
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
                if(decoder.active()&&(!acceptingFrames||stage.output()==null)){decoder.close();pending.clear();}
                if(kind.equals("connected")){
                    ui(epoch,()->{
                        readOnly=restricted;
                        connected();
                        updateInput();
                    });
                }else if(kind.equals("locked")||kind.equals("offline")){
                    decoder.close();pending.clear();
                    ui(epoch,()->{
                        offline();
                        desktopLocked=kind.equals("locked");
                        if(desktopLocked){
                            reason.setText(body);
                            recovery.setVisibility(View.GONE);
                            problem.setVisibility(View.VISIBLE);
                        }
                        status(desktopLocked?"连接已保留":body);
                    });
                }else if(kind.equals("stats")){
                    JSONObject sample=new JSONObject(body);
                    ui(epoch,()->{
                        if(online)trend.record(sample,visible&&current!=null);
                    });
                }else if(kind.equals("aux")){
                    JSONObject ext=new JSONObject(body);
                    String op=ext.optString("type");
                    if("hello".equals(op)){
                        // Older hosts omit the hint; the relay still requires both peers to bind.
                        boolean remember=binding&&ext.optBoolean("bindDevice",true);
                        binding=false;
                        final Link currentLink=channel;
                        ui(epoch,()->{
                            if(remember)workspace.devices.bind(currentLink,name);
                            canSuspend=ext.optBoolean("suspend");
                            if(canSuspend&&!visible)send("suspend","");
                        });
                    }
                    if(filesAllowed&&"share".equals(op))ui(epoch,()->files.configure(link,ext.optBoolean("files")));
                    if(filesAllowed&&"file".equals(op))ui(epoch,()->files.receive(body,"end".equals(ext.optString("op"))));
                    if(clipAllowed&&("hello".equals(op)||"clipState".equals(op)||"clipText".equals(op)))
                        ui(epoch,()->clipboard.receive(ext));
                    if(audioAllowed&&"hello".equals(op)&&ext.optBoolean("sound"))ui(epoch,()->{canSound=true;host.changed();});
                    if("audio".equals(op))audio.play(ext.optString("data"));
                    if("sound".equals(op)&&!ext.optBoolean("enabled"))ui(epoch,()->{
                        audio.stop();
                        if(ext.optBoolean("revoked"))canSound=false;
                        if(ext.has("error"))message(ext.optString("error"));
                        host.changed();
                    });
                    if("hello".equals(op)&&ext.optBoolean("tune"))ui(epoch,()->{
                        canTune=true;host.changed();
                        if(settings.changed)send("aux",settings.encode());
                    });
                    if("tuned".equals(op))ui(epoch,()->{
                        if(!resumeAfterList&&(acceptingFrames||switchingCodec))select(target);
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
                }else if(kind.equals("frame")){
                    JSONObject frame=new JSONObject(body);
                    int version=revision;
                    if(!acceptingFrames||!target.id.equals(frame.optString("source"))){
                        send("seen",frame.getString("id"));continue;
                    }
                    Picture next=new Picture(frame,version);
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
                        PictureStage.Output active=stage.output();
                        if(active==null){send("seen",frame.getString("id"));continue;}
                        long stamp=System.nanoTime()/1000;
                        pending.put(stamp,next);
                        while(pending.size()>32)pending.pollFirstEntry();
                        try{
                            if(!decoder.render(frame,payload,stamp,active)){
                                // Re-select, surface creation and decoder recovery already
                                // request a keyframe. Retire old deltas without resetting
                                // the sender's new prediction chain for each one.
                                pending.remove(stamp);
                                send("seen",frame.getString("id"));
                            }
                        }catch(Exception failure){
                            decoder.close();pending.clear();
                            ui(epoch,()->recoverDecoder(version));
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
            ui(epoch,()->disconnect(disconnectRequested?"":reason));
        }
    }

    private void recoverDecoder(int version){
        if(version!=revision||!visible||!acceptingFrames)return;
        clearFrame();
        if(++decodeFailures<3){
            acceptingFrames=true;
            status("正在恢复解码…");
            if(!send("refresh",""))pausePicture("网络繁忙，请稍后重试。");
            return;
        }
        // A failed codec can otherwise request a new keyframe for every
        // packet. Stop the old stream before negotiating a different one.
        if(canSuspend)send("suspend","");
        if(canTune&&settings.useCompatibleCodec()){
            switchingCodec=true;
            status("正在切换兼容画面…");
            if(send("aux",settings.encode())){
                int attempt=revision;
                stage.postDelayed(()->{
                    if(switchingCodec&&revision==attempt)pausePicture("切换画面超时，请重试。");
                },5000);
                return;
            }
        }
        pausePicture("无法解码，请重试或选择其他画面。");
    }

    static final class Picture{
        final JSONObject frame;final int revision;
        Picture(JSONObject f,int r){frame=f;revision=r;}
    }
    private void present(Picture next,int w,int h,Bitmap image){
        if(!acceptingFrames||next.revision!=revision||!target.id.equals(next.frame.optString("source"))||w<=0||h<=0)return;
        decodeFailures=0;
        stage.show(image);
        trend.submitted();
        boolean resize=w!=imageWidth||h!=imageHeight;
        if(resize||current!=null&&!current.optString("instance").equals(next.frame.optString("instance")))
            fingers.reset();
        current=next.frame;imageWidth=w;imageHeight=h;
        if(resize){
            stage.frameSize(w,h);
            pictureLabel="中转 · "+w+" × "+h;
            fit();host.changed();
        }
        send("shown",current.optString("id"));
    }
    private void fit(){
        int w=stage.getWidth(),h=stage.getHeight();
        if(w==0||h==0||imageHeight==0||imageWidth==0)return;
        viewport.layout(w,h,imageWidth,imageHeight);
        stage.fit(picture,imageWidth,imageHeight);
        if(current!=null)showPictureStatus();
    }
    private void chooseZoom(){
        if(current==null||!visible)return;
        float[] levels={1,1.25f,1.5f,2,3,4};
        String[] titles={"适应窗口","1.25×","1.5×","2×","3×","4×"};
        chooser=new AlertDialog.Builder(host).setTitle("画面缩放")
            .setItems(titles,(d,i)->setZoom(levels[i])).show();
    }
    private void setZoom(float scale){
        if(current==null||!visible)return;
        fingers.reset();
        viewport.zoom(scale);
        fit();
    }
    private void connected(){
        desktopLocked=false;
        problem.setVisibility(View.GONE);
        recovery.setVisibility(View.VISIBLE);
        online=true;
        host.changed();
        if(!visible){send("list","spark-desktop/2");return;}
        resumeAfterList=target!=PictureSource.MAIN;
        if(resumeAfterList)status("正在确认原画面…");
        else select(PictureSource.MAIN);
        send("list","spark-desktop/2");
    }
    private void toggleSound(){
        if(!online)return;
        boolean enable=!audio.enabled();
        if(enable&&!audio.start()){message("无法播放系统声音");return;}
        if(!enable)audio.stop();
        if(!send("aux","{\"type\":\"sound\",\"enabled\":"+enable+"}"))audio.stop();
        host.changed();
    }
    private void offline(){
        desktopLocked=false;
        canSuspend=false;
        files.reset();
        clipboard.reset();
        audio.stop();canSound=false;
        canTune=false;
        settings.dismiss();
        if(chooser!=null){chooser.dismiss();chooser=null;}
        closePicker();
        online=false;resumeAfterList=false;
        leaveFocus();
        problem.setVisibility(View.GONE);
        choices=new PictureSource[]{PictureSource.MAIN};
        clearFrame();
        updateInput();
    }
    private void listed(PictureSource[] items){
        if(!online)return;
        choices=items;
        if(sourcePicker!=null)sourcePicker.update(items);
        if(!target.in(choices)){
            // Clearing the surface alone leaves the peer capturing a window
            // whose ID may now refer to something else. A new select resumes it.
            if(canSuspend&&acceptingFrames)send("suspend","");
            pausePicture("原窗口已关闭或发生变化，请重新选择画面。");
        }else if(resumeAfterList)select(target);
        else if(problem.getVisibility()==View.VISIBLE)retry.setVisibility(View.VISIBLE);
    }
    private void pausePicture(String detail){
        clearFrame();
        resumeAfterList=false;
        status("画面已暂停");
        reason.setText(detail.isEmpty()?"请选择可用的显示器或窗口。":detail);
        retry.setVisibility(target.in(choices)?View.VISIBLE:View.GONE);
        problem.setVisibility(View.VISIBLE);
    }
    private void select(PictureSource next){
        if(!online||!visible)return;
        if(!next.in(choices)){pausePicture("画面列表已变更，请重新选择。");return;}
        clearFrame();
        if(!next.same(target)){
            viewport.reset(landscape);
        }
        target=next;
        resumeAfterList=false;
        decodeFailures=0;
        acceptingFrames=true;
        problem.setVisibility(View.GONE);
        status("正在获取画面…");
        if(!send("select",target.id))pausePicture("网络繁忙，请稍后重试。");
    }
    private void closePicker(){
        if(sourcePicker!=null){sourcePicker.dialog.dismiss();sourcePicker=null;}
    }
    private void choose(){
        if(!online||!visible||sourcePicker!=null)return;
        releaseKeyboard();
        PicturePicker picker=new PicturePicker(host,choices,target,this::select,()->send("list",""));
        sourcePicker=picker;
        picker.dialog.setOnDismissListener(d->{if(sourcePicker==picker)sourcePicker=null;});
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
        if(toolsOpen){
            // A tap in the display-cutout inset is outside the React surface.
            if(e.getActionMasked()==MotionEvent.ACTION_DOWN)command("tools","close");
            return true;
        }
        if(current==null||!visible||picture.isEmpty())return false;
        if(fingers.handle(e,canInput()))fit();
        return true;
    }

    private void message(String note){if(visible)Toast.makeText(host,note,Toast.LENGTH_SHORT).show();}
    void releaseKeyboard(){
        fingers.reset();
        stage.setFocusableInTouchMode(false);
        stage.setFocusable(false);
    }
    private void clearFrame(){
        releaseKeyboard();
        trend.reset();
        switchingCodec=false;
        acceptingFrames=false;
        revision++;current=null;picture.setEmpty();
        host.changed();
        stage.clear();
        imageWidth=imageHeight=0;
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
}
