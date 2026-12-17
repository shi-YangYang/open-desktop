package app.spark_sharkode.mobile;

import android.media.MediaCodec;
import android.view.Surface;
import android.util.Base64;
import org.json.*;
import java.nio.ByteBuffer;
import java.util.Arrays;

final class AvcViewer {
    private final StreamMeter meter;
    AvcViewer(StreamMeter meter){this.meter=meter;}
    private MediaCodec decoder;
    private final DecoderTrial trial=new DecoderTrial();
    private boolean usingSoftware;
    private String alternative;
    private int videoWidth,videoHeight;
    int width(){return videoWidth;}
    int height(){return videoHeight;}
    private Surface configuredSurface;
    private boolean awaitingSync;
    private Thread outputThread;
    private volatile boolean running,displayed;
    private volatile RuntimeException outputError;
    private byte[] config;
    private long timestamp;
    private volatile long suppressThrough, newestInput, lateThrough;
    private android.os.HandlerThread renderEvents;
    private double lastSample=Double.NEGATIVE_INFINITY;
    private static byte[] nal(String value){
        byte[] bytes=Base64.decode(value,0), result=new byte[4+bytes.length];
        result[3]=1;System.arraycopy(bytes,0,result,4,bytes.length);return result;
    }
    boolean render(JSONObject frame,Surface surface)throws Exception {
        if(!frame.has("avcPayload")||surface==null||!surface.isValid())return false;
        double sample=frame.optDouble("sampledAt",Double.NaN);
        if(sample<=lastSample)return displayed;
        JSONArray sets=frame.optJSONArray("avcParameterSets");
        if(awaitingSync&&(sets==null||sets.length()!=2))return false;
        if(sets!=null&&sets.length()==2){
            byte[] sps=nal(sets.getString(0)),pps=nal(sets.getString(1));
            byte[] both=ByteBuffer.allocate(sps.length+pps.length).put(sps).put(pps).array();
            boolean changed=surface!=configuredSurface||!Arrays.equals(both,config);
            DecoderTrial.Action decision=DecoderTrial.Action.KEEP;
            if(!changed&&frame.has("_arrivalUs")&&(alternative!=null||trial.testing()))
                decision=meter.compare(trial,alternative!=null&&!usingSoftware);
            if(changed||decision!=DecoderTrial.Action.KEEP){
                int[] size=AvcHeader.dimensions(sps);
                if(changed){trial.reset();alternative=null;}
                String next=decision==DecoderTrial.Action.TRY_SOFTWARE?alternative:null;
                close();
                if(decision!=DecoderTrial.Action.KEEP)meter.reset();
                decoder=VideoDecoder.open(size[0],size[1],sps,pps,surface,meter,next);
                usingSoftware=next!=null&&next.equalsIgnoreCase(decoder.getName());
                if(next!=null&&!usingSoftware)trial.abort();
                if(changed&&frame.has("_arrivalUs")&&Math.max(size[0],size[1])<=1280&&
                        DecoderTrial.qualcomm(decoder.getName().toLowerCase(java.util.Locale.ROOT)))
                    alternative=VideoDecoder.software(size[0],size[1]);
                videoWidth=size[0];videoHeight=size[1];
                renderEvents=new android.os.HandlerThread("spark-sharkode-frame-stats");
                renderEvents.start();
                decoder.setOnFrameRenderedListener((codec,pts,ns)->{
                    if(running&&codec==decoder&&pts>suppressThrough&&pts!=Long.MAX_VALUE)
                        meter.rendered(ns,pts);
                },new android.os.Handler(renderEvents.getLooper()));
                config=both;configuredSurface=surface;
            }
            awaitingSync=false;
            if(!running){
                running=true;
                outputThread=new Thread(this::drain,"spark-sharkode-video-output");
                outputThread.start();
            }
        }
        if(decoder==null||configuredSurface!=surface)return false;
        Object data=frame.get("avcPayload");
        ByteBuffer source=data instanceof ByteBuffer?((ByteBuffer)data).duplicate():
                ByteBuffer.wrap(data instanceof byte[]?(byte[])data:Base64.decode((String)data,0));
        int length=source.remaining();
        if(length<5||length>AvcHeader.MAX_FRAME)throw new JSONException("视频帧大小无效");
        if(outputError!=null)throw outputError;
        // Dropping a compressed reference frame corrupts its dependents. Skip stale
        // decoded output in drain() instead and bound waits for a stalled codec.
        long beforeNs=System.nanoTime();
        long before=android.os.SystemClock.elapsedRealtime();
        int input=decoder.dequeueInputBuffer(5000);
        for(int attempt=0;input<0&&attempt<7&&outputError==null;attempt++)input=decoder.dequeueInputBuffer(50000);
        meter.codecWait(android.os.SystemClock.elapsedRealtime()-before);
        if(input<0)throw new IllegalStateException("视频解码器繁忙");
        ByteBuffer target=decoder.getInputBuffer(input);
        if(target==null||target.remaining()<length)throw new JSONException("视频帧过大");
        // Codec input can be uncached DMA memory. Read NAL sizes only
        // from the source, then write Annex B sequentially without readback.
        source.order(java.nio.ByteOrder.BIG_ENDIAN);
        target.order(java.nio.ByteOrder.BIG_ENDIAN);
        while(source.hasRemaining()){
            if(source.remaining()<4)throw new JSONException("视频帧不完整");
            int n=source.getInt();
            if(n<1||n>source.remaining())throw new JSONException("无效视频帧");
            target.putInt(1);
            int end=source.position()+n,limit=source.limit();
            source.limit(end);
            target.put(source);
            source.limit(limit);
        }
        timestamp=Math.max(timestamp+1,frame.optLong("_arrivalUs",beforeNs/1000));
        if(frame.optBoolean("_late",false))lateThrough=timestamp;
        newestInput=timestamp;
        meter.queued(timestamp);
        decoder.queueInputBuffer(input,0,length,timestamp,0);
        if(!Double.isNaN(sample)){lastSample=sample;}
        return true;
    }
    // Surface output must not wait for the next incoming frame (especially on an idle desktop).
    private void drain(){
        android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_DISPLAY);
        MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
        long burstStart=0;
        try{
            while(running){
                int output=decoder.dequeueOutputBuffer(info,12000);
                if(output<0)continue;
                long pts=info.presentationTimeUs;
                // Only supersede an image when a newer output is actually ready.
                // Never wait for a future frame on a stationary desktop.
                long clock=System.nanoTime()/1000;
                // A long gap since the last presentation is exactly when
                // this probe matters. Never block waiting for a newer output.
                long staleBefore=clock-42000;
                for(int i=0;running&&i<8&&pts<newestInput&&(pts<staleBefore||pts<=lateThrough);i++){
                    int next=decoder.dequeueOutputBuffer(info,0);
                    if(next<0)break;
                    meter.skipped();
                    if(info.presentationTimeUs<=pts){
                        decoder.releaseOutputBuffer(next,false);
                    }else{
                        decoder.releaseOutputBuffer(output,false);
                        output=next;
                        pts=info.presentationTimeUs;
                    }
                }
                if(!running||pts<=suppressThrough){
                    if(running)meter.skipped();
                    decoder.releaseOutputBuffer(output,false);
                    continue;
                }
                // Give a brief burst a short catch-up window. Once it is
                // sustained, present available outputs until the queue clears.
                long behind=meter.behindUs(pts);
                if(behind<35000)burstStart=0;
                if(behind>95000){
                    if(burstStart==0)burstStart=clock;
                    if(clock-burstStart<65000){
                        meter.skipped();
                        decoder.releaseOutputBuffer(output,false);
                        continue;
                    }
                }
                decoder.releaseOutputBuffer(output,System.nanoTime());
                meter.submitted(pts);
                displayed=true;
            }
        }catch(RuntimeException e){outputError=e;}
    }
    private void stopOutput(){
        running=false;
        if(outputThread!=null){
            boolean interrupted=false;
            while(outputThread.isAlive())try{outputThread.join();}catch(InterruptedException e){interrupted=true;}
            if(interrupted)Thread.currentThread().interrupt();
            outputThread=null;
        }
    }
    void close(){
        stopOutput();
        if(decoder!=null){decoder.release();decoder=null;}
        configuredSurface=null;videoWidth=videoHeight=0;awaitingSync=false;
        if(renderEvents!=null){renderEvents.quit();renderEvents=null;}
        outputError=null;displayed=false;config=null;timestamp=0;suppressThrough=0;newestInput=0;lateThrough=0;lastSample=Double.NEGATIVE_INFINITY;
    }
}
