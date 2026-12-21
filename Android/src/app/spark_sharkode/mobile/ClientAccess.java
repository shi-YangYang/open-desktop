package app.spark_sharkode.mobile;

import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import org.json.JSONException;
import org.json.JSONObject;
import session.Account;
import session.Session;

/** Login tokens, server identity and DingTalk redirects never enter the React tree. */
final class ClientAccess {
    final Account account = new Account();
    private final String bundled = Session.bundledRelay();
    private final boolean fixed = !bundled.isEmpty();
    private final Main host;
    private final SharedPreferences settings;
    private final ConnectivityManager network;
    private ConnectivityManager.NetworkCallback reconnect;
    private final ExecutorService work = Executors.newSingleThreadExecutor();
    private final Handler ui = new Handler(Looper.getMainLooper());
    private String phase = "server", invitation = "", server, message = "";
    private boolean busy, closed, authenticated, paused, retrying, checking, viaDingTalk;
    private String queuedReturn;
    private final Runnable poll = () -> run("status", "");

    ClientAccess(Main host) {
        this.host = host;
        network = host.getSystemService(ConnectivityManager.class);
        account.setLoginStore(new LoginVault(host));
        settings = host.getSharedPreferences("login", Main.MODE_PRIVATE);
        server = fixed ? bundled : settings.getString("server", "");
        if (!server.isEmpty()) run("connect", server);
    }

    boolean ready() { return "ready".equals(phase); }
    String server() { return server; }
    void logout() { run("logout", ""); }
    void cancelLogin() { if ("authorizing".equals(phase)) run("cancel", ""); }
    void browserLogin() { if (viaDingTalk && "authorizing".equals(phase)) run("browser", ""); }
    void loginReturn(String url) {
        if (closed || !phase.equals("authorizing")) return;
        // A foreground status refresh may still be completing when Android
        // delivers the new intent. The Go account validates the exact state.
        if (busy && checking) queuedReturn = url;
        else run("return", url);
    }
    void error(String reason) { message = reason; host.changed(); }

    void describe(JSONObject state) throws JSONException {
        state.put("phase", phase).put("fixed", fixed).put("busy", busy && !checking)
            .put("offline", reconnect != null).put("retrying", retrying).put("signedIn", authenticated)
            .put("viaDingTalk", viaDingTalk).put("error", message);
    }

    void submit(String value) {
        if (closed || ready() || busy) return;
        String text = value.trim();
        if (phase.equals("server")) {
            invitation = !fixed && text.startsWith("spark-sharkode://") ? text : "";
            run("connect", fixed ? bundled : text);
        } else if (phase.equals("login")) run("login", "");
    }

    void scanned(String link) {
        if (!fixed && phase.equals("server") && Main.pairingLink(link)) submit(link);
    }

    // A restored network may retry bootstrap, never an authorization or a remote session.
    private boolean waitForNetwork() {
        if (network.getActiveNetwork() != null) return false;
        if (reconnect == null) {
            reconnect = new ConnectivityManager.NetworkCallback() {
                @Override public void onAvailable(Network available) {
                    if (reconnect == this && !paused) run("connect", bundled);
                }
            };
            network.registerDefaultNetworkCallback(reconnect, ui);
        }
        error("");
        return true;
    }
    private void stopWaiting() {
        if (reconnect == null) return;
        network.unregisterNetworkCallback(reconnect);
        reconnect = null;
    }
    private void run(String action, String input) {
        if (closed || busy) return;
        if (fixed && action.equals("connect")) {
            if (waitForNetwork()) return;
            stopWaiting();
        }
        busy = true;
        checking = action.equals("status");
        ui.removeCallbacks(poll);
        if (!checking) error("");
        work.execute(() -> {
            String raw = account.action(action.equals("noBrowser") ? "cancel" : action, input);
            ui.post(() -> apply(action, raw));
        });
    }

    private boolean launch(String url, String target) {
        if (url.isEmpty()) return false;
        Intent intent = new Intent(Intent.ACTION_VIEW, Uri.parse(url)).addCategory(Intent.CATEGORY_BROWSABLE);
        if (target != null) intent.setPackage(target);
        try {
            host.startActivity(intent);
            return true;
        } catch (ActivityNotFoundException | SecurityException unavailable) {
            return false;
        }
    }

    private void apply(String action, String raw) {
        if (closed) return;
        busy = false;
        boolean wasReady = ready();
        try {
            JSONObject state = new JSONObject(raw);
            authenticated = state.optBoolean("authenticated");
            retrying = state.optBoolean("retrying");
            phase = state.getString("phase");
            if (!phase.equals("authorizing")) viaDingTalk = false;
            server = state.getString("server");
            message = action.equals("noBrowser") ? "无法打开钉钉或浏览器，请重新登录。" : state.optString("error");
            if (action.equals("logout")) {
                settings.edit().remove("server").apply();
                invitation = "";
            } else if (!fixed && action.equals("connect") && !phase.equals("server")) {
                settings.edit().putString("server", server).apply();
            }
            if (!ready()) {
                if (wasReady) invitation = "";
                if (fixed && action.equals("connect") && phase.equals("server")) waitForNetwork();
                String url = state.optString("url");
                if (!url.isEmpty()) {
                    viaDingTalk = launch(state.optString("dingTalkURL"), "com.alibaba.android.rimet");
                    if (!viaDingTalk && !launch(url, null)) { run("noBrowser", ""); return; }
                }
            }
        } catch (JSONException invalid) {
            phase = "server";
            message = "无法读取登录状态，请重新连接。";
        }
        if (wasReady != ready()) {
            host.signedIn(ready(), invitation);
            invitation = "";
        }
        if (queuedReturn != null) {
            String url = queuedReturn;
            queuedReturn = null;
            loginReturn(url);
        }
        host.changed();
        scheduleStatus();
    }

    private void scheduleStatus() {
        ui.removeCallbacks(poll);
        if (paused || closed || busy) return;
        if (ready() || phase.equals("authorizing")) ui.postDelayed(poll, 2000);
    }
    void pause() {
        paused = true;
        ui.removeCallbacks(poll);
    }
    void resume() {
        paused = false;
        if (reconnect != null) run("connect", bundled);
        else if (ready() || phase.equals("authorizing")) run("status", "");
        else scheduleStatus();
    }
    void close() {
        closed = true;
        queuedReturn = null;
        invitation = "";
        stopWaiting();
        ui.removeCallbacksAndMessages(null);
        work.execute(account::close);
        work.shutdown();
    }
}
