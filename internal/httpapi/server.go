package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"tzpythoncenter/internal/auth"
	"tzpythoncenter/internal/service"
)

const (
	adminCookie = "sid_admin"
	adminTTL    = 12 * time.Hour
	maxBodySize = 32 << 20 // 上报请求最大 32 MB
	// 全局限流：正常上报是手动触发、按场次分批，1200 次/分钟足够；防止异常刷请求。
	reportRateLimitPerMinute = 1200
)

type ctxKey string

const (
	ctxSubject ctxKey = "subject"
	ctxToken   ctxKey = "token"
)

type Server struct {
	svc     *service.Service
	appName string
	webFS   fs.FS
	handler http.Handler

	loginMu    sync.Mutex
	loginFails map[string]*loginFail

	reportMu    sync.Mutex
	reportStart time.Time
	reportHits  int
}

type loginFail struct {
	count       int
	windowStart time.Time
	lockedUntil time.Time
}

func New(svc *service.Service, appName string, webFS fs.FS) *Server {
	s := &Server{svc: svc, appName: appName, webFS: webFS, loginFails: map[string]*loginFail{}}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.GetHead)
	r.Use(s.originCheck)

	// 教师机上报入口
	r.Post("/api/report", s.handleReport)
	r.Post("/api/v1/report", s.handleReport)
	r.Get("/api/health", s.health)
	r.Get("/api/directory", s.directory)
	r.Get("/api/papers", s.publicPapers)
	r.Get("/api/papers/{id}/download", s.publicPaperDownload)
	r.Get("/api/papers/{id}/answers", s.publicPaperAnswers)
	r.Get("/api/rosters", s.publicRosters)
	r.Get("/api/rosters/{id}/download", s.publicRosterDownload)
	r.Post("/api/rooms/bind", s.publicBindRoom)
	r.Post("/api/rooms/unbind", s.publicUnbindRoom)

	r.Route("/api/admin", func(r chi.Router) {
		r.Post("/login", s.adminLogin)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAdmin)
			r.Post("/logout", s.adminLogout)
			r.Get("/me", s.adminMe)
			r.Post("/password", s.adminChangePassword)
			r.Get("/info", s.adminInfo)
			r.Get("/rooms", s.adminRooms)
			r.Get("/schools", s.adminListSchools)
			r.Post("/schools", s.adminCreateSchool)
			r.Put("/schools/{name}", s.adminRenameSchool)
			r.Delete("/schools/{name}", s.adminDeleteSchool)
			r.Get("/exams", s.adminExams)
			r.Get("/submissions", s.adminListSubmissions)
			r.Get("/submissions/{id}", s.adminGetSubmission)
			r.Get("/export/submissions.csv", s.adminExportCSV)
			r.Get("/export/submissions.json", s.adminExportJSON)
			r.Get("/batches", s.adminBatches)
			r.Get("/tokens", s.adminListTokens)
			r.Post("/tokens", s.adminCreateToken)
			r.Put("/tokens/{id}", s.adminUpdateToken)
			r.Delete("/tokens/{id}", s.adminDeleteToken)
			r.Post("/tokens/{id}/unbind", s.adminUnbindRoom)
			r.Post("/uploads", s.adminUploadPaperImage)
			r.Get("/papers", s.adminListPapers)
			r.Post("/papers", s.adminUploadPaper)
			r.Post("/papers/save", s.adminSavePaperDoc)
			r.Get("/papers/{id}", s.adminGetPaperDoc)
			r.Get("/papers/{id}/download", s.adminPaperDownload)
			r.Get("/papers/{id}/images/{name}", s.adminPaperImage)
			r.Put("/papers/{id}/public", s.adminSetPaperPublic)
			r.Put("/papers/{id}/answers-release", s.adminSetPaperAnswersReleased)
			r.Post("/papers/{id}/publish", s.adminPublishPaper)
			r.Delete("/papers/{id}", s.adminDeletePaper)
			r.Get("/rosters", s.adminListRosters)
			r.Post("/rosters", s.adminUploadRoster)
			r.Get("/roster-entries", s.adminListRosterEntries)
			r.Post("/roster-entries", s.adminCreateRosterEntry)
			r.Post("/roster-entries/batch-delete", s.adminBatchDeleteRosterEntries)
			r.Put("/roster-entries/{id}", s.adminUpdateRosterEntry)
			r.Delete("/roster-entries/{id}", s.adminDeleteRosterEntry)
			r.Get("/student-report-status", s.adminStudentReportStatus)
			r.Get("/rosters/{id}/download", s.adminRosterDownload)
			r.Delete("/rosters/{id}", s.adminDeleteRoster)
			r.Post("/backup", s.adminBackup)
			r.Post("/clear-data", s.adminClearData)
		})
	})

	r.Get("/", s.serveWeb)
	r.Get("/admin", s.serveWeb)
	r.Get("/admin/*", s.serveWeb)

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			fail(w, http.StatusNotFound, 40400, "接口不存在")
			return
		}
		s.serveWeb(w, r)
	})
	s.handler = r
}

// ---------- 响应助手 ----------

type apiResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func writeJSON(w http.ResponseWriter, status, code int, msg string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResp{Code: code, Message: msg, Data: data})
}

func ok(w http.ResponseWriter, data any) { writeJSON(w, http.StatusOK, 0, "ok", data) }

func fail(w http.ResponseWriter, status, code int, msg string) {
	writeJSON(w, status, code, msg, nil)
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.svc.LogError("http handler error: %v", err)
	fail(w, http.StatusInternalServerError, 50000, "服务器内部错误")
}

func (s *Server) respondErr(w http.ResponseWriter, err error) {
	var he *service.HTTPError
	if errors.As(err, &he) {
		fail(w, he.Status, he.Code, he.Message)
		return
	}
	s.internalError(w, err)
}

func readJSON(r *http.Request, limit int64, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求体为空")
		}
		return errors.New("请求数据格式错误")
	}
	return nil
}

// clientIP 返回请求来源 IP。请求来自本机或内网反向代理（如 NPM/Nginx）时，
// 优先采用代理转发的 X-Forwarded-For 首地址或 X-Real-IP，避免记录成代理的内网地址；
// 直连公网来源不信任转发头，防止伪造。
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if isTrustedProxy(host) {
		if ip := forwardedClientIP(r.Header.Get("X-Forwarded-For")); ip != "" {
			return ip
		}
		if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(ip) != nil {
			return ip
		}
	}
	return host
}

func isTrustedProxy(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

func forwardedClientIP(header string) string {
	for _, part := range strings.Split(header, ",") {
		ip := strings.TrimSpace(part)
		if ip != "" && net.ParseIP(ip) != nil {
			return ip
		}
	}
	return ""
}

func setCookie(w http.ResponseWriter, name, value, path string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: path, MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// ---------- 中间件 ----------

func (s *Server) originCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		// 上报接口使用令牌鉴权，不依赖浏览器 Origin
		if strings.HasPrefix(r.URL.Path, "/api/report") || strings.HasPrefix(r.URL.Path, "/api/v1/report") {
			next.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			host := strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://")
			if host != r.Host {
				fail(w, http.StatusForbidden, 40300, "跨站请求被拒绝")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(adminCookie)
		if err != nil || c.Value == "" {
			fail(w, http.StatusUnauthorized, 40100, "请先登录")
			return
		}
		subject, valid := s.svc.GetSession("admin", c.Value)
		if !valid {
			fail(w, http.StatusUnauthorized, 40101, "登录已过期，请重新登录")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("X-CSRF-Token") != auth.CSRFForToken(c.Value) {
				fail(w, http.StatusForbidden, 40301, "CSRF 校验失败，请刷新页面重试")
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxSubject, subject)
		ctx = context.WithValue(ctx, ctxToken, c.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func subjectOf(r *http.Request) string {
	v, _ := r.Context().Value(ctxSubject).(string)
	return v
}

func tokenOf(r *http.Request) string {
	v, _ := r.Context().Value(ctxToken).(string)
	return v
}

// ---------- 上报入口 ----------

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	if !s.allowReportRequest(time.Now()) {
		fail(w, http.StatusTooManyRequests, 42900, "上报请求过于频繁，请稍后再试")
		return
	}
	headerRoom := r.Header.Get("X-Room-Id")
	ip := clientIP(r)
	// 先校验令牌、启用状态与已批准绑定，再读取最大 32MB 的请求体，
	// 避免无凭据或未绑定请求触发大内存读取。
	tok, err := s.svc.LoadReportToken(r.Header.Get("Authorization"))
	if err != nil {
		s.svc.LogRejected(headerRoom, "", ip, nil, err.Error())
		s.respondErr(w, err)
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxBodySize+1))
	if err != nil {
		fail(w, http.StatusBadRequest, 40000, "读取请求体失败")
		return
	}
	if len(rawBody) > maxBodySize {
		fail(w, http.StatusRequestEntityTooLarge, 41300, "请求体过大")
		return
	}
	if err := s.svc.VerifyReportSignature(tok, r.Header.Get("X-Signature"), rawBody); err != nil {
		s.svc.LogRejected(headerRoom, "", ip, tok, err.Error())
		s.respondErr(w, err)
		return
	}
	s.svc.TouchReportToken(tok)
	res, err := s.svc.Ingest(tok, headerRoom, ip, rawBody)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, res)
}

// allowReportRequest 是全局限流窗口；请求体尚未读取，被限流的请求不写拒绝日志，
// 避免异常刷请求继续放大数据库和日志。
func (s *Server) allowReportRequest(now time.Time) bool {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	if s.reportStart.IsZero() || now.Sub(s.reportStart) >= time.Minute {
		s.reportStart = now
		s.reportHits = 1
		return true
	}
	if s.reportHits >= reportRateLimitPerMinute {
		return false
	}
	s.reportHits++
	return true
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"status": "ok", "app": s.appName, "version": s.svc.Version()})
}

// directory 是公开只读接口：返回数据中心已登记的学校与机房，供教师机拉取填充上报配置。
func (s *Server) directory(w http.ResponseWriter, r *http.Request) {
	d, err := s.svc.Directory()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, d)
}

// ---------- 管理端 ----------

func (s *Server) adminLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		req.Username = service.DefaultAdminUser
	}
	ip := clientIP(r)
	if wait, locked := s.loginLocked(ip); locked {
		fail(w, http.StatusTooManyRequests, 42900, fmt.Sprintf("登录失败次数过多，请 %d 秒后再试", wait))
		return
	}
	if !s.svc.CheckAdminLogin(req.Username, req.Password) {
		s.recordLoginFail(ip)
		fail(w, http.StatusBadRequest, 40001, "用户名或密码错误")
		return
	}
	s.clearLoginFail(ip)
	username := s.svc.AdminUsername(req.Username)
	token, err := s.svc.CreateSession("admin", username, adminTTL)
	if err != nil {
		s.internalError(w, err)
		return
	}
	setCookie(w, adminCookie, token, "/", int(adminTTL.Seconds()))
	ok(w, map[string]any{"username": username, "csrf_token": auth.CSRFForToken(token)})
}

func (s *Server) loginLocked(key string) (int, bool) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	st, ok := s.loginFails[key]
	if !ok {
		return 0, false
	}
	now := time.Now()
	if !st.lockedUntil.IsZero() && now.Before(st.lockedUntil) {
		return int(st.lockedUntil.Sub(now).Seconds()) + 1, true
	}
	if now.Sub(st.windowStart) > 5*time.Minute {
		delete(s.loginFails, key)
	}
	return 0, false
}

func (s *Server) recordLoginFail(key string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	now := time.Now()
	st, ok := s.loginFails[key]
	if !ok || now.Sub(st.windowStart) > 5*time.Minute {
		st = &loginFail{windowStart: now}
		s.loginFails[key] = st
	}
	st.count++
	if st.count >= 5 {
		st.lockedUntil = now.Add(5 * time.Minute)
		st.count = 0
		st.windowStart = now
	}
}

func (s *Server) clearLoginFail(key string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	delete(s.loginFails, key)
}

func (s *Server) adminLogout(w http.ResponseWriter, r *http.Request) {
	s.svc.DeleteSession(tokenOf(r))
	clearCookie(w, adminCookie, "/")
	ok(w, nil)
}

func (s *Server) adminMe(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"username":   subjectOf(r),
		"csrf_token": auth.CSRFForToken(tokenOf(r)),
		"app_name":   s.appName,
		"version":    s.svc.Version(),
	})
}

func (s *Server) adminChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.ChangeAdminPassword(subjectOf(r), req.OldPassword, req.NewPassword, tokenOf(r)); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) adminInfo(w http.ResponseWriter, r *http.Request) {
	info, err := s.svc.Info(s.appName)
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, info)
}

func (s *Server) adminRooms(w http.ResponseWriter, r *http.Request) {
	rooms, err := s.svc.ListRooms()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, rooms)
}

func (s *Server) adminListSchools(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListSchools()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminCreateSchool(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	sc, err := s.svc.CreateSchool(req.Name)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, sc)
}

func (s *Server) adminRenameSchool(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	sc, err := s.svc.RenameSchool(name, req.Name)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, sc)
}

func (s *Server) adminDeleteSchool(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := s.svc.DeleteSchool(name); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) adminExams(w http.ResponseWriter, r *http.Request) {
	exams, err := s.svc.ListExams(r.URL.Query().Get("school"), r.URL.Query().Get("room_id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, exams)
}

func parseFilter(r *http.Request) service.SubmissionFilter {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	return service.SubmissionFilter{
		School: q.Get("school"), RoomID: q.Get("room_id"), ExamID: q.Get("exam_id"), SessionID: q.Get("session_id"), Q: q.Get("q"),
		Page: page, PageSize: pageSize,
	}
}

func (s *Server) adminListSubmissions(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r)
	items, total, err := s.svc.ListSubmissions(f)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 {
		f.PageSize = 50
	}
	if f.PageSize > 500 {
		f.PageSize = 500
	}
	ok(w, map[string]any{"items": items, "total": total, "page": f.Page, "page_size": f.PageSize})
}

func (s *Server) adminGetSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, 40001, "记录 ID 无效")
		return
	}
	d, err := s.svc.GetSubmission(id)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, d)
}

func (s *Server) adminExportCSV(w http.ResponseWriter, r *http.Request) {
	data, err := s.svc.ExportCSV(parseFilter(r))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	name := "submissions-" + time.Now().Format("20060102-150405") + ".csv"
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) adminExportJSON(w http.ResponseWriter, r *http.Request) {
	data, err := s.svc.ExportJSON(parseFilter(r))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	name := "submissions-" + time.Now().Format("20060102-150405") + ".json"
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) adminBatches(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.svc.ListBatches(limit)
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminListTokens(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListTokens()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) adminCreateToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		RoomID   string `json:"room_id"`
		School   string `json:"school"`
		RoomName string `json:"room_name"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	t, err := s.svc.CreateToken(req.School, req.RoomName, req.Name, req.RoomID)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, t)
}

func (s *Server) adminUpdateToken(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, 40001, "令牌 ID 无效")
		return
	}
	var req struct {
		School   string `json:"school"`
		RoomName string `json:"room_name"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	t, err := s.svc.UpdateToken(id, req.School, req.RoomName)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, t)
}

func (s *Server) adminDeleteToken(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, 40001, "令牌 ID 无效")
		return
	}
	if err := s.svc.DeleteToken(id); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) adminClearData(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm string `json:"confirm"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if strings.TrimSpace(req.Confirm) != "DELETE_ALL" {
		fail(w, http.StatusBadRequest, 40001, "确认口令不正确")
		return
	}
	res, err := s.svc.ClearAllData()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, res)
}

func (s *Server) adminBackup(w http.ResponseWriter, r *http.Request) {
	path, err := s.svc.Backup()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, map[string]any{"path": path})
}

// serveWeb 返回内嵌前端构建产物；非静态文件路径回退到 index.html，由前端路由接管。
func (s *Server) serveWeb(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" || p == "admin" || strings.HasPrefix(p, "admin/") {
		p = "index.html"
	}
	data, err := fs.ReadFile(s.webFS, p)
	if err != nil {
		// 带扩展名的静态资源缺失时返回 404，其余路径回退 SPA 入口
		if ext := path.Ext(p); ext != "" && ext != ".html" {
			http.NotFound(w, r)
			return
		}
		data, err = fs.ReadFile(s.webFS, "index.html")
		if err != nil {
			http.Error(w, "页面资源缺失", http.StatusInternalServerError)
			return
		}
		p = "index.html"
	}
	if p == "index.html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		ct := mime.TypeByExtension(path.Ext(p))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
	}
	_, _ = w.Write(data)
}
