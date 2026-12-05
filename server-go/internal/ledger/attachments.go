package ledger

import (
	"io"
	"local/ledger/internal/pixiucore"
	"mime"
	"net/http"
	"strconv"
)

func (s *Server) nativeListAttachments(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	data, e := store.Attachments(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 500, "无法读取附件")
		return
	}
	response(w, 200, data)
}
func (s *Server) nativeAddAttachment(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, pixiucore.MaxAttachmentBytes+(1<<20))
	if e = r.ParseMultipartForm(pixiucore.MaxAttachmentBytes + (1 << 20)); e != nil {
		problem(w, 400, "附件格式无效或超过 10 MB")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, e := r.FormFile("file")
	if e != nil {
		problem(w, 400, "请选择附件")
		return
	}
	defer file.Close()
	data, e := io.ReadAll(io.LimitReader(file, pixiucore.MaxAttachmentBytes+1))
	if e != nil || len(data) > pixiucore.MaxAttachmentBytes {
		problem(w, 413, "附件超过 10 MB")
		return
	}
	id, e := store.AddAttachment(r.Context(), r.PathValue("key"), header.Filename, data, u.ID, r.FormValue("request_id"))
	if e != nil {
		problem(w, 400, e.Error())
		return
	}
	response(w, 201, map[string]string{"id": id})
}
func (s *Server) nativeAttachment(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "") {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	name, contentType, data, e := store.Attachment(r.Context(), r.PathValue("key"))
	if e != nil {
		problem(w, 404, e.Error())
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}
func (s *Server) nativeDeleteAttachment(w http.ResponseWriter, r *http.Request, u *identity) {
	if !authorize(w, s.DB, r.PathValue("book"), u, "write") {
		return
	}
	var body struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &body) {
		return
	}
	store, e := s.nativeStore(r.PathValue("book"))
	if e != nil {
		problem(w, 404, "账本不存在")
		return
	}
	if e = store.DeleteCatalog(r.Context(), "Annex", r.PathValue("key"), u.ID, body.Revision); e != nil {
		problem(w, 409, e.Error())
		return
	}
	response(w, 200, map[string]bool{"ok": true})
}
