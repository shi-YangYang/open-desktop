package app.spark_sharkode.mobile;

import android.app.AlertDialog;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.*;
import android.widget.*;
import java.util.ArrayList;
import java.util.Locale;
import java.util.function.Consumer;

/** Filter only the list already supplied by the host. No automatic selection. */
final class PicturePicker extends BaseAdapter {
    private final ArrayList<PictureSource> matches=new ArrayList<>();
    private final Main host;
    private final PictureSource current;

    private PicturePicker(Main host,PictureSource current){this.host=host;this.current=current;}
    @Override public int getCount(){return matches.size();}
    @Override public PictureSource getItem(int i){return matches.get(i);}
    @Override public long getItemId(int i){return i;}
    @Override public View getView(int i,View old,ViewGroup parent){
        TextView row=old==null?host.label("",15):(TextView)old;
        row.setMinHeight(host.dp(48));row.setGravity(Gravity.CENTER_VERTICAL);
        PictureSource item=getItem(i);
        boolean active=current.same(item);
        String label=item.label();
        row.setTag(item);
        row.setText((active?"当前 · ":"")+(item.display()?"显示器":"窗口")+" · "+(label.isEmpty()?"未命名窗口":label));
        row.setTextColor(active?ClientStyle.BLUE:ClientStyle.INK);
        return row;
    }

    static AlertDialog show(Main host,PictureSource[] sources,PictureSource current,
                            Consumer<PictureSource> choose,Runnable refresh){
        ClientStyle style=new ClientStyle(host);
        LinearLayout content=host.column(),tools=new LinearLayout(host);
        int pad=host.dp(14);
        content.setPadding(pad,pad,pad,0);
        content.setFocusableInTouchMode(true);
        EditText query=host.input("应用或窗口标题");
        style.field(query);
        query.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(128)});
        tools.addView(query,new LinearLayout.LayoutParams(0,-2,1));
        Spinner kind=new Spinner(host);
        kind.setContentDescription("画面类型");
        kind.setAdapter(new ArrayAdapter<>(host,android.R.layout.simple_spinner_dropdown_item,
            new String[]{"全部","显示器","窗口"}));
        tools.addView(kind,new LinearLayout.LayoutParams(-2,host.dp(48)));
        content.addView(tools);
        TextView summary=style.detail("");
        content.addView(summary);
        PicturePicker adapter=new PicturePicker(host,current);
        ListView list=new ListView(host);list.setAdapter(adapter);
        content.addView(list,new LinearLayout.LayoutParams(-1,-2));
        Runnable filter=()->{
            String term=query.getText().toString().trim().toLowerCase(Locale.ROOT);
            int type=kind.getSelectedItemPosition();
            adapter.matches.clear();
            for(PictureSource item:sources){
                if(type==1&&!item.display()||type==2&&item.display())continue;
                if(term.isEmpty()||item.label().toLowerCase(Locale.ROOT).contains(term))adapter.matches.add(item);
            }
            adapter.notifyDataSetChanged();
            list.setSelection(0);
            summary.setText(adapter.matches.isEmpty()?"没有匹配的画面":"查找画面 · 找到 "+adapter.getCount()+" 项，点击切换");
        };
        query.addTextChangedListener(new TextWatcher(){
            public void beforeTextChanged(CharSequence s,int start,int count,int after){}
            public void onTextChanged(CharSequence s,int start,int before,int count){}
            public void afterTextChanged(Editable text){filter.run();}
        });
        kind.setOnItemSelectedListener(new AdapterView.OnItemSelectedListener(){
            public void onItemSelected(AdapterView<?> parent,View view,int position,long id){filter.run();}
            public void onNothingSelected(AdapterView<?> parent){}
        });
        filter.run();
        AlertDialog dialog=new AlertDialog.Builder(host).setView(content)
            .setNeutralButton("刷新列表",(d,i)->refresh.run()).setNegativeButton("取消",null).create();
        list.setOnItemClickListener((parent,row,i,id)->{
            if(!dialog.isShowing()||i<0||i>=adapter.getCount()||row.getTag()!=adapter.getItem(i))return;
            dialog.dismiss();
            choose.accept(adapter.getItem(i));
        });
        dialog.getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        dialog.show();
        return dialog;
    }
}
