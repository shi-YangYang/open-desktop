package app.spark_sharkode.mobile;

import android.content.SharedPreferences;
import org.json.JSONException;
import org.json.JSONObject;
import session.Session;

/** Local, non-secret preferences. Never persist pairing links or confirmation codes. */
final class ClientWorkspace {
    final DeviceList devices;
    private final SharedPreferences preferences;
    String message = "";

    ClientWorkspace(Main host) {
        preferences = host.getSharedPreferences("session", Main.MODE_PRIVATE);
        devices = new DeviceList(host);
    }
    boolean keepSessions() { return preferences.getBoolean("keep", true); }
    boolean relayOnly() { return preferences.getBoolean("relayOnly", false); }
    String name() { return preferences.getString("name", ""); }
    String bindingName() { return name().isEmpty() ? "Android 手机" : name(); }

    void setName(String text) {
        String value = text.trim();
        if (value.length() <= 32 && value.indexOf(0) < 0) preferences.edit().putString("name", value).apply();
    }
    void setRelay(boolean on) { preferences.edit().putBoolean("relayOnly", on).apply(); }
    void setKeep(boolean on) { preferences.edit().putBoolean("keep", on).apply(); }

    void describe(JSONObject state) throws JSONException {
        state.put("name", name()).put("relayOnly", relayOnly()).put("keep", keepSessions())
            .put("message", message).put("version", Session.clientVersion());
        devices.describe(state);
    }
}
