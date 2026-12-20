"""Entry point for the embedded GTK process. fd 3 belongs only to its Go parent."""

import json
import socket
import sys
import threading


class Client:
    def __init__(self):
        self.conn = socket.socket(fileno=3)
        self.bar = None
        self.portal = None

    def send(self, data=None, **msg):
        try:
            if data:
                msg["Size"] = len(data)
            self.conn.sendall(json.dumps(msg, ensure_ascii=False).encode() + b"\n")
            if data:
                self.conn.sendall(data)
        except OSError:
            Gtk.main_quit()

    def dispatch(self, msg):
        op, arg = msg["Op"], msg["Arg"]

        def reply(**values):
            self.send(ID=msg["ID"], **values)

        try:
            if op == "prepare" and self.portal is None:
                pinned = Gdk.Display.get_default().__gtype__.name == "GdkWaylandDisplay"
                if not pinned:
                    self.bar = HostBar(lambda scope: self.send(Event="stop", Scope=scope))
                self.portal = Portal(self.send)
                reply(Pinned=pinned)
            elif op == "bar":
                self.bar.update(arg)
                reply()
            else:
                self.portal.dispatch(op, arg, reply)
        except Exception as exc:
            # Do not log message bodies, clipboard contents or login URLs.
            print("Open Desktop:", op, type(exc).__name__, file=sys.stderr)
            reply(Error="桌面组件暂时不可用，请重新打开应用。")

    def read(self):
        try:
            with self.conn.makefile("rb") as stream:
                for line in stream:
                    GLib.idle_add(self.dispatch, json.loads(line))
        except (OSError, ValueError):
            pass
        finally:
            GLib.idle_add(Gtk.main_quit)

    def run(self):
        threading.Thread(target=self.read, daemon=True).start()
        try:
            Gtk.main()
        finally:
            if self.portal:
                self.portal.close()
            self.conn.close()


if __name__ == "__main__":
    Client().run()
