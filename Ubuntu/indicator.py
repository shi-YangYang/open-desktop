"""Non-activating X11 sharing indicator. On Wayland Tauri owns the pinned bar."""

import time

import gi
gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
from gi.repository import Gdk, Gio, GLib, Gtk


class HostBar:
    def __init__(self, stop):
        self.scope = None
        self.mini = False
        self.win = win = Gtk.Window(title="Open Desktop · 共享中")
        win.set_decorated(False)
        win.set_resizable(False)
        win.set_keep_above(True)
        win.set_accept_focus(False)
        win.set_focus_on_map(False)
        win.set_type_hint(Gdk.WindowTypeHint.UTILITY)
        win.set_skip_taskbar_hint(True)
        win.set_skip_pager_hint(True)
        win.connect("delete-event", lambda *_: self.stop() or True)
        win.connect("size-allocate", self.position)
        win.set_name("sparkbar")
        style = Gtk.CssProvider()
        style.load_from_data(b"""
          #sparkbar { background: #006df0; border-radius: 10px; }
          #sparkbar label { font-size: 14px; font-weight: 600; color: #fff; }
          #sparkbar #elapsed { font-family: monospace; }
          #sparkbar button { background: transparent; border: 0; border-radius: 8px;
            box-shadow: none; text-shadow: none; min-height: 26px; padding: 2px 9px; }
          #sparkbar button:hover { background: rgba(255,255,255,.20); }
          #sparkbar #stop { background: white; }
          #sparkbar #stop label { color: #c5283f; }
          #sparkbar #stop:hover { background: #fff1f2; }
        """)
        Gtk.StyleContext.add_provider_for_screen(win.get_screen(), style, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
        box = Gtk.Box(spacing=10, margin=6)
        win.add(box)
        self.title = Gtk.Label(margin_start=8)
        self.timer = Gtk.Label(name="elapsed")
        self.end = Gtk.Button(label="停止共享", name="stop")
        self.toggle = Gtk.Button()
        self.toggle.connect("clicked", self.collapse)
        self.end.connect("clicked", lambda *_: self.stop())
        self.stop = lambda: stop(self.scope) if self.scope is not None else None
        for child in (self.title, self.timer, self.end, self.toggle):
            box.add(child)
        GLib.timeout_add_seconds(1, self.tick)

    def tick(self):
        if self.scope is not None and not self.mini:
            now = max(0, int(time.monotonic() - self.since))
            self.timer.set_text((f"{now // 3600:02}:" if now >= 3600 else "") +
                                f"{now // 60 % 60:02}:{now % 60:02}")
        return True

    def position(self, win, allocation):
        monitor = win.get_display().get_primary_monitor() or win.get_display().get_monitor(0)
        if monitor:
            area = monitor.get_workarea()
            x = area.width - allocation.width - 12 if self.mini else (area.width - allocation.width) // 2
            win.move(area.x + max(0, x), area.y + 10)

    def update(self, state):
        if not state["title"]:
            self.scope = None
            self.win.hide()
            return
        if self.scope != state["scope"]:
            self.scope = state["scope"]
            self.since = time.monotonic() - state["elapsed"]
            self.mini = False
        self.state = state
        self.render()

    def collapse(self, *_):
        self.mini = not self.mini
        self.render()

    def render(self):
        self.title.set_text(self.state["compact" if self.mini else "title"])
        self.toggle.set_label("展开" if self.mini else "收起")
        self.tick()
        self.win.show_all()
        self.timer.set_visible(not self.mini)
        self.win.resize(1, 1)
