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
	attempts  int
	resumable bool
	progress  func(int64)
}

const (
	packageIdle = 30 * time.Second
	maxResumes  = 2
)

func (s *packageStream) close() {
	s.idle.Stop()
	s.cancel()
	if s.body != nil {
		s.body.Close()
		s.body = nil
	}
}

func (s *packageStream) open() error {
	attempt, cancel := context.WithCancel(s.ctx)
	s.cancel = cancel
	s.idle = time.AfterFunc(packageIdle, cancel)
	m := s.manifest
	resp, err := s.client.get(attempt, s.server, "/"+m.SHA256, 0, s.offset)
	if err != nil {
		s.close()
		return err
	}
	s.body = resp.Body
	if resp.Header.Get("Retry-After") == "" && (resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 504) {
		s.close()
		return updateUnavailable
	}
	same := resp.Header.Get("ETag") == strconv.Quote(m.SHA256)
	if s.offset == 0 {
		if resp.StatusCode != http.StatusOK {
			s.close()
			return errors.New("此版本已下架或不可用，请重新检查更新")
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
	s.idle.Reset(packageIdle)
	return nil
}

func (s *packageStream) Read(dst []byte) (int, error) {
	for {
		if err := s.ctx.Err(); err != nil {
			return 0, err
		}
		if s.body == nil {
			s.attempts++
			select {
			case <-s.ctx.Done():
				return 0, s.ctx.Err()
			case <-time.After(time.Duration(s.attempts) * time.Second):
			}
			if err := s.open(); err != nil {
				if errors.Is(err, updateUnavailable) && s.attempts < maxResumes {
					continue
				}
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
		if err == nil || !s.resumable || s.offset == 0 || s.offset >= s.manifest.Size || s.attempts >= maxResumes || s.ctx.Err() != nil {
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
