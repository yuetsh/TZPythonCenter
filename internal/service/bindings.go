package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"

	"tzpythoncenter/internal/auth"
)

// RoomBinding 是一条机房绑定申请记录。
type RoomBinding struct {
	ID         int64  `json:"id"`
	TokenID    int64  `json:"token_id"`
	School     string `json:"school"`
	RoomName   string `json:"room_name"`
	RoomID     string `json:"room_id"`
	ClientName string `json:"client_name"`
	ClientIP   string `json:"client_ip"`
	UserAgent  string `json:"user_agent"`
	Remark     string `json:"remark"`
	Status     string `json:"status"` // pending / approved / rejected / revoked
	CreatedAt  string `json:"created_at"`
	DecidedAt  string `json:"decided_at"`
	DecidedBy  string `json:"decided_by"`

	// 该机房当前已通过的绑定信息（用于管理员裁决冲突申请时对比）
	BoundName   string `json:"bound_name,omitempty"`
	BoundIP     string `json:"bound_ip,omitempty"`
	BoundRemark string `json:"bound_remark,omitempty"`
}

// BindTicket 是教师机发起绑定申请后得到的凭据（仅发起方可见）。
// 机房未被其他教师机绑定时自动通过（status=approved），存在冲突时为 pending 待管理员裁决。
type BindTicket struct {
	ClaimID   string `json:"claim_id"`
	PollToken string `json:"poll_token"`
	Status    string `json:"status"`
}

// BindStatus 是绑定申请的状态查询结果；仅 approved 时返回机房令牌。
type BindStatus struct {
	Status   string `json:"status"`
	School   string `json:"school,omitempty"`
	RoomName string `json:"room_name,omitempty"`
	RoomID   string `json:"room_id,omitempty"`
	Token    string `json:"token,omitempty"`
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (s *Service) loadTokenByID(id int64) (*ReportToken, error) {
	var t ReportToken
	var enabled int
	err := s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at FROM report_tokens WHERE id=?`, id).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt)
	if err == sql.ErrNoRows {
		return nil, notFound("机房不存在")
	}
	if err != nil {
		return nil, err
	}
	t.Enabled = enabled == 1
	return &t, nil
}

// CreateBindClaim 教师机申请绑定机房。机房需已在中心登记且启用。
// 默认自动绑定：机房当前没有已通过绑定时直接生效并轮换令牌；
// 已有其他设备绑定时视为冲突，转 pending 由管理员裁决。
func (s *Service) CreateBindClaim(school, roomName, roomID, clientName, clientIP, userAgent, remark string) (BindTicket, error) {
	school = strings.TrimSpace(school)
	roomName = strings.TrimSpace(roomName)
	roomID = strings.TrimSpace(roomID)
	clientName = strings.TrimSpace(clientName)
	if len(clientName) > 64 {
		clientName = clientName[:64]
	}
	if len(userAgent) > 200 {
		userAgent = userAgent[:200]
	}
	remark = truncateRunes(strings.TrimSpace(remark), 100)
	if roomID == "" && (school == "" || roomName == "") {
		return BindTicket{}, badRequest("请选择要绑定的学校与机房")
	}

	var t ReportToken
	var enabled int
	var err error
	if roomID != "" {
		err = s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at
			FROM report_tokens WHERE room_id=? AND enabled=1 ORDER BY id LIMIT 1`, roomID).
			Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt)
	} else {
		err = s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at
			FROM report_tokens WHERE school=? AND room_name=? AND enabled=1 ORDER BY id LIMIT 1`, school, roomName).
			Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt)
	}
	if err == sql.ErrNoRows {
		return BindTicket{}, badRequest("数据中心未找到该机房，请确认管理员已在「学校与机房」中登记并启用")
	}
	if err != nil {
		return BindTicket{}, err
	}
	t.Enabled = enabled == 1

	var pending int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM room_bindings WHERE token_id=? AND status='pending'`, t.ID).Scan(&pending); err != nil {
		return BindTicket{}, err
	}
	if pending >= 5 {
		return BindTicket{}, badRequest("该机房待确认的绑定申请过多，请等待管理员处理后再试")
	}

	claimID := auth.RandomToken(12)
	pollToken := auth.RandomToken(24)
	now := nowStr()

	tx, err := s.db.Begin()
	if err != nil {
		return BindTicket{}, err
	}
	defer tx.Rollback()

	// 原子判断并轮换令牌：仅当该机房尚无已通过绑定时才更新成功（自动绑定），否则视为冲突。
	res, err := tx.Exec(`UPDATE report_tokens SET token=? WHERE id=? AND NOT EXISTS (SELECT 1 FROM room_bindings WHERE token_id=? AND status='approved')`,
		auth.RandomToken(24), t.ID, t.ID)
	if err != nil {
		return BindTicket{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return BindTicket{}, err
	}
	status, decidedAt, decidedBy := "pending", "", ""
	if affected == 1 {
		status, decidedAt, decidedBy = "approved", now, "auto"
		if _, err := tx.Exec(`UPDATE room_bindings SET status='revoked', decided_at=?, decided_by=? WHERE token_id=? AND status IN ('pending','approved')`,
			now, decidedBy, t.ID); err != nil {
			return BindTicket{}, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO room_bindings(claim_id, poll_hash, token_id, school, room_name, room_id, client_name, client_ip, user_agent, remark, status, created_at, decided_at, decided_by)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		claimID, sha256Hex(pollToken), t.ID, t.School, t.RoomName, t.RoomID, clientName, strings.TrimSpace(clientIP), userAgent, remark, status, now, decidedAt, decidedBy); err != nil {
		return BindTicket{}, err
	}
	if err := tx.Commit(); err != nil {
		return BindTicket{}, err
	}
	if status == "approved" {
		s.logf("机房绑定自动通过：%s / %s (room_id=%s, 来自 %s %s, 备注：%s)", t.School, t.RoomName, t.RoomID, clientIP, clientName, remark)
	} else {
		s.logf("机房绑定申请（冲突待裁决）：%s / %s (room_id=%s, 来自 %s %s, 备注：%s)", t.School, t.RoomName, t.RoomID, clientIP, clientName, remark)
	}
	return BindTicket{ClaimID: claimID, PollToken: pollToken, Status: status}, nil
}

// BindClaimStatus 查询绑定申请状态；管理员确认后返回机房令牌。
func (s *Service) BindClaimStatus(claimID, pollToken string) (BindStatus, error) {
	claimID = strings.TrimSpace(claimID)
	pollToken = strings.TrimSpace(pollToken)
	if claimID == "" || pollToken == "" {
		return BindStatus{}, badRequest("缺少绑定凭据")
	}
	var b RoomBinding
	var pollHash string
	err := s.db.QueryRow(`SELECT id, token_id, school, room_name, room_id, status, poll_hash FROM room_bindings WHERE claim_id=?`, claimID).
		Scan(&b.ID, &b.TokenID, &b.School, &b.RoomName, &b.RoomID, &b.Status, &pollHash)
	if err == sql.ErrNoRows {
		return BindStatus{}, notFound("绑定申请不存在或已失效")
	}
	if err != nil {
		return BindStatus{}, err
	}
	if pollHash != sha256Hex(pollToken) {
		return BindStatus{}, unauthorized("绑定凭据无效")
	}
	out := BindStatus{Status: b.Status, School: b.School, RoomName: b.RoomName, RoomID: b.RoomID}
	if b.Status == "approved" {
		t, err := s.loadTokenByID(b.TokenID)
		if err != nil {
			return BindStatus{}, err
		}
		if !t.Enabled {
			out.Status = "revoked"
			return out, nil
		}
		out.Token = t.Token
		out.School = t.School
		out.RoomName = t.RoomName
		out.RoomID = t.RoomID
	}
	return out, nil
}

// ListRoomBindings 返回绑定申请记录（待确认的在最前）。
func (s *Service) ListRoomBindings() ([]RoomBinding, error) {
	rows, err := s.db.Query(`SELECT id, token_id, school, room_name, room_id, client_name, client_ip, user_agent, remark, status, created_at, decided_at, decided_by,
		COALESCE((SELECT b2.client_name FROM room_bindings b2 WHERE b2.token_id=room_bindings.token_id AND b2.status='approved' ORDER BY b2.id DESC LIMIT 1),''),
		COALESCE((SELECT b2.client_ip FROM room_bindings b2 WHERE b2.token_id=room_bindings.token_id AND b2.status='approved' ORDER BY b2.id DESC LIMIT 1),''),
		COALESCE((SELECT b2.remark FROM room_bindings b2 WHERE b2.token_id=room_bindings.token_id AND b2.status='approved' ORDER BY b2.id DESC LIMIT 1),'')
		FROM room_bindings ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RoomBinding, 0)
	for rows.Next() {
		var b RoomBinding
		if err := rows.Scan(&b.ID, &b.TokenID, &b.School, &b.RoomName, &b.RoomID, &b.ClientName, &b.ClientIP, &b.UserAgent, &b.Remark, &b.Status, &b.CreatedAt, &b.DecidedAt, &b.DecidedBy,
			&b.BoundName, &b.BoundIP, &b.BoundRemark); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ApproveRoomBinding 确认一条待处理的绑定申请：轮换该机房令牌并使该机房其他绑定失效。
func (s *Service) ApproveRoomBinding(id int64, actor string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tokenID int64
	var status, school, roomName string
	err = tx.QueryRow(`SELECT token_id, status, school, room_name FROM room_bindings WHERE id=?`, id).Scan(&tokenID, &status, &school, &roomName)
	if err == sql.ErrNoRows {
		return notFound("绑定申请不存在")
	}
	if err != nil {
		return err
	}
	if status != "pending" {
		return badRequest("该绑定申请已处理")
	}
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM report_tokens WHERE id=?`, tokenID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return notFound("机房不存在或已被删除")
	}
	newToken := auth.RandomToken(24)
	if _, err := tx.Exec(`UPDATE report_tokens SET token=? WHERE id=?`, newToken, tokenID); err != nil {
		return err
	}
	now := nowStr()
	if _, err := tx.Exec(`UPDATE room_bindings SET status='revoked', decided_at=?, decided_by=? WHERE token_id=? AND id<>? AND status IN ('pending','approved')`,
		now, actor, tokenID, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE room_bindings SET status='approved', decided_at=?, decided_by=? WHERE id=?`, now, actor, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.logf("机房绑定已确认：%s / %s (token_id=%d, 操作人=%s)", school, roomName, tokenID, actor)
	return nil
}

// ApproveAllBindingsResult 批量通过待确认绑定申请的结果。
type ApproveAllBindingsResult struct {
	Approved int `json:"approved"`
	Skipped  int `json:"skipped"`
}

// ApproveAllRoomBindings 一键通过全部待确认的绑定申请；已失效或同一机房重复的申请会被跳过。
func (s *Service) ApproveAllRoomBindings(actor string) (ApproveAllBindingsResult, error) {
	// 按 ID 倒序处理：同一机房有多条待确认申请时优先通过最新一条（教师机本地记录的是最近一次申请），
	// 旧申请会在通过时被自动作废，避免把教师机当前凭据撤销掉。
	rows, err := s.db.Query(`SELECT id FROM room_bindings WHERE status='pending' ORDER BY id DESC`)
	if err != nil {
		return ApproveAllBindingsResult{}, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil && err != sql.ErrNoRows {
			rows.Close()
			return ApproveAllBindingsResult{}, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ApproveAllBindingsResult{}, err
	}
	rows.Close()

	var res ApproveAllBindingsResult
	for _, id := range ids {
		if err := s.ApproveRoomBinding(id, actor); err != nil {
			var he *HTTPError
			if errors.As(err, &he) {
				res.Skipped++
				continue
			}
			return res, err
		}
		res.Approved++
	}
	return res, nil
}

// RejectRoomBinding 拒绝一条待处理的绑定申请。
func (s *Service) RejectRoomBinding(id int64, actor string) error {
	var status string
	err := s.db.QueryRow(`SELECT status FROM room_bindings WHERE id=?`, id).Scan(&status)
	if err == sql.ErrNoRows {
		return notFound("绑定申请不存在")
	}
	if err != nil {
		return err
	}
	if status != "pending" {
		return badRequest("该绑定申请已处理")
	}
	_, err = s.db.Exec(`UPDATE room_bindings SET status='rejected', decided_at=?, decided_by=? WHERE id=?`, nowStr(), actor, id)
	return err
}

// UnbindRoom 解除机房的设备绑定：轮换令牌使原教师机凭据失效，并作废相关绑定记录。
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
	now := nowStr()
	if _, err := tx.Exec(`UPDATE room_bindings SET status='revoked', decided_at=?, decided_by=? WHERE token_id=? AND status IN ('pending','approved')`,
		now, actor, tokenID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.logf("已解除机房绑定：%s / %s (token_id=%d, 操作人=%s)", school, roomName, tokenID, actor)
	return nil
}
