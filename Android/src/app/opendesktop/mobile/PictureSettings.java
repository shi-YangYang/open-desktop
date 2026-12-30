package app.opendesktop.mobile;

import java.util.Arrays;
import android.app.AlertDialog;
import android.view.View;
import android.widget.ArrayAdapter;
import android.widget.Button;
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
            this.label=edge==0?title:title+"\n"+edge+" · "+fps+" FPS";
            this.quality=quality;this.edge=edge;this.fps=fps;
        }
    }

    // A fallback belongs to the current tab, not the user's other computers.
    boolean useCompatibleCodec(){
        if(c==1)return false;
        c=1;
        changed=true;
        return true;
    }
    String encode(){
        try{
            return new JSONObject().put("type","tune").put("quality",QUALITY[q]).put("fps",FPS[f])
                .put("edge",EDGE[r]).put("codec",c==0?"auto":"jpeg").toString();
        }catch(JSONException impossible){throw new IllegalStateException(impossible);}
    }
    private static Spinner choice(Main view,LinearLayout group,int value,String... titles){
        Spinner picker=new Spinner(view);
        ArrayAdapter<String> adapter=new ArrayAdapter<>(view,android.R.layout.simple_spinner_dropdown_item,titles);
        picker.setAdapter(adapter);
        picker.setSelection(value);
        picker.setMinimumHeight(view.dp(48));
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
        LinearLayout grid=view.column();
        panel.addView(grid);
        LinearLayout line=new LinearLayout(view);
        boolean standard=false;
        for(Profile item:Profile.values()){
            if(line.getChildCount()==2)line=new LinearLayout(view);
            if(line.getChildCount()==0)grid.addView(line);
            int quality=Arrays.asList(QUALITY).indexOf(item.quality);
            int rate=Arrays.binarySearch(FPS,item.fps);
            int edge=Arrays.binarySearch(EDGE,item.edge);
            boolean selected=q==quality&&f==rate&&r==edge;
            standard|=selected;
            Button option=view.button(item.label,v->{
                dialog.dismiss();
                use(quality,rate,edge,c,apply);
            });
            style.button(option,selected);
            option.setSelected(selected);
            option.setTextSize(14);option.setMinHeight(view.dp(68));
            LinearLayout.LayoutParams params=new LinearLayout.LayoutParams(0,-1,1);
            params.setMargins(view.dp(3),view.dp(3),view.dp(3),view.dp(3));
            line.addView(option,params);
        }
        LinearLayout custom=view.column();
        panel.addView(custom);
        Spinner preset=choice(view,custom,q,"自动画质","流畅","高清","原画");
        Spinner rate=choice(view,custom,f,"自动帧率","10 FPS","15 FPS","24 FPS","30 FPS","60 FPS");
        Spinner edge=choice(view,custom,r,"自动分辨率","长边 960","长边 1280","长边 1600","长边 1920","长边 2560","长边 3840");
        Spinner codec=choice(view,custom,c,"自动编码","兼容 JPEG");
        dialog=new AlertDialog.Builder(view).setTitle("画质").setView(scroll)
            .setNeutralButton("自定义",null).setNegativeButton("取消",null)
            .setPositiveButton("应用",(d,which)->{
                if(d!=dialog)return;
                use(preset.getSelectedItemPosition(),rate.getSelectedItemPosition(),
                    edge.getSelectedItemPosition(),codec.getSelectedItemPosition(),apply);
            }).setOnDismissListener(d->{if(d==dialog)dialog=null;}).show();
        Button toggle=dialog.getButton(AlertDialog.BUTTON_NEUTRAL);
        Button confirm=dialog.getButton(AlertDialog.BUTTON_POSITIVE);
        java.util.function.Consumer<Boolean> showAdvanced=advanced->{
            grid.setVisibility(advanced?View.GONE:View.VISIBLE);
            custom.setVisibility(advanced?View.VISIBLE:View.GONE);
            confirm.setVisibility(custom.getVisibility());
            toggle.setText(advanced?"预设":c==0?"自定义":"自定义 · JPEG");
            scroll.scrollTo(0,0);
        };
        showAdvanced.accept(!standard);
        toggle.setOnClickListener(v->showAdvanced.accept(custom.getVisibility()!=View.VISIBLE));
    }

    private void use(int quality,int rate,int edge,int codec,Runnable apply){
        if(q==quality&&f==rate&&r==edge&&c==codec)return;
        q=quality;f=rate;r=edge;c=codec;
        changed=true;
        apply.run();
    }
}
