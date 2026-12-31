package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"tzpythoncenter/internal/auth"
)

const maxRosterSize = 10 << 20 // 单份名单文件上限（与教师机名单导入一致）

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
	ID        string `json:"id"`
	School    string `json:"school"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func sanitizeRosterFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "名单.csv"
	}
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
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".json"):
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return "", "", "", badRequest(label + " JSON 解析失败：应为对象数组")
		}
		if len(arr) == 0 {
			return "", "", "", badRequest(label + " JSON 中没有数据")
		}
	case strings.HasSuffix(lower, ".csv"):
		if len(trimmed) == 0 {
			return "", "", "", badRequest("文件为空")
		}
	default:
		return "", "", "", badRequest("仅支持 .csv 或 .json 格式的名单文件")
	}
	return kind, label, filename, nil
}

func newRoster(school, kind, filename string, data []byte) Roster {
	now := nowStr()
	return Roster{
		ID:        auth.RandomToken(12),
		School:    school,
		Kind:      kind,
		Title:     rosterTitleFromFilename(filename),
		Filename:  filename,
		Size:      int64(len(data)),
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// CreateRoster 保存一份名单到指定学校的名单库，供该校教师机拉取。
func (s *Service) CreateRoster(school, kind, filename string, data []byte) (Roster, error) {
	school = strings.TrimSpace(school)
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
	kind, label, filename, err := validateRosterPayload(kind, filename, data)
	if err != nil {
		return Roster{}, err
	}
	r := newRoster(school, kind, filename, data)
	if _, err := s.db.Exec(`INSERT INTO rosters(id, school, kind, title, filename, size, content, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		r.ID, r.School, r.Kind, r.Title, r.Filename, r.Size, data, r.CreatedAt, r.UpdatedAt); err != nil {
		return Roster{}, err
	}
	s.logf("%s已入库 %s: [%s] %s (%s, %d bytes)", label, r.ID, school, r.Title, r.Filename, r.Size)
	return r, nil
}

// CreateRosterAllSchools 将同一份名单分别保存到每所学校下。
// 教师名单通常是一张覆盖全部学校的表，由各校教师机拉取本校那份后在导入时按「学校」列过滤。
func (s *Service) CreateRosterAllSchools(kind, filename string, data []byte) ([]Roster, error) {
	kind, label, filename, err := validateRosterPayload(kind, filename, data)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT name FROM schools ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, badRequest("尚未添加学校，请先在「学校与机房」中添加学校")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := make([]Roster, 0, len(names))
	for _, name := range names {
		r := newRoster(name, kind, filename, data)
		if _, err := tx.Exec(`INSERT INTO rosters(id, school, kind, title, filename, size, content, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			r.ID, r.School, r.Kind, r.Title, r.Filename, r.Size, data, r.CreatedAt, r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.logf("%s已入库到 %d 所学校: %s (%s, %d bytes)", label, len(out), out[0].Title, out[0].Filename, out[0].Size)
	return out, nil
}

// ListRosters 返回名单库列表（按最近更新倒序，不含文件内容）。
// school 非空时只返回该校名单（不包含未归属的旧数据）；kind 非空时只返回对应类型；
// 两者都为空时返回全部（管理端使用）。
func (s *Service) ListRosters(school, kind string) ([]Roster, error) {
	school = strings.TrimSpace(school)
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" {
		var err error
		if kind, err = NormalizeRosterKind(kind); err != nil {
			return nil, err
		}
	}
	sqlStr := `SELECT id, school, kind, title, filename, size, created_at, updated_at FROM rosters`
	var where []string
	var args []any
	if school != "" {
		where = append(where, `school=?`)
		args = append(args, school)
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
		if err := rows.Scan(&r.ID, &r.School, &r.Kind, &r.Title, &r.Filename, &r.Size, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRoster 返回名单元信息与原始文件内容。
func (s *Service) GetRoster(id string) (Roster, []byte, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Roster{}, nil, notFound("名单不存在")
	}
	var r Roster
	var data []byte
	err := s.db.QueryRow(`SELECT id, school, kind, title, filename, size, content, created_at, updated_at FROM rosters WHERE id=?`, id).
		Scan(&r.ID, &r.School, &r.Kind, &r.Title, &r.Filename, &r.Size, &data, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return Roster{}, nil, notFound("名单不存在或已被删除")
	}
	return r, data, nil
}

// DeleteRoster 从名单库删除一份名单。
func (s *Service) DeleteRoster(id string) error {
	id = strings.TrimSpace(id)
	res, err := s.db.Exec(`DELETE FROM rosters WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("名单不存在或已被删除")
	}
	return nil
}
