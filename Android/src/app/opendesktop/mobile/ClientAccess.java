package app.opendesktop.mobile;

import android.content.ActivityNotFoundException;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import com.android.dingtalk.openauth.AuthLoginParam;
import com.android.dingtalk.openauth.DDAuthApiFactory;
import com.android.dingtalk.openauth.utils.DDAuthConstant;
import com.android.dingtalk.openauth.utils.DDAuthUtil;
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
    private boolean busy, closed, authenticated, paused, retrying, checking, missingReturn;
    private String sdkState;
    private Intent queuedReturn;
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
    void browserLogin() { if ("authorizing".equals(phase)) run("browser", ""); }
    void loginReturn(Intent intent) {
        if (closed || sdkState == null || !phase.equals("authorizing") ||
            !sdkState.equals(intent.getStringExtra(DDAuthConstant.CALLBACK_EXTRA_STATE))) return;
        if (busy) {
            if (checking) queuedReturn = intent;
            return;
        }
        String code = intent.getStringExtra(DDAuthConstant.CALLBACK_EXTRA_AUTH_CODE);
        String error = intent.getStringExtra(DDAuthConstant.CALLBACK_EXTRA_ERROR);
        intent.replaceExtras((android.os.Bundle)null);
        if (code == null || code.isEmpty() || code.length() > 2048 ||
                (error != null && !error.isEmpty() && !"0".equals(error))) {
            run("-2".equals(error) ? "cancel" : "denied", "");
            return;
        }
        try {
            run("androidReturn", new JSONObject().put("state", sdkState).put("authCode", code).toString());
        } catch (JSONException invalid) {
            run("denied", "");
        }
    }
    void error(String reason) { message = reason; host.changed(); }

    void describe(JSONObject state) throws JSONException {
        state.put("phase", phase).put("fixed", fixed).put("busy", busy && !checking)
            .put("offline", reconnect != null).put("retrying", retrying).put("signedIn", authenticated)
            .put("viaDingTalk", sdkState != null).put("missingReturn", missingReturn).put("error", message);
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
        if (!checking) {
            missingReturn = false;
            error("");
        }
        work.execute(() -> {
            String op = action;
            if (action.equals("noBrowser") || action.equals("denied")) op = "cancel";
            if (action.equals("login") && !hasDingTalk()) op = "browser";
            String raw = account.action(op, input);
            ui.post(() -> apply(action, raw));
        });
    }

    private boolean hasDingTalk() {
        return DDAuthUtil.isDDAppInstalled(host) && DDAuthUtil.isDDSupportAPI(host);
    }

    private boolean launchDingTalk(JSONObject request) throws JSONException {
        sdkState = request.getString("state");
        AuthLoginParam params = AuthLoginParam.AuthLoginParamBuilder.newBuilder()
            .appId(request.getString("clientId")).redirectUri(server + "/v1/auth/dingtalk/callback")
            .responseType("code").scope("openid%20corpid").prompt("consent").state(sdkState).build();
        try {
            DDAuthApiFactory.createDDAuthApi(host, params).authLogin();
            return true;
        } catch (RuntimeException unavailable) {
            sdkState = null;
            return false;
        }
    }

    private boolean launchBrowser(String url) {
        Intent intent = new Intent(Intent.ACTION_VIEW, Uri.parse(url)).addCategory(Intent.CATEGORY_BROWSABLE);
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
            if (!phase.equals("authorizing") || action.equals("browser")) sdkState = null;
            missingReturn = checking && !paused && phase.equals("authorizing");
            server = state.getString("server");
            message = action.equals("noBrowser") ? "无法打开钉钉或浏览器，请重新登录。" :
                action.equals("denied") ? "钉钉授权未完成，请重新登录。" : state.optString("error");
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
                JSONObject sdk = state.optJSONObject("android");
                if (sdk != null) {
                    if (!launchDingTalk(sdk)) { run("browser", ""); return; }
                } else if (!url.isEmpty() && !launchBrowser(url)) {
                    run("noBrowser", "");
                    return;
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
            Intent intent = queuedReturn;
            queuedReturn = null;
            loginReturn(intent);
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
