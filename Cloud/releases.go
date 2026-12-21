package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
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
	conflict              = errors.New("该版本已在架，或与下架前的签名清单不一致")
	staleRelease          = errors.New("发布记录已更新，请刷新")
	releaseDirUnavailable = errors.New("发布目录不可写")
)

// Reject a known conflict before receiving the large package. Publication
// rechecks the index under the write lock after staging.
func (r *repository) readManifest(src io.Reader) (update.Manifest, error) {
	m, err := update.Decode(src, r.key)
	if err != nil {
		return m, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.conflicts(m) {
		return m, conflict
	}
	return m, nil
}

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
	return ok && old.Manifest.Version == m.Version && (old.Live || old.Manifest != m)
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
	old := r.byTarget[m.Target]
	// A withdrawn index no longer owns a binary, even on a same-version relist.
	shared := old.Live && old.Manifest.SHA256 == m.SHA256
	if m.Size > 0 {
		if err := os.Rename(tmp, r.object(m)); err != nil {
			return err
		}
	}
	if e := r.commit(release{m, true, time.Now().UTC()}); e != nil {
		if m.Size > 0 && !shared {
			os.Remove(r.object(m))
		}
		return e
	}
	if m.Size > 0 {
		r.prunePackages(m)
	}
	return nil
}

// Called under the publication lock, only after the new index is committed.
// Sweep only this target's content objects, including leftovers from a previous
// interrupted cleanup. A new version may still reference exactly the same bytes.
func (r *repository) prunePackages(current update.Manifest) {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		log.Printf("release cleanup: %v", err)
		return
	}
	keep := filepath.Base(r.object(current))
	for _, entry := range entries {
		name := entry.Name()
		if name == keep || !entry.Type().IsRegular() {
			continue
		}
		suffix, ok := strings.CutPrefix(name, current.Target+"-")
		if !ok {
			continue
		}
		sum, ok := strings.CutSuffix(suffix, ".bin")
		if !ok || len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
			continue
		}
		if err := os.Remove(filepath.Join(r.dir, name)); err != nil && !os.IsNotExist(err) {
			log.Printf("release cleanup: %v", err)
		}
	}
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
