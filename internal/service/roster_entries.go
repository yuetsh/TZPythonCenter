package service

import (
	"bytes"
	"crypto/sha1"
	"database/sql"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// RosterEntry 是名单库中的一名学生/教师记录，用于管理台展示与逐条维护。
type RosterEntry struct {
	ID        int64  `json:"id"`
	RosterID  string `json:"roster_id"`
	School    string `json:"school"`
	ClassName string `json:"class_name"`
	Name      string `json:"name"`
	ExamNo    string `json:"exam_no"`
	RoomID    string `json:"room_id"`
}

// RosterEntryInput 是新增 / 编辑名单条目的请求体。
type RosterEntryInput struct {
	Kind      string `json:"kind"`
	School    string `json:"school"`
	ClassName string `json:"class_name"`
	Name      string `json:"name"`
	ExamNo    string `json:"exam_no"`
	RoomID    string `json:"room_id"`
}

// CenterTeacherExamNo 为教师名单中未提供准考证号的任课老师生成稳定考号：
// 「TA」+ 4 位数字，与教师机生成规则一致。
func CenterTeacherExamNo(school, name string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(school) + "\x00" + strings.TrimSpace(name)))
	n := binary.BigEndian.Uint32(sum[:4]) % 10000
	return fmt.Sprintf("TA%04d", n)
}

func insertRosterEntryTx(tx *sql.Tx, rosterID, kind, rosterSchool, school, className, name, examNo, roomID, now string) error {
	school = strings.TrimSpace(school)
	if school == "" {
		school = strings.TrimSpace(rosterSchool)
	}
	className = strings.TrimSpace(className)
	name = strings.TrimSpace(name)
	examNo = strings.TrimSpace(examNo)
	roomID = strings.TrimSpace(roomID)
	if kind == RosterKindTeacher && examNo == "" && name != "" {
		examNo = CenterTeacherExamNo(school, name)
	}
	_, err := tx.Exec(`INSERT INTO roster_entries(roster_id, school, class_name, name, exam_no, room_id, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		rosterID, school, className, name, examNo, roomID, now, now)
	return err
}

// ListRosterEntries 返回名单库中的全部结构化条目。
// school/kind 为空时不限制（教师名单为全局共享，不受 school 过滤）；q 非空时按学校、班级、姓名、准考证号、机房模糊匹配。
func (s *Service) ListRosterEntries(school, kind, q string) ([]RosterEntry, error) {
	school = strings.TrimSpace(school)
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" {
		var err error
		if kind, err = NormalizeRosterKind(kind); err != nil {
			return nil, err
		}
	}
	sqlStr := `SELECT e.id, e.roster_id, e.school, e.class_name, e.name, e.exam_no, e.room_id, r.school, r.kind
		FROM roster_entries e JOIN rosters r ON r.id = e.roster_id`
	var where []string
	var args []any
	if school != "" {
		if kind == RosterKindTeacher {
			// 教师名单为全局共享，不按学校过滤
		} else if kind == "" {
			where = append(where, `(r.school=? OR r.kind=?)`)
			args = append(args, school, RosterKindTeacher)
		} else {
			where = append(where, `r.school=?`)
			args = append(args, school)
		}
	}
	if kind != "" {
		where = append(where, `r.kind=?`)
		args = append(args, kind)
	}
	if len(where) > 0 {
		sqlStr += ` WHERE ` + strings.Join(where, ` AND `)
	}
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	out := make([]RosterEntry, 0)
	for rows.Next() {
		var e RosterEntry
		var rosterSchool, rosterKind string
		if err := rows.Scan(&e.ID, &e.RosterID, &e.School, &e.ClassName, &e.Name, &e.ExamNo, &e.RoomID, &rosterSchool, &rosterKind); err != nil {
			rows.Close()
			return nil, err
		}
		if e.School == "" {
			e.School = rosterSchool
		}
		if rosterKind == RosterKindTeacher && e.ExamNo == "" && e.Name != "" {
			e.ExamNo = CenterTeacherExamNo(e.School, e.Name)
		}
		if needle != "" && !entryMatches(e, needle) {
			continue
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.School != b.School {
			return a.School < b.School
		}
		if a.ClassName != b.ClassName {
			return naturalLess(a.ClassName, b.ClassName)
		}
		if a.ExamNo != b.ExamNo {
			return naturalLess(a.ExamNo, b.ExamNo)
		}
		return a.Name < b.Name
	})
	return out, nil
}

// targetRosterForEntry 返回新增条目应归属的名单：优先该校（或全局教师）最近更新的名单，
// 不存在时自动创建一份默认名单文件。
func (s *Service) targetRosterForEntry(kind, school string) (rosterID, rosterSchool string, err error) {
	if kind == RosterKindTeacher {
		err = s.db.QueryRow(`SELECT id, school FROM rosters WHERE kind=? ORDER BY updated_at DESC, created_at DESC, id DESC LIMIT 1`, RosterKindTeacher).
			Scan(&rosterID, &rosterSchool)
	} else {
		err = s.db.QueryRow(`SELECT id, school FROM rosters WHERE kind=? AND school=? ORDER BY updated_at DESC, created_at DESC, id DESC LIMIT 1`, RosterKindStudent, school).
			Scan(&rosterID, &rosterSchool)
	}
	if err == nil {
		return rosterID, rosterSchool, nil
	}
	if err != sql.ErrNoRows {
		return "", "", err
	}
	rosterSchool = school
	filename := school + "-学生名单.csv"
	if kind == RosterKindTeacher {
		filename = "任课教师名单.csv"
		rosterSchool = ""
	}
	r := newRoster(rosterSchool, kind, filename, 0)
	if _, err := s.db.Exec(`INSERT INTO rosters(id, school, kind, title, filename, created_at, updated_at) VALUES(?,?,?,?,?,?,?)`,
		r.ID, r.School, r.Kind, r.Title, r.Filename, r.CreatedAt, r.UpdatedAt); err != nil {
		return "", "", err
	}
	return r.ID, rosterSchool, nil
}

func normalizeRosterEntryFields(kind, school, className, name, examNo, roomID string) (RosterEntry, error) {
	school = strings.TrimSpace(school)
	className = strings.TrimSpace(className)
	name = strings.TrimSpace(name)
	examNo = strings.TrimSpace(examNo)
	roomID = strings.TrimSpace(roomID)
	if name == "" {
		return RosterEntry{}, badRequest("请填写姓名")
	}
	if len([]rune(name)) > 60 {
		return RosterEntry{}, badRequest("姓名过长")
	}
	if len([]rune(school)) > 100 {
		return RosterEntry{}, badRequest("学校名称过长")
	}
	if len([]rune(className)) > 60 {
		return RosterEntry{}, badRequest("班级名称过长")
	}
	if len([]rune(roomID)) > 60 {
		return RosterEntry{}, badRequest("机房名称过长")
	}
	if kind == RosterKindTeacher {
		if examNo == "" {
			examNo = CenterTeacherExamNo(school, name)
		}
	} else if examNo == "" {
		return RosterEntry{}, badRequest("请填写准考证号")
	}
	if len([]rune(examNo)) > 40 {
		return RosterEntry{}, badRequest("准考证号过长")
	}
	return RosterEntry{School: school, ClassName: className, Name: name, ExamNo: examNo, RoomID: roomID}, nil
}

func (s *Service) rosterEntryExamNoExists(rosterID, examNo string, excludeID int64) (bool, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM roster_entries WHERE roster_id=? AND exam_no=? AND id<>?`, rosterID, examNo, excludeID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// CreateRosterEntry 新增一名学生或教师。
func (s *Service) CreateRosterEntry(in RosterEntryInput) (RosterEntry, error) {
	kind, err := NormalizeRosterKind(in.Kind)
	if err != nil {
		return RosterEntry{}, err
	}
	school := strings.TrimSpace(in.School)
	if school == "" {
		if kind == RosterKindTeacher {
			return RosterEntry{}, badRequest("请填写学校名称")
		}
		return RosterEntry{}, badRequest("请选择学生所属学校")
	}
	if kind == RosterKindStudent {
		exists, err := s.schoolExists(school)
		if err != nil {
			return RosterEntry{}, err
		}
		if !exists {
			return RosterEntry{}, badRequest("学校不存在，请先在「学校与机房」中添加学校")
		}
	}
	rosterID, rosterSchool, err := s.targetRosterForEntry(kind, school)
	if err != nil {
		return RosterEntry{}, err
	}
	if kind == RosterKindStudent && rosterSchool != "" {
		school = rosterSchool
	}
	e, err := normalizeRosterEntryFields(kind, school, in.ClassName, in.Name, in.ExamNo, in.RoomID)
	if err != nil {
		return RosterEntry{}, err
	}
	dup, err := s.rosterEntryExamNoExists(rosterID, e.ExamNo, 0)
	if err != nil {
		return RosterEntry{}, err
	}
	if dup {
		return RosterEntry{}, badRequest("该名单中准考证号已存在：" + e.ExamNo)
	}
	now := nowStr()
	res, err := s.db.Exec(`INSERT INTO roster_entries(roster_id, school, class_name, name, exam_no, room_id, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		rosterID, e.School, e.ClassName, e.Name, e.ExamNo, e.RoomID, now, now)
	if err != nil {
		return RosterEntry{}, err
	}
	id, _ := res.LastInsertId()
	e.ID = id
	e.RosterID = rosterID
	if err := s.touchRoster(rosterID); err != nil {
		return RosterEntry{}, err
	}
	return e, nil
}

// UpdateRosterEntry 修改一条学生/教师记录。
func (s *Service) UpdateRosterEntry(id int64, in RosterEntryInput) (RosterEntry, error) {
	var rosterID, existingSchool, kind, rosterSchool string
	err := s.db.QueryRow(`SELECT e.roster_id, e.school, r.kind, r.school FROM roster_entries e JOIN rosters r ON r.id = e.roster_id WHERE e.id=?`, id).
		Scan(&rosterID, &existingSchool, &kind, &rosterSchool)
	if err == sql.ErrNoRows {
		return RosterEntry{}, notFound("名单记录不存在或已被删除")
	}
	if err != nil {
		return RosterEntry{}, err
	}
	school := strings.TrimSpace(in.School)
	if school == "" {
		school = strings.TrimSpace(existingSchool)
	}
	if school == "" {
		school = strings.TrimSpace(rosterSchool)
	}
	if kind == RosterKindStudent && strings.TrimSpace(rosterSchool) != "" {
		school = strings.TrimSpace(rosterSchool)
	}
	e, err := normalizeRosterEntryFields(kind, school, in.ClassName, in.Name, in.ExamNo, in.RoomID)
	if err != nil {
		return RosterEntry{}, err
	}
	dup, err := s.rosterEntryExamNoExists(rosterID, e.ExamNo, id)
	if err != nil {
		return RosterEntry{}, err
	}
	if dup {
		return RosterEntry{}, badRequest("该名单中准考证号已存在：" + e.ExamNo)
	}
	if _, err := s.db.Exec(`UPDATE roster_entries SET school=?, class_name=?, name=?, exam_no=?, room_id=?, updated_at=? WHERE id=?`,
		e.School, e.ClassName, e.Name, e.ExamNo, e.RoomID, nowStr(), id); err != nil {
		return RosterEntry{}, err
	}
	e.ID = id
	e.RosterID = rosterID
	if err := s.touchRoster(rosterID); err != nil {
		return RosterEntry{}, err
	}
	return e, nil
}

// DeleteRosterEntry 删除一条学生/教师记录。
func (s *Service) DeleteRosterEntry(id int64) error {
	var rosterID string
	err := s.db.QueryRow(`SELECT roster_id FROM roster_entries WHERE id=?`, id).Scan(&rosterID)
	if err == sql.ErrNoRows {
		return notFound("名单记录不存在或已被删除")
	}
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM roster_entries WHERE id=?`, id); err != nil {
		return err
	}
	return s.touchRoster(rosterID)
}

// DeleteRosterEntries 批量删除学生/教师记录，返回实际删除条数。
func (s *Service) DeleteRosterEntries(ids []int64) (int64, error) {
	seen := make(map[int64]struct{}, len(ids))
	clean := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return 0, badRequest("请选择要删除的记录")
	}

	const chunkSize = 400
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	rosterIDs := map[string]struct{}{}
	var deleted int64
	for start := 0; start < len(clean); start += chunkSize {
		end := start + chunkSize
		if end > len(clean) {
			end = len(clean)
		}
		chunk := clean[start:end]
		args := make([]any, len(chunk))
		marks := make([]string, len(chunk))
		for i, id := range chunk {
			args[i] = id
			marks[i] = "?"
		}
		in := strings.Join(marks, ",")
		rows, err := tx.Query(`SELECT DISTINCT roster_id FROM roster_entries WHERE id IN (`+in+`)`, args...)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var rosterID string
			if err := rows.Scan(&rosterID); err != nil {
				rows.Close()
				return 0, err
			}
			rosterIDs[rosterID] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return 0, err
		}
		rows.Close()
		res, err := tx.Exec(`DELETE FROM roster_entries WHERE id IN (`+in+`)`, args...)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		deleted += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	for rosterID := range rosterIDs {
		if err := s.touchRoster(rosterID); err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}

func (s *Service) touchRoster(id string) error {
	_, err := s.db.Exec(`UPDATE rosters SET updated_at=? WHERE id=?`, nowStr(), id)
	return err
}

// rosterCounts 统计名单库中的学生数、教师数和班级数（按「学校+班级」去重，忽略空班级）。
// 学生名单按条目累计；教师名单为全局共享，所有教师记录计入教师数。
func (s *Service) rosterCounts() (classes, students, teachers int, err error) {
	rows, err := s.db.Query(`SELECT e.school, e.class_name, r.school, r.kind
		FROM roster_entries e JOIN rosters r ON r.id = e.roster_id`)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()

	classSet := map[string]struct{}{}
	for rows.Next() {
		var entrySchool, className, rosterSchool, kind string
		if err := rows.Scan(&entrySchool, &className, &rosterSchool, &kind); err != nil {
			return 0, 0, 0, err
		}
		if kind == RosterKindTeacher {
			teachers++
			continue
		}
		students++
		cls := strings.TrimSpace(className)
		if cls == "" {
			continue
		}
		sch := strings.TrimSpace(entrySchool)
		if sch == "" {
			sch = strings.TrimSpace(rosterSchool)
		}
		classSet[sch+"\x00"+cls] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, 0, err
	}
	return len(classSet), students, teachers, nil
}

func entryMatches(e RosterEntry, needle string) bool {
	for _, v := range []string{e.School, e.ClassName, e.Name, e.ExamNo, e.RoomID} {
		if strings.Contains(strings.ToLower(v), needle) {
			return true
		}
	}
	return false
}

// naturalLess 按自然顺序比较字符串（提取连续数字段按数值比较），使「2班」排在「10班」前。
func naturalLess(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		da, db := ca >= '0' && ca <= '9', cb >= '0' && cb <= '9'
		if da && db {
			ja, jb := ia, ib
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na, nb := strings.TrimLeft(a[ia:ja], "0"), strings.TrimLeft(b[ib:jb], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			ia, ib = ja, jb
			continue
		}
		if ca != cb {
			return ca < cb
		}
		ia++
		ib++
	}
	return len(a) < len(b)
}

func parseRosterEntriesCSV(data []byte) ([]RosterEntry, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		out, err := simplifiedchinese.GBK.NewDecoder().Bytes(data)
		if err != nil || bytes.Contains(out, []byte("\uFFFD")) {
			return nil, errors.New("文件编码无法识别，请使用 UTF-8 或 GBK 编码的 CSV")
		}
		data = bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV 解析失败: %w", err)
	}
	return parseRosterEntriesRecords(records)
}

func parseRosterEntriesRecords(records [][]string) ([]RosterEntry, error) {
	start := 0
	cols := map[string]int{}
	if len(records) > 0 {
		if m, ok := rosterHeaderMap(records[0]); ok {
			cols = m
			start = 1
		}
	}
	if len(cols) == 0 {
		cols = map[string]int{"exam_no": 0, "name": 1, "class_name": 2, "room_id": 3}
	}
	entries := make([]RosterEntry, 0, len(records))
	for i := start; i < len(records); i++ {
		rec := records[i]
		empty := true
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		get := func(key string) string {
			idx, ok := cols[key]
			if !ok || idx >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[idx])
		}
		e := RosterEntry{
			School:    get("school"),
			ClassName: get("class_name"),
			Name:      get("name"),
			ExamNo:    get("exam_no"),
			RoomID:    get("room_id"),
		}
		if e.School == "" && e.ClassName == "" && e.Name == "" && e.ExamNo == "" && e.RoomID == "" {
			continue
		}
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return nil, errors.New("CSV 中没有有效数据")
	}
	return entries, nil
}

func rosterHeaderMap(rec []string) (map[string]int, bool) {
	m := map[string]int{}
	for i, c := range rec {
		key := strings.ToLower(strings.TrimSpace(c))
		key = strings.TrimPrefix(key, "\ufeff")
		switch key {
		case "exam_no", "examno", "准考证号", "考号", "学号":
			m["exam_no"] = i
		case "name", "姓名", "学生姓名":
			m["name"] = i
		case "class_name", "classname", "class", "班级", "班级名称":
			m["class_name"] = i
		case "room_id", "roomid", "room", "room_name", "机房", "机房名称", "机房id", "机房ID":
			m["room_id"] = i
		case "school", "school_name", "学校", "学校名称":
			m["school"] = i
		}
	}
	_, hasExam := m["exam_no"]
	_, hasName := m["name"]
	return m, hasExam || hasName
}

type SchoolRoster struct {
	Students []CandidateEntry `json:"students"`
	Teachers []CandidateEntry `json:"teachers"`
}

type CandidateEntry struct {
	School    string `json:"school"`
	ClassName string `json:"class_name"`
	Name      string `json:"name"`
	ExamNo    string `json:"exam_no"`
}

// SchoolRosterEntries 按名单更新时间倒序返回本校考生，教师机按考号保留最新条目。
func (s *Service) SchoolRosterEntries(school string) (SchoolRoster, error) {
	out := SchoolRoster{Students: []CandidateEntry{}, Teachers: []CandidateEntry{}}
	rows, err := s.db.Query(`SELECT r.kind, e.school, e.class_name, e.name, e.exam_no
		FROM roster_entries e JOIN rosters r ON r.id=e.roster_id
		WHERE e.school=? AND (r.kind='teacher' OR (r.kind='student' AND r.school=?))
		ORDER BY r.updated_at DESC, r.created_at DESC, r.rowid DESC, e.id`, school, school)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var e CandidateEntry
		if err := rows.Scan(&kind, &e.School, &e.ClassName, &e.Name, &e.ExamNo); err != nil {
			return out, err
		}
		if kind == RosterKindTeacher {
			out.Teachers = append(out.Teachers, e)
		} else {
			out.Students = append(out.Students, e)
		}
	}
	return out, rows.Err()
}
