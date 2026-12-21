"""Non-interactive Secret Service access. Values travel only over pipes."""
import sys

import gi

gi.require_version("Secret", "1")
from gi.repository import Gio, GLib, Secret


def access(op, key):
    service = Secret.Service.get_sync(Secret.ServiceFlags.OPEN_SESSION)
    attrs = {"application": "spark-sharkode", "origin": key}
    items = service.search_sync(None, attrs, Secret.SearchFlags.NONE)
    item = items[0] if items else None
    if item and item.get_locked():
        return

    if op == "lookup":
        if item and item.load_secret_sync():
            sys.stdout.write(item.get_secret().get_text() or "")
    elif op == "clear":
        if item:
            item.call_sync("Delete", None, Gio.DBusCallFlags.NONE, 3000)
    elif op == "store":
        value = Secret.Value.new(sys.stdin.read(), -1, "text/plain")
        if item:
            item.set_secret_sync(value)
            return
        collection = Secret.Collection.for_alias_sync(
            service, Secret.COLLECTION_DEFAULT, Secret.CollectionFlags.NONE
        )
        if not collection or collection.get_locked():
            return
        # Use libsecret's negotiated session, but never run an Unlock or a
        # Prompt returned by CreateItem/Delete. Closing this helper cancels it.
        properties = GLib.Variant("a{sv}", {
            "org.freedesktop.Secret.Item.Label": GLib.Variant("s", "Open Desktop"),
            "org.freedesktop.Secret.Item.Attributes": GLib.Variant("a{ss}", attrs),
        })
        params = GLib.Variant.new_tuple(
            properties, service.encode_dbus_secret(value), GLib.Variant("b", False)
        )
        collection.call_sync("CreateItem", params, Gio.DBusCallFlags.NONE, 3000)


if __name__ == "__main__":
    access(*sys.argv[1:])
