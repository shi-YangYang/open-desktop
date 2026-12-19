package app.spark_sharkode.mobile;

import android.app.*;
import android.content.Context;
import android.content.Intent;
import android.os.IBinder;
import android.os.ResultReceiver;
import android.os.SystemClock;

/** Short, user-visible grace period for an existing connection. This service
 * never creates a session, acquires a wake lock or restarts after process death. */
public final class PausedSession extends Service {
    private static final String CHANNEL="session-pause",END="disconnect";
    private static final int NOTICE=41;
    private long deadline;
    private ResultReceiver callback;

    static void start(Context context,long deadline,ResultReceiver callback){
        Intent intent=new Intent(context,PausedSession.class)
            .putExtra("until",deadline).putExtra("result",callback);
        try{context.startForegroundService(intent);}
        catch(IllegalStateException|SecurityException denied){
            // Some systems disallow service startup during the transition.
            // The activity still enforces the same deadline if it survives.
        }
    }

    private Notification notice(long left){
        NotificationChannel channel=new NotificationChannel(CHANNEL,"连接暂停",NotificationManager.IMPORTANCE_LOW);
        getSystemService(NotificationManager.class).createNotificationChannel(channel);
        Intent resume=new Intent(this,Main.class)
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP|Intent.FLAG_ACTIVITY_SINGLE_TOP);
        Intent end=new Intent(this,PausedSession.class).setAction(END).putExtra("until",deadline);
        int flags=PendingIntent.FLAG_IMMUTABLE|PendingIntent.FLAG_UPDATE_CURRENT;
        Notification.Builder builder=new Notification.Builder(this,CHANNEL)
            .setSmallIcon(android.R.drawable.ic_media_pause)
            .setContentTitle("远程画面和输入已暂停")
            .setContentText("点按返回，倒计时结束后自动断开")
            .setWhen(System.currentTimeMillis()+left).setUsesChronometer(true).setChronometerCountDown(true)
            .setOngoing(true).setOnlyAlertOnce(true).setVisibility(Notification.VISIBILITY_PRIVATE)
            .setContentIntent(PendingIntent.getActivity(this,0,resume,flags))
            .addAction(new Notification.Action.Builder(android.R.drawable.ic_menu_close_clear_cancel,"结束全部远控",
                PendingIntent.getService(this,(int)deadline,end,flags)).build());
        if(android.os.Build.VERSION.SDK_INT>=31)
            builder.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE);
        return builder.build();
    }

    @Override public int onStartCommand(Intent intent,int flags,int startId){
        if(intent==null){stopSelf(startId);return START_NOT_STICKY;}
        long until=intent.getLongExtra("until",0);
        if(END.equals(intent.getAction())){
            if(callback==null||until==deadline)end();
            return START_NOT_STICKY;
        }
        callback=intent.getParcelableExtra("result");
        deadline=until;
        long left=until-SystemClock.elapsedRealtime();
        if(left<=0||callback==null){end();return START_NOT_STICKY;}
        try{startForeground(NOTICE,notice(left));}
        catch(IllegalStateException|SecurityException denied){stopSelf(startId);}
        return START_NOT_STICKY;
    }

    private void end(){
        if(callback!=null)callback.send(0,null);
        callback=null;
        stopSelf();
    }
    @Override public void onTaskRemoved(Intent root){end();}
    @Override public void onTimeout(int startId){end();}
    @Override public void onTimeout(int startId,int type){end();}
    @Override public IBinder onBind(Intent intent){return null;}
}
