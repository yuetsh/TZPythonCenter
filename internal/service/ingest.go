package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"

	"tzpythoncenter/internal/auth"
	"tzpythoncenter/internal/model"
)

type ReportToken struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Token      string `json:"token"`
	RoomID     string `json:"room_id"`
	School     string `json:"school"`
	RoomName   string `json:"room_name"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at"`
}

func (s *Service) ListTokens() ([]ReportToken, error) {
	rows, err := s.db.Query(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at FROM report_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReportToken, 0)
	for rows.Next() {
		var t ReportToken
		var enabled int
		if err := rows.Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		t.Enabled = enabled == 1
		out = append(out, t)
	}
	return out, rows.Err()
}

// CreateToken 创建机房的接入令牌。school/roomName 用于管理台按学校、机房展示；
// roomID 留空且填写了学校或机房名称时自动生成唯一机房标识，教师机无需再配置机房 ID。
func (s *Service) CreateToken(school, roomName, name, roomID string) (ReportToken, error) {
	school = strings.TrimSpace(school)
	roomName = strings.TrimSpace(roomName)
	name = strings.TrimSpace(name)
	roomID = strings.TrimSpace(roomID)
	if len(school) > 100 {
		return ReportToken{}, badRequest("学校名称过长")
	}
	if len(roomName) > 64 {
		return ReportToken{}, badRequest("机房名称过长")
	}
	if len(roomID) > 64 {
		return ReportToken{}, badRequest("机房 ID 过长")
	}
	if school == "" && roomName != "" {
		return ReportToken{}, badRequest("请先选择学校")
	}
	if school != "" {
		ok, err := s.schoolExists(school)
		if err != nil {
			return ReportToken{}, err
		}
		if !ok {
			return ReportToken{}, badRequest("学校不存在，请先添加学校")
		}
	}
	if name == "" {
		name = strings.TrimSpace(school + " " + roomName)
	}
	if name == "" {
		name = "机房上报令牌"
	}
	if len(name) > 64 {
		name = name[:64]
	}
	hasRoomInfo := school != "" || roomName != ""
	if roomName == "" {
		roomName = name
	}
	if roomID == "" && hasRoomInfo {
		roomID = "room-" + auth.RandomToken(4)
	}
	t := ReportToken{
		Name:      name,
		Token:     auth.RandomToken(24),
		RoomID:    roomID,
		School:    school,
		RoomName:  roomName,
		Enabled:   true,
		CreatedAt: nowStr(),
	}
	res, err := s.db.Exec(`INSERT INTO report_tokens(name, token, room_id, school, room_name, enabled, created_at) VALUES(?,?,?,?,?,1,?)`,
		t.Name, t.Token, t.RoomID, t.School, t.RoomName, t.CreatedAt)
	if err != nil {
		return ReportToken{}, err
	}
	t.ID, _ = res.LastInsertId()
	return t, nil
}

// UpdateToken 修改已有令牌的学校、机房名称，并同步到该令牌历史上报数据。
func (s *Service) UpdateToken(id int64, school, roomName string) (ReportToken, error) {
	school = strings.TrimSpace(school)
	roomName = strings.TrimSpace(roomName)
	if id <= 0 {
		return ReportToken{}, badRequest("令牌 ID 无效")
	}
	if school == "" {
		return ReportToken{}, badRequest("请填写学校名称")
	}
	if roomName == "" {
		return ReportToken{}, badRequest("请填写机房名称")
	}
	if len(school) > 100 {
		return ReportToken{}, badRequest("学校名称过长")
	}
	if len(roomName) > 64 {
		return ReportToken{}, badRequest("机房名称过长")
	}
	ok, err := s.schoolExists(school)
	if err != nil {
		return ReportToken{}, err
	}
	if !ok {
		return ReportToken{}, badRequest("学校不存在，请先添加学校")
	}
	// 检查令牌是否存在
	var t ReportToken
	var enabled int
	err = s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at FROM report_tokens WHERE id=?`, id).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt)
	if err == sql.ErrNoRows {
		return ReportToken{}, notFound("令牌不存在")
	}
	if err != nil {
		return ReportToken{}, err
	}
	if _, err := s.db.Exec(`UPDATE report_tokens SET school=?, room_name=? WHERE id=?`, school, roomName, id); err != nil {
		return ReportToken{}, err
	}
	if _, err := s.db.Exec(`UPDATE submissions SET school=?, room_name=? WHERE token_id=?`, school, roomName, id); err != nil {
		return ReportToken{}, err
	}
	if _, err := s.db.Exec(`UPDATE report_batches SET school=?, room_name=? WHERE token_id=?`, school, roomName, id); err != nil {
		return ReportToken{}, err
	}
	t.School = school
	t.RoomName = roomName
	t.Enabled = enabled == 1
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

var reportRoomMu sync.Mutex

// AuthenticateReport 识别上报机房：
//   - 携带 Authorization: Bearer <token> 时按原令牌方式鉴权（若带 X-Signature 同时校验 HMAC-SHA256）；
//   - 未携带令牌时按请求体里的学校、机房名称识别机房，首次出现自动建档。
func (s *Service) AuthenticateReport(authHeader, sigHeader string, rawBody []byte) (*ReportToken, error) {
	authHeader = strings.TrimSpace(authHeader)
	if authHeader == "" {
		return s.resolveRoomByInfo(rawBody)
	}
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
	err := s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at FROM report_tokens WHERE token=?`, plain).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt)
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

// resolveRoomByInfo 按学校 + 机房名称查找机房；不存在时自动创建一个（内部仍生成随机令牌，但教师机无需填写）。
func (s *Service) resolveRoomByInfo(rawBody []byte) (*ReportToken, error) {
	var batch model.ReportBatch
	if err := json.Unmarshal(rawBody, &batch); err != nil {
		return nil, badRequest("请求数据格式错误")
	}
	school := strings.TrimSpace(batch.School)
	roomName := strings.TrimSpace(batch.RoomName)
	if school == "" || roomName == "" {
		return nil, unauthorized("缺少上报凭据：请填写学校名称和机房名称（或配置机房上报码）")
	}
	if len(school) > 100 {
		return nil, badRequest("学校名称过长")
	}
	if len(roomName) > 64 {
		return nil, badRequest("机房名称过长")
	}

	reportRoomMu.Lock()
	defer reportRoomMu.Unlock()

	// 首次上报自动登记学校（先有学校，再有学校下的机房）。
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO schools(name, created_at) VALUES(?,?)`, school, nowStr()); err != nil {
		return nil, err
	}

	var t ReportToken
	var enabled int
	err := s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, enabled, created_at, last_used_at
		FROM report_tokens WHERE school=? AND room_name=? ORDER BY id LIMIT 1`, school, roomName).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &enabled, &t.CreatedAt, &t.LastUsedAt)
	if err == sql.ErrNoRows {
		now := nowStr()
		t = ReportToken{
			Name:      strings.TrimSpace(school + " " + roomName),
			Token:     "auto-" + auth.RandomToken(24),
			RoomID:    "room-" + auth.RandomToken(4),
			School:    school,
			RoomName:  roomName,
			Enabled:   true,
			CreatedAt: now,
		}
		if len(t.Name) > 64 {
			t.Name = t.Name[:64]
		}
		res, ierr := s.db.Exec(`INSERT INTO report_tokens(name, token, room_id, school, room_name, enabled, created_at) VALUES(?,?,?,?,?,1,?)`,
			t.Name, t.Token, t.RoomID, t.School, t.RoomName, t.CreatedAt)
		if ierr != nil {
			return nil, ierr
		}
		t.ID, _ = res.LastInsertId()
		s.logf("免上报码：自动创建机房 %s / %s (room_id=%s)", school, roomName, t.RoomID)
		return &t, nil
	}
	if err != nil {
		return nil, err
	}
	if enabled != 1 {
		return nil, unauthorized("该学校机房已被停用")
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

// Ingest 接收并落库一批上报数据，按 (room_id, session_id, exam_no) upsert。
func (s *Service) Ingest(tok *ReportToken, headerRoomID, remoteIP string, rawBody []byte) (IngestResult, error) {
	var batch model.ReportBatch
	if err := json.Unmarshal(rawBody, &batch); err != nil {
		msg := "请求数据格式错误"
		s.LogRejected(headerRoomID, "", remoteIP, tok, msg)
		return IngestResult{}, badRequest(msg)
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
	// 令牌已绑定机房时以令牌绑定的机房为准，教师机无需填写机房 ID。
	if tok.RoomID != "" {
		roomID = tok.RoomID
	}
	school := tok.School
	roomName := tok.RoomName
	if roomName == "" {
		roomName = tok.Name
	}
	teacherName := strings.TrimSpace(batch.TeacherName)
	if len(teacherName) > 64 {
		teacherName = teacherName[:64]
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
		sessionID, sessionName  string
		school                  string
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
		if tok.RoomID != "" {
			recRoom = tok.RoomID
		} else if recRoom == "" {
			recRoom = roomID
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
		sessionID := strings.TrimSpace(rec.SessionID)
		if sessionID == "" {
			sessionID = strings.TrimSpace(batch.SessionID)
		}
		if sessionID == "" {
			// 兼容旧版教师机：无场次信息时以 exam_id 作为场次键
			sessionID = examID
		}
		sessionName := strings.TrimSpace(rec.SessionName)
		if sessionName == "" {
			sessionName = strings.TrimSpace(batch.SessionName)
		}
		if len(sessionID) > 100 {
			sessionID = sessionID[:100]
		}
		if len(sessionName) > 100 {
			sessionName = sessionName[:100]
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
		recSchool := strings.TrimSpace(rec.School)
		if recSchool == "" {
			recSchool = school
		}
		cleaned = append(cleaned, cleanedRec{
			rec: rec, examNo: examNo, examID: examID, roomID: recRoom,
			sessionID: sessionID, sessionName: sessionName, school: recSchool,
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
		err = tx.QueryRow(`SELECT id, revision, updated_at FROM submissions WHERE room_id=? AND session_id=? AND exam_no=?`,
			c.roomID, c.sessionID, c.examNo).Scan(&oldID, &oldRev, &oldUpdated)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.Exec(`INSERT INTO submissions(
				room_id, school, room_name, teacher_name, exam_id, session_id, session_name, exam_no, client_uuid, revision, name, class_name, exam_title,
				submitted_at, updated_at, ip, ua, answers_json, scores_json, total_score,
				token_id, last_batch_id, first_received_at, last_received_at
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				c.roomID, c.school, roomName, teacherName, c.examID, c.sessionID, c.sessionName, c.examNo, rec.ClientUUID, rec.Revision, rec.Name, rec.ClassName, rec.ExamTitle,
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
				client_uuid=?, revision=?, name=?, class_name=?, exam_title=?, session_name=?,
				submitted_at=?, updated_at=?, ip=?, ua=?, answers_json=?, scores_json=?, total_score=?,
				school=?, room_name=?, teacher_name=?, token_id=?, last_batch_id=?, last_received_at=?
				WHERE id=?`,
				rec.ClientUUID, rec.Revision, rec.Name, rec.ClassName, rec.ExamTitle, c.sessionName,
				rec.SubmittedAt, rec.UpdatedAt, rec.IP, rec.UA, c.answersJSON, c.scoresJSON, rec.TotalScore,
				c.school, roomName, teacherName, tok.ID, batchID, now, oldID); err != nil {
				return IngestResult{}, err
			}
			res.Updated++
		}
	}

	examID := strings.TrimSpace(batch.ExamID)
	if examID == "" && len(cleaned) > 0 {
		examID = cleaned[0].examID
	}
	batchSessionID := strings.TrimSpace(batch.SessionID)
	batchSessionName := strings.TrimSpace(batch.SessionName)
	if len(cleaned) > 0 {
		if batchSessionID == "" {
			batchSessionID = cleaned[0].sessionID
		}
		if batchSessionName == "" {
			batchSessionName = cleaned[0].sessionName
		}
	}
	if batchSessionID == "" {
		batchSessionID = examID
	}
	if len(batchSessionID) > 100 {
		batchSessionID = batchSessionID[:100]
	}
	if len(batchSessionName) > 100 {
		batchSessionName = batchSessionName[:100]
	}
	if _, err := tx.Exec(`INSERT INTO report_batches(batch_id, room_id, school, room_name, teacher_name, exam_id, session_id, session_name, count, inserted, updated, ignored, status, error, remote_ip, token_id, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'ok','',?,?,?)`,
		batchID, roomID, school, roomName, teacherName, examID, batchSessionID, batchSessionName, res.Received, res.Inserted, res.Updated, res.Ignored, remoteIP, tok.ID, now); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	s.logf("收到上报批次 %s: room=%s exam=%s session=%s count=%d inserted=%d updated=%d ignored=%d from=%s",
		batchID, roomID, examID, batchSessionID, res.Received, res.Inserted, res.Updated, res.Ignored, remoteIP)
	return res, nil
}

// LogRejected 记录被拒绝的上报请求（鉴权失败/格式错误等）。
func (s *Service) LogRejected(roomID, examID, remoteIP string, tok *ReportToken, msg string) {
	var tokenID any
	var school, roomName string
	if tok != nil {
		tokenID = tok.ID
		school = tok.School
		roomName = tok.RoomName
		if roomName == "" {
			roomName = tok.Name
		}
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, _ = s.db.Exec(`INSERT INTO report_batches(batch_id, room_id, school, room_name, exam_id, count, status, error, remote_ip, token_id, created_at)
		VALUES('',?,?,?,?,?, 'rejected', ?,?,?,?)`,
		strings.TrimSpace(roomID), school, roomName, strings.TrimSpace(examID), 0, msg, remoteIP, tokenID, nowStr())
	s.logf("拒绝上报请求: room=%s from=%s reason=%s", roomID, remoteIP, msg)
}

// BatchLog 是上报批次日志的一行。
type BatchLog struct {
	ID          int64  `json:"id"`
	BatchID     string `json:"batch_id"`
	RoomID      string `json:"room_id"`
	School      string `json:"school"`
	RoomName    string `json:"room_name"`
	TeacherName string `json:"teacher_name"`
	ExamID      string `json:"exam_id"`
	SessionID   string `json:"session_id"`
	SessionName string `json:"session_name"`
	Count       int    `json:"count"`
	Inserted    int    `json:"inserted"`
	Updated     int    `json:"updated"`
	Ignored     int    `json:"ignored"`
	Status      string `json:"status"`
	Error       string `json:"error"`
	RemoteIP    string `json:"remote_ip"`
	CreatedAt   string `json:"created_at"`
}

func (s *Service) ListBatches(limit int) ([]BatchLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id, batch_id, room_id, school, room_name, teacher_name, exam_id, session_id, session_name, count, inserted, updated, ignored, status, error, remote_ip, created_at
		FROM report_batches ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BatchLog, 0)
	for rows.Next() {
		var b BatchLog
		if err := rows.Scan(&b.ID, &b.BatchID, &b.RoomID, &b.School, &b.RoomName, &b.TeacherName, &b.ExamID, &b.SessionID, &b.SessionName, &b.Count, &b.Inserted, &b.Updated, &b.Ignored,
			&b.Status, &b.Error, &b.RemoteIP, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
