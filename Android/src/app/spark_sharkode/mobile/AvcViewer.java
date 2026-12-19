package app.spark_sharkode.mobile;

import android.media.MediaCodec;
import android.os.Handler;
import android.os.HandlerThread;
import android.util.Base64;
import android.view.Surface;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;
import java.nio.ByteBuffer;
import java.util.Arrays;
import java.util.Locale;
import java.util.concurrent.locks.LockSupport;

final class AvcViewer {
    interface Presentation {void released(long pts,int width,int height);}
    private final Presentation presentation;
    private final DecoderTrial trial=new DecoderTrial();
    private String alternative;
    private volatile StreamMeter meter;
    private HandlerThread renderEvents;
    private MediaCodec decoder;
    private int videoWidth,videoHeight;
    private Surface configuredSurface;
    private byte[] config;
    private Thread outputThread;
    private volatile boolean running;
    private volatile RuntimeException outputError;
    private volatile long newestInput;

    AvcViewer(Presentation presentation){this.presentation=presentation;}
    boolean active(){return decoder!=null;}

    private static byte[] nal(String value){
        byte[] bytes=Base64.decode(value,0), result=new byte[4+bytes.length];
        result[3]=1;
        System.arraycopy(bytes,0,result,4,bytes.length);
        return result;
    }
    private void configure(JSONArray sets,Surface surface)throws Exception {
        byte[] sps=nal(sets.getString(0)),pps=nal(sets.getString(1));
        byte[] both=ByteBuffer.allocate(sps.length+pps.length).put(sps).put(pps).array();
        boolean changed=surface!=configuredSurface||!Arrays.equals(both,config);
        DecoderTrial.Action decision=DecoderTrial.Action.KEEP;
        if(changed){
            trial.reset();
            alternative=null;
        }else{
            if(meter!=null)decision=meter.compare(trial);
            if(decision==DecoderTrial.Action.KEEP){
                if(trial.finished())stopMeasuring();
                return;
            }
        }
        int[] size=AvcHeader.dimensions(sps);
        String next=decision==DecoderTrial.Action.TRY_SOFTWARE?alternative:null;
        close();
        decoder=VideoDecoder.open(size[0],size[1],sps,pps,surface,next);
        if(next!=null&&!next.equalsIgnoreCase(decoder.getName()))trial.abort();
        if(changed&&Math.max(size[0],size[1])<=1280&&DecoderTrial.qualcomm(decoder.getName().toLowerCase(Locale.ROOT)))
            alternative=VideoDecoder.software(size[0],size[1]);
        if(alternative!=null&&!trial.finished()){
            StreamMeter measurements=new StreamMeter();
            meter=measurements;
            renderEvents=new HandlerThread("spark-sharkode-decoder-trial");
            renderEvents.start();
            decoder.setOnFrameRenderedListener((codec,pts,ns)->measurements.rendered(ns,pts),
                    new Handler(renderEvents.getLooper()));
        }
        videoWidth=size[0];videoHeight=size[1];
        config=both;configuredSurface=surface;
        running=true;
        outputThread=new Thread(this::drain,"spark-sharkode-video-output");
        outputThread.start();
    }

    boolean render(JSONObject frame,byte[] payload,long pts,Surface surface)throws Exception {
        JSONArray sets=frame.optJSONArray("avcParameterSets");
        if(sets!=null&&sets.length()==2)configure(sets,surface);
        if(decoder==null||configuredSurface!=surface)return false;
        if(outputError!=null)throw outputError;
        // Never drop compressed reference frames. Bound waits for a stalled codec.
        int input=decoder.dequeueInputBuffer(5000);
        for(int attempt=0;input<0&&attempt<7&&outputError==null;attempt++)input=decoder.dequeueInputBuffer(50000);
        if(input<0)throw new IllegalStateException("视频解码器繁忙");
        ByteBuffer target=decoder.getInputBuffer(input);
        if(target==null||target.remaining()<payload.length)throw new JSONException("视频帧过大");
        // Read NAL sizes from the source, not uncached codec memory.
        ByteBuffer source=ByteBuffer.wrap(payload);
        target.order(java.nio.ByteOrder.BIG_ENDIAN);
        while(source.hasRemaining()){
            if(source.remaining()<4)throw new JSONException("视频帧不完整");
            int n=source.getInt();
            if(n<1||n>source.remaining())throw new JSONException("无效视频帧");
            target.putInt(1);
            target.put(payload,source.position(),n);
            source.position(source.position()+n);
        }
        newestInput=pts;
        if(meter!=null)meter.queued(pts);
        decoder.queueInputBuffer(input,0,payload.length,pts,0);
        return true;
    }

    // Surface output must not wait for a future packet on a stationary desktop.
    private void drain(){
        android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_DISPLAY);
        MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
        long lastRelease=0;
        try{
            while(running){
                int output=decoder.dequeueOutputBuffer(info,12000);
                if(output<0)continue;
                long pts=info.presentationTimeUs;
                long staleBefore=System.nanoTime()/1000-42000;
                // Supersede stale frames only when newer decoded output is ready.
                while(running&&pts<newestInput&&pts<staleBefore){
                    int next=decoder.dequeueOutputBuffer(info,0);
                    if(next<0)break;
                    decoder.releaseOutputBuffer(output,false);
                    output=next;
                    pts=info.presentationTimeUs;
                }
                // Space short bursts for TextureView without building an unbounded playout queue.
                long due=Math.min(lastRelease+15_000_000L,pts*1000+30_000_000L);
                LockSupport.parkNanos(due-System.nanoTime());
                if(!running){decoder.releaseOutputBuffer(output,false);break;}
                lastRelease=System.nanoTime();
                StreamMeter measurements=meter;
                if(measurements!=null)measurements.submitted(pts);
                decoder.releaseOutputBuffer(output,lastRelease);
                presentation.released(pts,videoWidth,videoHeight);
            }
        }catch(RuntimeException e){outputError=e;}
    }
    private void stopMeasuring(){
        if(renderEvents==null)return;
        decoder.setOnFrameRenderedListener(null,null);
        renderEvents.quit();
        renderEvents=null;
        meter=null;
    }
    void close(){
        running=false;
        if(outputThread!=null){
            LockSupport.unpark(outputThread);
            boolean interrupted=false;
            while(outputThread.isAlive())try{outputThread.join();}catch(InterruptedException e){interrupted=true;}
            if(interrupted)Thread.currentThread().interrupt();
            outputThread=null;
        }
        stopMeasuring();
        if(decoder!=null){decoder.release();decoder=null;}
        configuredSurface=null;
        outputError=null;config=null;newestInput=0;
    }
}
