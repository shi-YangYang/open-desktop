package app.opendesktop.mobile;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.provider.Settings;
import android.os.Handler;
import android.os.Looper;
import android.view.View;
import android.widget.*;
import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.math.BigInteger;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONObject;
import session.Session;
import session.DownloadTask;

/** Only a verified package with our own app id and Android signer can reach the installer. */
final class ClientUpdates {
    static final int INSTALL_PERMISSION=13;
    private final Main activity;
    private final SharedPreferences settings;
    private final ExecutorService tasks=Executors.newSingleThreadExecutor();
    private boolean automatic;
    private final boolean bundled=!Session.bundledRelay().isEmpty();
    private final ClientAccess access;
    private final String version,server;
    private final Handler ui=new Handler(Looper.getMainLooper());
    private AlertDialog dialog;
    private TextView status;
    private Button check,download,stop;
    private ProgressBar progress;
    private JSONObject offer;
    private String message="";
    private boolean checking,ready,closed,stopping,awaitingPermission;
    private DownloadTask transfer;

    ClientUpdates(Main host,ClientAccess access){
        this.access=access;
        server=access.server();
        activity=host;
        settings=host.getSharedPreferences("updates",Context.MODE_PRIVATE);
        version=Session.clientVersion();
        String saved=settings.getString("server","");
        automatic=bundled?settings.getBoolean("bundledAuto",true):!saved.isEmpty()&&saved.equals(server);
        if(automatic)lookup();
    }
    void automatic(boolean on) {
        automatic=on;
        if(bundled)settings.edit().putBoolean("bundledAuto",on).apply();
        else if(on)settings.edit().putString("server",server).apply();
        else settings.edit().remove("server").apply();
        activity.changed();
    }
    JSONObject snapshot() throws org.json.JSONException {
        return new JSONObject().put("auto",automatic).put("checking",checking).put("available",offer!=null)
            .put("message",offer==null?message:(ready?"已下载 v":"可更新至 v")+offer.optString("version"));
    }
    void checkOrShow() {
        if(offer==null)lookup();
        else show();
    }
    private boolean live(){
        return !closed&&access.ready()&&!activity.isDestroyed()&&!activity.isFinishing();
    }
    private void show(){
        if(!live()||dialog!=null&&dialog.isShowing())return;
        int pad=Math.round(activity.getResources().getDisplayMetrics().density*20);
        LinearLayout body=new LinearLayout(activity);
        body.setPadding(pad,pad/2,pad,0);
        body.setOrientation(LinearLayout.VERTICAL);
        check=new Button(activity);
        check.setText("检查更新");
        check.setOnClickListener(v->lookup());
        body.addView(check);
        status=new TextView(activity);
        status.setPadding(0,pad/2,0,pad/2);
        body.addView(status);
        progress=new ProgressBar(activity,null,android.R.attr.progressBarStyleHorizontal);
        progress.setMax(100);
        body.addView(progress);
        stop=new Button(activity);
        stop.setText("停止下载");
        stop.setOnClickListener(v->{
            if(transfer==null||stopping)return;
            stopping=true;
            transfer.cancel();
            stop.setEnabled(false);
            status.setText("正在停止下载…");
        });
        body.addView(stop);
        download=new Button(activity);
        download.setOnClickListener(v->{if(ready)install();else fetch();});
        body.addView(download);
        ScrollView scroll=new ScrollView(activity);scroll.addView(body);
        dialog=new AlertDialog.Builder(activity).setTitle("客户端更新 · v"+version)
                .setView(scroll).setNegativeButton("完成",null).create();
        dialog.show();
        render();
    }
    private void render(){
        if(dialog==null||!dialog.isShowing())return;
        boolean running=transfer!=null;
        progress.setVisibility(running?View.VISIBLE:View.GONE);
        stop.setVisibility(running?View.VISIBLE:View.GONE);
        stop.setEnabled(running&&!stopping);
        check.setEnabled(!checking&&!running);
        download.setVisibility(!running&&offer!=null?View.VISIBLE:View.GONE);
        download.setText(ready?"打开系统安装器":"下载并安装");
        dialog.setCancelable(!running);
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(!running);
        if(running){showProgress();return;}
        if(offer!=null&&message.isEmpty()){
            String detail="已验证版本 v"+offer.optString("version")+" · "+
                String.format(java.util.Locale.ROOT,"%.1f MiB",offer.optLong("size")/1048576.0);
            if(!offer.optString("notes").isEmpty())detail+="\n"+offer.optString("notes");
            status.setText(detail);
        }else status.setText(message);
    }
    private void showProgress(){
        if(transfer==null||stopping||!live()||!dialog.isShowing())return;
        long received=transfer.received(),total=Math.max(1,offer.optLong("size"));
        int percent=(int)Math.min(100,100*received/total);
        progress.setProgress(percent);
        status.setText(percent==100?"正在校验安装包…":String.format(java.util.Locale.ROOT,
            "正在下载 %d%% · %.1f / %.1f MiB",percent,received/1048576.0,total/1048576.0));
        ui.postDelayed(progressTick,300);
    }
    private final Runnable progressTick=this::showProgress;

    private void lookup(){lookup(null);}
    private void lookup(String withdrawn){
        if(!live()||checking||transfer!=null)return;
        checking=true;
        ready=false;
        offer=null;
        message="正在检查…";
        activity.changed();render();
        tasks.execute(()->{
            try{
                JSONObject release=new JSONObject(access.account.checkUpdate()).optJSONObject("release");
                boolean available=release!=null&&!release.optString("signature").equals(withdrawn);
                boolean cached=available&&matchesCache(release);
                ui.post(()->{
                    if(!live())return;
                    checking=false;
                    offer=available?release:null;
                    ready=cached;
                    message=offer!=null?"":withdrawn==null?"已是最新版本":"该版本暂不可用，请稍后再检查。";
                    activity.changed();render();
                });
            }catch(Exception e){ui.post(()->failed(e));}
        });
    }

    // The system installer can outlive our process. Reuse only the exact APK
    // from the current signed offer, not a saved flag or a matching version.
    private boolean matchesCache(JSONObject release){
        File apk=UpdatePackage.file(activity);
        if(!apk.isFile()||apk.length()!=release.optLong("size"))return false;
        try(FileInputStream file=new FileInputStream(apk)){
            MessageDigest digest=MessageDigest.getInstance("SHA-256");
            byte[] buffer=new byte[64*1024];
            for(int n;(n=file.read(buffer))>0;){
                if(Thread.currentThread().isInterrupted())return false;
                digest.update(buffer,0,n);
            }
            String hash=String.format(java.util.Locale.ROOT,"%064x",new BigInteger(1,digest.digest()));
            if(!hash.equals(release.getString("sha256")))return false;
            validate(apk,release.getString("version"));
            return true;
        }catch(Exception stale){return false;}
    }
    private void failed(Exception e){
        if(!live())return;
        boolean lookupFailed=checking;
        boolean withdrawn=transfer!=null&&transfer.withdrawn()&&!stopping;
        checking=false;
        transfer=null;
        ui.removeCallbacks(progressTick);
        // A replacement always needs a fresh user action, even for the same version.
        if(withdrawn){lookup(offer.optString("signature"));return;}
        message=lookupFailed?"暂时无法检查":stopping?"已停止下载，可重新下载。":e.getMessage()==null?"更新失败，请重试。":e.getMessage();
        stopping=false;
        activity.changed();render();
    }
    private void validate(File file,String expected)throws Exception{
        PackageManager pm=activity.getPackageManager();
        int flags=PackageManager.GET_SIGNING_CERTIFICATES;
        PackageInfo here=pm.getPackageInfo(activity.getPackageName(),flags);
        PackageInfo next=pm.getPackageArchiveInfo(file.getAbsolutePath(),flags);
        if(next==null||!here.packageName.equals(next.packageName)||!expected.equals(next.versionName)||
           expected.equals(here.versionName)||next.signingInfo==null||here.signingInfo==null||
           !Arrays.equals(here.signingInfo.getApkContentsSigners(),next.signingInfo.getApkContentsSigners()))
            throw new IOException("安装包版本、应用标识或 Android 签名不匹配。");
    }
    private void fetch(){
        if(!live()||checking||transfer!=null||offer==null)return;
        DownloadTask task;
        try{task=access.account.newDownload();}
        catch(Exception e){failed(e);return;}
        String manifest=offer.toString(),next=offer.optString("version");
        transfer=task;
        stopping=false;
        message="";
        render();
        tasks.execute(()->{
            File temp=null;
            try{
                temp=new File(task.start(manifest,activity.getCacheDir().getAbsolutePath()));
                validate(temp,next);
                File verified=temp;
                if(ui.post(()->finish(verified)))temp=null;
            }catch(Exception e){ui.post(()->failed(e));}
            finally{if(temp!=null)temp.delete();}
        });
    }
    private void finish(File verified){
        try{
            if(!live())return;
            if(stopping||!verified.renameTo(UpdatePackage.file(activity))){
                failed(new IOException("无法保存安装包。"));
                return;
            }
            transfer=null;
            ui.removeCallbacks(progressTick);
            ready=true;
            activity.changed();render();
            if(dialog.isShowing()&&(activity.hasWindowFocus()||dialog.getWindow().getDecorView().hasWindowFocus()))install();
        }finally{verified.delete();}
    }
    void permissionReturned(){
        if(!awaitingPermission)return;
        awaitingPermission=false;
        if(!live()||!ready||!dialog.isShowing())return;
        if(!activity.getPackageManager().canRequestPackageInstalls()){
            status.setText("未允许安装。安装包已保留，可以稍后重试。");
            return;
        }
        install();
    }
    private void install(){
        if(!live()||!ready||awaitingPermission||!activity.canInstallUpdate())return;
        try{
            if(!UpdatePackage.file(activity).isFile()){
                ready=false;message="安装包已清理，请重新下载。";activity.changed();render();return;
            }
            if(!activity.getPackageManager().canRequestPackageInstalls()){
                activity.startActivityForResult(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                      Uri.parse("package:"+activity.getPackageName())),INSTALL_PERMISSION);
                awaitingPermission=true;
                return;
            }
            status.setText("请在系统安装器中确认更新。");
            Intent view=new Intent(Intent.ACTION_VIEW).setDataAndType(UpdatePackage.uri(activity),UpdatePackage.TYPE)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            activity.startActivity(view);
        }catch(RuntimeException e){status.setText("无法打开系统安装器，请检查安装权限。");}
    }
    void close(){
        closed=true;
        awaitingPermission=false;
        ui.removeCallbacks(progressTick);
        if(transfer!=null)transfer.cancel();
        if(dialog!=null)dialog.dismiss();
        tasks.shutdownNow();
    }
}
