package service

import (
	"database/sql"
	"strings"

	"tzpythoncenter/internal/auth"
)

// BindInput 是教师机绑定机房的参数。
type BindInput struct {
	School     string
	RoomName   string
	RoomID     string
	ClientName string
	ClientIP   string
	UserAgent  string
	Remark     string // 申请人（教师机管理员姓名）
}

// BindResult 是绑定成功的结果，直接携带机房令牌。
type BindResult struct {
	Status   string `json:"status"`
	School   string `json:"school"`
	RoomName string `json:"room_name"`
	RoomID   string `json:"room_id"`
	Token    string `json:"token"`
}

// BindRoom 教师机绑定机房（一次性绑定）：
// 机房需已在中心登记；机房空闲时立即绑定并轮换令牌返回，已被绑定则拒绝。
func (s *Service) BindRoom(in BindInput) (BindResult, error) {
	school := strings.TrimSpace(in.School)
	roomName := strings.TrimSpace(in.RoomName)
	roomID := strings.TrimSpace(in.RoomID)
	clientName := strings.TrimSpace(in.ClientName)
	clientIP := strings.TrimSpace(in.ClientIP)
	userAgent := in.UserAgent
	remark := truncateRunes(strings.TrimSpace(in.Remark), 100)
	if len(clientName) > 64 {
		clientName = clientName[:64]
	}
	if len(userAgent) > 200 {
		userAgent = userAgent[:200]
	}
	if roomID == "" && (school == "" || roomName == "") {
		return BindResult{}, badRequest("请选择要绑定的学校与机房")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return BindResult{}, err
	}
	defer tx.Rollback()

	var t ReportToken
	if roomID != "" {
		err = tx.QueryRow(`SELECT id, school, room_name, room_id FROM report_tokens WHERE room_id=? ORDER BY id LIMIT 1`, roomID).
			Scan(&t.ID, &t.School, &t.RoomName, &t.RoomID)
	} else {
		err = tx.QueryRow(`SELECT id, school, room_name, room_id FROM report_tokens WHERE school=? AND room_name=? ORDER BY id LIMIT 1`, school, roomName).
			Scan(&t.ID, &t.School, &t.RoomName, &t.RoomID)
	}
	if err == sql.ErrNoRows {
		return BindResult{}, badRequest("数据中心未找到该机房，请确认管理员已在「学校与机房」中登记")
	}
	if err != nil {
		return BindResult{}, err
	}

	// 机房已有生效绑定：拒绝，先绑者占用；需要更换绑定请联系数据中心管理员解除
	var boundBy string
	err = tx.QueryRow(`SELECT remark FROM room_bindings WHERE token_id=? AND status='approved' ORDER BY id DESC LIMIT 1`, t.ID).Scan(&boundBy)
	if err != nil && err != sql.ErrNoRows {
		return BindResult{}, err
	}
	if err == nil {
		who := strings.TrimSpace(boundBy)
		if who == "" {
			who = "其他教师机"
		}
		return BindResult{}, httpErr(409, 40901, "该机房已被 "+who+" 绑定，请联系数据中心管理员解除绑定后再试")
	}

	newToken := auth.RandomToken(24)
	if _, err := tx.Exec(`UPDATE report_tokens SET token=? WHERE id=?`, newToken, t.ID); err != nil {
		return BindResult{}, err
	}
	now := nowStr()
	if _, err := tx.Exec(`INSERT INTO room_bindings(token_id, school, room_name, room_id, client_name, client_ip, user_agent, remark, status, created_at, decided_at, decided_by)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.School, t.RoomName, t.RoomID, clientName, clientIP, userAgent, remark, "approved", now, now, "auto"); err != nil {
		return BindResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return BindResult{}, err
	}
	s.logf("机房绑定成功：%s / %s (room_id=%s, 绑定人：%s, 来自 %s %s)", t.School, t.RoomName, t.RoomID, remark, clientIP, clientName)
	return BindResult{Status: "approved", School: t.School, RoomName: t.RoomName, RoomID: t.RoomID, Token: newToken}, nil
}

// SelfUnbindRoom 教师机凭当前机房令牌解除自己的绑定：在同一事务内校验令牌、
// 轮换令牌并作废绑定记录，避免管理员解绑/重新绑定后旧请求误撤新绑定。
func (s *Service) SelfUnbindRoom(roomID, token string) error {
	roomID = strings.TrimSpace(roomID)
	token = strings.TrimSpace(token)
	if roomID == "" || token == "" {
		return badRequest("缺少机房绑定凭据")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var id int64
	var school, roomName string
	err = tx.QueryRow(`SELECT id, school, room_name FROM report_tokens WHERE room_id=?`, roomID).Scan(&id, &school, &roomName)
	if err == sql.ErrNoRows {
		return notFound("机房不存在")
	}
	if err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE report_tokens SET token=? WHERE id=? AND room_id=? AND token=?`,
		auth.RandomToken(24), id, roomID, token)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return unauthorized("机房绑定凭据无效")
	}
	if err := revokeApprovedBindings(tx, id, "client"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.logf("已解除机房绑定：%s / %s (token_id=%d, 操作人=client)", school, roomName, id)
	return nil
}

// UnbindRoom 解除机房的设备绑定：轮换令牌使原教师机失效，并作废生效绑定记录。
func (s *Service) UnbindRoom(tokenID int64, actor string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var school, roomName string
	err = tx.QueryRow(`SELECT school, room_name FROM report_tokens WHERE id=?`, tokenID).Scan(&school, &roomName)
	if err == sql.ErrNoRows {
		return notFound("机房不存在")
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE report_tokens SET token=? WHERE id=?`, auth.RandomToken(24), tokenID); err != nil {
		return err
	}
	if err := revokeApprovedBindings(tx, tokenID, actor); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.logf("已解除机房绑定：%s / %s (token_id=%d, 操作人=%s)", school, roomName, tokenID, actor)
	return nil
}

// revokeApprovedBindings 在调用方的事务内将令牌的生效绑定标记为已吊销。
func revokeApprovedBindings(tx *sql.Tx, tokenID int64, actor string) error {
	_, err := tx.Exec(`UPDATE room_bindings SET status='revoked', decided_at=?, decided_by=? WHERE token_id=? AND status='approved'`,
		nowStr(), actor, tokenID)
	return err
}
