package app.spark_sharkode.mobile;

import java.util.ArrayList;
import java.util.Arrays;

/** Bounded control-path telemetry; a missing echo is not a 0 ms round trip. */
final class SessionTrend {
    static final class Sample {
        final long time;
        final int rtt,fps,kbps;
        Sample(long time,int rtt,int fps,int kbps){
            this.time=time;this.rtt=rtt;this.fps=fps;this.kbps=kbps;
        }
    }
    private final ArrayList<Sample> rows=new ArrayList<>();

    void add(long time,int rtt,int fps,int kbps){
        if(rtt< -1||fps<0||kbps<0)return;
        rows.add(new Sample(time,rtt,fps,kbps));
        prune(time);
    }
    private void prune(long now){
        while(!rows.isEmpty()&&(rows.size()>64||now-rows.get(0).time>=60000))rows.remove(0);
    }
    Summary snapshot(long now){
        int n=rows.size();
        if(n==0||now-rows.get(n-1).time>=4000)return null;
        int start=0;
        while(start<n&&now-rows.get(start).time>=60000)start++;
        return new Summary(rows.subList(start,n).toArray(new Sample[0]),now);
    }

    static final class Summary {
        final Sample[] series;
        final Sample last;
        final int valid,p95,fps,kbps,recentCount,highDelay;
        final long ceiling;
        final String state;
        final boolean warning;
        Summary(Sample[] samples,long now){
            series=samples;
            int n=series.length;
            last=series[n-1];
            int[] times=new int[n];
            int count=0,recent=0,missing=0,high=0,totalHigh=0,low=Integer.MAX_VALUE,peak=0;
            long frames=0,rate=0;
            for(int i=0;i<n;i++){
                Sample s=series[i];
                frames+=s.fps;
                rate+=s.kbps;
                if(s.rtt>=0)times[count++]=s.rtt;
                if(s.rtt>=150)totalHigh++;
                if(i<n-5||now-s.time>=8000)continue;
                recent++;
                if(s.rtt<0){missing++;continue;}
                if(s.rtt>=150)high++;
                low=Math.min(low,s.rtt);peak=Math.max(peak,s.rtt);
            }
            // Never infer a network stall from a stationary desktop's FPS.
            if(recent>=4&&missing>=3)state="回报不足";
            else if(recent>=4&&high>=3)state="延迟偏高";
            else if(recent-missing>=4)state=peak-low>=100?"延迟波动":"延迟平稳";
            else state="采样中";
            warning=!"采样中".equals(state)&&!"延迟平稳".equals(state);
            Arrays.sort(times,0,count);
            valid=count;recentCount=recent;highDelay=totalHigh;
            p95=count==0?-1:times[(count*95+99)/100-1];
            ceiling=count==0?100:Math.max(100,(times[count-1]+49L)/50*50);
            fps=(int)((frames+n/2)/n);
            kbps=(int)((rate+n/2)/n);
        }
    }
}
