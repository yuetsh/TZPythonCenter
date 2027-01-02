package service

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"fmt"
	"path"
	"strings"

	"tzpythoncenter/internal/auth"
)

const maxRosterSize = 10 << 20 // 单份 CSV 上传上限

// 名单类型：学生名单 / 教师名单（教师任课老师也参加考试，班级为「教师」）。
const (
	RosterKindStudent = "student"
	RosterKindTeacher = "teacher"
)

// NormalizeRosterKind 校验并规范化名单类型，空值默认为学生名单。
func NormalizeRosterKind(kind string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "", RosterKindStudent:
		return RosterKindStudent, nil
	case RosterKindTeacher:
		return RosterKindTeacher, nil
	default:
		return "", badRequest("名单类型无效，仅支持 student 或 teacher")
	}
}

func rosterKindLabel(kind string) string {
	if kind == RosterKindTeacher {
		return "教师名单"
	}
	return "学生名单"
}

// Roster 是数据中心名单库中的一份名单元信息（不含内容）。
type Roster struct {
	ID         string `json:"id"`
	School     string `json:"school"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Filename   string `json:"filename"`
	EntryCount int    `json:"entry_count"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

func sanitizeRosterFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	return truncateRunes(name, 200)
}

func rosterTitleFromFilename(filename string) string {
	base := path.Base(strings.ReplaceAll(filename, "\\", "/"))
	ext := path.Ext(base)
	title := strings.TrimSpace(strings.TrimSuffix(base, ext))
	if title == "" {
		title = "名单"
	}
	return truncateRunes(title, 120)
}

// validateRosterPayload 校验名单类型与文件内容，返回规范化后的类型、显示名和文件名。
func validateRosterPayload(kind, filename string, data []byte) (string, string, string, error) {
	kind, err := NormalizeRosterKind(kind)
	if err != nil {
		return "", "", "", err
	}
	label := rosterKindLabel(kind)
	filename = sanitizeRosterFilename(filename)
	if len(data) == 0 {
		return "", "", "", badRequest("文件为空")
	}
	if len(data) > maxRosterSize {
		return "", "", "", badRequest(fmt.Sprintf("名单文件不能超过 %d MB", maxRosterSize>>20))
	}
	if !strings.EqualFold(path.Ext(filename), ".csv") {
		return "", "", "", badRequest("仅支持 .csv 格式的名单文件")
	}
	return kind, label, filename, nil
}

// validateUploadedRosterEntries 把上传文件中的原始条目规范化为当前名单可入库的数据。
// 解析失败返回 400；逐行校验姓名、考号、学校归属和同名单内考号唯一性。
func validateUploadedRosterEntries(kind, rosterSchool string, entries []RosterEntry) ([]RosterEntry, error) {
	rosterSchool = strings.TrimSpace(rosterSchool)
	out := make([]RosterEntry, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for i, raw := range entries {
		row := i + 1
		school := strings.TrimSpace(raw.School)
		if kind == RosterKindStudent {
			if school == "" {
				school = rosterSchool
			}
			if school != rosterSchool {
				return nil, badRequest(fmt.Sprintf("第 %d 行学校「%s」与名单所属学校「%s」不一致", row, school, rosterSchool))
			}
		} else if school == "" {
			return nil, badRequest(fmt.Sprintf("第 %d 行缺少学校", row))
		}
		e, err := normalizeRosterEntryFields(kind, school, raw.ClassName, raw.Name, raw.ExamNo, raw.RoomID)
		if err != nil {
			return nil, badRequest(fmt.Sprintf("第 %d 行：%v", row, err))
		}
		if seen[e.ExamNo] {
			return nil, badRequest(fmt.Sprintf("第 %d 行准考证号重复：%s", row, e.ExamNo))
		}
		seen[e.ExamNo] = true
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, badRequest("名单中没有有效数据")
	}
	return out, nil
}

func newRoster(school, kind, filename string, count int) Roster {
	now := nowStr()
	return Roster{
		ID:         auth.RandomToken(12),
		School:     school,
		Kind:       kind,
		Title:      rosterTitleFromFilename(filename),
		Filename:   filename,
		EntryCount: count,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// CreateRoster 保存一份名单到名单库。
// 学生名单按学校上传。教师名单可含多校教师，拉取时按条目中的学校筛选。
func (s *Service) CreateRoster(school, kind, filename string, data []byte) (Roster, error) {
	kind, err := NormalizeRosterKind(kind)
	if err != nil {
		return Roster{}, err
	}
	school = strings.TrimSpace(school)
	if kind == RosterKindTeacher {
		school = ""
	} else {
		if school == "" {
			return Roster{}, badRequest("请选择名单所属学校")
		}
		exists, err := s.schoolExists(school)
		if err != nil {
			return Roster{}, err
		}
		if !exists {
			return Roster{}, badRequest("学校不存在，请先在「学校与机房」中添加学校")
		}
	}
	kind, label, filename, err := validateRosterPayload(kind, filename, data)
	if err != nil {
		return Roster{}, err
	}
	entries, perr := parseRosterEntriesCSV(data)
	if perr != nil {
		return Roster{}, badRequest(label + "解析失败：" + perr.Error())
	}
	entries, err = validateUploadedRosterEntries(kind, school, entries)
	if err != nil {
		return Roster{}, err
	}
	r := newRoster(school, kind, filename, len(entries))
	tx, err := s.db.Begin()
	if err != nil {
		return Roster{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO rosters(id, school, kind, title, filename, created_at, updated_at) VALUES(?,?,?,?,?,?,?)`,
		r.ID, r.School, r.Kind, r.Title, r.Filename, r.CreatedAt, r.UpdatedAt); err != nil {
		return Roster{}, err
	}
	now := r.CreatedAt
	for _, e := range entries {
		if err := insertRosterEntryTx(tx, r.ID, r.Kind, r.School, e.School, e.ClassName, e.Name, e.ExamNo, e.RoomID, now); err != nil {
			return Roster{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Roster{}, err
	}
	s.logf("%s已入库 %s: [%s] %s (%s, %d 人)", label, r.ID, school, r.Title, r.Filename, r.EntryCount)
	return r, nil
}

// ListRosters 返回名单库列表（按最近更新倒序，不含文件内容）。
// school 非空时只返回该校学生名单；教师名单为全局共享，不受 school 过滤。
// kind 非空时只返回对应类型；两者都为空时返回全部（管理端使用）。
func (s *Service) ListRosters(school, kind string) ([]Roster, error) {
	school = strings.TrimSpace(school)
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" {
		var err error
		if kind, err = NormalizeRosterKind(kind); err != nil {
			return nil, err
		}
	}
	sqlStr := `SELECT id, school, kind, title, filename, (SELECT COUNT(*) FROM roster_entries WHERE roster_id=rosters.id), created_at, updated_at FROM rosters`
	var where []string
	var args []any
	if school != "" {
		if kind == RosterKindTeacher {
			// 教师名单为全局共享，不按学校过滤
		} else if kind == "" {
			where = append(where, `(school=? OR kind=?)`)
			args = append(args, school, RosterKindTeacher)
		} else {
			where = append(where, `school=?`)
			args = append(args, school)
		}
	}
	if kind != "" {
		where = append(where, `kind=?`)
		args = append(args, kind)
	}
	if len(where) > 0 {
		sqlStr += ` WHERE ` + strings.Join(where, ` AND `)
	}
	sqlStr += ` ORDER BY updated_at DESC, created_at DESC, id DESC`
	rows, err := s.db.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Roster, 0)
	for rows.Next() {
		var r Roster
		if err := rows.Scan(&r.ID, &r.School, &r.Kind, &r.Title, &r.Filename, &r.EntryCount, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRoster 从当前名单条目生成 CSV，不保存上传文件或副本。
func (s *Service) GetRoster(id string) (Roster, []byte, error) {
	var r Roster
	err := s.db.QueryRow(`SELECT id,school,kind,title,filename,created_at,updated_at FROM rosters WHERE id=?`, strings.TrimSpace(id)).
		Scan(&r.ID, &r.School, &r.Kind, &r.Title, &r.Filename, &r.CreatedAt, &r.UpdatedAt)
	if err == sql.ErrNoRows {
		return Roster{}, nil, notFound("名单不存在或已被删除")
	}
	if err != nil {
		return Roster{}, nil, err
	}
	rows, err := s.db.Query(`SELECT school,class_name,name,exam_no,room_id FROM roster_entries WHERE roster_id=? ORDER BY id`, r.ID)
	if err != nil {
		return Roster{}, nil, err
	}
	defer rows.Close()
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"学校", "班级", "姓名", "准考证号", "机房"})
	for rows.Next() {
		var e RosterEntry
		if err := rows.Scan(&e.School, &e.ClassName, &e.Name, &e.ExamNo, &e.RoomID); err != nil {
			return Roster{}, nil, err
		}
		_ = w.Write(csvTextRow([]string{e.School, e.ClassName, e.Name, e.ExamNo, e.RoomID}))
		r.EntryCount++
	}
	if err := rows.Err(); err != nil {
		return Roster{}, nil, err
	}
	w.Flush()
	return r, buf.Bytes(), w.Error()
}

// DeleteRoster 从名单库删除一份名单及其条目。
func (s *Service) DeleteRoster(id string) error {
	id = strings.TrimSpace(id)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM rosters WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("名单不存在或已被删除")
	}
	if _, err := tx.Exec(`DELETE FROM roster_entries WHERE roster_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
