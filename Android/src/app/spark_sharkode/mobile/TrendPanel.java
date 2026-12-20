package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.os.SystemClock;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import java.util.Locale;
import org.json.JSONObject;

final class TrendPanel {
    private static final int WARNING=0xff9c5100;
    private final Main host;
    String metrics="";
    boolean warning;
    private final android.os.Handler ui=new android.os.Handler(android.os.Looper.getMainLooper());
    private SessionTrend trend=new SessionTrend();
    private final Runnable expiry=this::render;
    private AlertDialog dialog;
    private TextView headline,counts,averages,usage;
    private long sessionStarted,previousBytes,receivedBytes=-1;
    private Chart chart;
    private long sampleStart;
    private int submissions;

    TrendPanel(Main host){
        this.host=host;
    }
    // A tab outlives its transports. Each new connection starts its byte counter at zero.
    void connected(){
        if(sessionStarted==0)sessionStarted=SystemClock.elapsedRealtime();
        previousBytes+=Math.max(0,receivedBytes);
        receivedBytes=-1;
    }
    // Count local video/JPEG submissions, not network ACKs or display refreshes.
    void submitted(){
        if(sampleStart==0)sampleStart=SystemClock.elapsedRealtime();
        submissions++;
    }
    void record(JSONObject sample,boolean drawing){
        receivedBytes=sample.optLong("receivedBytes",-1);
        if(!drawing)return;
        long now=SystemClock.elapsedRealtime();
        if(sampleStart==0||now-sampleStart<500)return;
        int fps=Math.round(submissions*1000f/(now-sampleStart));
        sampleStart=now;
        submissions=0;
        trend.add(now,sample.optInt("rtt",-1),fps,sample.optInt("kbps"));
        ui.removeCallbacks(expiry);
        ui.postDelayed(expiry,4001);
        render();
    }
    void reset(){
        sampleStart=0;submissions=0;
        trend=new SessionTrend();
        ui.removeCallbacks(expiry);
        metrics="";warning=false;
        host.changed();
        if(dialog!=null)dialog.dismiss();
    }
    private static String speed(int rate){
        return rate>=1000?String.format(Locale.ROOT,"%.2f Mbps",rate/1000.0):rate+" kbps";
    }
    private static String usageLabel(long sec,long bytes){
        if(sec<0||bytes<0)return "";
        String duration=String.format(Locale.ROOT,"%02d:%02d:%02d",sec/3600,sec/60%60,sec%60);
        double amount=bytes;
        String unit="B";
        for(String next:new String[]{"KB","MB","GB","TB"}){
            if(amount<1000)break;
            amount/=1000;unit=next;
        }
        String value=bytes<1000?Long.toString(bytes):String.format(Locale.ROOT,"%.2f",amount);
        return "本次会话 "+duration+" · 已接收 "+value+" "+unit;
    }
    private void render(){
        SessionTrend.Summary s=trend.snapshot(SystemClock.elapsedRealtime());
        String label="暂无新采样";
        if(s!=null){
            SessionTrend.Sample last=s.last;
            label=(s.warning?"⚠ ":"")+(last.rtt<0?"—":last.rtt+" ms")+" · "+last.fps+" FPS · ↓ "+speed(last.kbps);
        }
        metrics=label;
        warning=s!=null&&s.warning;
        host.changed();
        if(dialog==null||!dialog.isShowing())return;
        headline.setText(s==null?"等待网络数据":s.state+" · "+(s.last.rtt<0?"—":s.last.rtt+" ms"));
        headline.setTextColor(s!=null&&s.warning?WARNING:ClientStyle.INK);
        chart.data=s;chart.invalidate();
        String total=s==null||receivedBytes<0?"":usageLabel(
            (SystemClock.elapsedRealtime()-sessionStarted)/1000,previousBytes+receivedBytes);
        usage.setVisibility(total.isEmpty()?View.GONE:View.VISIBLE);
        usage.setText(total);
        counts.setText(s==null?"":"近 60 秒操作往返 · 0–"+s.ceiling+" ms");
        averages.setText(s==null?"":"操作延迟 P95     "+(s.p95<0?"—":s.p95+" ms")+
            "\n平均画面帧率     "+s.fps+" FPS\n平均接收速率     "+speed(s.kbps));
    }
    void show(){
        if(dialog!=null)return;
        ClientStyle style=new ClientStyle(host);
        ScrollView scroll=new ScrollView(host);
        LinearLayout content=host.column();
        int pad=host.dp(18);
        content.setPadding(pad,host.dp(10),pad,0);scroll.addView(content);
        headline=style.title("",15);
        content.addView(headline);
        chart=new Chart(host);
        chart.setBackground(style.rounded(ClientStyle.TINT,10,false));
        content.addView(chart,-1,host.dp(82));
        counts=style.detail("");content.addView(counts);
        averages=host.label("",15);averages.setLineSpacing(host.dp(4),1);
        style.append(content,averages,4);
        usage=style.title("",14);
        usage.setBackground(style.rounded(ClientStyle.TINT,8,false));
        int inset=host.dp(8);
        usage.setPadding(inset,inset,inset,inset);
        style.append(content,usage,6);
        dialog=new AlertDialog.Builder(host).setTitle("网络详情").setView(scroll)
            .setPositiveButton("关闭",null).setOnDismissListener(d->{
                dialog=null;chart=null;headline=counts=averages=usage=null;
            }).show();
        render();
    }

    private static final class Chart extends View {
        final Paint pen=new Paint(Paint.ANTI_ALIAS_FLAG);
        SessionTrend.Summary data;
        Chart(Main host){
            super(host);
            pen.setColor(ClientStyle.BLUE);pen.setStrokeWidth(host.dp(2));
            pen.setStrokeCap(Paint.Cap.ROUND);
        }
        @Override protected void onDraw(Canvas canvas){
            if(data==null)return;
            float pad=pen.getStrokeWidth()*2,prevX=0,prevY=0;
            long previous=-1;
            for(SessionTrend.Sample value:data.series){
                if(value.rtt<0){previous=-1;continue;}
                float x=pad+(getWidth()-pad*2)*(1-(data.last.time-value.time)/60000f);
                float y=getHeight()-pad-(getHeight()-pad*2)*value.rtt/data.ceiling;
                if(previous>=0&&value.time-previous<=2500)canvas.drawLine(prevX,prevY,x,y,pen);
                else canvas.drawPoint(x,y,pen);
                previous=value.time;prevX=x;prevY=y;
            }
        }
    }
}
