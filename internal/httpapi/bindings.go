package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"tzpythoncenter/internal/service"
)

// ---------- 机房绑定（教师机自动申请） ----------

type bindRequest struct {
	School     string `json:"school"`
	RoomName   string `json:"room_name"`
	RoomID     string `json:"room_id"`
	ClientName string `json:"client_name"`
	Remark     string `json:"remark"`
	// 换绑前旧绑定凭据（可选），新绑定生效后用于自动释放旧机房绑定
	PreviousRoomID    string `json:"previous_room_id"`
	PreviousToken     string `json:"previous_token"`
	PreviousClaimID   string `json:"previous_claim_id"`
	PreviousPollToken string `json:"previous_poll_token"`
}

// publicBindRoom 教师机发起机房绑定申请。
func (s *Server) publicBindRoom(w http.ResponseWriter, r *http.Request) {
	var req bindRequest
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	ticket, err := s.svc.CreateBindClaim(service.BindClaimInput{
		School:            req.School,
		RoomName:          req.RoomName,
		RoomID:            req.RoomID,
		ClientName:        req.ClientName,
		ClientIP:          clientIP(r),
		UserAgent:         r.UserAgent(),
		Remark:            req.Remark,
		PreviousRoomID:    req.PreviousRoomID,
		PreviousToken:     req.PreviousToken,
		PreviousClaimID:   req.PreviousClaimID,
		PreviousPollToken: req.PreviousPollToken,
	})
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, ticket)
}

type unbindRequest struct {
	RoomID    string `json:"room_id"`
	Token     string `json:"token"`
	ClaimID   string `json:"claim_id"`
	PollToken string `json:"poll_token"`
}

// publicUnbindRoom 教师机退出登录或清除本机数据时，凭当前绑定凭据解除自己的绑定。
func (s *Server) publicUnbindRoom(w http.ResponseWriter, r *http.Request) {
	var req unbindRequest
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	if err := s.svc.SelfUnbindRoom(req.RoomID, req.Token, req.ClaimID, req.PollToken); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

// publicBindStatus 教师机轮询绑定申请状态；管理员确认后返回机房令牌。
func (s *Server) publicBindStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClaimID   string `json:"claim_id"`
		PollToken string `json:"poll_token"`
	}
	if err := readJSON(r, 1<<20, &req); err != nil {
		fail(w, http.StatusBadRequest, 40001, err.Error())
		return
	}
	st, err := s.svc.BindClaimStatus(req.ClaimID, req.PollToken)
	if err != nil {
		s.respondErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ok(w, st)
}

// ---------- 管理端：机房绑定审批 ----------

func (s *Server) adminListRoomBindings(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListRoomBindings()
	if err != nil {
		s.internalError(w, err)
		return
	}
	ok(w, list)
}

func bindingID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func (s *Server) adminApproveRoomBinding(w http.ResponseWriter, r *http.Request) {
	id, okID := bindingID(r)
	if !okID {
		fail(w, http.StatusBadRequest, 40001, "申请 ID 无效")
		return
	}
	if err := s.svc.ApproveRoomBinding(id, subjectOf(r)); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) adminApproveAllRoomBindings(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.ApproveAllRoomBindings(subjectOf(r))
	if err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, res)
}

func (s *Server) adminRejectRoomBinding(w http.ResponseWriter, r *http.Request) {
	id, okID := bindingID(r)
	if !okID {
		fail(w, http.StatusBadRequest, 40001, "申请 ID 无效")
		return
	}
	if err := s.svc.RejectRoomBinding(id, subjectOf(r)); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}

func (s *Server) adminUnbindRoom(w http.ResponseWriter, r *http.Request) {
	id, okID := bindingID(r)
	if !okID {
		fail(w, http.StatusBadRequest, 40001, "机房 ID 无效")
		return
	}
	if err := s.svc.UnbindRoom(id, subjectOf(r)); err != nil {
		s.respondErr(w, err)
		return
	}
	ok(w, nil)
}
