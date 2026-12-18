package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var captureHelperSHA string

func verifiedVideoHelper() string {
	exe, e := os.Executable()
	if e != nil || len(captureHelperSHA) != 64 {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "media", "spark-sharkode-video.exe")
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	sum := sha256.New()
	if _, e = io.Copy(sum, f); e != nil || hex.EncodeToString(sum.Sum(nil)) != captureHelperSHA {
		return ""
	}
	return path
}
func videoHelper() string            { return localEncoder.ready(time.Now(), verifiedVideoHelper) }
func (*winDesktop) videoReady() bool { return videoHelper() != "" }
func (d *winDesktop) runVideo(parent context.Context, target string, emit func(screenContext, []byte, [][]byte) error) error {
	wakeDisplayForView()
	return d.captureVideo(parent, target, emit, false, parent.Value(relayCaptureKey{}) == true)
}

func (d *winDesktop) captureVideo(parent context.Context, target string, emit func(screenContext, []byte, [][]byte) error, compat, dedup bool) error {
	helperPath := videoHelper()
	if helperPath == "" {
		return invalidVideo
	}
	var hwnd uintptr
	var selector string
	var selected monitor
	if isDisplay(target) {
		m, err := selectMonitor(monitors(), target)
		if err != nil {
			return err
		}
		selected = m
		selector = m.source()
	} else {
		_, v, ok := strings.Cut(target, "/")
		u, e := strconv.ParseUint(v, 16, 64)
		if !ok || e != nil || u == 0 {
			return invalidVideo
		}
		hwnd = uintptr(u)
		selector = fmt.Sprintf("hwnd=%d", u)
	}
	geometryNow := func() (screenContext, error) {
		if e := captureDesktopAccess(); e != nil {
			return screenContext{}, e
		}
		if hwnd != 0 {
			return windowGeometry(hwnd, target)
		}
		sc, err := displayGeometry(target)
		if err != nil {
			return sc, err
		}
		if sc.monitor != selected {
			return sc, errors.New("显示器已变化，请重新连接。")
		}
		return sc, nil
	}
	initial, e := geometryNow()
	if e != nil {
		return e
	}
	w, h := initial.width, initial.height
	if w <= 0 || h <= 0 {
		return invalidVideo
	}
	edge, rate := videoProfile(parent)
	t := tuning(parent)
	if t.Quality != "" || t.Edge > 0 {
		edge = int(t.profile(parent.Value(qualityKey{}).(string)).edge)
		base, _ := strconv.Atoi(strings.TrimSuffix(rate, "k"))
		rate = strconv.Itoa(t.rate(base*1000)/1000) + "k"
	}
	if w > edge || h > edge {
		if w >= h {
			h = h * edge / w
			w = edge
		} else {
			w = w * edge / h
			h = edge
		}
	}
	w = w / 2 * 2
	h = h / 2 * 2
	if w < 2 || h < 2 {
		return invalidVideo
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// Source selection is a validated native handle; never substitute the display
	// for a closed or protected window. The software MF encoder also works on PCs
	// without an accessible hardware encoder.
	fps := 60
	if parent.Value(pacedVideoKey{}) == true {
		fps = 30
		if parent.Value(qualityKey{}) == "relay-low" {
			fps = 24
		}
	}
	fps = t.fps(fps, true)
	format := "format=nv12"
	if dedup {
		format = relayFilter(fps)
	}
	filter := fmt.Sprintf("gfxcapture=%s:display_border=1:capture_cursor=1:max_framerate=%d:width=%d:height=%d:resize_mode=scale_aspect,hwdownload,format=bgra,%s", selector, fps, w, h, format)
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if compat {
		args = append(args, "-f", "gdigrab", "-framerate", strconv.Itoa(fps), "-i", fmt.Sprintf("hwnd=%d", hwnd), "-vf", fmt.Sprintf("scale=%d:%d,%s", w, h, format))
	} else {
		args = append(args, "-filter_complex", filter)
	}
	if dedup {
		args = append(args, "-fps_mode", "vfr")
	}
	args = append(args, videoEncoderArgs(parent.Value(relayCaptureKey{}) == true, compat, parent.Value(qualityKey{}) == "direct-fast", rate)...)
	cmd := exec.CommandContext(ctx, helperPath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		if parent.Err() == nil {
			localEncoder.failed(time.Now())
		}
		return e
	}
	var got atomic.Bool
	timer := time.AfterFunc(6*time.Second, func() {
		if !got.Load() {
			cancel()
		}
	})
	defer timer.Stop()
	go func() {
		ticker := time.NewTicker(160 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, e := geometryNow(); e != nil {
					cancel()
					return
				}
			}
		}
	}()
	e = decodeFLV(out, func(b []byte, sets [][]byte) error {
		sc, e := geometryNow()
		if e != nil {
			return e
		}
		if sc.width != initial.width || sc.height != initial.height {
			return errors.New("窗口发生变化，请等待下一帧。")
		}
		got.Store(true)
		return emit(sc, b, sets)
	})
	cancel()
	_ = cmd.Wait()
	if !got.Load() && parent.Err() == nil {
		if _, check := geometryNow(); check == nil {
			if dedup {
				// Older bundled helpers may lack mpdecimate. Preserve the original source.
				return d.captureVideo(parent, target, emit, compat, false)
			}
			if hwnd != 0 {
				if !compat {
					return d.captureVideo(parent, target, emit, true, parent.Value(relayCaptureKey{}) == true)
				}
			} else {
				localEncoder.failed(time.Now())
			}
		}
	}
	return e
}
