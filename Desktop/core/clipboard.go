package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"spark-sharkode/Session"
)

const maxClipText = 16 << 10

type nativeClipboard interface {
	sequence() uint32
	read() (string, bool)
	write(string) bool
}

func validClip(s string) bool {
	return len(s) > 0 && len(s) <= maxClipText && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && !strings.Contains(strings.ToLower(s), "spark-sharkode://")
}

// The OS clipboard is global. Allow only one explicitly approved session at
// a time. Snapshot the sequence when BOTH sides arm; never pull old contents.
type clipHub struct {
	mu          sync.Mutex
	system      nativeClipboard
	owner       *session.Link
	stop        chan struct{}
	peerEnabled bool
	seq         uint32
	last        [32]byte
}

func (c *clipHub) enabled(l *session.Link) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return l != nil && c.owner == l
}
func (c *clipHub) enable(l *session.Link) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.system == nil || l == nil || c.owner != nil && c.owner != l {
		return false
	}
	if c.owner == l {
		return true
	}
	c.owner = l
	c.stop = make(chan struct{})
	go c.watch(l, c.stop)
	return true
}
func (c *clipHub) disable(l *session.Link) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l == nil || c.owner != l {
		return
	}
	close(c.stop)
	c.owner = nil
	c.stop = nil
	c.peerEnabled = false
	c.last = [32]byte{}
}
func (c *clipHub) peer(l *session.Link, on bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owner != l || l == nil {
		return false
	}
	if on && !c.peerEnabled {
		c.seq = c.system.sequence()
	}
	c.peerEnabled = on
	return on
}
func (c *clipHub) receive(l *session.Link, s string) {
	if !validClip(s) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owner != l || !c.peerEnabled {
		return
	}
	if c.system.write(s) {
		c.seq = c.system.sequence()
		c.last = sha256.Sum256([]byte(s))
	}
}
func (c *clipHub) next(l *session.Link) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owner != l || !c.peerEnabled {
		return ""
	}
	seq := c.system.sequence()
	if seq == 0 || seq == c.seq {
		return ""
	}
	value, ok := c.system.read()
	if !ok {
		return ""
	}
	c.seq = seq
	if !validClip(value) {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	if sum == c.last {
		return ""
	}
	c.last = sum
	return value
}
func (c *clipHub) watch(l *session.Link, stop <-chan struct{}) {
	tick := time.NewTicker(450 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			if value := c.next(l); value != "" {
				select {
				case <-stop:
					return
				default:
				}
				raw, _ := json.Marshal(object{"type": "clipText", "text": value})
				if len(raw) < 65000 && l.Send("aux", string(raw), nil) != nil {
					return
				}
			}
		}
	}
}
