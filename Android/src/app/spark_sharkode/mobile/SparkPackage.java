package app.spark_sharkode.mobile;

import android.app.Activity;
import com.facebook.react.BaseReactPackage;
import com.facebook.react.bridge.NativeModule;
import com.facebook.react.bridge.ReactApplicationContext;
import com.facebook.react.module.model.ReactModuleInfo;
import com.facebook.react.module.model.ReactModuleInfoProvider;
import java.util.Collections;
import org.json.JSONException;
import org.json.JSONObject;

/** RN owns the presentation. The activity owns the authenticated account and media lifecycle. */
public final class SparkPackage extends BaseReactPackage {
    @Override public NativeModule getModule(String name, ReactApplicationContext context) {
        return NativeSparkMobileSpec.NAME.equals(name) ? new Module(context) : null;
    }

    @Override public ReactModuleInfoProvider getReactModuleInfoProvider() {
        String name = NativeSparkMobileSpec.NAME;
        return () -> Collections.singletonMap(name,
            new ReactModuleInfo(name, Module.class.getName(), false, false, false, true));
    }

    public static final class Module extends NativeSparkMobileSpec {
        Module(ReactApplicationContext context) { super(context); }

        @Override public void dispatch(String action, String data) {
            ReactApplicationContext context = getReactApplicationContext();
            context.runOnUiQueueThread(() -> {
                Activity current = context.getCurrentActivity();
                if (!(current instanceof Main) || current.isDestroyed() || current.isFinishing()) return;
                try {
                    ((Main) current).dispatch(this, action, new JSONObject(data));
                } catch (JSONException ignored) {
                    ((Main) current).notice("操作未完成，请重试。");
                }
            });
        }

        void publish(String state) {
            if (getReactApplicationContext().hasActiveReactInstance()) emitOnState(state);
        }
    }
}
