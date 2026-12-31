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

// Roster 是数据中心学生名单库中的一份名单元信息（不含内容）。
type Roster struct {
	ID        string `json:"id"`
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
		name = "学生名单.csv"
	}
	return truncateRunes(name, 200)
}

func rosterTitleFromFilename(filename string) string {
	base := path.Base(strings.ReplaceAll(filename, "\\", "/"))
	ext := path.Ext(base)
	title := strings.TrimSpace(strings.TrimSuffix(base, ext))
	if title == "" {
		title = "学生名单"
	}
	return truncateRunes(title, 120)
}

// CreateRoster 保存一份学生名单到名单库，供教师机拉取。
func (s *Service) CreateRoster(filename string, data []byte) (Roster, error) {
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
			return Roster{}, badRequest("名单 JSON 解析失败：应为学生对象数组")
		}
		if len(arr) == 0 {
			return Roster{}, badRequest("名单 JSON 中没有学生数据")
		}
	case strings.HasSuffix(lower, ".csv"):
		if len(trimmed) == 0 {
			return Roster{}, badRequest("文件为空")
		}
	default:
		return Roster{}, badRequest("仅支持 .csv 或 .json 格式的学生名单文件")
	}
	now := nowStr()
	r := Roster{
		ID:        auth.RandomToken(12),
		Title:     rosterTitleFromFilename(filename),
		Filename:  filename,
		Size:      int64(len(data)),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := s.db.Exec(`INSERT INTO rosters(id, title, filename, size, content, created_at, updated_at) VALUES(?,?,?,?,?,?,?)`,
		r.ID, r.Title, r.Filename, r.Size, data, r.CreatedAt, r.UpdatedAt); err != nil {
		return Roster{}, err
	}
	s.logf("学生名单已入库 %s: %s (%s, %d bytes)", r.ID, r.Title, r.Filename, r.Size)
	return r, nil
}

// ListRosters 返回学生名单库列表（按最近更新倒序，不含文件内容）。
func (s *Service) ListRosters() ([]Roster, error) {
	rows, err := s.db.Query(`SELECT id, title, filename, size, created_at, updated_at FROM rosters ORDER BY updated_at DESC, created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Roster, 0)
	for rows.Next() {
		var r Roster
		if err := rows.Scan(&r.ID, &r.Title, &r.Filename, &r.Size, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRoster 返回学生名单元信息与原始文件内容。
func (s *Service) GetRoster(id string) (Roster, []byte, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Roster{}, nil, notFound("学生名单不存在")
	}
	var r Roster
	var data []byte
	err := s.db.QueryRow(`SELECT id, title, filename, size, content, created_at, updated_at FROM rosters WHERE id=?`, id).
		Scan(&r.ID, &r.Title, &r.Filename, &r.Size, &data, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return Roster{}, nil, notFound("学生名单不存在或已被删除")
	}
	return r, data, nil
}

// DeleteRoster 从学生名单库删除一份名单。
func (s *Service) DeleteRoster(id string) error {
	id = strings.TrimSpace(id)
	res, err := s.db.Exec(`DELETE FROM rosters WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("学生名单不存在或已被删除")
	}
	return nil
}
