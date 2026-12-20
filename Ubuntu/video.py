"""A single negotiated PipeWire stream. No fallback to an unapproved source."""

import os
from concurrent.futures import ThreadPoolExecutor
import gi
gi.require_version("Gst", "1.0")
gi.require_version("GstApp", "1.0")
from gi.repository import GLib, Gst, GstApp

Gst.init(None)


class Capture:
    def __init__(self, session, config):
        self.config = config
        node, w, h, fps, rate, quality = config
        self.pipe = None
        self.fd = -1
        # Only drop RAW samples. Losing an encoded P-frame would invalidate
        # all its dependents. The link's ACK budget controls the pull rate.
        encoder = f"jpegenc quality={quality}"
        if rate:
            encoder = (f"x264enc tune=zerolatency speed-preset=ultrafast byte-stream=true "
                       f"bitrate={max(200, rate // 1000)} key-int-max={fps * 5} bframes=0 "
                       "! video/x-h264,profile=constrained-baseline,stream-format=byte-stream,alignment=au")
        try:
            self.fd = session.open_pipewire_remote()
            if self.fd < 0:
                raise RuntimeError()
            os.set_inheritable(self.fd, False)
            # Mutter sends variable-rate buffers without a duration. A
            # videorate filter can abort on those; Go paces pulls instead.
            self.pipe = Gst.parse_launch(
                f"pipewiresrc fd={self.fd} path={node} always-copy=true keepalive-time=1800 do-timestamp=true "
                "! queue leaky=downstream max-size-buffers=1 max-size-time=0 max-size-bytes=0 "
                "! videoconvertscale add-borders=false "
                f"! video/x-raw,format=I420,width={w},height={h},pixel-aspect-ratio=1/1 "
                f"! {encoder} ! appsink name=frames max-buffers=1 sync=false wait-on-eos=false")
            self.sink = self.pipe.get_by_name("frames")
            if self.pipe.set_state(Gst.State.PLAYING) == Gst.StateChangeReturn.FAILURE:
                raise RuntimeError()
        except Exception:
            self.close()
            raise

    def close(self):
        if self.pipe:
            self.pipe.set_state(Gst.State.NULL)
            self.pipe = None
        if self.fd >= 0:
            os.close(self.fd)
            self.fd = -1

    def pull(self):
        sample = self.sink.try_pull_sample(3 * Gst.SECOND)
        if not sample:
            raise RuntimeError()
        buffer = sample.get_buffer()
        return buffer.extract_dup(0, buffer.get_size())


class Video:
    def __init__(self):
        self.capture = None
        self.inflight = None
        self.avc = Gst.ElementFactory.find("x264enc") is not None
        self.worker = ThreadPoolExecutor(max_workers=1, thread_name_prefix="capture")

    def stop(self):
        self.inflight = None
        if self.capture:
            self.capture.close()
            self.capture = None

    def frame(self, session, arg, reply):
        # All parameters originate in the local Go capture plan. PipeWire
        # node IDs are validated against the current portal grant beforehand.
        config = tuple(int(arg[k]) for k in ("node", "w", "h", "fps", "bitrate", "quality"))
        if self.capture and (self.capture.config != config or arg["refresh"]):
            self.stop()
        if not self.capture:
            self.capture = Capture(session, config)
        stream = self.capture
        if self.inflight:
            raise RuntimeError()
        self.inflight = reply
        # Never wait for a frame on GTK's main loop: Stop, lock and key
        # release must work while the selected desktop is completely idle.
        def read():
            try:
                data = stream.pull()
            except Exception:
                data = None
            GLib.idle_add(self.deliver, stream, reply, data)
        self.worker.submit(read)

    def deliver(self, stream, reply, data):
        if self.inflight == reply:
            self.inflight = None
        if self.capture != stream or not data:
            reply(Error="未收到屏幕画面，请重新选择屏幕。")
        else:
            reply(data=data)
