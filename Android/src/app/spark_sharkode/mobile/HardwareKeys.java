package app.spark_sharkode.mobile;

import android.view.KeyEvent;
import static android.view.KeyEvent.*;

/** A named chord is a complete press/release pair on the host. No modifier
 * can be left down by a Bluetooth disconnect or a change of tabs. */
final class HardwareKeys {
    private HardwareKeys(){}
    static String chord(int code,boolean control,boolean alt,boolean shift,boolean meta){
        if(code==KEYCODE_FORWARD_DEL&&control&&alt)return null;
        String key=name(code);
        if(key==null)return null;
        return (meta?"Win|":"")+(control?"⌃|":"")+(alt?"⌥|":"")+(shift?"⇧|":"")+key;
    }
    static String chord(KeyEvent event){
        return chord(event.getKeyCode(),event.isCtrlPressed(),event.isAltPressed(),
                event.isShiftPressed(),event.isMetaPressed());
    }
    static String name(int code){
        if(code>=KEYCODE_A&&code<=KEYCODE_Z)return Character.toString((char)('a'+code-KEYCODE_A));
        if(code>=KEYCODE_0&&code<=KEYCODE_9)return Integer.toString(code-KEYCODE_0);
        if(code>=KEYCODE_F1&&code<=KEYCODE_F12)return "F"+(code-KEYCODE_F1+1);
        if(code>=KEYCODE_NUMPAD_0&&code<=KEYCODE_NUMPAD_9)return "Numpad"+(code-KEYCODE_NUMPAD_0);
        switch(code){
            case KEYCODE_ESCAPE:return "Esc";
            case KEYCODE_TAB:return "Tab";
            case KEYCODE_ENTER:return "↩";
            case KEYCODE_SPACE:return "space";
            case KEYCODE_DEL:return "⌫";
            case KEYCODE_FORWARD_DEL:return "Del";
            case KEYCODE_INSERT:return "Insert";
            case KEYCODE_MOVE_HOME:return "Home";
            case KEYCODE_MOVE_END:return "End";
            case KEYCODE_PAGE_UP:return "PageUp";
            case KEYCODE_PAGE_DOWN:return "PageDown";
            case KEYCODE_DPAD_LEFT:return "←";
            case KEYCODE_DPAD_RIGHT:return "→";
            case KEYCODE_DPAD_UP:return "↑";
            case KEYCODE_DPAD_DOWN:return "↓";
            case KEYCODE_MINUS:return "-";
            case KEYCODE_EQUALS:return "=";
            case KEYCODE_LEFT_BRACKET:return "[";
            case KEYCODE_RIGHT_BRACKET:return "]";
            case KEYCODE_BACKSLASH:return "\\";
            case KEYCODE_SEMICOLON:return ";";
            case KEYCODE_APOSTROPHE:return "'";
            case KEYCODE_COMMA:return ",";
            case KEYCODE_PERIOD:return ".";
            case KEYCODE_SLASH:return "/";
            case KEYCODE_GRAVE:return "`";
            case KEYCODE_CAPS_LOCK:return "CapsLock";
            case KEYCODE_SCROLL_LOCK:return "ScrollLock";
            case KEYCODE_NUM_LOCK:return "NumLock";
            case KEYCODE_NUMPAD_DOT:return "NumpadDecimal";
            case KEYCODE_NUMPAD_ENTER:return "NumpadEnter";
            case KEYCODE_NUMPAD_ADD:return "NumpadAdd";
            case KEYCODE_NUMPAD_SUBTRACT:return "NumpadSubtract";
            case KEYCODE_NUMPAD_MULTIPLY:return "NumpadMultiply";
            case KEYCODE_NUMPAD_DIVIDE:return "NumpadDivide";
            case KEYCODE_NUMPAD_EQUALS:return "NumpadEqual";
            case KEYCODE_BREAK:return "Pause";
            case KEYCODE_SYSRQ:return "PrintScreen";
            default:return null;
        }
    }
}
