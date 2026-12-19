package app.spark_sharkode.mobile;

import android.os.SystemClock;

/** Only used while comparing hardware and software AVC decoding. */
final class StreamMeter {
    private static final class Second {
        long time=-1,queueUs,codecUs,surfaceUs;
        int input,shown,matches;
    }

    private final long began=SystemClock.elapsedRealtime()/1000;
    private final Second[] seconds={new Second(),new Second(),new Second()};
    // Renderer callbacks may arrive in batches; ignore a late callback once its slot is reused.
    private final long[] stamps=new long[128],inputs=new long[128],outputs=new long[128];
    private int cursor;

    private Second current(){
        long now=SystemClock.elapsedRealtime()/1000;
        int i=(int)(now%seconds.length);
        if(seconds[i].time!=now){
            seconds[i]=new Second();
            seconds[i].time=now;
        }
        return seconds[i];
    }
    synchronized void queued(long pts){
        current().input++;
        int i=cursor++&127;
        stamps[i]=pts;
        inputs[i]=System.nanoTime()/1000;
        outputs[i]=0;
    }
    private int find(long pts){
        for(int j=1;j<=stamps.length;j++){
            int i=(cursor-j)&127;
            if(stamps[i]==pts)return i;
        }
        return -1;
    }
    synchronized void submitted(long pts){
        int i=find(pts);
        if(i>=0)outputs[i]=System.nanoTime()/1000;
    }
    synchronized void rendered(long ns,long pts){
        if(pts==Long.MAX_VALUE)return;
        Second s=current();
        s.shown++;
        int i=find(pts);
        if(i<0||outputs[i]<inputs[i]||ns/1000<outputs[i])return;
        s.queueUs+=inputs[i]-pts;
        s.codecUs+=outputs[i]-inputs[i];
        s.surfaceUs+=ns/1000-outputs[i];
        s.matches++;
    }

    // Compare two complete seconds, excluding decoder start-up.
    synchronized DecoderTrial.Action compare(DecoderTrial trial){
        long now=SystemClock.elapsedRealtime()/1000;
        if(now-began<3)return DecoderTrial.Action.KEEP;
        int input=0,shown=0,count=0;
        long queue=0,codec=0,surface=0;
        boolean eligible=true;
        for(long t=now-2;t<now;t++){
            Second s=seconds[(int)(t%seconds.length)];
            if(s.time!=t){eligible=false;continue;}
            input+=s.input;shown+=s.shown;count+=s.matches;
            queue+=s.queueUs;codec+=s.codecUs;surface+=s.surfaceUs;
            eligible&=s.input>=16&&s.matches>=6&&s.codecUs>=75000L*s.matches;
        }
        long unit=Math.max(1,count)*1000L;
        return trial.observe(now,eligible,input,shown,count,(int)(queue/unit),(int)(codec/unit),(int)(surface/unit));
    }
}
