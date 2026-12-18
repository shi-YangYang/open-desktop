package app.spark_sharkode.mobile;

import android.content.res.ColorStateList;
import android.graphics.*;
import android.graphics.drawable.*;
import android.view.Gravity;
import android.view.View;
import android.widget.*;

final class ClientStyle {
    static final int INK=0xff16243b,MUTED=0xff5e6e89,BLUE=0xff335ef5,TINT=0xffedf2ff,
        CANVAS=0xfff5f8fd,LINE=0xffdfe6f3;
    final Main host;
    ClientStyle(Main host){this.host=host;}

    GradientDrawable rounded(int color,int radius,boolean outline){
        GradientDrawable shape=new GradientDrawable();
        shape.setColor(color);
        shape.setCornerRadius(host.dp(radius));
        if(outline)shape.setStroke(Math.max(1,host.dp(1)),LINE);
        return shape;
    }

    TextView title(String value,int size){
        TextView view=host.label(value,size);
        view.setTypeface(Typeface.DEFAULT_BOLD);
        view.setTextColor(INK);
        return view;
    }

    TextView detail(String value){
        TextView view=host.label(value,14);
        view.setTextColor(MUTED);
        view.setLineSpacing(host.dp(2),1);
        return view;
    }

    LinearLayout card(){
        LinearLayout view=host.column();
        int pad=host.dp(16);
        view.setPadding(pad,pad,pad,pad);
        view.setBackground(rounded(Color.WHITE,19,true));
        return view;
    }

    void append(LinearLayout parent,View item,int top){
        LinearLayout.LayoutParams params=new LinearLayout.LayoutParams(-1,-2);
        params.topMargin=host.dp(top);
        parent.addView(item,params);
    }

    void field(EditText input){
        input.setBackground(rounded(Color.WHITE,11,true));
        input.setPadding(host.dp(12),host.dp(10),host.dp(12),host.dp(10));
        input.setTextSize(15);
        input.setMinHeight(host.dp(48));
        input.setHintTextColor(0xff8491a7);
        input.setTextColor(INK);
    }

    void button(Button button,boolean primary){
        button.setTextColor(primary?Color.WHITE:BLUE);
        button.setTextSize(15);
        button.setTypeface(Typeface.DEFAULT_BOLD);
        button.setStateListAnimator(null);
        button.setBackground(new RippleDrawable(ColorStateList.valueOf(0x26002a99),
            rounded(primary?BLUE:TINT,12,false),null));
        button.setMinHeight(host.dp(46));
        button.setPadding(host.dp(8),host.dp(8),host.dp(8),host.dp(8));
    }

    // Keep a 48dp touch target; the inset is visual spacing, not a smaller hit area.
    void sessionButton(Button button,boolean disconnect){
        int[][] states={{-android.R.attr.state_enabled},{android.R.attr.state_selected},{}};
        int[] foreground={MUTED,Color.WHITE,disconnect?0xffb6313e:INK};
        int[] background={TINT,BLUE,disconnect?0xffffeeee:Color.WHITE};
        int[] stroke={LINE,BLUE,disconnect?0xffffc9ce:LINE};
        GradientDrawable face=rounded(Color.WHITE,10,false);
        face.setColor(new ColorStateList(states,background));
        face.setStroke(Math.max(1,host.dp(1)),new ColorStateList(states,stroke));
        RippleDrawable ripple=new RippleDrawable(ColorStateList.valueOf(0x26002a99),face,null);
        button.setBackground(new InsetDrawable(ripple,host.dp(3),host.dp(5),host.dp(3),host.dp(5)));
        button.setStateListAnimator(null);
        button.setTextColor(new ColorStateList(states,foreground));
        button.setMinWidth(host.dp(48));button.setMinHeight(host.dp(48));
        button.setSingleLine(true);
        button.setTextSize(14);
        button.setLetterSpacing(0);
        button.setPadding(host.dp(12),host.dp(5),host.dp(12),host.dp(5));
    }

    View mark(){
        View icon=new View(host){
            final Paint paint=new Paint(Paint.ANTI_ALIAS_FLAG);
            final Path bolt=new Path();
            @Override protected void onDraw(Canvas c){
                c.scale(getWidth()/36f,getHeight()/36f);
                paint.setColor(Color.WHITE);
                bolt.reset();
                bolt.moveTo(21,6);bolt.lineTo(9,20);bolt.lineTo(17,20);
                bolt.lineTo(15,30);bolt.lineTo(27,15);bolt.lineTo(19,15);bolt.close();
                c.drawPath(bolt,paint);
            }
        };
        icon.setBackground(rounded(BLUE,11,false));
        icon.setContentDescription("spark-sharkode");
        return icon;
    }

    LinearLayout brand(){
        LinearLayout brand=new LinearLayout(host);
        brand.setGravity(Gravity.CENTER_VERTICAL);
        brand.addView(mark(),host.dp(36),host.dp(36));
        brand.addView(title("spark-sharkode",17));
        return brand;
    }
}
