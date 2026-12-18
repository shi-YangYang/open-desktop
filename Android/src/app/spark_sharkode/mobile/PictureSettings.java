package app.spark_sharkode.mobile;

import java.util.Arrays;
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
    private AlertDialog dialog;

    private enum Profile {
        AUTO("自动","auto",0,0), SAVE("省流","smooth",1280,30),
        BALANCED("平衡","auto",1920,60), READ("阅读","hd",2560,24);
        final String label,quality;
        final int edge,fps;
        Profile(String title,String quality,int edge,int fps){
            this.label=edge==0?title:title+"\n"+edge+" / "+fps;
            this.quality=quality;this.edge=edge;this.fps=fps;
        }
    }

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
    void dismiss(){
        if(dialog!=null){dialog.dismiss();dialog=null;}
    }
    void show(Main view,Runnable apply){
        if(dialog!=null)return;
        ClientStyle style=new ClientStyle(view);
        ScrollView scroll=new ScrollView(view);
        LinearLayout panel=view.column();
        panel.setPadding(view.dp(16),view.dp(6),view.dp(16),view.dp(6));
        scroll.addView(panel);
        panel.addView(style.detail("快捷选择 · 长边 / 帧率上限，保留编码"));
        LinearLayout grid=view.column();
        panel.addView(grid);
        Spinner preset=choice(panel,q,"自动画质","流畅","高清","原画");
        Spinner rate=choice(panel,f,"自动帧率","10 FPS","15 FPS","24 FPS","30 FPS","60 FPS");
        Spinner edge=choice(panel,r,"自动分辨率","长边 960","长边 1280","长边 1600","长边 1920","长边 2560","长边 3840");
        Spinner codec=choice(panel,c,"自动编码","兼容 JPEG");
        LinearLayout line=new LinearLayout(view);
        for(Profile item:Profile.values()){
            if(line.getChildCount()==2)line=new LinearLayout(view);
            if(line.getChildCount()==0)grid.addView(line);
            android.widget.Button option=view.button(item.label,v->{
                preset.setSelection(Arrays.asList(QUALITY).indexOf(item.quality));
                rate.setSelection(Arrays.binarySearch(FPS,item.fps));
                edge.setSelection(Arrays.binarySearch(EDGE,item.edge));
            });
            style.button(option,false);
            option.setTextSize(14);
            LinearLayout.LayoutParams params=new LinearLayout.LayoutParams(0,-1,1);
            params.setMargins(view.dp(3),view.dp(3),view.dp(3),view.dp(3));
            line.addView(option,params);
        }
        panel.addView(style.detail("点击应用后生效。阅读档可能增加流量。"));
        dialog=new AlertDialog.Builder(view).setTitle("画质与帧率上限").setView(scroll).setNegativeButton("取消",null)
            .setPositiveButton("应用",(d,which)->{
                if(d!=dialog)return;
                q=preset.getSelectedItemPosition();f=rate.getSelectedItemPosition();
                r=edge.getSelectedItemPosition();c=codec.getSelectedItemPosition();
                changed=true;apply.run();
            }).setOnDismissListener(d->{if(d==dialog)dialog=null;}).show();
    }
}
