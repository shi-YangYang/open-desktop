package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Keep the wire format in sync with Desktop/ui/src/transfer.ts. Only the
// receiving app chooses a destination; a peer can supply a basename, not a path.
const (
	fileBlock  = 24 << 10
	fileBuffer = 128 << 10
	fileWait   = time.Minute
)

type filePacket struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Op        string `json:"op"`
	Name      string `json:"name,omitempty"`
	Size      *int64 `json:"size,omitempty"`
	SHA       string `json:"sha,omitempty"`
	Offset    *int64 `json:"offset,omitempty"`
	Data      []byte `json:"data,omitempty"`
	TrackSave bool   `json:"trackSave,omitempty"`
}
type fileStatus struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Done    int64  `json:"done"`
	Message string `json:"message"`
}

// FileTransfer streams one file at a time with a bounded in-flight window.
// Staging uses a private, anonymous file instead of several full-size copies
// in the Go, Swift or Java heaps. Close on revoke, disconnect or offline.
type FileTransfer struct {
	mu             sync.Mutex
	folder         string
	send           func(string) error
	detach         func() bool
	state          fileStatus
	stage          *os.File
	checksum       hash.Hash
	expected       string
	wireID         string
	sent           int64
	window         fileWindow
	timer          *time.Timer
	deadline       time.Time
	nextSaveReport time.Time
	closed         bool
	auto           bool
}

func (l *Link) NewFileTransfer(cache string) *FileTransfer {
	if !l.Allows("files") || !filepath.IsAbs(cache) || l.ctx.Err() != nil {
		return nil
	}
	f := &FileTransfer{folder: cache, send: func(body string) error { return l.Send("aux", body, nil) }}
	f.mu.Lock()
	f.detach = context.AfterFunc(l.ctx, f.Close)
	f.mu.Unlock()
	return f
}

func validFilename(s string) bool {
	if !utf8.ValidString(s) || strings.TrimSpace(s) == "" || len(s) > 720 || len(utf16.Encode([]rune(s))) > 180 ||
		strings.ContainsAny(s, "\\/:*?\"<>|") || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return false
		}
	}
	base, _, _ := strings.Cut(strings.ToUpper(s), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	return !(len(base) == 4 && (base[:3] == "LPT" || base[:3] == "COM") && base[3] >= '1' && base[3] <= '9')
}

func (f *FileTransfer) Status() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(f.state)
	return string(raw)
}
func (f *FileTransfer) closeStage() {
	if f.stage != nil {
		_ = f.stage.Close()
		f.stage = nil
	}
}
func (f *FileTransfer) clear(message string) {
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.closeStage()
	f.sent = 0
	f.nextSaveReport = time.Time{}
	f.expected = ""
	f.wireID = ""
	f.checksum = nil
	f.state = fileStatus{Message: message}
}
func (f *FileTransfer) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.closed = true
	if f.detach != nil {
		f.detach()
	}
	f.clear("")
}

func (f *FileTransfer) touch() {
	f.deadline = time.Now().Add(fileWait)
	if f.timer != nil {
		f.timer.Reset(fileWait)
		return
	}
	id := f.state.ID
	f.timer = time.AfterFunc(fileWait, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.state.ID == id && f.timer != nil && !time.Now().Before(f.deadline) {
			f.abort("文件传输已超时")
		}
	})
}
func (f *FileTransfer) open() error {
	tmp, err := os.CreateTemp(f.folder, ".spark-file-*")
	if err != nil {
		return err
	}
	// Darwin and Android continue to support IO on an unlinked descriptor.
	// This prevents even a force-quit leaving an accepted file on disk.
	if err = os.Remove(tmp.Name()); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	f.stage = tmp
	f.checksum = sha256.New()
	f.touch()
	return nil
}

func (f *FileTransfer) emit(p filePacket) error {
	p.Type = "file"
	if p.ID == "" {
		p.ID = f.wireID
	}
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > maxBody {
		return badPacket
	}
	return f.send(string(raw))
}
func (f *FileTransfer) abort(why string) {
	if f.state.ID != "" && f.state.State != "reading" && (f.auto || f.state.State != "verified") {
		_ = f.emit(filePacket{Op: "cancel"})
	}
	f.clear(why)
}
func (f *FileTransfer) transmit(p filePacket) error {
	if err := f.emit(p); err != nil {
		f.clear("文件传输已中断")
		return err
	}
	return nil
}

var noTransfer = errors.New("文件传输已取消或失效")

// AutoReceive applies to this already-authorized file channel only. The
// local adapter commits verified bytes to its inbox before acknowledging.
func (f *FileTransfer) AutoReceive() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auto = true
}

// Begin is called only after a local document picker returns.
func (f *FileTransfer) Begin(name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.state.ID != "" {
		return "", noTransfer
	}
	if !validFilename(name) {
		return "", errors.New("文件名不受支持")
	}
	f.state = fileStatus{ID: uuid.NewString(), Name: name, State: "reading"}
	f.wireID = f.state.ID
	if err := f.open(); err != nil {
		f.clear("无法创建临时文件")
		return "", errors.New(f.state.Message)
	}
	return f.state.ID, nil
}
func (f *FileTransfer) appendBlock(b []byte) error {
	if _, err := f.stage.Write(b); err != nil {
		f.abort("写入临时文件失败")
		return errors.New(f.state.Message)
	}
	f.checksum.Write(b)
	f.touch()
	return nil
}
func (f *FileTransfer) AppendBytes(id string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state.State != "reading" || id != f.state.ID {
		return noTransfer
	}
	if len(data) > fileBuffer {
		f.clear("文件数据块过大")
		return errors.New(f.state.Message)
	}
	if err := f.appendBlock(data); err != nil {
		return err
	}
	f.state.Size += int64(len(data))
	return nil
}
func (f *FileTransfer) Offer(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state.State != "reading" || id != f.state.ID {
		return noTransfer
	}
	f.state.State = "offered"
	f.touch()
	return f.transmit(filePacket{Op: "offer", Name: f.state.Name, Size: &f.state.Size, SHA: hex.EncodeToString(f.checksum.Sum(nil))})
}
func (f *FileTransfer) Accept(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state.State != "invited" || id != f.state.ID {
		return noTransfer
	}
	return f.accept()
}

func (f *FileTransfer) accept() error {
	if f.open() != nil {
		f.abort("无法创建临时文件")
		return errors.New(f.state.Message)
	}
	f.state.State = "receiving"
	return f.transmit(filePacket{Op: "accept"})
}
func (f *FileTransfer) Cancel(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != "" && id == f.state.ID {
		f.abort("已取消")
	}
}

// Only a fully verified transfer is readable by the local storage adapter.
func (f *FileTransfer) ReadBytes(id string, offset int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state.State != "verified" || id != f.state.ID || offset < 0 || offset > f.state.Size {
		return nil, noTransfer
	}
	return f.readAt(offset, fileBuffer)
}

// Saving reports actual writes to the local inbox. A slow copy can take
// longer than fileWait; only an advancing offset extends the sender's wait.
// Older senders don't request these messages. Saved remains the only commit.
func (f *FileTransfer) Saving(id string, written int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.auto || f.state.State != "verified" || f.state.ID != id || written <= f.state.Done || written >= f.state.Size {
		return
	}
	f.state.Done = written
	if !f.nextSaveReport.IsZero() && !time.Now().Before(f.nextSaveReport) {
		f.nextSaveReport = time.Now().Add(5 * time.Second)
		_ = f.emit(filePacket{Op: "saving", Offset: &written})
	}
}

func (f *FileTransfer) Saved(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state.State == "verified" && f.state.ID == id {
		if f.auto {
			_ = f.emit(filePacket{Op: "verified"})
			f.clear("已保存到下载目录的 Open Desktop 文件夹")
		} else {
			f.clear("已保存")
		}
	}
}

// SaveFailed releases the inbox slot without telling the sender it succeeded.
func (f *FileTransfer) SaveFailed(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.auto && f.state.State == "verified" && f.state.ID == id {
		f.abort("文件保存失败，请检查下载目录和可用空间")
	}
}
func (f *FileTransfer) readAt(offset, n int64) ([]byte, error) {
	data := make([]byte, min(n, f.state.Size-offset))
	if len(data) > 0 {
		read, err := f.stage.ReadAt(data, offset)
		if err != nil {
			return nil, err
		}
		if read != len(data) {
			return nil, io.ErrUnexpectedEOF
		}
	}
	return data, nil
}

// File chunks share the socket with the screen and input. Measure the
// spacing within a group of ACKs, not the round trip to a distant computer.
// Keep the wire format and the receiver's four-block bound unchanged.
type fileWindow struct {
	limit, acks int
	start       time.Time
}

func (w *fileWindow) acknowledge(now time.Time) {
	w.acks++
	if w.limit == 1 {
		// One outstanding block can't measure spacing. Occasionally try a pair.
		if w.acks >= 32 || now.Sub(w.start) >= 6*time.Second {
			w.limit, w.acks = 2, 0
		}
		return
	}
	if w.acks == 1 {
		w.start = now
	}
	if w.acks < w.limit {
		return
	}
	gap := now.Sub(w.start) / time.Duration(w.acks-1)
	w.acks = 0
	switch {
	case gap >= 80*time.Millisecond:
		w.limit, w.start = 1, now
	case gap <= 40*time.Millisecond:
		w.limit = 4
	default:
		w.limit = 2
	}
}

func (f *FileTransfer) pump() {
	for f.sent < f.state.Size && f.sent-f.state.Done < int64(f.window.limit)*fileBlock {
		data, err := f.readAt(f.sent, fileBlock)
		if err != nil {
			f.abort("读取临时文件失败")
			return
		}
		start := f.sent
		if f.transmit(filePacket{Op: "chunk", Offset: &start, Data: data}) != nil {
			return
		}
		f.sent += int64(len(data))
	}
	if f.state.Done == f.state.Size {
		f.state.State = "sent"
		_ = f.transmit(filePacket{Op: "end"})
	}
}

func (f *FileTransfer) Receive(body string) {
	if len(body) > maxBody {
		return
	}
	var p filePacket
	if json.Unmarshal([]byte(body), &p) != nil || p.Type != "file" {
		return
	}
	if id, err := uuid.Parse(p.ID); err != nil || id.String() != p.ID {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	if p.Op == "offer" {
		digest, err := hex.DecodeString(p.SHA)
		if f.state.ID != "" || !validFilename(p.Name) || p.Size == nil || *p.Size < 0 || err != nil ||
			len(digest) != sha256.Size || strings.ToLower(p.SHA) != p.SHA {
			_ = f.emit(filePacket{ID: p.ID, Op: "cancel"})
			return
		}
		// A stale local cancel/save must never apply to a reused wire ID.
		f.state = fileStatus{ID: uuid.NewString(), Name: p.Name, Size: *p.Size, State: "invited"}
		f.wireID = p.ID
		f.expected = p.SHA
		if f.auto {
			_ = f.accept()
		} else {
			f.touch()
		}
		return
	}
	if f.wireID != p.ID || f.state.State == "verified" || f.state.State == "reading" {
		return
	}
	if p.Op == "cancel" {
		f.clear("对方已取消传输")
		return
	}
	f.touch()
	switch f.state.State {
	case "offered":
		if p.Op == "accept" {
			f.state.State = "sending"
			f.window = fileWindow{limit: 2}
			f.pump()
			return
		}
	case "sending":
		if p.Op == "ack" && p.Offset != nil && *p.Offset <= f.sent &&
			*p.Offset == f.state.Done+min(fileBlock, f.state.Size-f.state.Done) {
			f.state.Done = *p.Offset
			f.window.acknowledge(time.Now())
			f.pump()
			return
		}
	case "sent":
		if p.Op == "verified" {
			f.clear("对方已接收并校验")
			return
		}
	case "receiving":
		remaining := f.state.Size - f.state.Done
		if p.Op == "chunk" && p.Offset != nil && *p.Offset == f.state.Done && len(p.Data) > 0 && int64(len(p.Data)) == min(fileBlock, remaining) {
			if f.appendBlock(p.Data) != nil {
				return
			}
			f.state.Done += int64(len(p.Data))
			_ = f.transmit(filePacket{Op: "ack", Offset: &f.state.Done})
			return
		}
		if p.Op == "end" && remaining == 0 {
			if hex.EncodeToString(f.checksum.Sum(nil)) != f.expected {
				f.abort("校验失败，已丢弃")
				return
			}
			f.timer.Stop()
			f.timer = nil
			f.state.State = "verified"
			if f.auto {
				f.state.Done = 0
				if p.TrackSave {
					f.nextSaveReport = time.Now().Add(5 * time.Second)
				}
			} else {
				_ = f.emit(filePacket{Op: "verified"})
			}
			return
		}
	}
	f.abort("文件传输次序错误，已中止")
}
