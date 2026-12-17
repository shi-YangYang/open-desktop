package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.net.Uri;
import android.provider.Settings;
import android.text.InputType;
import android.view.View;
import android.widget.*;
import java.io.File;
import java.io.IOException;
import java.util.Arrays;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONObject;
import session.Session;

/** Only a verified package with our own app id and Android signer can reach the installer. */
final class ClientUpdates {
    private final Main activity;
    private final SharedPreferences settings;
    private final ExecutorService tasks=Executors.newSingleThreadExecutor();
    private final Button entry;
    private final String version,suggested;
    private final boolean fixed=!Session.bundledRelay().isEmpty();
    private AlertDialog dialog;
    private EditText server;
    private CheckBox remember;
    private TextView status;
    private Button check,download;
    private JSONObject offer;
    private String checkedServer;
    private int attempt;
    private boolean working,ready;

    ClientUpdates(Main host,Button button,String suggested){
        this.suggested=suggested;
        activity=host;
        settings=host.getSharedPreferences("updates",Context.MODE_PRIVATE);
        entry=button;
        version=Session.clientVersion();
        badge();
        button.setOnClickListener(v->show());
        String saved=fixed&&settings.contains("server")?suggested:settings.getString("server","");
        if(!saved.isEmpty()){
            final int id=++attempt;
            tasks.execute(()->{
                try{
                    JSONObject report=new JSONObject(Session.checkUpdate(saved));
                    activity.runOnUiThread(()->{
                        if(id!=attempt || activity.isDestroyed())return;
                        checkedServer=saved;offer=report.optJSONObject("release");badge();
                    });
                }catch(Exception ignored){/* Background checks never interrupt pairing. */}
            });
        }
    }
    private void badge(){
        entry.setText(offer==null?"检查更新 · v"+version:"可更新至 v"+offer.optString("version"));
    }
    private boolean live(int id){
        return id==attempt && !activity.isDestroyed() && !activity.isFinishing() &&
            dialog!=null && dialog.isShowing();
    }
    private void show(){
        ++attempt;
        int pad=Math.round(activity.getResources().getDisplayMetrics().density*20);
        LinearLayout body=new LinearLayout(activity);
        body.setPadding(pad,pad/2,pad,0);
        body.setOrientation(LinearLayout.VERTICAL);
        server=new EditText(activity);
        server.setSingleLine();
        server.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_URI);
        server.setHint("https://中转服务器域名");
        server.setText(fixed?suggested:checkedServer==null?settings.getString("server",suggested):checkedServer);
        if(!fixed)body.addView(server);
        remember=new CheckBox(activity);
        remember.setText(fixed?"启动时检查更新":"记住地址，启动时检查更新");
        remember.setChecked(settings.contains("server"));
        remember.setOnCheckedChangeListener((b,on)->{if(!on)settings.edit().remove("server").apply();});
        body.addView(remember);
        check=new Button(activity);
        check.setText("检查更新");
        check.setOnClickListener(v->lookup());
        body.addView(check);
        status=new TextView(activity);
        status.setPadding(0,pad/2,0,pad/2);
        body.addView(status);
        download=new Button(activity);
        download.setOnClickListener(v->{
            if(!server.getText().toString().trim().equals(checkedServer)){lookup();return;}
            if(ready)install();else fetch();
        });
        body.addView(download);
        ScrollView scroll=new ScrollView(activity);scroll.addView(body);
        dialog=new AlertDialog.Builder(activity).setTitle("客户端更新 · v"+version)
                .setView(scroll).setNegativeButton("完成",null).create();
        dialog.setOnDismissListener(d->attempt++);
        dialog.show();
        if(offer!=null)describe();else download.setVisibility(View.GONE);
    }
    private void describe(){
        String text="已验证版本 v"+offer.optString("version")+" · "+
            String.format(java.util.Locale.ROOT,"%.1f MiB",offer.optLong("size")/1048576.0);
        if(!offer.optString("notes").isEmpty())text+="\n"+offer.optString("notes");
        status.setText(text);
        download.setText(ready?"打开系统安装器":"下载并安装");
        download.setVisibility(View.VISIBLE);
    }
    private void lock(boolean state){
        working=state;
        check.setEnabled(!state);server.setEnabled(!state);remember.setEnabled(!state);
        download.setEnabled(!state);
        dialog.setCancelable(!state);
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(!state);
    }
    private void failed(int id,Exception e){
        activity.runOnUiThread(()->{
            if(!live(id))return;
            lock(false);
            status.setText(e.getMessage()==null?"更新失败，请重试。":e.getMessage());
        });
    }
    private void lookup(){
        if(working)return;
        String address=server.getText().toString().trim();
        int id=++attempt;
        lock(true);ready=false;offer=null;badge();
        download.setVisibility(View.GONE);
        status.setText("正在检查…");
        tasks.execute(()->{
            try{
                JSONObject response=new JSONObject(Session.checkUpdate(address));
                activity.runOnUiThread(()->{
                    if(!live(id))return;
                    lock(false);checkedServer=address;
                    if(remember.isChecked())settings.edit().putString("server",address).apply();
                    offer=response.optJSONObject("release");badge();
                    if(offer==null)status.setText("当前已是最新版本。");else describe();
                });
            }catch(Exception e){failed(id,e);}
        });
    }
    private void validate(File file,String expected)throws Exception{
        PackageManager pm=activity.getPackageManager();
        int flags=PackageManager.GET_SIGNING_CERTIFICATES;
        PackageInfo here=pm.getPackageInfo(activity.getPackageName(),flags);
        PackageInfo next=pm.getPackageArchiveInfo(file.getAbsolutePath(),flags);
        if(next==null||!here.packageName.equals(next.packageName)||!expected.equals(next.versionName)||
           next.getLongVersionCode()<=here.getLongVersionCode()||next.signingInfo==null||here.signingInfo==null||
           !Arrays.equals(here.signingInfo.getApkContentsSigners(),next.signingInfo.getApkContentsSigners()))
            throw new IOException("安装包版本、应用标识或 Android 签名不匹配。");
    }
    private void fetch(){
        if(working||offer==null)return;
        int id=++attempt;
        String manifest=offer.toString(),next=offer.optString("version"),address=checkedServer;
        status.setText("正在下载并校验安装包…");lock(true);
        tasks.execute(()->{
            File temp=null;
            try{
                temp=new File(Session.downloadUpdate(address,manifest,activity.getCacheDir().getAbsolutePath()));
                validate(temp,next);
                if(!temp.renameTo(UpdatePackage.file(activity)))throw new IOException("无法保存安装包。");
                activity.runOnUiThread(()->{
                    if(!live(id))return;
                    ready=true;lock(false);describe();
                    if(activity.hasWindowFocus() || dialog.getWindow().getDecorView().hasWindowFocus())install();
                });
            }catch(Exception e){failed(id,e);}
            finally{if(temp!=null)temp.delete();}
        });
    }
    private void install(){
        try{
            if(!UpdatePackage.file(activity).isFile()){
                ready=false;describe();status.setText("安装包已清理，请重新下载。");return;
            }
            if(!activity.getPackageManager().canRequestPackageInstalls()){
                new AlertDialog.Builder(activity).setTitle("需要安装权限")
                    .setMessage("请在系统中允许此应用安装更新，返回后点击「打开系统安装器」。")
                    .setNegativeButton("取消",null)
                    .setPositiveButton("打开设置",(d,i)->{
                        try{activity.startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                              Uri.parse("package:"+activity.getPackageName())));}
                        catch(RuntimeException e){status.setText("请手动在系统设置中管理安装权限。");}
                    }).show();
                return;
            }
            Intent view=new Intent(Intent.ACTION_VIEW).setDataAndType(UpdatePackage.uri(activity),UpdatePackage.TYPE)
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            activity.startActivity(view);
        }catch(RuntimeException e){status.setText("无法打开系统安装器，请检查安装权限。");}
    }
    void close(){
        attempt++;
        if(dialog!=null)dialog.dismiss();
        tasks.shutdownNow();
    }
}
