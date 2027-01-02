package httpapi

import (
	"fmt"
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"

	"tzpythoncenter/internal/service"
)

// ---------- 机房试卷库接口（供教师机拉取） ----------

func (s *Server) publicPapers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, err := s.svc.AuthenticateReport(r.Header.Get("Authorization"), "", nil); err != nil {
		s.respondErr(w, err)
		return
	}

	list, err := s.svc.ListPublicPapers()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, map[string]any{"papers": list})
}

// publicPaperDownload 下载教师机版，剔除标准答案和隐藏用例。
func (s *Server) publicPaperDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, err := s.svc.AuthenticateReport(r.Header.Get("Authorization"), "", nil); err != nil {
		s.respondErr(w, err)
		return
	}

	s.paperDownload(w, r, false)
}

// adminPaperDownload 管理端下载：保留完整试卷内容（含正确答案）。
func (s *Server) adminPaperDownload(w http.ResponseWriter, r *http.Request) {
	s.paperDownload(w, r, true)
}

func (s *Server) paperDownload(w http.ResponseWriter, r *http.Request, includeAnswers bool) {
	p, data, filename, err := s.svc.GetPaperFile(chi.URLParam(r, "id"), includeAnswers)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	w.Header().Set("X-Paper-Updated-At", p.UpdatedAt)
	if p.Version != "" {
		w.Header().Set("X-Paper-Version", p.Version)
	}
	name := filename
	if name == "" {
		name = p.Filename
	}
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

// publicPaperAnswers 供教师机考后凭上报令牌获取试卷答案用于本地判分。
func (s *Server) publicPaperAnswers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if _, err := s.svc.AuthenticateReport(r.Header.Get("Authorization"), "", nil); err != nil {
		s.respondErr(w, err)
		return
	}
	answers, err := s.svc.PaperAnswersForVersion(chi.URLParam(r, "id"), r.URL.Query().Get("version"), r.URL.Query().Get("updated_at"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, answers)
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

func (s *Server) adminGetPaperDoc(w http.ResponseWriter, r *http.Request) {
	doc, err := s.svc.GetPaperDoc(chi.URLParam(r, "id"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, doc)
}

func (s *Server) adminSavePaperDoc(w http.ResponseWriter, r *http.Request) {
	var in service.PaperDocInput
	if err := readJSON(r, 64<<20, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	doc, err := s.svc.SavePaperDoc(in)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, doc)
}

func (s *Server) adminPaperImage(w http.ResponseWriter, r *http.Request) {
	mimeType, data, err := s.svc.GetPaperImage(chi.URLParam(r, "id"), chi.URLParam(r, "name"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

// adminUploadPaperImage 供富文本编辑器上传题干图片：校验后返回 data URI，保存试卷时转存为试卷图片。
func (s *Server) adminUploadPaperImage(w http.ResponseWriter, r *http.Request) {
	const maxImg = 5 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxImg+1<<20)
	if err := r.ParseMultipartForm(maxImg + 1<<20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "图片过大（最大 5 MB）或格式错误")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择图片文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxImg+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取图片失败")
		return
	}
	if len(data) > maxImg {
		fail(w, http.StatusBadRequest, 40001, "图片不能超过 5 MB")
		return
	}
	url, err := s.svc.UploadPaperImage(data)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, map[string]string{"url": url})
}

func (s *Server) adminSetPaperPublic(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Public *bool `json:"public"`
	}
	if err := readJSON(r, 1<<20, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if in.Public == nil {
		fail(w, http.StatusBadRequest, 40001, "缺少 public 参数")
		return
	}
	id := chi.URLParam(r, "id")
	if err := s.svc.SetPaperPublic(id, *in.Public); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, map[string]any{"id": id, "public": *in.Public})
}

func (s *Server) adminSetPaperAnswersReleased(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Released *bool `json:"released"`
	}
	if err := readJSON(r, 1<<20, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if in.Released == nil {
		fail(w, http.StatusBadRequest, 40001, "缺少 released 参数")
		return
	}
	id := chi.URLParam(r, "id")
	if err := s.svc.SetPaperAnswersReleased(id, *in.Released); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, map[string]any{"id": id, "answers_released": *in.Released})
}

func (s *Server) adminDeletePaper(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeletePaper(chi.URLParam(r, "id")); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}
