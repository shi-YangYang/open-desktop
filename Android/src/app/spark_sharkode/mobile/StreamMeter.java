package app.spark_sharkode.mobile;

import android.os.SystemClock;
import java.util.Locale;

/** Rolling on-device counts only. No screenshots, identifiers or network requests. */
final class StreamMeter {
    private final long[] second=new long[6];
    private final int[] in=new int[6],out=new int[6],wait=new int[6];
    private final int[] decoded=new int[6],skipped=new int[6];
    private final int[] rendered=new int[6],latency=new int[6],gap=new int[6];
    private final long[] assembly=new long[6],reader=new long[6],samples=new long[6];
    private final long[] beforeCodec=new long[6],insideCodec=new long[6],surface=new long[6],matched=new long[6];
    // Bounded PTS lookup. Late vendor callbacks are excluded from the breakdown
    // if their entry has already been reused.
    private final long[] stamps=new long[128],inputs=new long[128],outputs=new long[128];
    private int cursor;
    volatile int requestedHz=60;
    private String decoder="";
    synchronized void decoder(String name,boolean requested){
        decoder=name+(requested?"":"（兼容模式）");
    }
    // Sample complete seconds only; never switch on codec setup or a single hitch.
    synchronized DecoderTrial.Action compare(DecoderTrial trial,boolean eligible){
        long now=SystemClock.elapsedRealtime()/1000;
        if(now-began<3)return DecoderTrial.Action.KEEP;
        int input=0,shown=0;
        long count=0,q=0,c=0,d=0;
        for(long t=now-2;t<now;t++){
            int i=(int)(t%6);
            if(second[i]!=t)continue;
            input+=in[i];shown+=rendered[i];count+=matched[i];
            q+=beforeCodec[i];c+=insideCodec[i];d+=surface[i];
            if(eligible&&(in[i]<16||matched[i]<6||insideCodec[i]<75000L*matched[i]))eligible=false;
        }
        long unit=Math.max(1,count)*1000;
        return trial.observe(now,eligible,input,shown,(int)count,(int)(q/unit),(int)(c/unit),(int)(d/unit));
    }
    // Require sustained pressure, excluding startup and isolated stalls.
    synchronized boolean overloaded(){
        long now=SystemClock.elapsedRealtime()/1000;
        if(now-began<3)return false;
        for(long t=now-2;t<now;t++){
            int i=(int)(t%6);
            if(second[i]!=t||in[i]<20)return false;
            // Missing or batched vendor render callbacks must not hide a sustained
            // input/output deficit. Discarded frames never contribute to matched[].
            boolean behind=out[i]*4<in[i]*3 || out[i]*10<in[i]*9 && worstLag[i]>=65000;
            boolean slow=matched[i]>=6 && beforeCodec[i]+insideCodec[i]>=65000L*matched[i];
            if(!behind&&!slow)return false;
        }
        return true;
    }
    // Restore one quality step after eight complete, moving, low-latency seconds.
    // A static desktop is not evidence of available decoding capacity.
    private int healthySeconds;
    private long examined=-1;
    synchronized boolean recovered(){
        long last=SystemClock.elapsedRealtime()/1000-1;
        if(last==examined)return false;
        if(last!=examined+1)healthySeconds=0;
        examined=last;
        int i=(int)(last%6);
        if(last<began+1||second[i]!=last||in[i]<20||matched[i]<12||rendered[i]*10<in[i]*9||
                (beforeCodec[i]+insideCodec[i])>32000L*matched[i]||wait[i]>35)healthySeconds=0;
        else healthySeconds++;
        return healthySeconds>=8;
    }
    private long began,previousNs;
    // Monotonic phone time, shared with the codec PTS. No clock sync with the host.
    private volatile long latestArrival,latestKey;
    boolean superseded(long arrival){return arrival<latestKey;}
    long behindUs(long pts){return Math.max(0,latestArrival-pts);}
    private final long[] worstLag=new long[6];
    synchronized void reset(){
        latestKey=latestArrival=0;healthySeconds=0;examined=-1;previousNs=0;began=SystemClock.elapsedRealtime()/1000;
        java.util.Arrays.fill(second,-1);java.util.Arrays.fill(stamps,0);
    }
    private int slot(){
        long now=SystemClock.elapsedRealtime()/1000;
        int i=(int)(now%6);
        if(second[i]!=now){second[i]=now;worstLag[i]=0;decoded[i]=skipped[i]=in[i]=out[i]=wait[i]=rendered[i]=latency[i]=gap[i]=0;
            assembly[i]=reader[i]=samples[i]=beforeCodec[i]=insideCodec[i]=surface[i]=matched[i]=0;}
        return i;
    }
    synchronized void received(long arrival,boolean key){
        latestArrival=arrival;
        if(key)latestKey=arrival;
        in[slot()]++;
    }
    synchronized void network(long buildUs,long readUs){
        int i=slot();assembly[i]+=buildUs;reader[i]+=readUs;samples[i]++;
    }
    synchronized void queued(long pts){
        int k=cursor++&127;
        stamps[k]=pts;inputs[k]=System.nanoTime()/1000;outputs[k]=0;
    }
    private int find(long pts){
        for(int j=1;j<=128;j++){
            int k=(cursor-j)&127;
            if(stamps[k]==pts)return k;
        }
        return -1;
    }
    synchronized void skipped(){int i=slot();decoded[i]++;skipped[i]++;}
    interface Presentation {void accept(long pts,boolean rendered);}
    volatile Presentation presentation;
    synchronized void submitted(long pts){
        int i=slot();decoded[i]++;out[i]++;worstLag[i]=Math.max(worstLag[i],behindUs(pts));
        int k=find(pts);
        if(k>=0){
            outputs[k]=System.nanoTime()/1000;
            Presentation callback=presentation;if(callback!=null)callback.accept(pts,false);
        }
    }
    synchronized void rendered(long ns,long pts){
        long ms=(ns/1000-pts)/1000;
        if(ms<0||ms>10000||ns<=previousNs)return;
        int i=slot();
        int k=find(pts);
        if(k>=0&&inputs[k]>=pts&&outputs[k]>=inputs[k]&&ns/1000>=outputs[k]){
            Presentation callback=presentation;if(callback!=null)callback.accept(pts,true);
            beforeCodec[i]+=inputs[k]-pts;insideCodec[i]+=outputs[k]-inputs[k];
            surface[i]+=ns/1000-outputs[k];matched[i]++;
        }
        rendered[i]++;latency[i]+=(int)ms;
        if(previousNs!=0)gap[i]=Math.max(gap[i],(int)((ns-previousNs)/1000000));
        previousNs=ns;
    }
    synchronized void codecWait(long ms){int i=slot();wait[i]=Math.max(wait[i],(int)ms);}
    synchronized String summary(){
        long now=SystemClock.elapsedRealtime()/1000;
        int seconds=(int)Math.min(now-began-1,5);
        if(seconds<1)return "";
        int frames=0,decodedCount=0,discarded=0,updates=0,max=0,shown=0,total=0,longest=0;
        long worst=0,a=0,r=0,n=0,b=0,c=0,d=0,m=0;
        for(int i=0;i<6;i++)if(second[i]>=now-seconds&&second[i]<now){
            decodedCount+=decoded[i];discarded+=skipped[i];worst=Math.max(worst,worstLag[i]);a+=assembly[i];r+=reader[i];n+=samples[i];
            b+=beforeCodec[i];c+=insideCodec[i];d+=surface[i];m+=matched[i];
            shown+=rendered[i];total+=latency[i];longest=Math.max(longest,gap[i]);frames+=in[i];updates+=out[i];max=Math.max(max,wait[i]);
        }
        return String.format(Locale.ROOT,"\n近 %d 秒  ·  接收 %.1f  /  送显 %.1f 帧/秒\n解码缓冲最长等待  %d ms",seconds,frames/(double)seconds,updates/(double)seconds,max)
            +String.format(Locale.ROOT,"\n解码输出 %.1f · 主动跳过 %.1f 帧/秒",decodedCount/(double)seconds,discarded/(double)seconds)
            +(shown==0?"":String.format(Locale.ROOT,"\n渲染回报 %.1f 帧/秒 · 收帧至渲染平均 %d ms\n最长画面间隔（含静止） %d ms",shown/(double)seconds,total/shown,longest))
            +(m==0?"":String.format(Locale.ROOT,"\n平均排队 %d · 解码 %d · 显示 %d ms",b/m/1000,c/m/1000,d/m/1000))
            +(n==0?"":String.format(Locale.ROOT,"\n组帧 %d · 接收队列 %d ms（抽样）",a/n/1000,r/n/1000))
            +(frames==0?"":"\n送显时落后最新收帧最多 "+worst/1000+" ms")
            +(decoder.isEmpty()?"":"\n解码器  "+decoder);
    }
}
