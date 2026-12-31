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

// CreateRoster 保存一份名单到名单库，供教师机拉取。
func (s *Service) CreateRoster(kind, filename string, data []byte) (Roster, error) {
	kind, err := NormalizeRosterKind(kind)
	if err != nil {
		return Roster{}, err
	}
	label := rosterKindLabel(kind)
	filename = sanitizeRosterFilename(filename)
	if len(data) == 0 {
		return Roster{}, badRequest("文件为空")
	}
	if len(data) > maxRosterSize {
		return Roster{}, badRequest(fmt.Sprintf("名单文件不能超过 %d MB", maxRosterSize>>20))
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".json"):
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return Roster{}, badRequest(label + " JSON 解析失败：应为对象数组")
		}
		if len(arr) == 0 {
			return Roster{}, badRequest(label + " JSON 中没有数据")
		}
	case strings.HasSuffix(lower, ".csv"):
		if len(trimmed) == 0 {
			return Roster{}, badRequest("文件为空")
		}
	default:
		return Roster{}, badRequest("仅支持 .csv 或 .json 格式的名单文件")
	}
	now := nowStr()
	r := Roster{
		ID:        auth.RandomToken(12),
		Kind:      kind,
		Title:     rosterTitleFromFilename(filename),
		Filename:  filename,
		Size:      int64(len(data)),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := s.db.Exec(`INSERT INTO rosters(id, kind, title, filename, size, content, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		r.ID, r.Kind, r.Title, r.Filename, r.Size, data, r.CreatedAt, r.UpdatedAt); err != nil {
		return Roster{}, err
	}
	s.logf("%s已入库 %s: %s (%s, %d bytes)", label, r.ID, r.Title, r.Filename, r.Size)
	return r, nil
}

// ListRosters 返回名单库列表（按最近更新倒序，不含文件内容）。kind 为空时返回全部。
func (s *Service) ListRosters(kind string) ([]Roster, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "" {
		var err error
		if kind, err = NormalizeRosterKind(kind); err != nil {
			return nil, err
		}
	}
	sqlStr := `SELECT id, kind, title, filename, size, created_at, updated_at FROM rosters`
	var args []any
	if kind != "" {
		sqlStr += ` WHERE kind=?`
		args = append(args, kind)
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
		if err := rows.Scan(&r.ID, &r.Kind, &r.Title, &r.Filename, &r.Size, &r.CreatedAt, &r.UpdatedAt); err != nil {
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
	err := s.db.QueryRow(`SELECT id, kind, title, filename, size, content, created_at, updated_at FROM rosters WHERE id=?`, id).
		Scan(&r.ID, &r.Kind, &r.Title, &r.Filename, &r.Size, &data, &r.CreatedAt, &r.UpdatedAt)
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
