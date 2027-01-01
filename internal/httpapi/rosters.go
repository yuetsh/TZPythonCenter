package httpapi

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"tzpythoncenter/internal/service"

	"github.com/go-chi/chi/v5"
)

// ---------- 公开名单库接口（供教师机拉取） ----------

// publicRosters 按学校返回名单库列表：教师机必须带上本机学校；学生名单只返回本校的，教师名单为全局共享。
func (s *Server) publicRosters(w http.ResponseWriter, r *http.Request) {
	school := strings.TrimSpace(r.URL.Query().Get("school"))
	if school == "" {
		fail(w, http.StatusBadRequest, 40001, "缺少 school 参数，请先在教师机设置本机学校")
		return
	}
	list, err := s.svc.ListRosters(school, r.URL.Query().Get("kind"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, map[string]any{"rosters": list})
}

func (s *Server) publicRosterDownload(w http.ResponseWriter, r *http.Request) {
	roster, data, err := s.svc.GetRoster(chi.URLParam(r, "id"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	name := roster.Filename
	if name == "" {
		name = roster.Title
	}
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// ---------- 管理端名单库接口 ----------

func (s *Server) adminListRosters(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListRosters(r.URL.Query().Get("school"), r.URL.Query().Get("kind"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminListRosterEntries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.svc.ListRosterEntries(q.Get("school"), q.Get("kind"), q.Get("q"))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminCreateRosterEntry(w http.ResponseWriter, r *http.Request) {
	var in service.RosterEntryInput
	if err := readJSON(r, 1<<20, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.CreateRosterEntry(in)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, e)
}

func rosterEntryID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(chi.URLParam(r, "id")), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, 40001, "名单记录 ID 无效")
		return 0, false
	}
	return id, true
}

func (s *Server) adminUpdateRosterEntry(w http.ResponseWriter, r *http.Request) {
	id, okID := rosterEntryID(w, r)
	if !okID {
		return
	}
	var in service.RosterEntryInput
	if err := readJSON(r, 1<<20, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	e, err := s.svc.UpdateRosterEntry(id, in)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, e)
}

func (s *Server) adminDeleteRosterEntry(w http.ResponseWriter, r *http.Request) {
	id, okID := rosterEntryID(w, r)
	if !okID {
		return
	}
	if err := s.svc.DeleteRosterEntry(id); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) adminBatchDeleteRosterEntries(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(r, 1<<20, &in); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	deleted, err := s.svc.DeleteRosterEntries(in.IDs)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, map[string]any{"deleted": deleted})
}

func (s *Server) adminStudentReportStatus(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListStudentReportStatus()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminUploadRoster(w http.ResponseWriter, r *http.Request) {
	const maxSize = 10 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+2<<20)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		fail(w, http.StatusBadRequest, 40001, "名单文件过大（最大 10 MB）或格式错误")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "请选择要上传的名单文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40001, "读取文件失败")
		return
	}
	if len(data) > maxSize {
		fail(w, http.StatusBadRequest, 40001, "名单文件不能超过 10 MB")
		return
	}
	roster, err := s.svc.CreateRoster(r.FormValue("school"), r.FormValue("kind"), hdr.Filename, data)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, roster)
}

func (s *Server) adminDeleteRoster(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteRoster(chi.URLParam(r, "id")); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}
