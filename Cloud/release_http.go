package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"spark-sharkode/Update"
)

func (a *console) upload(w http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()
	version := query.Get("version")
	if _, err := update.Number(version); err != nil {
		fail(w, http.StatusBadRequest, "请填写版本号，例如 0.1.1")
		return
	}
	r := a.releases
	select {
	case r.uploading <- struct{}{}:
		defer func() { <-r.uploading }()
	default:
		fail(w, 409, "已有发布任务进行中")
		return
	}
	setUploadTimeout(w)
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
	m, e := r.readManifest(meta)
	if errors.Is(e, conflict) {
		fail(w, http.StatusConflict, e.Error())
		return
	}
	if e != nil {
		fail(w, 400, e.Error())
		return
	}
	// Compare the operator's input with the signed data before staging bytes.
	// The supplied version never overrides any field of the signed manifest.
	if version != m.Version {
		fail(w, http.StatusBadRequest, "填写的版本号与签名清单不一致")
		return
	}
	if target := query.Get("target"); target != "" && target != m.Target {
		fail(w, http.StatusBadRequest, "在线更新清单与所选系统不一致")
		return
	}
	tmp := ""
	if m.Size > 0 {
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
	w.WriteHeader(204)
}

func (a *console) withdraw(w http.ResponseWriter, req *http.Request) {
	target, version := req.PathValue("target"), req.PathValue("version")
	err := a.releases.withdraw(target, version)
	if errors.Is(err, staleRelease) {
		fail(w, 409, err.Error())
		return
	}
	if err != nil {
		fail(w, 500, "下架失败")
		return
	}
	w.WriteHeader(204)
}

func setUploadTimeout(w http.ResponseWriter) {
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
	// A link from the admin page must never download a newer manifest
	// alongside the selected version's installer. Match the signer's JSON format.
	if version := req.PathValue("version"); version != "" {
		if !ok || !item.Live || item.Manifest.Version != version {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+item.Manifest.Filename()+`.json"`)
		w.Header().Set("Content-Type", "application/json")
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(item.Manifest)
		return
	}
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
	// Don't spend a client's resume attempt just because a slow but healthy
	// response crossed the shorter admin upload deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(update.DownloadTimeout + time.Minute))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+m.Filename()+`"`)
	w.Header().Set("ETag", `"`+m.SHA256+`"`)
	http.ServeContent(w, req, m.Filename(), item.Published, f)
}
