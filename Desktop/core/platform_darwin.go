package desktop

/*
#cgo LDFLAGS: -framework Foundation -framework Security
#include <stdint.h>
#include <stdlib.h>
char *sparkReadLogin(const char*);
void sparkWriteLogin(const char*, const char*);
#include "bridge_darwin.h"
static inline void dispatchMac(MacDispatch call,uintptr_t token,const char *op,const char *value) {
    call(token,op,value);
}
*/
import "C"
import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"runtime/cgo"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"spark-sharkode/Session"
)

var macDispatch C.MacDispatch

//export SparkDesktopAttachMac
func SparkDesktopAttachMac(dispatch C.MacDispatch) { macDispatch = dispatch }

type macReply struct {
	value string
	err   error
}

// Only background goroutines wait here. Swift copies both strings before
// returning and completes each command on the main actor exactly once.
func macCall(op, value string) (string, error) {
	ch := make(chan macReply, 1)
	h := cgo.NewHandle(ch)
	defer h.Delete()
	command, payload := C.CString(op), C.CString(value)
	C.dispatchMac(macDispatch, C.uintptr_t(h), command, payload)
	C.free(unsafe.Pointer(command))
	C.free(unsafe.Pointer(payload))
	v := <-ch
	return v.value, v.err
}

//export SparkMacReply
func SparkMacReply(token C.uintptr_t, value, problem *C.char) {
	var r macReply
	if problem != nil {
		r.err = errors.New(C.GoString(problem))
	} else {
		r.value = C.GoString(value)
	}
	cgo.Handle(token).Value().(chan macReply) <- r
}

type macKeychain struct{}

func (macKeychain) ReadLogin(key string) string {
	k := C.CString(key)
	defer C.free(unsafe.Pointer(k))
	v := C.sparkReadLogin(k)
	if v == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(v))
	return C.GoString(v)
}
func (macKeychain) WriteLogin(key, value string) {
	k, v := C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(k))
	defer C.free(unsafe.Pointer(v))
	C.sparkWriteLogin(k, v)
}

type macClipboard struct{}

func (macClipboard) sequence() uint32 {
	text, _ := macCall("clipSequence", "")
	n, _ := strconv.ParseUint(text, 10, 32)
	return uint32(n)
}
func (macClipboard) read() (string, bool) {
	text, err := macCall("clipRead", "")
	return text, err == nil && validClip(text)
}
func (c macClipboard) write(text string) bool {
	if !validClip(text) {
		return false
	}
	return c.copyLocal(text)
}
func (c macClipboard) copyLocal(text string) bool {
	_, err := macCall("clipWrite", text)
	return err == nil
}

func initPlatform(ctx context.Context, p *panel) (func(), error) {
	if macDispatch == nil {
		return nil, errors.New("无法载入 Mac 桌面组件。")
	}
	d := &macDesktop{}
	p.desktop = d
	p.interactive = func() error {
		state, err := macCall("unlocked", "")
		if err != nil {
			return err
		}
		switch state {
		case "ready":
			return nil
		case "locked":
			return errDesktopLocked
		default:
			return errors.New("无法确认当前 Mac 用户会话。")
		}
	}
	p.prepare = func(automatic bool) error {
		if automatic {
			return nil
		}
		_, err := macCall("permissions", "")
		return err
	}
	p.openDingTalk = func(url string) error {
		return exec.Command("/usr/bin/open", "-b", "com.alibaba.DingTalkMac", url).Run()
	}
	p.openBrowser = func(url string) error { return exec.Command("/usr/bin/open", url).Run() }
	p.account.SetLoginStore(macKeychain{})
	p.clip.system = macClipboard{}
	p.copyInvite = macClipboard{}.copyLocal
	p.audio.capture = macAudio
	events := make(chan struct{}, 1)
	p.notifyBar = func() {
		select {
		case events <- struct{}{}:
		default:
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-events:
				p.mu.Lock()
				state := p.bar
				p.mu.Unlock()
				_, err := macCall("bar", encodeResponse(object{"mode": state.mode, "since": state.since.UnixMilli(), "generation": state.generation}))
				if err != nil {
					p.stopSharing(&state)
				}
			}
		}
	}()
	return func() { _, _ = macCall("close", "") }, nil
}

//export SparkMacStop
func SparkMacStop(generation C.longlong, since C.longlong) {
	desktopCore.Lock()
	e := desktopCore.app
	desktopCore.Unlock()
	if e == nil {
		return
	}
	go func() {
		p := e.panel
		p.mu.Lock()
		state := p.bar
		p.mu.Unlock()
		if state.generation == int(generation) && state.since.UnixMilli() == int64(since) {
			p.stopSharing(&state)
		}
	}()
}

type macDesktop struct{ input bool }

func (d *macDesktop) beginShare(_ context.Context, l *session.Link) error {
	d.input = l.Allows("control")
	_, err := macCall("begin", strconv.FormatBool(d.input))
	return err
}
func (d *macDesktop) canControl() bool { return d.input }
func (d *macDesktop) endShare()        { d.input = false; _, _ = macCall("end", "") }
func (d *macDesktop) windows() []windowTarget {
	raw, err := macCall("windows", "")
	var out []windowTarget
	if err == nil {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}
func (d *macDesktop) reveal(id string) error { _, err := macCall("reveal", id); return err }
func (d *macDesktop) releasePeerInput()      { _, _ = macCall("reset", "") }
func (d *macDesktop) control(gesture map[string]json.RawMessage, sc screenContext) error {
	if !d.input {
		return errors.New("当前仅允许查看画面。")
	}
	_, err := macCall("input", encodeResponse(object{"frame": sc.pinned, "gesture": gesture}))
	return err
}

// A native selection retains the capture capabilities and VideoToolbox
// history of the Mac engine. Data never goes through JSON or JS on capture.
type macStream struct {
	ctx  context.Context
	link *session.Link
	send func(string, screenContext, []byte, [][]byte) error
}

func (d *macDesktop) streamSelection(ctx context.Context, l *session.Link, target string, send func(string, screenContext, []byte, [][]byte) error) error {
	s := &macStream{ctx, l, send}
	h := cgo.NewHandle(s)
	defer h.Delete()
	t := tuning(ctx)
	if t.Quality == "" {
		t.Quality = "auto"
	}
	if t.Codec == "" {
		t.Codec = "auto"
	}
	_, err := macCall("stream", encodeResponse(object{"target": target, "token": uintptr(h), "settings": object{"quality": t.Quality, "edge": t.Edge, "codec": t.Codec, "fps": t.FPS, "type": "tune"}}))
	return err
}

//export SparkMacBudget
func SparkMacBudget(token C.uintptr_t) C.DesktopBudget {
	s := cgo.Handle(token).Value().(*macStream)
	b := C.DesktopBudget{}
	if s.ctx.Err() != nil {
		return b
	}
	b.bitrate = C.int(s.link.Bitrate())
	if s.link.WantsFrame() {
		b.wantsFrame = 1
	}
	if s.link.NeedsKeyframe() {
		b.keyframe = 1
	}
	return b
}

//export SparkMacWait
func SparkMacWait(token C.uintptr_t) C.int {
	s := cgo.Handle(token).Value().(*macStream)
	if s.ctx.Err() == nil && s.link.WaitForFrame(32) {
		return 1
	}
	return 0
}

//export SparkMacFrame
func SparkMacFrame(token C.uintptr_t, id, codec, headers *C.char, data unsafe.Pointer, count C.int) C.int {
	s := cgo.Handle(token).Value().(*macStream)
	if s.ctx.Err() != nil || count <= 0 {
		return 0
	}
	var sets [][]byte
	if headers != nil && json.Unmarshal([]byte(C.GoString(headers)), &sets) != nil {
		return 0
	}
	sc := screenContext{at: time.Now(), pinned: C.GoString(id)}
	if s.send(C.GoString(codec), sc, C.GoBytes(data, count), sets) != nil {
		return 0
	}
	return 1
}

var soundStreams sync.Map
var soundSerial atomic.Uint64

func macAudio(ctx context.Context, ready func(), send func([]byte)) error {
	id := soundSerial.Add(1)
	key := strconv.FormatUint(id, 10)
	soundStreams.Store(id, send)
	defer soundStreams.Delete(id)
	defer macCall("soundStop", key)
	if _, err := macCall("soundStart", key); err != nil {
		return err
	}
	if ctx.Err() == nil && ready != nil {
		ready()
	}
	<-ctx.Done()
	return ctx.Err()
}

//export SparkMacAudio
func SparkMacAudio(id C.uint64_t, bytes unsafe.Pointer, count C.int) {
	if send, ok := soundStreams.Load(uint64(id)); ok && count == 640 {
		send.(func([]byte))(C.GoBytes(bytes, count))
	}
}
