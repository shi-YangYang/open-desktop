package update

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
)

// Transfer is single-use. Received counts unique bytes, not retry traffic;
// callers may sample it from their UI thread while Run writes a temporary file.
type Transfer struct {
	ctx             context.Context
	cancel          context.CancelFunc
	client          client
	server          string
	received        atomic.Int64
	started, closed atomic.Bool
}

func NewTransfer(ctx context.Context, server string) *Transfer {
	return native().transfer(ctx, server)
}

func (c client) transfer(ctx context.Context, server string) *Transfer {
	ctx, cancel := context.WithCancel(ctx)
	return &Transfer{ctx: ctx, cancel: cancel, client: c, server: server}
}

func (t *Transfer) Received() int64 { return t.received.Load() }

// Only the winner of the close race may hand a file to the installer. A true
// result guarantees that Run will discard even a just-completed download.
func (t *Transfer) Cancel() bool {
	if !t.closed.CompareAndSwap(false, true) {
		return false
	}
	t.cancel()
	return true
}

var stopped = errors.New("已停止下载")

func (t *Transfer) Run(raw, dir string) (string, error) {
	if !t.started.CompareAndSwap(false, true) {
		return "", errors.New("下载任务已经使用")
	}
	defer t.cancel()
	if t.ctx.Err() != nil {
		t.closed.Store(true)
		return "", stopped
	}
	path, err := t.fromManifest(raw, dir)
	if !t.closed.CompareAndSwap(false, true) || t.ctx.Err() != nil {
		if path != "" {
			_ = os.Remove(path)
		}
		return "", stopped
	}
	return path, err
}

func (t *Transfer) fromManifest(raw, dir string) (string, error) {
	if len(raw) > MaxManifest {
		return "", errors.New("版本清单过长")
	}
	m, err := Decode(strings.NewReader(raw), t.client.key)
	if err != nil {
		return "", err
	}
	return t.client.save(t.ctx, t.server, m, dir, t.received.Store)
}
