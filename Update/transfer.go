package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Only resume a partial transfer within the same signed download. The caller
// feeds this reader to CopyPackage once, so one size bound and digest cover
// all responses. No partial file is trusted across runs.
type packageStream struct {
	ctx       context.Context
	client    client
	server    string
	manifest  Manifest
	body      io.ReadCloser
	cancel    context.CancelFunc
	idle      *time.Timer
	offset    int64
	retries   int
	streak    int
	requestAt int64
	resumable bool
	progress  func(int64)
}

const (
	packageIdle    = 30 * time.Second
	maxConsecutive = 2
	maxHandover    = 5
	maxResumes     = 8
	healthySegment = 4 << 20
)

// ErrWithdrawn invalidates just this signed offer, not the account.
var ErrWithdrawn = errors.New("此版本已下架或不可用，请重新检查更新")

// Only network interruptions and transient HTTP responses can be replayed.
// Retry-After is a lower bound: return control to the user for long waits.
type temporary struct {
	error
	after time.Duration
}

func busyError(header string) error {
	busy := errors.New("更新服务繁忙，请稍后重试")
	var delay time.Duration
	if header != "" {
		if seconds, err := strconv.ParseUint(header, 10, 32); err == nil {
			delay = time.Duration(seconds) * time.Second
		} else if date, err := http.ParseTime(header); err == nil {
			delay = time.Until(date)
		} else {
			return busy
		}
	}
	if delay > 5*time.Second {
		return busy
	}
	return temporary{busy, delay}
}

func waitRetry(ctx context.Context, attempt int, after time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(max(after, time.Duration(attempt)*time.Second)):
		return ctx.Err() == nil
	}
}

func (s *packageStream) close() {
	s.idle.Stop()
	s.cancel()
	if s.body != nil {
		s.body.Close()
		s.body = nil
	}
}

// A productive range can recover the short retry budget, never the overall
// limit. Repeated 503s and tiny fragments still stop after two retries.
func (s *packageStream) canRetry(limit int) bool {
	return s.streak < limit && s.retries < maxResumes
}

func (s *packageStream) backoff(after time.Duration) bool {
	s.retries++
	s.streak++
	return waitRetry(s.ctx, s.streak, after)
}

func (s *packageStream) open() error {
	started := time.Now()
	for {
		err := s.request()
		retry, ok := err.(temporary)
		if !ok {
			return err
		}
		// A network change can reject connections for several seconds. Give a
		// useful, resumable prefix time to survive it, but don't extend slow
		// timeouts, server throttling or the total budget.
		limit := maxConsecutive
		if retry.error == updateUnavailable && s.resumable && s.offset >= healthySegment && time.Since(started) < 15*time.Second {
			limit = maxHandover
		}
		if !s.canRetry(limit) {
			return err
		}
		if !s.backoff(retry.after) {
			return s.ctx.Err()
		}
	}
}

func (s *packageStream) request() error {
	attempt, cancel := context.WithCancel(s.ctx)
	s.cancel = cancel
	s.idle = time.AfterFunc(packageIdle, cancel)
	m := s.manifest
	resp, err := s.client.get(attempt, s.server, "/"+m.SHA256, s.offset)
	if err != nil {
		s.close()
		return err
	}
	s.body = resp.Body
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		s.close()
		return ErrWithdrawn
	}
	same := resp.Header.Get("ETag") == strconv.Quote(m.SHA256)
	if s.offset == 0 {
		if resp.StatusCode != http.StatusOK {
			s.close()
			return errors.New("此安装包暂时无法下载，请稍后重试")
		}
		s.resumable = same && strings.EqualFold(resp.Header.Get("Accept-Ranges"), "bytes")
	} else {
		expected := fmt.Sprintf("bytes %d-%d/%d", s.offset, m.Size-1, m.Size)
		if resp.StatusCode != http.StatusPartialContent || !same || resp.Header.Get("Content-Range") != expected {
			s.close()
			return errors.New("续传未能确认同一安装包，请重新下载")
		}
	}
	if resp.ContentLength >= 0 && resp.ContentLength != m.Size-s.offset {
		s.close()
		return errors.New("安装包长度不匹配")
	}
	s.requestAt = s.offset
	s.idle.Reset(packageIdle)
	return nil
}

func (s *packageStream) Read(dst []byte) (int, error) {
	for {
		if err := s.ctx.Err(); err != nil {
			return 0, err
		}
		if s.body == nil {
			if !s.backoff(0) {
				return 0, s.ctx.Err()
			}
			if err := s.open(); err != nil {
				return 0, err
			}
		}
		n, err := s.body.Read(dst)
		if n > 0 {
			s.offset += int64(n)
			if s.progress != nil {
				s.progress(min(s.offset, s.manifest.Size))
			}
			s.idle.Reset(packageIdle)
		}
		if err == nil || (s.offset > 0 && !s.resumable) || s.offset >= s.manifest.Size || s.ctx.Err() != nil {
			return n, err
		}
		if s.offset-s.requestAt >= healthySegment {
			s.streak = 0
		}
		if !s.canRetry(maxConsecutive) {
			return n, err
		}
		// An EOF is premature if the signed length has not been reached.
		// Pass any bytes already received to the digest before reconnecting.
		s.close()
		if n > 0 {
			return n, nil
		}
	}
}
