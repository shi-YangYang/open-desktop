package app.spark_sharkode.mobile;

import android.app.Activity;
import android.app.AlertDialog;
import android.widget.ArrayAdapter;
import android.widget.LinearLayout;
import android.widget.Spinner;
import android.widget.ScrollView;
import org.json.JSONException;
import org.json.JSONObject;

final class PictureSettings {
    private static final String[] QUALITY={"auto","smooth","hd","original"};
    private static final int[] FPS={0,10,15,24,30,60};
    private static final int[] EDGE={0,960,1280,1600,1920,2560,3840};
    private int q,f,r,c;
    boolean changed;

    String encode(){
        try{
            return new JSONObject().put("type","tune").put("quality",QUALITY[q]).put("fps",FPS[f])
                .put("edge",EDGE[r]).put("codec",c==0?"auto":"jpeg").toString();
        }catch(JSONException impossible){throw new IllegalStateException(impossible);}
    }
    private static Spinner choice(LinearLayout group,int value,String... titles){
        Spinner picker=new Spinner(group.getContext());
        ArrayAdapter<String> adapter=new ArrayAdapter<>(group.getContext(),android.R.layout.simple_spinner_dropdown_item,titles);
        picker.setAdapter(adapter);
        picker.setSelection(value);
        group.addView(picker,-1,-2);
        return picker;
    }
    void show(Activity view,Runnable apply){
        ScrollView scroll=new ScrollView(view);
        LinearLayout panel=new LinearLayout(view);
        panel.setOrientation(LinearLayout.VERTICAL);
        panel.setPadding(24,12,24,12);
        scroll.addView(panel);
        Spinner preset=choice(panel,q,"自动画质","流畅","高清","原画");
        Spinner rate=choice(panel,f,"自动帧率","10 FPS","15 FPS","24 FPS","30 FPS","60 FPS");
        Spinner edge=choice(panel,r,"自动分辨率","长边 960","长边 1280","长边 1600","长边 1920","长边 2560","长边 3840");
        Spinner codec=choice(panel,c,"自动编码","兼容 JPEG");
        new AlertDialog.Builder(view).setTitle("画质与帧率上限").setView(scroll).setNegativeButton("取消",null)
            .setPositiveButton("应用",(d,which)->{
                q=preset.getSelectedItemPosition();f=rate.getSelectedItemPosition();
                r=edge.getSelectedItemPosition();c=codec.getSelectedItemPosition();
                changed=true;apply.run();
            }).show();
    }
}
