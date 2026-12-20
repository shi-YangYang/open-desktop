"""Translate the desktop protocol only through a live, user-approved Xdp.Session."""

import math
import gi

gi.require_version("Gdk", "3.0")
gi.require_version("Xdp", "1.0")
from gi.repository import Gdk, GLib, Xdp

# Browser KeyboardEvent.code -> XKB keysyms. Manual shortcuts and physical keys
# share the same allowlist. Arbitrary key names from a peer are not resolved.
KEY_NAMES = {
    "Backspace": "BackSpace", "⌫": "BackSpace", "Enter": "Return", "↩": "Return",
    "Tab": "Tab", "Escape": "Escape", "Esc": "Escape", "Space": "space", "space": "space",
    "PageUp": "Page_Up", "PageDown": "Page_Down", "End": "End", "Home": "Home",
    "ArrowLeft": "Left", "←": "Left", "ArrowRight": "Right", "→": "Right",
    "ArrowDown": "Down", "↓": "Down", "ArrowUp": "Up", "↑": "Up",
    "Insert": "Insert", "Delete": "Delete", "Del": "Delete", "Pause": "Pause",
    "PrintScreen": "Print", "ContextMenu": "Menu", "CapsLock": "Caps_Lock",
    "NumLock": "Num_Lock", "ScrollLock": "Scroll_Lock",
    "ControlLeft": "Control_L", "ControlRight": "Control_R", "AltLeft": "Alt_L", "AltRight": "Alt_R",
    "MetaLeft": "Super_L", "MetaRight": "Super_R", "ShiftLeft": "Shift_L", "ShiftRight": "Shift_R",
    "NumpadEnter": "KP_Enter", "NumpadMultiply": "KP_Multiply", "NumpadAdd": "KP_Add",
    "NumpadSubtract": "KP_Subtract", "NumpadDivide": "KP_Divide", "NumpadEqual": "KP_Equal",
    "NumpadDecimal": "KP_Decimal", "NumpadComma": "KP_Separator",
    "AudioVolumeMute": "AudioMute", "AudioVolumeDown": "AudioLowerVolume", "AudioVolumeUp": "AudioRaiseVolume",
    "MediaTrackNext": "AudioNext", "MediaTrackPrevious": "AudioPrev", "MediaStop": "AudioStop",
    "MediaPlayPause": "AudioPlay", "BrowserBack": "Back", "BrowserForward": "Forward",
    "BrowserHome": "HomePage", "BrowserRefresh": "Refresh", "BrowserSearch": "Search",
    "BrowserFavorites": "Favorites", "BrowserStop": "Stop",
    "Convert": "Henkan", "NonConvert": "Muhenkan", "KanaMode": "Kana_Lock", "IntlYen": "yen",
    "IntlBackslash": "less", "IntlRo": "backslash",
}
KEY_NAMES.update({f"F{n}": f"F{n}" for n in range(1, 25)})
KEY_NAMES.update({f"Numpad{n}": f"KP_{n}" for n in range(10)})
for char in "abcdefghijklmnopqrstuvwxyz0123456789":
    KEY_NAMES[char] = KEY_NAMES["Digit" + char if char.isdigit() else "Key" + char.upper()] = char
for key, char, symbol in (
        ("Semicolon", ";", "semicolon"), ("Equal", "=", "equal"), ("Comma", ",", "comma"),
        ("Minus", "-", "minus"), ("Period", ".", "period"), ("Slash", "/", "slash"),
        ("Backquote", "`", "grave"), ("BracketLeft", "[", "bracketleft"), ("Quote", "'", "apostrophe"),
        ("BracketRight", "]", "bracketright"), ("Backslash", "\\", "backslash")):
    KEY_NAMES[key] = KEY_NAMES[char] = symbol

MODIFIERS = {"Win": "MetaLeft", "⌘": "ControlLeft", "⌃": "ControlLeft",
             "⌥": "AltLeft", "⇧": "ShiftLeft"}


def number(value, low, high):
    if type(value) not in (int, float) or not math.isfinite(value) or not low <= value <= high:
        raise ValueError()
    return value


class PeerInput:
    def __init__(self, session):
        self.session = session
        self.keys = set()
        self.dragging = False
        self.timeout = None

    def key(self, name, down):
        symbol = Gdk.keyval_from_name(KEY_NAMES[name])
        if not symbol or symbol == Gdk.KEY_VoidSymbol or type(down) is not bool:
            raise ValueError()
        if not down and name not in self.keys:
            return
        control = self.keys.intersection(("ControlLeft", "ControlRight"))
        alt = self.keys.intersection(("AltLeft", "AltRight"))
        if down and control and alt and (name in ("Delete", "Del") or name.startswith("F")):
            raise ValueError()
        self.session.keyboard_key(True, symbol, Xdp.KeyState.PRESSED if down else Xdp.KeyState.RELEASED)
        if down:
            self.keys.add(name)
        else:
            self.keys.discard(name)

    def keyboard(self, name, data):
        text = data["_0"]
        if not isinstance(text, str) or not text or len(text.encode()) > 4096:
            raise ValueError()
        if name == "keyEvent":
            self.key(text, data["_1"])
        elif name == "manualText":
            if not text.isprintable():
                raise ValueError()
            for char in text:
                symbol = Gdk.unicode_to_keyval(ord(char))
                self.session.keyboard_key(True, symbol, Xdp.KeyState.PRESSED)
                self.session.keyboard_key(True, symbol, Xdp.KeyState.RELEASED)
        else:
            parts = ("Win|Space" if text == "inputSource" else text).split("|")
            if len(parts) > 5:
                raise ValueError()
            chord = [MODIFIERS[item] for item in parts[:-1]] + [parts[-1]]
            if any(item not in KEY_NAMES for item in chord):
                raise ValueError()
            pressed = []
            try:
                for item in chord:
                    if item not in self.keys:
                        self.key(item, True)
                        pressed.append(item)
            finally:
                for item in reversed(pressed):
                    self.key(item, False)

    def drag(self, down):
        if down != self.dragging:
            self.session.pointer_button(0x110, Xdp.ButtonState.PRESSED if down else Xdp.ButtonState.RELEASED)
            self.dragging = down

    def release(self):
        if self.timeout:
            GLib.source_remove(self.timeout)
            self.timeout = None
        self.drag(False)
        for key in list(self.keys):
            self.key(key, False)

    def apply(self, node, size, gesture):
        if len(gesture) != 1:
            raise ValueError()
        name, data = next(iter(gesture.items()))
        if name in ("keyEvent", "manualText", "manualKey"):
            self.keyboard(name, data)
        else:
            self.pointer(name, data, node, *size)
        if self.timeout:
            GLib.source_remove(self.timeout)
            self.timeout = None
        if self.dragging or self.keys:
            self.timeout = GLib.timeout_add(5000, self.expire)

    def expire(self):
        self.timeout = None
        self.release()
        return False

    def pointer(self, name, data, node, width, height):
        def absolute(x, y):
            self.session.pointer_position(node, number(x, 0, 1) * (width - 1), number(y, 0, 1) * (height - 1))

        if name == "padRelative":
            name = data["_0"]
            dx, dy = (number(data[key], -2048, 2048) for key in ("_1", "_2"))
            if name == "wheel":
                self.session.pointer_axis(True, dx, -dy)
                return
            if name == "dragUp" or name == "dragDown":
                self.drag(name == "dragDown")
                return
            if name in ("move", "dragMove", "drag"):
                if abs(dx) > 1 or abs(dy) > 1 or (name == "dragMove" and not self.dragging):
                    raise ValueError()
                if name == "drag":
                    self.drag(True)
                self.session.pointer_motion(dx * width, dy * height)
                if name == "drag":
                    self.drag(False)
                return
            name = {"click": "click", "secondary": "secondaryClick", "double": "padDouble"}[name]
        elif name == "padDrag":
            x, y = number(data["_2"], 0, 1), number(data["_3"], 0, 1)
            absolute(data["_0"], data["_1"])
            self.drag(True)
            absolute(x, y)
            self.drag(False)
            return
        elif name in ("scroll", "scrollPixels", "padWheel"):
            if name == "padWheel":
                dx, dy = number(data["_2"], -2048, 2048), number(data["_3"], -2048, 2048)
            elif name == "scrollPixels":
                dx, dy = 0, number(data["_2"], -12000, 12000) * height / 10000
            else:
                dx, dy = 0, number(data["_2"], -10, 10) * 15
            absolute(data["_0"], data["_1"])
            self.session.pointer_axis(True, dx, -dy)
            return
        elif name in ("pointerMove", "click", "secondaryClick", "padDouble"):
            absolute(data["_0"], data["_1"])
            if name == "pointerMove":
                return
        else:
            raise ValueError()
        button = 0x111 if name == "secondaryClick" else 0x110
        for _ in range(2 if name == "padDouble" else 1):
            self.session.pointer_button(button, Xdp.ButtonState.PRESSED)
            self.session.pointer_button(button, Xdp.ButtonState.RELEASED)
