package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.text.TextUtils;
import android.view.*;
import android.widget.*;
import java.util.ArrayList;
import java.util.Locale;
import java.util.function.Consumer;

/** Refresh sources in place without losing a search or selecting a different window. */
final class PicturePicker extends BaseAdapter {
    private final ArrayList<PictureSource> matches=new ArrayList<>();
    private final Main host;
    private final PictureSource current;

    final AlertDialog dialog;
    private final EditText query;
    private final Spinner kind;
    private final ListView list;
    private final TextView empty;
    private PictureSource[] sources;

    @Override public int getCount(){return matches.size();}
    @Override public PictureSource getItem(int i){return matches.get(i);}
    @Override public long getItemId(int i){return i;}
    @Override public View getView(int i,View old,ViewGroup parent){
        TextView row=old==null?host.label("",15):(TextView)old;
        row.setMinHeight(host.dp(48));row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMaxLines(2);
        row.setEllipsize(TextUtils.TruncateAt.END);
        PictureSource item=getItem(i);
        boolean active=current.same(item);
        String label=item.label();
        row.setTag(item);
        row.setText((active?"当前 · ":"")+(item.display()?"显示器":"窗口")+" · "+(label.isEmpty()?"未命名窗口":label));
        row.setTextColor(active?ClientStyle.BLUE:ClientStyle.INK);
        return row;
    }

    PicturePicker(Main host,PictureSource[] sources,PictureSource current,
                  Consumer<PictureSource> choose,Runnable refresh){
        this.host=host;this.current=current;this.sources=sources;
        ClientStyle style=new ClientStyle(host);
        LinearLayout content=host.column(),tools=new LinearLayout(host);
        int pad=host.dp(14);
        content.setPadding(pad,pad,pad,0);
        content.setFocusableInTouchMode(true);
        query=host.input("搜索应用或窗口");
        style.field(query);
        query.setImeOptions(android.view.inputmethod.EditorInfo.IME_ACTION_DONE);
        query.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(128)});
        tools.addView(query,new LinearLayout.LayoutParams(0,-2,1));
        kind=new Spinner(host);
        kind.setContentDescription("画面类型");
        kind.setAdapter(new ArrayAdapter<>(host,android.R.layout.simple_spinner_dropdown_item,
            new String[]{"全部","显示器","窗口"}));
        tools.addView(kind,new LinearLayout.LayoutParams(-2,host.dp(48)));
        content.addView(tools);
        empty=style.detail("没有匹配的画面");
        content.addView(empty);
        list=new ListView(host);list.setAdapter(this);
        content.addView(list,new LinearLayout.LayoutParams(-1,-2));
        ClientStyle.whenEdited(query,()->filter(true));
        kind.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener(){
            public void onItemSelected(AdapterView<?> parent,View view,int position,long id){filter(true);}
            public void onNothingSelected(AdapterView<?> parent){}
        });
        filter(true);
        dialog=new AlertDialog.Builder(host).setView(content)
            .setNeutralButton("刷新",null).setNegativeButton("取消",null).create();
        list.setOnItemClickListener((parent,row,i,id)->{
            if(!dialog.isShowing()||i<0||i>=getCount()||row.getTag()!=getItem(i))return;
            dialog.dismiss();
            choose.accept(getItem(i));
        });
        dialog.getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setOnClickListener(v->refresh.run());
        refresh.run();
    }

    void update(PictureSource[] items){
        sources=items;
        filter(false);
    }

    private void filter(boolean reset){
        String term=query.getText().toString().trim().toLowerCase(Locale.ROOT);
        int type=kind.getSelectedItemPosition();
        matches.clear();
        for(PictureSource item:sources){
            if(type==1&&!item.display()||type==2&&item.display())continue;
            if(term.isEmpty()||item.label().toLowerCase(Locale.ROOT).contains(term))matches.add(item);
        }
        empty.setVisibility(matches.isEmpty()?View.VISIBLE:View.GONE);
        notifyDataSetChanged();
        if(reset)list.setSelection(0);
    }
}
