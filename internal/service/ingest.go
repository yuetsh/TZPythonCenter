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
	School     string `json:"school"`
	RoomName   string `json:"room_name"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at"`

	Bound       bool   `json:"bound"`
	BoundAt     string `json:"bound_at"`
	BoundName   string `json:"bound_name"`
	BoundIP     string `json:"bound_ip"`
	BoundRemark string `json:"bound_remark"`
}

// tokenQueryer 兼容 *sql.DB 与 *sql.Tx 的单行查询。
type tokenQueryer interface {
	QueryRow(query string, args ...any) *sql.Row
}

// roomTokenExists 检查同校同名机房是否已被占用；excludeID 供修改时排除自身。
func roomTokenExists(q tokenQueryer, school, roomName string, excludeID int64) (bool, error) {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM report_tokens WHERE school=? AND room_name=? AND id<>?`,
		school, roomName, excludeID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// roomIDExists 检查机房 ID 是否已被占用。
func roomIDExists(q tokenQueryer, roomID string) (bool, error) {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM report_tokens WHERE room_id=?`, roomID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Service) ListTokens() ([]ReportToken, error) {
	rows, err := s.db.Query(`SELECT t.id, t.name, t.token, t.room_id, t.school, t.room_name, t.created_at, t.last_used_at,
		COALESCE(b.decided_at,''), COALESCE(b.client_name,''), COALESCE(b.client_ip,''), COALESCE(b.remark,'')
		FROM report_tokens t
		LEFT JOIN room_bindings b ON b.id = (
			SELECT MAX(b2.id) FROM room_bindings b2 WHERE b2.token_id=t.id AND b2.status='approved'
		)
		ORDER BY t.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ReportToken, 0)
	for rows.Next() {
		var t ReportToken
		if err := rows.Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &t.CreatedAt, &t.LastUsedAt,
			&t.BoundAt, &t.BoundName, &t.BoundIP, &t.BoundRemark); err != nil {
			return nil, err
		}
		t.Bound = t.BoundAt != ""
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
	if dup, err := roomTokenExists(s.db, school, roomName, 0); err != nil {
		return ReportToken{}, err
	} else if dup {
		return ReportToken{}, badRequest("该校已存在同名机房")
	}
	if roomID != "" {
		if dup, err := roomIDExists(s.db, roomID); err != nil {
			return ReportToken{}, err
		} else if dup {
			return ReportToken{}, badRequest("机房 ID 已存在")
		}
	}
	t := ReportToken{
		Name:      name,
		Token:     auth.RandomToken(24),
		RoomID:    roomID,
		School:    school,
		RoomName:  roomName,
		CreatedAt: nowStr(),
	}
	res, err := s.db.Exec(`INSERT INTO report_tokens(name, token, room_id, school, room_name, created_at) VALUES(?,?,?,?,?,?)`,
		t.Name, t.Token, t.RoomID, t.School, t.RoomName, t.CreatedAt)
	if err != nil {
		if isUniqueErr(err) {
			return ReportToken{}, badRequest("机房名称或机房 ID 与已有记录重复")
		}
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
	tx, err := s.db.Begin()
	if err != nil {
		return ReportToken{}, err
	}
	defer tx.Rollback()
	// 检查令牌是否存在
	var t ReportToken
	err = tx.QueryRow(`SELECT id, name, token, room_id, school, room_name, created_at, last_used_at FROM report_tokens WHERE id=?`, id).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &t.CreatedAt, &t.LastUsedAt)
	if err == sql.ErrNoRows {
		return ReportToken{}, notFound("令牌不存在")
	}
	if err != nil {
		return ReportToken{}, err
	}
	if school != t.School || roomName != t.RoomName {
		var bound int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM room_bindings WHERE token_id=? AND status='approved'`, id).Scan(&bound); err != nil {
			return ReportToken{}, err
		}
		if bound > 0 {
			return ReportToken{}, badRequest("该机房已被教师机绑定，请先解除绑定后再修改学校或机房名称")
		}
	}
	if dup, err := roomTokenExists(tx, school, roomName, id); err != nil {
		return ReportToken{}, err
	} else if dup {
		return ReportToken{}, badRequest("该校已存在同名机房")
	}
	if _, err := tx.Exec(`UPDATE report_tokens SET school=?, room_name=? WHERE id=?`, school, roomName, id); err != nil {
		if isUniqueErr(err) {
			return ReportToken{}, badRequest("该校已存在同名机房")
		}
		return ReportToken{}, err
	}
	if _, err := tx.Exec(`UPDATE submissions SET school=?, room_name=? WHERE token_id=?`, school, roomName, id); err != nil {
		return ReportToken{}, err
	}
	if _, err := tx.Exec(`UPDATE report_batches SET school=?, room_name=? WHERE token_id=?`, school, roomName, id); err != nil {
		return ReportToken{}, err
	}
	if _, err := tx.Exec(`UPDATE room_bindings SET school=?, room_name=? WHERE token_id=?`, school, roomName, id); err != nil {
		return ReportToken{}, err
	}
	if err := tx.Commit(); err != nil {
		return ReportToken{}, err
	}
	t.School = school
	t.RoomName = roomName
	return t, nil
}

func (s *Service) DeleteToken(id int64) error {
	_, _ = s.db.Exec(`DELETE FROM room_bindings WHERE token_id=?`, id)
	res, err := s.db.Exec(`DELETE FROM report_tokens WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("令牌不存在")
	}
	return nil
}

// LoadReportToken 校验 Authorization 中的令牌存在、启用且已有已批准的机房绑定。
// 不读取请求体、不校验 HMAC，供上报入口在读取大请求体前先完成鉴权。
func (s *Service) LoadReportToken(authHeader string) (*ReportToken, error) {
	authHeader = strings.TrimSpace(authHeader)
	if authHeader == "" {
		return nil, unauthorized("缺少上报令牌：请先在教师机完成机房绑定")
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
	err := s.db.QueryRow(`SELECT id, name, token, room_id, school, room_name, created_at, last_used_at FROM report_tokens WHERE token=?`, plain).
		Scan(&t.ID, &t.Name, &t.Token, &t.RoomID, &t.School, &t.RoomName, &t.CreatedAt, &t.LastUsedAt)
	if err == sql.ErrNoRows {
		return nil, unauthorized("上报令牌无效，请重新绑定机房")
	}
	if err != nil {
		return nil, err
	}
	var bound int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM room_bindings WHERE token_id=? AND status='approved'`, t.ID).Scan(&bound); err != nil {
		return nil, err
	}
	if bound == 0 {
		return nil, unauthorized("机房尚未绑定，请先在教师机完成绑定")
	}
	return &t, nil
}

// VerifyReportSignature 校验可选的 HMAC 签名；未提供签名时保持兼容不校验。
func (s *Service) VerifyReportSignature(tok *ReportToken, sigHeader string, rawBody []byte) error {
	if sig := strings.TrimSpace(sigHeader); sig != "" {
		mac := hmac.New(sha256.New, []byte(tok.Token))
		mac.Write(rawBody)
		want := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(want)) {
			return unauthorized("签名校验失败")
		}
	}
	return nil
}

// TouchReportToken 刷新令牌最近使用时间。
func (s *Service) TouchReportToken(tok *ReportToken) {
	if tok == nil {
		return
	}
	_, _ = s.db.Exec(`UPDATE report_tokens SET last_used_at=? WHERE id=?`, nowStr(), tok.ID)
}

// AuthenticateReport 校验令牌、已批准绑定与可选签名，并刷新最近使用时间。
func (s *Service) AuthenticateReport(authHeader, sigHeader string, rawBody []byte) (*ReportToken, error) {
	tok, err := s.LoadReportToken(authHeader)
	if err != nil {
		return nil, err
	}
	if err := s.VerifyReportSignature(tok, sigHeader, rawBody); err != nil {
		return nil, err
	}
	s.TouchReportToken(tok)
	return tok, nil
}

// IngestResult 是一批上报的处理结果。
type IngestResult struct {
	Duplicates int    `json:"duplicates"` // ignored 中内容、身份和版本均相同的重复记录
	BatchID    string `json:"batch_id"`
	Received   int    `json:"received"`
	Inserted   int    `json:"inserted"`
	Updated    int    `json:"updated"`
	Ignored    int    `json:"ignored"`
}

const maxRecordsPerBatch = 5000

// 上报批次日志（成功与拒绝）只保留最近记录，避免拒绝请求持续膨胀数据库。
const maxReportLogRows = 5000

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
		if rec.ScoreVersion < 0 {
			return IngestResult{}, badRequest("无效成绩版本")
		}
		if len(batch.Questions) > 0 && batch.ExamID != "" && rec.ExamID != "" && batch.ExamID != rec.ExamID {
			return IngestResult{}, badRequest("题目快照与记录试卷编号不一致")
		}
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
		// 学校以机房令牌绑定身份为准，记录里的 school 不覆盖令牌身份。
		recSchool := school
		cleaned = append(cleaned, cleanedRec{
			rec: rec, examNo: examNo, examID: examID, roomID: recRoom,
			sessionID: sessionID, sessionName: sessionName, school: recSchool,
			answersJSON: string(answersJSON), scoresJSON: string(scoresJSON),
		})
	}

	var paperJSON, snapshotKey string
	if len(batch.Questions) > 0 {
		pb, perr := json.Marshal(model.ReportPaper{MultiplePartial: batch.MultiplePartial, Questions: batch.Questions})
		if perr != nil {
			return IngestResult{}, perr
		}
		paperJSON = string(pb)
		hash := sha256.Sum256(pb)
		snapshotKey = hex.EncodeToString(hash[:])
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
		var oldRev, oldVersion int
		var oldUpdated, oldUUID, oldSnapshot, oldExam string
		var matches bool
		err = tx.QueryRow(`SELECT id,revision,score_version,updated_at,client_uuid,snapshot_key,exam_id,
			(total_score IS ? AND answers_json=? AND scores_json=?)
			FROM submissions WHERE room_id=? AND session_id=? AND exam_no=?`,
			rec.TotalScore, c.answersJSON, c.scoresJSON, c.roomID, c.sessionID, c.examNo).
			Scan(&oldID, &oldRev, &oldVersion, &oldUpdated, &oldUUID, &oldSnapshot, &oldExam, &matches)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.Exec(`INSERT INTO submissions(
				room_id, school, room_name, exam_id, session_id, session_name, exam_no, client_uuid, revision, name, class_name, exam_title,
				submitted_at, updated_at, ip, ua, answers_json, scores_json, total_score,
				token_id, last_batch_id, first_received_at, last_received_at,score_version,snapshot_key
			) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				c.roomID, c.school, roomName, c.examID, c.sessionID, c.sessionName, c.examNo, rec.ClientUUID, rec.Revision, rec.Name, rec.ClassName, rec.ExamTitle,
				rec.SubmittedAt, rec.UpdatedAt, rec.IP, rec.UA, c.answersJSON, c.scoresJSON, rec.TotalScore,
				tok.ID, batchID, now, now, rec.ScoreVersion, snapshotKey); err != nil {
				return IngestResult{}, err
			}
			res.Inserted++
		case err != nil:
			return IngestResult{}, err
		default:
			if oldExam != c.examID || !newerIncoming(rec.Revision, rec.ScoreVersion, oldRev, oldVersion) {
				if oldExam == c.examID && rec.Revision == oldRev && rec.ScoreVersion == oldVersion && rec.ClientUUID == oldUUID && matches && snapshotKey == oldSnapshot && rec.UpdatedAt == oldUpdated {
					res.Duplicates++
				}
				res.Ignored++
				continue
			}
			if _, err := tx.Exec(`UPDATE submissions SET
				client_uuid=?, revision=?, name=?, class_name=?, exam_title=?, session_name=?,
				submitted_at=?, updated_at=?, ip=?, ua=?, answers_json=?, scores_json=?, total_score=?,
				school=?, room_name=?, token_id=?, last_batch_id=?, last_received_at=?,score_version=?,snapshot_key=COALESCE(NULLIF(?,''),snapshot_key)
				WHERE id=?`,
				rec.ClientUUID, rec.Revision, rec.Name, rec.ClassName, rec.ExamTitle, c.sessionName,
				rec.SubmittedAt, rec.UpdatedAt, rec.IP, rec.UA, c.answersJSON, c.scoresJSON, rec.TotalScore,
				c.school, roomName, tok.ID, batchID, now, rec.ScoreVersion, snapshotKey, oldID); err != nil {
				return IngestResult{}, err
			}
			res.Updated++
		}
	}
	if snapshotKey != "" && res.Inserted+res.Updated > 0 {
		if _, err := tx.Exec(`INSERT INTO submission_papers(snapshot_key,paper_json,updated_at) VALUES(?,?,?) ON CONFLICT(snapshot_key) DO NOTHING`, snapshotKey, paperJSON, now); err != nil {
			return IngestResult{}, err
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
	if _, err := tx.Exec(`INSERT INTO report_batches(batch_id, room_id, school, room_name, exam_id, session_id, session_name, count, inserted, updated, ignored, status, error, remote_ip, token_id, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,'ok','',?,?,?)`,
		batchID, roomID, school, roomName, examID, batchSessionID, batchSessionName, res.Received, res.Inserted, res.Updated, res.Ignored, remoteIP, tok.ID, now); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	s.trimReportLogs(maxReportLogRows)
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
	s.trimReportLogs(maxReportLogRows)
	s.logf("拒绝上报请求: room=%s from=%s reason=%s", roomID, remoteIP, msg)
}

// trimReportLogs 只保留最近 limit 条上报批次日志。
func (s *Service) trimReportLogs(limit int) {
	if limit <= 0 {
		return
	}
	_, _ = s.db.Exec(`DELETE FROM report_batches WHERE id IN (
		SELECT id FROM report_batches ORDER BY id DESC LIMIT -1 OFFSET ?
	)`, limit)
}

// BatchLog 是上报批次日志的一行。
type BatchLog struct {
	ID          int64  `json:"id"`
	BatchID     string `json:"batch_id"`
	RoomID      string `json:"room_id"`
	School      string `json:"school"`
	RoomName    string `json:"room_name"`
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
	rows, err := s.db.Query(`SELECT id, batch_id, room_id, school, room_name, exam_id, session_id, session_name, count, inserted, updated, ignored, status, error, remote_ip, created_at
		FROM report_batches ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BatchLog, 0)
	for rows.Next() {
		var b BatchLog
		if err := rows.Scan(&b.ID, &b.BatchID, &b.RoomID, &b.School, &b.RoomName, &b.ExamID, &b.SessionID, &b.SessionName, &b.Count, &b.Inserted, &b.Updated, &b.Ignored,
			&b.Status, &b.Error, &b.RemoteIP, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
