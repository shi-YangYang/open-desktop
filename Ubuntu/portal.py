"""A fresh desktop portal session for each authenticated share."""

import os
import gi
gi.require_version("Xdp", "1.0")
from gi.repository import Gio, GLib, Xdp


class LockState:
    """Listen for an immediate lock; independently re-check it on the Go timer."""
    def __init__(self, on_lock):
        self.on_lock = on_lock
        self.same_user_lock = False
        self.session_id = None
        self.unlocked = False
        self.screen = None
        self.login = None
        try:
            self.screen = Gio.bus_get_sync(Gio.BusType.SESSION)
            self.screen.signal_subscribe("org.gnome.ScreenSaver", "org.gnome.ScreenSaver",
                                         "ActiveChanged", "/org/gnome/ScreenSaver", None,
                                         Gio.DBusSignalFlags.NONE, self.changed)
        except GLib.Error:
            pass
        try:
            self.login = Gio.bus_get_sync(Gio.BusType.SYSTEM)
        except GLib.Error:
            pass

    def changed(self, conn, sender, path, interface, signal, args):
        if args.unpack()[0]:
            self.lock()

    def lock(self):
        if self.unlocked:
            self.unlocked = False
            self.on_lock()

    def check(self):
        self.same_user_lock = False
        unlocked = None
        if self.screen:
            try:
                active = self.screen.call_sync("org.gnome.ScreenSaver", "/org/gnome/ScreenSaver",
                                               "org.gnome.ScreenSaver", "GetActive", None,
                                               GLib.VariantType("(b)"), Gio.DBusCallFlags.NO_AUTO_START, 500)
                unlocked = not active.unpack()[0]
            except GLib.Error:
                pass
        if self.login:
            try:
                props = self.login.call_sync(
                    "org.freedesktop.login1", "/org/freedesktop/login1/session/auto",
                    "org.freedesktop.DBus.Properties", "GetAll",
                    GLib.Variant("(s)", ("org.freedesktop.login1.Session",)),
                    GLib.VariantType("(a{sv})"), Gio.DBusCallFlags.NO_AUTO_START, 500).unpack()[0]
                owner = props.get("User", (None,))[0]
                session_id = props.get("Id")
                current = bool(session_id) and props.get("Active") is True and owner == os.getuid()
                if current and self.session_id is None:
                    self.session_id = session_id
                current = current and session_id == self.session_id
                self.same_user_lock = current and (unlocked is False or props.get("LockedHint") is True)
                unlocked = current and unlocked is not False and props.get("LockedHint") is False
            except GLib.Error:
                unlocked = False
        if not self.login or not unlocked:
            self.lock()
            return False
        self.unlocked = True
        return True


class Portal:
    def __init__(self, send):
        self.send = send
        self.session = None
        self.scope = None
        self.pending = None
        self.peer = None
        self.sources = {}
        self.wake_pending = False
        self.lock = LockState(self.locked)
        self.video = Video()
        self.portal = Xdp.Portal.new()
        self.devices = Xdp.DeviceType.KEYBOARD | Xdp.DeviceType.POINTER

    def locked(self):
        self.close()
        self.send(Event="locked")

    def close(self):
        self.scope = None
        if self.pending:
            self.pending.cancel()
            self.pending = None
        self.reset()
        self.peer = None
        self.sources.clear()
        session, self.session = self.session, None
        if session and session.get_session_state() != Xdp.SessionState.CLOSED:
            session.close()

    def reset(self):
        if self.peer:
            self.peer.release()
        self.video.stop()

    def revoked(self, session):
        if self.session is session:
            scope = self.scope
            # The compositor has already released the devices.
            if self.peer:
                self.peer.keys.clear()
                self.peer.dragging = False
            self.close()
            self.send(Event="revoked", Scope=scope)

    def begin(self, arg, reply):
        if self.scope is not None or not self.lock.check():
            reply(Error="请在已解锁的本机桌面上开启共享。")
            return
        self.scope = scope = arg["scope"]
        self.pending = Gio.Cancellable()
        control = arg["control"]

        def failed(message):
            if self.scope == scope:
                self.close()
                reply(Error=message)

        def closed(session):
            # Some portals emit "closed" before start_finish on cancel.
            # Complete the pending request once instead of waiting for its timeout.
            if self.scope == scope and self.pending:
                failed("屏幕共享已取消。")
            else:
                self.revoked(session)

        def authorized(session, result, *_):
            if self.scope != scope:
                return
            try:
                if not session.start_finish(result) or not self.lock.check():
                    failed("屏幕共享已取消。")
                    return
                # GNOME may grant the picture without remote interaction.
                # Never upgrade that choice to keyboard/pointer access.
                interactive = control and session.get_devices() & self.devices == self.devices
                screens = []
                for node, props in session.get_streams().unpack():
                    w, h = props.get("size", (0, 0))
                    if node > 0 and w > 1 and h > 1:
                        self.sources[node] = (w, h)
                        screens.append({"ID": node, "Width": w, "Height": h})
                if not screens:
                    failed("系统未提供可用的屏幕，请重新选择显示器。")
                    return
                self.pending = None
                self.wake_pending = True
                self.peer = PeerInput(session) if interactive else None
                reply(Displays=screens, Video=self.video.avc, Control=interactive)
            except GLib.Error:
                failed("未获得系统共享许可。")
            except Exception:
                failed("无法读取所选屏幕。")

        def created(portal, result, *_):
            try:
                session = (portal.create_remote_desktop_session_finish(result) if control
                           else portal.create_screencast_session_finish(result))
                if self.scope != scope:
                    session.close()
                    return
                self.session = session
                session.connect("closed", closed)
                session.start(None, self.pending, authorized, None)
            except Exception:
                failed("系统共享服务不可用，请检查 Ubuntu 的桌面门户。")

        if control:
            self.portal.create_remote_desktop_session(
                self.devices, Xdp.OutputType.MONITOR, Xdp.RemoteDesktopFlags.MULTIPLE,
                Xdp.CursorMode.EMBEDDED, self.pending, created, None)
        else:
            self.portal.create_screencast_session(
                Xdp.OutputType.MONITOR | Xdp.OutputType.WINDOW, Xdp.ScreencastFlags.MULTIPLE,
                Xdp.CursorMode.EMBEDDED, Xdp.PersistMode.NONE, None, self.pending, created, None)

    def wake_display(self):
        # Mutter exposes transient output power, not the login or idle policy.
        # Only a verified peer requesting its first permitted frame gets here.
        bus = self.lock.screen
        if not bus:
            return
        interface = "org.gnome.Mutter.DisplayConfig"
        props = (interface, "/org/gnome/Mutter/DisplayConfig", "org.freedesktop.DBus.Properties")
        flags = Gio.DBusCallFlags.NO_AUTO_START
        try:
            mode = bus.call_sync(*props, "Get", GLib.Variant("(ss)", (interface, "PowerSaveMode")),
                                 GLib.VariantType("(v)"), flags, 200).unpack()[0]
            if mode in (1, 2, 3):
                value = GLib.Variant("(ssv)", (interface, "PowerSaveMode", GLib.Variant("i", 0)))
                bus.call_sync(*props, "Set", value, None, flags, 200)
        except GLib.Error:
            pass  # Unsupported compositor: keep the authorized stream usable.

    def dispatch(self, op, arg, reply):
        if op == "unlocked":
            ready = self.lock.check()
            reply(Locked=self.lock.same_user_lock, Error="" if ready else "桌面已锁定或无法确认当前会话。")
        elif op == "begin":
            self.begin(arg, reply)
        elif op in ("reset", "end"):
            if arg == self.scope:
                self.reset() if op == "reset" else self.close()
            reply()
        elif (self.scope is None or self.pending or arg["scope"] != self.scope or
              not self.lock.unlocked or arg["node"] not in self.sources or
              self.session.get_session_state() != Xdp.SessionState.ACTIVE):
            reply(Error="屏幕授权已结束。")
        elif op == "frame":
            if self.wake_pending:
                self.wake_pending = False
                self.wake_display()
            self.video.frame(self.session, arg, reply)
        elif op == "input" and self.peer:
            try:
                self.peer.apply(arg["node"], self.sources[arg["node"]], arg["gesture"])
                reply()
            except (KeyError, ValueError, OverflowError, TypeError, AttributeError):
                self.peer.release()
                reply(Error="不支持该输入。")
        else:
            reply(Error="当前仅允许查看屏幕。")
