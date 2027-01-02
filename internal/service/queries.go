package service

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"

	"tzpythoncenter/internal/model"
)

type RoomInfo struct {
	RoomID        string `json:"room_id"`
	School        string `json:"school"`
	RoomName      string `json:"room_name"`
	SubmissionCnt int    `json:"submission_count"`
	ExamCnt       int    `json:"exam_count"`
	LastReceived  string `json:"last_received_at"`
}

type ExamInfo struct {
	RoomID        string `json:"room_id"`
	School        string `json:"school"`
	RoomName      string `json:"room_name"`
	ExamID        string `json:"exam_id"`
	ExamTitle     string `json:"exam_title"`
	SessionID     string `json:"session_id"`
	SessionName   string `json:"session_name"`
	SubmissionCnt int    `json:"submission_count"`
	LastReceived  string `json:"last_received_at"`
}

type SubmissionSummary struct {
	ID              int64    `json:"id"`
	RoomID          string   `json:"room_id"`
	School          string   `json:"school"`
	RoomName        string   `json:"room_name"`
	TeacherName     string   `json:"teacher_name"`
	ExamID          string   `json:"exam_id"`
	ExamTitle       string   `json:"exam_title"`
	SessionID       string   `json:"session_id"`
	SessionName     string   `json:"session_name"`
	ExamNo          string   `json:"exam_no"`
	Name            string   `json:"name"`
	ClassName       string   `json:"class_name"`
	TotalScore      *float64 `json:"total_score"`
	Revision        int      `json:"revision"`
	SubmittedAt     string   `json:"submitted_at"`
	UpdatedAt       string   `json:"updated_at"`
	FirstReceivedAt string   `json:"first_received_at"`
	LastReceivedAt  string   `json:"last_received_at"`
	LastBatchID     string   `json:"last_batch_id"`
}

type SubmissionDetail struct {
	ScoreVersion int `json:"score_version"`
	SubmissionSummary
	ClientUUID string                     `json:"client_uuid"`
	IP         string                     `json:"ip"`
	UA         string                     `json:"ua"`
	Answers    map[string]json.RawMessage `json:"answers"`
	Scores     []model.ReportScore        `json:"scores"`
	Paper      *model.ReportPaper         `json:"paper,omitempty"`
}

type SubmissionFilter struct {
	School    string
	RoomID    string
	ExamID    string
	SessionID string
	Q         string
	Page      int
	PageSize  int
}

type Info struct {
	AppName            string              `json:"app_name"`
	Version            string              `json:"version"`
	Schools            int                 `json:"schools"`
	Classes            int                 `json:"classes"`
	Students           int                 `json:"students"`
	Teachers           int                 `json:"teachers"`
	ReportedStudents   int                 `json:"reported_students"`
	SchoolStudentStats []SchoolStudentStat `json:"school_student_stats"`
	Rooms              int                 `json:"rooms"`
	Exams              int                 `json:"exams"`
	Submissions        int                 `json:"submissions"`
	Batches            int                 `json:"batches"`
	Tokens             int                 `json:"tokens"`
	LastReportAt       string              `json:"last_report_at"`
	RecentBatches      []BatchLog          `json:"recent_batches"`
}

func (s *Service) Info(appName string) (Info, error) {
	info := Info{AppName: appName, Version: s.version}
	count := func(q string) int {
		var n int
		_ = s.db.QueryRow(q).Scan(&n)
		return n
	}
	info.Schools = count(`SELECT COUNT(*) FROM schools`)
	classes, students, teachers, err := s.rosterCounts()
	if err != nil {
		return info, err
	}
	info.Classes, info.Students, info.Teachers = classes, students, teachers
	stats, reported, err := s.studentReportStats()
	if err != nil {
		return info, err
	}
	info.SchoolStudentStats = stats
	info.ReportedStudents = reported
	// 机房数包含「学校与机房」中已登记的机房以及历史上报中出现过的机房。
	_ = s.db.QueryRow(`SELECT COUNT(DISTINCT room_id) FROM (
		SELECT room_id FROM report_tokens WHERE room_id <> ''
		UNION
		SELECT room_id FROM submissions WHERE room_id <> ''
	)`).Scan(&info.Rooms)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM (SELECT DISTINCT room_id, exam_id, session_id FROM submissions)`).Scan(&info.Exams)
	info.Submissions = count(`SELECT COUNT(*) FROM submissions`)
	info.Batches = count(`SELECT COUNT(*) FROM report_batches`)
	info.Tokens = count(`SELECT COUNT(*) FROM report_tokens`)
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(created_at),'') FROM report_batches WHERE status='ok'`).Scan(&info.LastReportAt)
	recent, err := s.ListBatches(10)
	if err != nil {
		return info, err
	}
	info.RecentBatches = recent
	return info, nil
}

func (s *Service) ListRooms() ([]RoomInfo, error) {
	rows, err := s.db.Query(`SELECT room_id, COALESCE(MAX(school),''), COALESCE(MAX(room_name),''), COUNT(*), COUNT(DISTINCT session_id), MAX(last_received_at)
		FROM submissions GROUP BY room_id ORDER BY COALESCE(MAX(school),''), COALESCE(MAX(room_name),''), room_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RoomInfo, 0)
	for rows.Next() {
		var r RoomInfo
		if err := rows.Scan(&r.RoomID, &r.School, &r.RoomName, &r.SubmissionCnt, &r.ExamCnt, &r.LastReceived); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DirectoryRoom 是公开的学校/机房目录项，供教师机选择并绑定机房。
type DirectoryRoom struct {
	RoomID   string `json:"room_id"`
	School   string `json:"school"`
	RoomName string `json:"room_name"`
}

// Directory 是公开的学校/机房目录。
type Directory struct {
	Schools []string        `json:"schools"`
	Rooms   []DirectoryRoom `json:"rooms"`
}

// Directory 汇总数据中心已登记的学校与已启用的机房，供教师机选择并申请绑定。
func (s *Service) Directory() (Directory, error) {
	out := Directory{Schools: []string{}, Rooms: []DirectoryRoom{}}
	seenSchool := map[string]bool{}
	addSchool := func(school string) {
		school = strings.TrimSpace(school)
		if school == "" || seenSchool[school] {
			return
		}
		seenSchool[school] = true
		out.Schools = append(out.Schools, school)
	}

	srows, err := s.db.Query(`SELECT name FROM schools ORDER BY name`)
	if err != nil {
		return Directory{}, err
	}
	for srows.Next() {
		var name string
		if err := srows.Scan(&name); err != nil {
			srows.Close()
			return Directory{}, err
		}
		addSchool(name)
	}
	if err := srows.Err(); err != nil {
		srows.Close()
		return Directory{}, err
	}
	srows.Close()

	rows, err := s.db.Query(`SELECT room_id, school, room_name FROM report_tokens
		WHERE enabled=1 AND school<>'' AND room_name<>'' ORDER BY school, room_name, id`)
	if err != nil {
		return Directory{}, err
	}
	defer rows.Close()
	seenRoom := map[string]bool{}
	for rows.Next() {
		var roomID, school, roomName string
		if err := rows.Scan(&roomID, &school, &roomName); err != nil {
			return Directory{}, err
		}
		roomID = strings.TrimSpace(roomID)
		school = strings.TrimSpace(school)
		roomName = strings.TrimSpace(roomName)
		if school == "" || roomName == "" {
			continue
		}
		key := school + "\x00" + roomName
		if seenRoom[key] {
			continue
		}
		seenRoom[key] = true
		out.Rooms = append(out.Rooms, DirectoryRoom{RoomID: roomID, School: school, RoomName: roomName})
		addSchool(school)
	}
	if err := rows.Err(); err != nil {
		return Directory{}, err
	}
	sort.Strings(out.Schools)
	return out, nil
}

func (s *Service) ListExams(school, roomID string) ([]ExamInfo, error) {
	q := `SELECT room_id, COALESCE(MAX(school),''), COALESCE(MAX(room_name),''), exam_id, COALESCE(MAX(exam_title),''),
		session_id, COALESCE(MAX(session_name),''), COUNT(*), MAX(last_received_at)
		FROM submissions`
	var conds []string
	var args []any
	if strings.TrimSpace(school) != "" {
		conds = append(conds, `school=?`)
		args = append(args, strings.TrimSpace(school))
	}
	if strings.TrimSpace(roomID) != "" {
		conds = append(conds, `room_id=?`)
		args = append(args, strings.TrimSpace(roomID))
	}
	if len(conds) > 0 {
		q += ` WHERE ` + strings.Join(conds, ` AND `)
	}
	q += ` GROUP BY room_id, exam_id, session_id ORDER BY COALESCE(MAX(school),''), COALESCE(MAX(room_name),''), room_id, exam_id, session_id`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ExamInfo, 0)
	for rows.Next() {
		var e ExamInfo
		if err := rows.Scan(&e.RoomID, &e.School, &e.RoomName, &e.ExamID, &e.ExamTitle, &e.SessionID, &e.SessionName, &e.SubmissionCnt, &e.LastReceived); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func normalizeFilter(f SubmissionFilter) SubmissionFilter {
	f.School = strings.TrimSpace(f.School)
	f.RoomID = strings.TrimSpace(f.RoomID)
	f.ExamID = strings.TrimSpace(f.ExamID)
	f.SessionID = strings.TrimSpace(f.SessionID)
	f.Q = strings.TrimSpace(f.Q)
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 {
		f.PageSize = 50
	}
	if f.PageSize > 500 {
		f.PageSize = 500
	}
	return f
}

func (s *Service) buildSubmissionWhere(f SubmissionFilter) (string, []any) {
	var conds []string
	var args []any
	if f.School != "" {
		conds = append(conds, `school=?`)
		args = append(args, f.School)
	}
	if f.RoomID != "" {
		conds = append(conds, `room_id=?`)
		args = append(args, f.RoomID)
	}
	if f.ExamID != "" {
		conds = append(conds, `exam_id=?`)
		args = append(args, f.ExamID)
	}
	if f.SessionID != "" {
		conds = append(conds, `session_id=?`)
		args = append(args, f.SessionID)
	}
	if f.Q != "" {
		like := "%" + f.Q + "%"
		conds = append(conds, `(exam_no LIKE ? OR name LIKE ? OR class_name LIKE ? OR session_name LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (s *Service) ListSubmissions(f SubmissionFilter) ([]SubmissionSummary, int, error) {
	f = normalizeFilter(f)
	where, args := s.buildSubmissionWhere(f)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM submissions`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT id, room_id, school, room_name, teacher_name, exam_id, exam_title, session_id, session_name, exam_no, name, class_name, total_score, revision,
		submitted_at, updated_at, first_received_at, last_received_at, last_batch_id
		FROM submissions` + where + ` ORDER BY school, room_name, room_id, exam_id, session_id, exam_no LIMIT ? OFFSET ?`
	args = append(args, f.PageSize, (f.Page-1)*f.PageSize)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]SubmissionSummary, 0)
	for rows.Next() {
		var r SubmissionSummary
		var total sql.NullFloat64
		if err := rows.Scan(&r.ID, &r.RoomID, &r.School, &r.RoomName, &r.TeacherName, &r.ExamID, &r.ExamTitle, &r.SessionID, &r.SessionName, &r.ExamNo, &r.Name, &r.ClassName,
			&total, &r.Revision, &r.SubmittedAt, &r.UpdatedAt, &r.FirstReceivedAt, &r.LastReceivedAt, &r.LastBatchID); err != nil {
			return nil, 0, err
		}
		if total.Valid {
			v := total.Float64
			r.TotalScore = &v
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Service) GetSubmission(id int64) (*SubmissionDetail, error) {
	var d SubmissionDetail
	var total sql.NullFloat64
	var answersJSON, scoresJSON, paperJSON string
	err := s.db.QueryRow(`SELECT id, room_id, school, room_name, teacher_name, exam_id, exam_title, session_id, session_name, exam_no, name, class_name, total_score, revision,
		submitted_at, updated_at, first_received_at, last_received_at, last_batch_id,
		client_uuid, ip, ua, answers_json, scores_json,score_version,
        COALESCE((SELECT paper_json FROM submission_papers WHERE snapshot_key=submissions.snapshot_key),'')
        FROM submissions WHERE id=?`, id).Scan(
		&d.ID, &d.RoomID, &d.School, &d.RoomName, &d.TeacherName, &d.ExamID, &d.ExamTitle, &d.SessionID, &d.SessionName, &d.ExamNo, &d.Name, &d.ClassName, &total, &d.Revision,
		&d.SubmittedAt, &d.UpdatedAt, &d.FirstReceivedAt, &d.LastReceivedAt, &d.LastBatchID,
		&d.ClientUUID, &d.IP, &d.UA, &answersJSON, &scoresJSON, &d.ScoreVersion, &paperJSON)
	if err == sql.ErrNoRows {
		return nil, notFound("记录不存在")
	}
	if err != nil {
		return nil, err
	}
	if total.Valid {
		v := total.Float64
		d.TotalScore = &v
	}
	d.Answers = map[string]json.RawMessage{}
	_ = json.Unmarshal([]byte(answersJSON), &d.Answers)
	d.Scores = []model.ReportScore{}
	_ = json.Unmarshal([]byte(scoresJSON), &d.Scores)
	if paperJSON != "" {
		var paper model.ReportPaper
		if json.Unmarshal([]byte(paperJSON), &paper) == nil && len(paper.Questions) > 0 {
			d.Paper = &paper
		}
	}
	return &d, nil
}

// loadExportRows 取出符合筛选条件的全部记录（不分页），按机房、考试、准考证号排序。
func (s *Service) loadExportRows(f SubmissionFilter) ([]SubmissionDetail, error) {
	f = normalizeFilter(f)
	where, args := s.buildSubmissionWhere(f)
	q := `SELECT id, room_id, school, room_name, teacher_name, exam_id, exam_title, session_id, session_name, exam_no, name, class_name, total_score, revision,
		submitted_at, updated_at, first_received_at, last_received_at, last_batch_id,
		client_uuid, ip, ua, answers_json, scores_json
		FROM submissions` + where + ` ORDER BY school, room_name, room_id, exam_id, session_id, exam_no`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SubmissionDetail
	for rows.Next() {
		var d SubmissionDetail
		var total sql.NullFloat64
		var answersJSON, scoresJSON string
		if err := rows.Scan(&d.ID, &d.RoomID, &d.School, &d.RoomName, &d.TeacherName, &d.ExamID, &d.ExamTitle, &d.SessionID, &d.SessionName, &d.ExamNo, &d.Name, &d.ClassName, &total, &d.Revision,
			&d.SubmittedAt, &d.UpdatedAt, &d.FirstReceivedAt, &d.LastReceivedAt, &d.LastBatchID,
			&d.ClientUUID, &d.IP, &d.UA, &answersJSON, &scoresJSON); err != nil {
			return nil, err
		}
		if total.Valid {
			v := total.Float64
			d.TotalScore = &v
		}
		d.Answers = map[string]json.RawMessage{}
		_ = json.Unmarshal([]byte(answersJSON), &d.Answers)
		d.Scores = []model.ReportScore{}
		_ = json.Unmarshal([]byte(scoresJSON), &d.Scores)
		out = append(out, d)
	}
	return out, rows.Err()
}
