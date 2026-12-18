package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"spark-sharkode/Update"
)

type release struct {
	Manifest  update.Manifest `json:"manifest"`
	Live      bool            `json:"live"`
	Published time.Time       `json:"published"`
}

type repository struct {
	dir       string
	key       ed25519.PublicKey
	mu        sync.RWMutex
	byTarget  map[string]release
	uploading chan struct{}
}

func (r *repository) object(m update.Manifest) string {
	return filepath.Join(r.dir, m.Target+"-"+m.SHA256+".bin")
}
func newRepository(dir string, key ed25519.PublicKey) (*repository, error) {
	if len(key) != ed25519.PublicKeySize || dir == "" {
		return nil, errors.New("invalid publisher public key or release directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	r := &repository{dir: dir, key: key, byTarget: map[string]release{}, uploading: make(chan struct{}, 1)}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		target, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !update.ValidTarget(target) {
			continue
		}
		info, e := entry.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > update.MaxManifest+1024 {
			return nil, fmt.Errorf("invalid release index: %s", target)
		}
		b, e := os.ReadFile(filepath.Join(dir, entry.Name()))
		var item release
		if e != nil || json.Unmarshal(b, &item) != nil || item.Manifest.Target != target || item.Manifest.Verify(key) != nil {
			return nil, fmt.Errorf("invalid release signature: %s", target)
		}
		if item.Live && item.Manifest.Size != 0 {
			path := r.object(item.Manifest)
			fi, e := os.Lstat(path)
			if e != nil || !fi.Mode().IsRegular() || fi.Size() != item.Manifest.Size {
				return nil, fmt.Errorf("missing or damaged release: %s", target)
			}
			f, e := os.Open(path)
			if e != nil {
				return nil, e
			}
			e = item.Manifest.CopyPackage(io.Discard, f)
			f.Close()
			if e != nil {
				return nil, fmt.Errorf("release integrity check failed: %s", target)
			}
		}
		r.byTarget[target] = item
	}
	return r, nil
}

func (r *repository) list() []release {
	r.mu.RLock()
	defer r.mu.RUnlock()
	items := make([]release, 0, len(r.byTarget))
	for _, v := range r.byTarget {
		items = append(items, v)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Published.After(items[j].Published) })
	return items
}

// The rename commits the metadata only after the content object exists on disk.
// Readers that already opened an older file can finish without holding this lock.
func (r *repository) commit(item release) error {
	f, err := os.CreateTemp(r.dir, ".index-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(item); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(r.dir, item.Manifest.Target+".json")); err != nil {
		return err
	}
	r.byTarget[item.Manifest.Target] = item
	return nil
}

var (
	conflict              = errors.New("版本已变更，不能用旧版本或同版本的不同内容覆盖")
	staleRelease          = errors.New("发布记录已更新，请刷新")
	releaseDirUnavailable = errors.New("发布目录不可写")
)

// Stage outside the index lock. The caller discards the temporary file if the
// rest of the multipart request is invalid or publication fails.
func (r *repository) stagePackage(m update.Manifest, src io.Reader) (string, error) {
	f, err := os.CreateTemp(r.dir, ".upload-*")
	if err != nil {
		return "", releaseDirUnavailable
	}
	err = m.CopyPackage(f, src)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Called with r.mu held. A withdrawn version can be re-listed only
// with its original signed manifest. Recheck after staging as well.
func (r *repository) conflicts(m update.Manifest) bool {
	old, ok := r.byTarget[m.Target]
	if !ok {
		return false
	}
	before, _ := update.Number(old.Manifest.Version)
	after, _ := update.Number(m.Version)
	return before > after || before == after && (old.Live || old.Manifest != m)
}

func (r *repository) publish(ctx context.Context, m update.Manifest, tmp string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// An upload may have been cancelled after staging, including while
	// queued behind another metadata change. Do not begin a new commit.
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.conflicts(m) {
		return conflict
	}
	old, ok := r.byTarget[m.Target]
	if m.Size > 0 {
		if err := os.Rename(tmp, r.object(m)); err != nil {
			return err
		}
	}
	if e := r.commit(release{m, true, time.Now().UTC()}); e != nil {
		if m.Size > 0 && (!ok || old.Manifest.SHA256 != m.SHA256) {
			os.Remove(r.object(m))
		}
		return e
	}
	if ok && old.Manifest.Size > 0 && old.Manifest.SHA256 != m.SHA256 {
		os.Remove(r.object(old.Manifest))
	}
	return nil
}

func (r *repository) withdraw(target, version string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.byTarget[target]
	if !ok || !item.Live || item.Manifest.Version != version {
		return staleRelease
	}
	item.Live = false
	if err := r.commit(item); err != nil {
		return err
	}
	if item.Manifest.Size > 0 {
		os.Remove(r.object(item.Manifest))
	}
	return nil
}

func (a *console) upload(w http.ResponseWriter, req *http.Request) {
	r := a.releases
	select {
	case r.uploading <- struct{}{}:
		defer func() { <-r.uploading }()
	default:
		fail(w, 409, "已有发布任务进行中")
		return
	}
	setTransferTimeout(w)
	req.Body = http.MaxBytesReader(w, req.Body, update.MaxPackage+(128<<10))
	stream, e := req.MultipartReader()
	if e != nil {
		fail(w, 400, "请提交清单与安装包")
		return
	}
	meta, e := stream.NextPart()
	if e != nil || meta.FormName() != "manifest" {
		fail(w, 400, "请先选择签名清单")
		return
	}
	m, e := update.Decode(meta, r.key)
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	// Reject known conflicts after checking the signature, before opening
	// a temporary file or streaming potentially hundreds of MiB to disk.
	r.mu.RLock()
	blocked := r.conflicts(m)
	r.mu.RUnlock()
	if blocked {
		fail(w, http.StatusConflict, conflict.Error())
		return
	}
	tmp := ""
	if m.Target != "ios" {
		pkg, e := stream.NextPart()
		if e != nil || pkg.FormName() != "package" {
			fail(w, 400, "此平台需要安装包")
			return
		}
		tmp, e = r.stagePackage(m, pkg)
		if errors.Is(e, releaseDirUnavailable) {
			fail(w, 500, e.Error())
			return
		}
		if e != nil {
			fail(w, 400, "安装包与清单不符，或存储空间不足")
			return
		}
		defer os.Remove(tmp)
	}
	if _, e := stream.NextPart(); e != io.EOF {
		fail(w, 400, "多余的文件或未完成的请求")
		return
	}
	if e = r.publish(req.Context(), m, tmp); errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
		fail(w, http.StatusRequestTimeout, "上传已中止，请重新提交")
		return
	} else if errors.Is(e, conflict) {
		fail(w, 409, e.Error())
		return
	} else if e != nil {
		log.Printf("release metadata: %v", e)
		fail(w, 500, "版本保存失败")
		return
	}
	a.record(req, auditEvent{Action: "publish", Release: m.Target + " · " + m.Version})
	w.WriteHeader(204)
}

func (a *console) withdraw(w http.ResponseWriter, req *http.Request) {
	err := a.releases.withdraw(req.PathValue("target"), req.PathValue("version"))
	if errors.Is(err, staleRelease) {
		fail(w, 409, err.Error())
		return
	}
	if err != nil {
		fail(w, 500, "下架失败")
		return
	}
	a.record(req, auditEvent{Action: "withdraw", Release: req.PathValue("target") + " · " + req.PathValue("version")})
	w.WriteHeader(204)
}

func setTransferTimeout(w http.ResponseWriter) {
	ctrl := http.NewResponseController(w)
	until := time.Now().Add(13 * time.Minute)
	_ = ctrl.SetReadDeadline(until)
	_ = ctrl.SetWriteDeadline(until)
}

func (r *repository) latest(w http.ResponseWriter, req *http.Request) {
	target := req.PathValue("target")
	if !update.ValidTarget(target) {
		w.WriteHeader(404)
		return
	}
	r.mu.RLock()
	item, ok := r.byTarget[target]
	r.mu.RUnlock()
	if !ok || !item.Live {
		w.WriteHeader(204)
		return
	}
	respond(w, item.Manifest)
}
func (r *repository) file(w http.ResponseWriter, req *http.Request) {
	r.mu.RLock()
	item, ok := r.byTarget[req.PathValue("target")]
	m := item.Manifest
	if !ok || !item.Live || m.Size <= 0 || req.PathValue("sum") != m.SHA256 {
		r.mu.RUnlock()
		w.WriteHeader(404)
		return
	}
	f, e := os.Open(r.object(m))
	r.mu.RUnlock()
	if e != nil {
		w.WriteHeader(404)
		return
	}
	defer f.Close()
	setTransferTimeout(w)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+m.Filename()+`"`)
	w.Header().Set("ETag", `"`+m.SHA256+`"`)
	http.ServeContent(w, req, m.Filename(), item.Published, f)
}
