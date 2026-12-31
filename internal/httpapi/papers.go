package httpapi

import (
	"fmt"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// ---------- 公开试卷库接口（供教师机拉取） ----------

func (s *Server) publicPapers(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListPapers()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, map[string]any{"papers": list})
}

func (s *Server) publicPaperDownload(w http.ResponseWriter, r *http.Request) {
	p, data, err := s.svc.GetPaper(chi.URLParam(r, "id"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	name := p.Filename
	if name == "" {
		name = p.Title
	}
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// ---------- 管理端试卷库接口 ----------

func (s *Server) adminListPapers(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListPapers()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminUploadPaper(w http.ResponseWriter, r *http.Request) {
	const maxSize = 60 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+2<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "试卷文件过大（最大 60 MB）或格式错误")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择要上传的试卷文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取文件失败")
		return
	}
	if len(data) > maxSize {
		fail(w, http.StatusBadRequest, 40001, "试卷文件不能超过 60 MB")
		return
	}
	p, err := s.svc.CreatePaper(hdr.Filename, data)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, p)
}

func (s *Server) adminDeletePaper(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeletePaper(chi.URLParam(r, "id")); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}
