package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"tzpythoncenter/internal/service"
)

// ---------- 机房绑定（教师机一次性绑定，管理台可手动解除） ----------

type bindRequest struct {
	School     string `json:"school"`
	RoomName   string `json:"room_name"`
	RoomID     string `json:"room_id"`
	ClientName string `json:"client_name"`
	Remark     string `json:"remark"`
}

// publicBindRoom 教师机绑定机房：空闲机房直接绑定并返回令牌，已绑定则拒绝。
func (s *Server) publicBindRoom(w http.ResponseWriter, r *http.Request) {
	var req bindRequest
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	res, err := s.svc.BindRoom(service.BindInput{
		School:     req.School,
		RoomName:   req.RoomName,
		RoomID:     req.RoomID,
		ClientName: req.ClientName,
		ClientIP:   clientIP(r),
		UserAgent:  r.UserAgent(),
		Remark:     req.Remark,
	})
	if err != nil {
		s.respondErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ok(w, res)
}

type unbindRequest struct {
	RoomID string `json:"room_id"`
	Token  string `json:"token"`
}

// publicUnbindRoom 教师机退出登录或删除所有数据时，凭当前机房令牌解除自己的绑定。
func (s *Server) publicUnbindRoom(w http.ResponseWriter, r *http.Request) {
	var req unbindRequest
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.SelfUnbindRoom(req.RoomID, req.Token); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

// ---------- 管理端：解除机房绑定 ----------

func (s *Server) adminUnbindRoom(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, 40001, "机房 ID 无效")
		return
	}
	if err := s.svc.UnbindRoom(id, subjectOf(r)); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}
