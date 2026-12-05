package ledger

import (
	"local/ledger/internal/pixiucore"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"
)

func attachmentQuery(r *http.Request) pixiucore.AttachmentQuery {
	v := r.URL.Query()
	read := func(key string, fallback int) int {
		if !v.Has(key) {
			return fallback
		}
		n, e := strconv.Atoi(v.Get(key))
		if e != nil {
			return -1
		}
		return n
	}
	return pixiucore.AttachmentQuery{Search: v.Get("search"), Start: v.Get("start"), End: v.Get("end"), Availability: v.Get("availability"), Media: v.Get("media"), Sort: v.Get("sort"), Limit: read("limit", 20), Offset: read("offset", 0), ETag: v.Get("etag")}
}

func (s *Server) nativeAttachmentWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	result, e := store.AttachmentWorkspace(r.Context(), attachmentQuery(r))
	if e != nil {
		depositError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, 200, result)
}

func (s *Server) nativeExportAttachmentWorkspace(w http.ResponseWriter, r *http.Request, u *identity) {
	store := s.productStore(w, r, u, false)
	if store == nil {
		return
	}
	file, e := os.CreateTemp("", "richme-attachments-*.zip")
	if e != nil {
		problem(w, 500, "无法创建附件下载文件")
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if e = store.ExportAttachmentWorkspace(r.Context(), attachmentQuery(r), file); e != nil {
		depositError(w, e)
		return
	}
	if _, e = file.Seek(0, 0); e != nil {
		problem(w, 500, "无法读取附件下载文件")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "RICHME-附件.zip"}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "RICHME-附件.zip", time.Time{}, file)
}
