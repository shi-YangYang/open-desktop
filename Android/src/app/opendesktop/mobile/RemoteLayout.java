package app.opendesktop.mobile;

import android.graphics.Color;
import android.os.Build;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import androidx.core.graphics.Insets;
import androidx.core.view.ViewCompat;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;

/** Keep the native picture mounted through rotation. In landscape the collapsed
 * React surface is only the settings target, so no gestures go through JS. */
final class RemoteLayout extends ViewGroup {
    private final View controls;
    private final Window window;
    private final int button, margin;
    private RemoteTab tab;
    private boolean fullscreen;
    private Insets bars=Insets.NONE, safe=Insets.NONE;
    private int x,y;

    RemoteLayout(Main host,View controls){
        super(host);
        this.controls=controls;
        window=host.getWindow();
        button=host.dp(48);
        margin=host.dp(12);
        setBackgroundColor(ClientStyle.CANVAS);
        controls.setBackgroundColor(Color.TRANSPARENT);
        setMotionEventSplittingEnabled(false);
        addView(controls);
        // Apply cutouts to controls, not to the content window. Changing the
        // cutout mode during rotation can leave the last portrait inset in place.
        WindowManager.LayoutParams attrs=window.getAttributes();
        attrs.layoutInDisplayCutoutMode=Build.VERSION.SDK_INT>=30?
            WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS:
            WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES;
        window.setAttributes(attrs);
        WindowCompat.setDecorFitsSystemWindows(window,false);
        ViewCompat.setOnApplyWindowInsetsListener(this,(view,insets)->{
            int cutout=WindowInsetsCompat.Type.displayCutout();
            int keyboard=WindowInsetsCompat.Type.ime();
            bars=insets.getInsets(cutout|keyboard|WindowInsetsCompat.Type.systemBars());
            safe=insets.getInsets(cutout|keyboard);
            requestLayout();
            return insets;
        });
    }

    void select(RemoteTab next){
        tab=next;
        boolean wide=next!=null&&next.landscape;
        if(wide!=fullscreen){
            fullscreen=wide;
            WindowInsetsControllerCompat controller=WindowCompat.getInsetsController(window,this);
            if(wide){
                controller.setSystemBarsBehavior(WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
                controller.hide(WindowInsetsCompat.Type.systemBars());
            }else{
                controller.setSystemBarsBehavior(WindowInsetsControllerCompat.BEHAVIOR_DEFAULT);
                controller.show(WindowInsetsCompat.Type.systemBars());
            }
            ViewCompat.requestApplyInsets(this);
        }
        requestLayout();
    }

    private static int exact(int size){
        return MeasureSpec.makeMeasureSpec(Math.max(0,size),MeasureSpec.EXACTLY);
    }

    @Override protected void onMeasure(int widthSpec,int heightSpec){
        int w=MeasureSpec.getSize(widthSpec),h=MeasureSpec.getSize(heightSpec);
        setMeasuredDimension(w,h);
        Insets insets=fullscreen?safe:bars;
        x=insets.left;
        y=insets.top;
        if(tab!=null&&tab.remote.getVisibility()==VISIBLE){
            if(fullscreen){
                tab.remote.measure(exact(w),exact(h));
            }else{
                tab.remote.measure(exact(w-bars.left-bars.right),
                    MeasureSpec.makeMeasureSpec(Math.max(0,h-bars.top-bars.bottom),MeasureSpec.AT_MOST));
                y+=tab.remote.getMeasuredHeight();
            }
        }
        if(fullscreen&&!tab.toolsOpen){
            x=w-safe.right-margin-button;
            y+=margin;
            controls.measure(exact(button),exact(button));
        }else{
            controls.measure(exact(w-x-insets.right),exact(h-y-insets.bottom));
        }
    }

    @Override protected void onLayout(boolean changed,int left,int top,int right,int bottom){
        if(tab!=null&&tab.remote.getVisibility()==VISIBLE){
            int l=fullscreen?0:bars.left, t=fullscreen?0:bars.top;
            tab.remote.layout(l,t,l+tab.remote.getMeasuredWidth(),t+tab.remote.getMeasuredHeight());
        }
        controls.layout(x,y,x+controls.getMeasuredWidth(),y+controls.getMeasuredHeight());
    }
}
