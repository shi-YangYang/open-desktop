package app.opendesktop.mobile;

import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.Matrix;
import android.graphics.RectF;
import android.view.Surface;
import android.view.SurfaceHolder;
import android.view.SurfaceView;
import android.widget.FrameLayout;
import android.widget.ImageView;

/** One crop for both the video layer and the static JPEG fallback. */
final class PictureStage extends FrameLayout implements SurfaceHolder.Callback {
    private final SurfaceView video;
    private final ImageView still;
    private final Matrix transform=new Matrix();
    private final Runnable refresh;
    private volatile Output output;
    private boolean revealing;
    private int sourceWidth=16,sourceHeight=9,controlsHeight;

    // SurfaceHolder can reuse the same Java Surface across independent lifetimes.
    static final class Output {
        final Surface surface;
        final long periodNs;
        Output(Surface surface,float hz){
            this.surface=surface;
            periodNs=Math.round(1_000_000_000d/hz);
        }
    }
    Output output(){return output;}

    PictureStage(Context context,Runnable refresh){
        super(context);
        this.refresh=refresh;
        setBackgroundColor(Color.BLACK);
        setContentDescription("远程画面，双指捏合缩放、滑动平移");
        video=new SurfaceView(context);
        video.setPivotX(0);video.setPivotY(0);
        video.getHolder().addCallback(this);
        still=new ImageView(context);
        still.setBackgroundColor(Color.BLACK);
        still.setScaleType(ImageView.ScaleType.MATRIX);
        addView(video);
        addView(still);
    }

    void frameSize(int width,int height){
        sourceWidth=width;
        sourceHeight=height;
        requestLayout();
    }

    void reserveControls(int height){
        if(controlsHeight==height)return;
        controlsHeight=height;
        requestLayout();
    }

    // Size the touch surface itself to the unzoomed frame. The rest belongs
    // to the controls; zoom and pan never change the layout of the page.
    @Override protected void onMeasure(int widthSpec,int heightSpec){
        int width=MeasureSpec.getSize(widthSpec),height=MeasureSpec.getSize(heightSpec);
        if(controlsHeight==0){
            super.onMeasure(MeasureSpec.makeMeasureSpec(width,MeasureSpec.EXACTLY),
                            MeasureSpec.makeMeasureSpec(height,MeasureSpec.EXACTLY));
            return;
        }
        int available=height-Math.min(controlsHeight,height*2/3);
        double scale=Math.min((double)width/sourceWidth,(double)available/sourceHeight);
        int w=(int)Math.round(sourceWidth*scale),h=(int)Math.round(sourceHeight*scale);
        super.onMeasure(MeasureSpec.makeMeasureSpec(w,MeasureSpec.EXACTLY),
                        MeasureSpec.makeMeasureSpec(h,MeasureSpec.EXACTLY));
    }

    void fit(RectF picture,int width,int height){
        video.setScaleX(picture.width()/getWidth());
        video.setScaleY(picture.height()/getHeight());
        video.setTranslationX(picture.left);
        video.setTranslationY(picture.top);
        transform.setScale(picture.width()/width,picture.height()/height);
        transform.postTranslate(picture.left,picture.top);
        still.setImageMatrix(transform);
    }
    private final Runnable reveal=this::showVideo;
    private void showVideo(){
        revealing=false;
        still.setImageBitmap(null);
        still.setVisibility(GONE);
    }
    void show(Bitmap image){
        if(image!=null){
            cover(image);
        }else if(!revealing&&still.getVisibility()==VISIBLE&&output!=null){
            // Cover the old source through the decoder's presentation window.
            revealing=true;
            postOnAnimationDelayed(reveal,2*output.periodNs/1_000_000);
        }
    }
    private void cover(Bitmap image){
        removeCallbacks(reveal);
        revealing=false;
        still.setImageBitmap(image);
        still.setVisibility(VISIBLE);
    }
    void clear(){cover(null);}

    @Override public void surfaceCreated(SurfaceHolder holder){
        output=new Output(holder.getSurface(),getDisplay().getRefreshRate());
        refresh.run();
    }
    @Override public void surfaceDestroyed(SurfaceHolder holder){output=null;}
    @Override public void surfaceChanged(SurfaceHolder holder,int format,int w,int h){}
}
