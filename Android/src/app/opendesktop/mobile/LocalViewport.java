package app.opendesktop.mobile;

import android.graphics.RectF;
import android.view.MotionEvent;

/** Local-only crop. The normalized focus survives rotation and frame resizing. */
final class LocalViewport {
    final RectF picture=new RectF();
    private float scale=1,focusX=.5f,focusY=.5f;
    private float middleX,middleY,lastX,lastY,lastSpan;
    private int contacts;
    private boolean browsing,fill;

    float scale(){return scale;}
    boolean filling(){return fill;}
    void reset(boolean cover){
        fill=cover;
        scale=1;
        focusX=focusY=.5f;
    }
    void zoom(float value){
        fill=false;
        scale=Math.max(1,Math.min(4,value));
        if(scale==1)focusX=focusY=.5f;
    }

    void layout(int w,int h,int imageWidth,int imageHeight){
        middleX=w/2f;middleY=h/2f;
        float sx=(float)w/imageWidth,sy=(float)h/imageHeight;
        float fit=Math.min(sx,sy);
        if(fill)scale=Math.max(sx,sy)/fit;
        float width=imageWidth*fit*scale,height=imageHeight*fit*scale;
        float x=origin(w,width,focusX),y=origin(h,height,focusY);
        picture.set(x,y,x+width,y+height);
        focusX=(middleX-x)/width;
        focusY=(middleY-y)/height;
    }
    private static float origin(float view,float image,float focus){
        return image<=view?(view-image)/2:Math.max(view-image,Math.min(0,view/2-image*focus));
    }

    void cancel(){
        contacts=0;
        browsing=false;
    }

    // Once a second finger appears, the whole contact sequence belongs to
    // the viewport, including the last ACTION_UP. Never synthesize a click.
    boolean local(MotionEvent event,boolean paused){
        int type=event.getActionMasked(),n=event.getPointerCount();
        if(type==MotionEvent.ACTION_DOWN){contacts=0;browsing=paused;}
        if(n>1)browsing=true;
        if(!browsing)return false;
        if(type==MotionEvent.ACTION_UP||type==MotionEvent.ACTION_CANCEL){cancel();return true;}
        if(n>2||type==MotionEvent.ACTION_POINTER_UP){contacts=0;return true;}

        float x=event.getX(),y=event.getY(),span=0;
        if(n==2){
            float otherX=event.getX(1),otherY=event.getY(1);
            span=(float)Math.hypot(x-otherX,y-otherY);
            x=(x+otherX)/2;y=(y+otherY)/2;
        }
        if(type==MotionEvent.ACTION_MOVE&&n==contacts&&!picture.isEmpty()){
            float old=scale;
            if(n==2&&lastSpan>8&&span>8)zoom(old*span/lastSpan);
            if(scale>1){
                focusX=(lastX-picture.left+(middleX-x)*old/scale)/picture.width();
                focusY=(lastY-picture.top+(middleY-y)*old/scale)/picture.height();
            }
        }
        contacts=n;lastX=x;lastY=y;lastSpan=span;
        return true;
    }
}
