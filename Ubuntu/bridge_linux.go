//go:build linux && !android

// Package ubuntu is the native PipeWire/portal adapter to the shared desktop client.
// Only the parent and the system portal adapter have access to the inherited socket.
package ubuntu

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

//go:embed *.py
var source embed.FS

type Display struct {
	ID            uint32
	Width, Height int
}

type Reply struct {
	Pinned       bool
	Locked       bool
	ID           uint64
	Event, Error string
	Scope        int64
	Displays     []Display
	Size         int
	Video        bool
	Control      bool
	Data         []byte `json:"-"`
}

type Bridge struct {
	socket  net.Conn
	process *exec.Cmd
	tx      sync.Mutex
	mu      sync.Mutex
	next    uint64
	pending map[uint64]chan Reply
	events  chan Reply
	done    chan struct{}
}

// Python is started in isolated mode from embedded source, never from the
// working directory. Portal requests and buffers travel via fd 3.
func Start() (*Bridge, error) {
	var script bytes.Buffer
	script.WriteString("import os\nos.set_inheritable(3, False)\n")
	script.WriteString("from gi.repository import GLib\nGLib.set_prgname('open-desktop')\nGLib.set_application_name('Open Desktop')\n")
	for _, name := range []string{"indicator.py", "input.py", "video.py", "portal.py", "main.py"} {
		data, err := source.ReadFile(name)
		if err != nil {
			return nil, err
		}
		script.Write(data)
		script.WriteByte('\n')
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	parent, child := os.NewFile(uintptr(pair[0]), "parent"), os.NewFile(uintptr(pair[1]), "gtk")
	defer child.Close()
	socket, err := net.FileConn(parent)
	parent.Close()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("/usr/bin/python3", "-I", "-u", "-")
	cmd.Stdin = &script
	cmd.Stderr = os.Stderr
	cmd.ExtraFiles = []*os.File{child}
	if err = cmd.Start(); err != nil {
		socket.Close()
		return nil, err
	}
	b := &Bridge{socket: socket, process: cmd, pending: make(map[uint64]chan Reply), events: make(chan Reply, 8), done: make(chan struct{})}
	go b.receive()
	return b, nil
}

func (b *Bridge) Events() <-chan Reply  { return b.events }
func (b *Bridge) Done() <-chan struct{} { return b.done }

func (b *Bridge) Close() {
	b.socket.Close()
	// Allow GTK to stop PipeWire and close the portal before reaping it.
	kill := time.AfterFunc(3*time.Second, func() { _ = b.process.Process.Kill() })
	_ = b.process.Wait()
	kill.Stop()
}

func (b *Bridge) receive() {
	defer close(b.done)
	defer b.socket.Close()
	r := bufio.NewReaderSize(b.socket, 128<<10)
	for {
		line, err := r.ReadSlice('\n')
		var reply Reply
		if err != nil || json.Unmarshal(line, &reply) != nil || reply.Size < 0 || reply.Size > 16<<20 {
			return
		}
		if reply.Size > 0 {
			reply.Data = make([]byte, reply.Size)
			if _, err = io.ReadFull(r, reply.Data); err != nil {
				return
			}
		}
		if reply.Event != "" {
			select {
			case b.events <- reply:
			default:
				return
			}
			continue
		}
		b.mu.Lock()
		ch := b.pending[reply.ID]
		b.mu.Unlock()
		if ch != nil {
			select {
			case ch <- reply:
			default:
				return
			}
		}
	}
}

var ErrClosed = errors.New("桌面窗口已关闭")

// A frame can wait on PipeWire without blocking Stop, the window, or incoming
// key-up events. A partial write invalidates the entire message stream.
func (b *Bridge) Call(ctx context.Context, op string, arg any) (Reply, error) {
	if err := ctx.Err(); err != nil {
		return Reply{}, err
	}
	ch := make(chan Reply, 1)
	b.mu.Lock()
	b.next++
	id := b.next
	b.pending[id] = ch
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.pending, id); b.mu.Unlock() }()
	msg, err := json.Marshal(struct {
		ID  uint64
		Op  string
		Arg any
	}{id, op, arg})
	if err != nil {
		return Reply{}, err
	}
	b.tx.Lock()
	if err = ctx.Err(); err == nil {
		b.socket.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if _, err = b.socket.Write(append(msg, '\n')); err != nil {
			b.socket.Close()
		}
	}
	b.tx.Unlock()
	if err != nil {
		return Reply{}, err
	}
	select {
	case <-ctx.Done():
		return Reply{}, ctx.Err()
	case <-b.done:
		return Reply{}, ErrClosed
	case reply := <-ch:
		if reply.Error != "" {
			return reply, errors.New(reply.Error)
		}
		return reply, nil
	}
}

func (b *Bridge) Request(op string, arg any) (Reply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return b.Call(ctx, op, arg)
}
