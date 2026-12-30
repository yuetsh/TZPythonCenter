package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"

	"tzpythoncenter/internal/auth"
	"tzpythoncenter/internal/model"
)

type ReportToken struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Token      string `json:"token"`
	RoomID     string `json:"room_id"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at"`
}

func (s *Service) ListTokens() ([]ReportToken, error) {
	rows, err := s.db.Query(`SELECT id, name, token, room_id, enabled, created_at, last_used_at FROM report_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReportToken, 0)
	for rows.Next() {
		var t ReportToken
		var enabled int
		if err := rows.Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &enabled, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		t.Enabled = enabled == 1
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) CreateToken(name, roomID string) (ReportToken, error) {
	name = strings.TrimSpace(name)
	roomID = strings.TrimSpace(roomID)
	if name == "" {
		name = "机房上报令牌"
	}
	if len(name) > 64 {
		name = name[:64]
	}
	if len(roomID) > 64 {
		return ReportToken{}, badRequest("机房 ID 过长")
	}
	t := ReportToken{
		Name:      name,
		Token:     auth.RandomToken(24),
		RoomID:    roomID,
		Enabled:   true,
		CreatedAt: nowStr(),
	}
	res, err := s.db.Exec(`INSERT INTO report_tokens(name, token, room_id, enabled, created_at) VALUES(?,?,?,1,?)`,
		t.Name, t.Token, t.RoomID, t.CreatedAt)
	if err != nil {
		return ReportToken{}, err
	}
	t.ID, _ = res.LastInsertId()
	return t, nil
}

func (s *Service) DeleteToken(id int64) error {
	res, err := s.db.Exec(`DELETE FROM report_tokens WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("令牌不存在")
	}
	return nil
}

// AuthenticateReport 校验上报请求的 Bearer 令牌；若携带 X-Signature 则同时校验 HMAC-SHA256。
func (s *Service) AuthenticateReport(authHeader, sigHeader string, rawBody []byte) (*ReportToken, error) {
	authHeader = strings.TrimSpace(authHeader)
	const prefix = "bearer "
	if len(authHeader) <= len(prefix) || !strings.EqualFold(authHeader[:len(prefix)], prefix) {
		return nil, unauthorized("缺少 Authorization: Bearer <token>")
	}
	plain := strings.TrimSpace(authHeader[len(prefix):])
	if plain == "" {
		return nil, unauthorized("缺少上报令牌")
	}
	var t ReportToken
	var enabled int
	err := s.db.QueryRow(`SELECT id, name, token, room_id, enabled, created_at, last_used_at FROM report_tokens WHERE token=?`, plain).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &enabled, &t.CreatedAt, &t.LastUsedAt)
	if err == sql.ErrNoRows {
		return nil, unauthorized("上报令牌无效")
	}
	if err != nil {
		return nil, err
	}
	if enabled != 1 {
		return nil, unauthorized("上报令牌已停用")
	}
	if sig := strings.TrimSpace(sigHeader); sig != "" {
		mac := hmac.New(sha256.New, []byte(t.Token))
		mac.Write(rawBody)
		want := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(want)) {
			return nil, unauthorized("签名校验失败")
		}
	}
	t.Enabled = true
	_, _ = s.db.Exec(`UPDATE report_tokens SET last_used_at=? WHERE id=?`, nowStr(), t.ID)
	return &t, nil
}

// IngestResult 是一批上报的处理结果。
type IngestResult struct {
	BatchID  string `json:"batch_id"`
	Received int    `json:"received"`
	Inserted int    `json:"inserted"`
	Updated  int    `json:"updated"`
	Ignored  int    `json:"ignored"`
}

const maxRecordsPerBatch = 5000

// Ingest 接收并落库一批上报数据，按 (room_id, exam_id, exam_no) upsert。
func (s *Service) Ingest(tok *ReportToken, headerRoomID, remoteIP string, rawBody []byte) (IngestResult, error) {
	var batch model.ReportBatch
	if err := json.Unmarshal(rawBody, &batch); err != nil {
		msg := "请求数据格式错误"
		s.LogRejected(headerRoomID, "", remoteIP, tok, msg)
		return IngestResult{}, badRequest(msg)
	}
	if tok.RoomID != "" {
		hdrRoom := strings.TrimSpace(headerRoomID)
		if hdrRoom != "" && hdrRoom != tok.RoomID {
			msg := "上报令牌与机房不匹配"
			s.LogRejected(hdrRoom, batch.ExamID, remoteIP, tok, msg)
			return IngestResult{}, forbidden(msg)
		}
	}
	roomID := strings.TrimSpace(batch.RoomID)
	if roomID == "" {
		roomID = strings.TrimSpace(headerRoomID)
	}
	if roomID == "" {
		roomID = tok.RoomID
	}
	if roomID == "" {
		roomID = "room"
	}
	if tok.RoomID != "" && roomID != tok.RoomID {
		msg := "上报令牌与机房不匹配"
		s.LogRejected(roomID, batch.ExamID, remoteIP, tok, msg)
		return IngestResult{}, forbidden(msg)
	}
	if len(batch.Records) == 0 {
		msg := "records 为空"
		s.LogRejected(roomID, batch.ExamID, remoteIP, tok, msg)
		return IngestResult{}, badRequest(msg)
	}
	if len(batch.Records) > maxRecordsPerBatch {
		msg := "单批记录数超过上限"
		s.LogRejected(roomID, batch.ExamID, remoteIP, tok, msg)
		return IngestResult{}, badRequest(msg)
	}
	batchID := strings.TrimSpace(batch.BatchID)
	if batchID == "" {
		batchID = auth.NewUUID()
	}

	// 先完成全部校验与序列化，再开事务，避免在事务持有数据库连接时写入拒绝日志。
	type cleanedRec struct {
		rec                     model.ReportRecord
		examNo, examID, roomID  string
		answersJSON, scoresJSON string
	}
	cleaned := make([]cleanedRec, 0, len(batch.Records))
	for i := range batch.Records {
		rec := batch.Records[i]
		examNo := strings.TrimSpace(rec.ExamNo)
		examID := strings.TrimSpace(rec.ExamID)
		if examID == "" {
			examID = strings.TrimSpace(batch.ExamID)
		}
		recRoom := strings.TrimSpace(rec.RoomID)
		if recRoom == "" {
			recRoom = roomID
		}
		if tok.RoomID != "" && recRoom != tok.RoomID {
			msg := "上报令牌与机房不匹配"
			s.LogRejected(roomID, examID, remoteIP, tok, msg)
			return IngestResult{}, forbidden(msg)
		}
		if examNo == "" {
			msg := "记录缺少 exam_no"
			s.LogRejected(roomID, examID, remoteIP, tok, msg)
			return IngestResult{}, badRequest(msg)
		}
		if examID == "" {
			msg := "记录缺少 exam_id"
			s.LogRejected(roomID, examID, remoteIP, tok, msg)
			return IngestResult{}, badRequest(msg)
		}
		if rec.Answers == nil {
			rec.Answers = map[string]json.RawMessage{}
		}
		answersJSON, err := json.Marshal(rec.Answers)
		if err != nil {
			return IngestResult{}, err
		}
		if rec.Scores == nil {
			rec.Scores = []model.ReportScore{}
		}
		scoresJSON, err := json.Marshal(rec.Scores)
		if err != nil {
			return IngestResult{}, err
		}
		cleaned = append(cleaned, cleanedRec{
			rec: rec, examNo: examNo, examID: examID, roomID: recRoom,
			answersJSON: string(answersJSON), scoresJSON: string(scoresJSON),
		})
	}

	tx, err := s.db.Begin()
	if err != nil {
		return IngestResult{}, err
	}
	defer tx.Rollback()

	now := nowStr()
	res := IngestResult{BatchID: batchID, Received: len(cleaned)}
	for _, c := range cleaned {
		rec := c.rec
		var oldID int64
		var oldRev int
		var oldUpdated string
		err = tx.QueryRow(`SELECT id, revision, updated_at FROM submissions WHERE room_id=? AND exam_id=? AND exam_no=?`,
			c.roomID, c.examID, c.examNo).Scan(&oldID, &oldRev, &oldUpdated)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.Exec(`INSERT INTO submissions(
				room_id, exam_id, exam_no, client_uuid, revision, name, class_name, exam_title,
				submitted_at, updated_at, ip, ua, answers_json, scores_json, total_score,
				token_id, last_batch_id, first_received_at, last_received_at
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				c.roomID, c.examID, c.examNo, rec.ClientUUID, rec.Revision, rec.Name, rec.ClassName, rec.ExamTitle,
				rec.SubmittedAt, rec.UpdatedAt, rec.IP, rec.UA, c.answersJSON, c.scoresJSON, rec.TotalScore,
				tok.ID, batchID, now, now); err != nil {
				return IngestResult{}, err
			}
			res.Inserted++
		case err != nil:
			return IngestResult{}, err
		default:
			if !newerIncoming(rec.Revision, rec.UpdatedAt, oldRev, oldUpdated) {
				res.Ignored++
				continue
			}
			if _, err := tx.Exec(`UPDATE submissions SET
				client_uuid=?, revision=?, name=?, class_name=?, exam_title=?,
				submitted_at=?, updated_at=?, ip=?, ua=?, answers_json=?, scores_json=?, total_score=?,
				token_id=?, last_batch_id=?, last_received_at=?
				WHERE id=?`,
				rec.ClientUUID, rec.Revision, rec.Name, rec.ClassName, rec.ExamTitle,
				rec.SubmittedAt, rec.UpdatedAt, rec.IP, rec.UA, c.answersJSON, c.scoresJSON, rec.TotalScore,
				tok.ID, batchID, now, oldID); err != nil {
				return IngestResult{}, err
			}
			res.Updated++
		}
	}

	examID := strings.TrimSpace(batch.ExamID)
	if examID == "" && len(cleaned) > 0 {
		examID = cleaned[0].examID
	}
	if _, err := tx.Exec(`INSERT INTO report_batches(batch_id, room_id, exam_id, count, inserted, updated, ignored, status, error, remote_ip, token_id, created_at)
		VALUES(?,?,?,?,?,?,?,'ok','',?,?,?)`,
		batchID, roomID, examID, res.Received, res.Inserted, res.Updated, res.Ignored, remoteIP, tok.ID, now); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	s.logf("收到上报批次 %s: room=%s exam=%s count=%d inserted=%d updated=%d ignored=%d from=%s",
		batchID, roomID, examID, res.Received, res.Inserted, res.Updated, res.Ignored, remoteIP)
	return res, nil
}

// LogRejected 记录被拒绝的上报请求（鉴权失败/格式错误等）。
func (s *Service) LogRejected(roomID, examID, remoteIP string, tok *ReportToken, msg string) {
	var tokenID any
	if tok != nil {
		tokenID = tok.ID
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, _ = s.db.Exec(`INSERT INTO report_batches(batch_id, room_id, exam_id, count, status, error, remote_ip, token_id, created_at)
		VALUES('',?,?,?, 'rejected', ?,?,?,?)`,
		strings.TrimSpace(roomID), strings.TrimSpace(examID), 0, msg, remoteIP, tokenID, nowStr())
	s.logf("拒绝上报请求: room=%s from=%s reason=%s", roomID, remoteIP, msg)
}

// BatchLog 是上报批次日志的一行。
type BatchLog struct {
	ID        int64  `json:"id"`
	BatchID   string `json:"batch_id"`
	RoomID    string `json:"room_id"`
	ExamID    string `json:"exam_id"`
	Count     int    `json:"count"`
	Inserted  int    `json:"inserted"`
	Updated   int    `json:"updated"`
	Ignored   int    `json:"ignored"`
	Status    string `json:"status"`
	Error     string `json:"error"`
	RemoteIP  string `json:"remote_ip"`
	CreatedAt string `json:"created_at"`
}

func (s *Service) ListBatches(limit int) ([]BatchLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id, batch_id, room_id, exam_id, count, inserted, updated, ignored, status, error, remote_ip, created_at
		FROM report_batches ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BatchLog, 0)
	for rows.Next() {
		var b BatchLog
		if err := rows.Scan(&b.ID, &b.BatchID, &b.RoomID, &b.ExamID, &b.Count, &b.Inserted, &b.Updated, &b.Ignored,
			&b.Status, &b.Error, &b.RemoteIP, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
