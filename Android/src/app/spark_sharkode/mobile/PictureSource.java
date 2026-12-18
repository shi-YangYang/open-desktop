package app.spark_sharkode.mobile;

import java.util.LinkedHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

// A platform window ID alone can be reused while the connection is down.
final class PictureSource {
    static final PictureSource MAIN=new PictureSource("$main-display","主显示器","");
    final String id,app,title;

    private PictureSource(String id,String app,String title){
        this.id=id;
        this.app=app;
        this.title=title;
    }
    String label(){return title.isEmpty()?app:app+" · "+title;}

    boolean display(){return MAIN.id.equals(id)||id.startsWith("$display-");}
    boolean same(PictureSource item){
        return id.equals(item.id)&&app.equals(item.app)&&title.equals(item.title);
    }
    boolean in(PictureSource[] list){
        for(PictureSource item:list)if(same(item))return true;
        return false;
    }

    static PictureSource[] parse(JSONArray items){
        LinkedHashMap<String,PictureSource> list=new LinkedHashMap<>();
        list.put(MAIN.id,MAIN);
        for(int i=0;i<items.length();i++){
            JSONObject item=items.optJSONObject(i);
            if(item==null)continue;
            String id=item.optString("id");
            if(!id.isEmpty())list.putIfAbsent(id,new PictureSource(id,item.optString("app"),item.optString("title")));
        }
        return list.values().toArray(new PictureSource[0]);
    }
}
