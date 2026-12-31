package service

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"tzpythoncenter/internal/auth"
)

const (
	maxPaperSize       = 60 << 20 // 单份试卷文件上限
	maxPaperJSONSize   = 10 << 20 // 试卷 JSON 上限（zip 内或单独 json）
	maxPaperZipEntries = 1000
)

// Paper 是数据中心试卷库中的一份试卷元信息（不含内容）。
type Paper struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type paperDoc struct {
	Title string `json:"title"`
	Paper *struct {
		Questions []json.RawMessage `json:"questions"`
	} `json:"paper"`
	Questions []json.RawMessage `json:"questions"`
}

func (d paperDoc) hasQuestions() bool {
	if d.Paper != nil && len(d.Paper.Questions) > 0 {
		return true
	}
	return len(d.Questions) > 0
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func sanitizePaperFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "试卷.json"
	}
	return truncateRunes(name, 200)
}

func paperBaseName(filename string) string {
	name := sanitizePaperFilename(filename)
	ext := path.Ext(name)
	return strings.TrimSpace(strings.TrimSuffix(name, ext))
}

func isZipMagic(data []byte) bool {
	if len(data) < 4 || data[0] != 'P' || data[1] != 'K' {
		return false
	}
	return (data[2] == 3 && data[3] == 4) || (data[2] == 5 && data[3] == 6) || (data[2] == 7 && data[3] == 8)
}

func cleanZipName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimLeft(name, "/")
	cleaned := path.Clean(name)
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func paperTitleFromJSON(filename string, data []byte) (string, error) {
	var doc paperDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", fmt.Errorf("试卷 JSON 解析失败：%v", err)
	}
	if !doc.hasQuestions() {
		return "", errors.New("试卷 JSON 格式不正确：未找到题目数据（需要 paper.questions 或 questions 数组）")
	}
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		title = paperBaseName(filename)
	}
	if title == "" {
		title = "未命名试卷"
	}
	return truncateRunes(title, 120), nil
}

func paperTitleFromZip(filename string, data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errors.New("压缩包无法解析，请使用标准 ZIP 格式")
	}
	var jsonName string
	var jsonData []byte
	entries := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		entries++
		if entries > maxPaperZipEntries {
			return "", fmt.Errorf("压缩包内文件数量过多（最多 %d 个）", maxPaperZipEntries)
		}
		norm := cleanZipName(f.Name)
		if norm == "" || strings.HasPrefix(norm, "__MACOSX/") || strings.Contains(norm, "/__MACOSX/") {
			continue
		}
		base := path.Base(norm)
		if strings.HasPrefix(base, "._") || base == ".DS_Store" || strings.EqualFold(base, "Thumbs.db") {
			continue
		}
		if !strings.EqualFold(path.Ext(norm), ".json") {
			continue
		}
		if jsonName != "" {
			return "", fmt.Errorf("压缩包内只能包含一个 JSON 试卷文件（发现 %s 和 %s）", jsonName, norm)
		}
		rc, err := f.Open()
		if err != nil {
			return "", errors.New("解压失败")
		}
		b, rerr := io.ReadAll(io.LimitReader(rc, maxPaperJSONSize+1))
		rc.Close()
		if rerr != nil {
			return "", errors.New("解压失败")
		}
		if len(b) > maxPaperJSONSize {
			return "", errors.New("JSON 文件不能超过 10 MB")
		}
		jsonName, jsonData = norm, b
	}
	if jsonName == "" {
		return "", errors.New("压缩包内未找到 JSON 试卷文件（如 paper.json）")
	}
	return paperTitleFromJSON(filename, jsonData)
}

// extractPaperTitle 校验试卷文件并提取标题：支持 .json 与 .zip（压缩包内含 1 个 JSON 与图片）。
func extractPaperTitle(filename string, data []byte) (string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lower, ".zip") || isZipMagic(data):
		return paperTitleFromZip(filename, data)
	case strings.HasSuffix(lower, ".json"):
		return paperTitleFromJSON(filename, data)
	default:
		return "", errors.New("仅支持 .json 或 .zip 格式的试卷文件")
	}
}

// CreatePaper 保存一份试卷到试卷库，供教师机拉取。
func (s *Service) CreatePaper(filename string, data []byte) (Paper, error) {
	filename = sanitizePaperFilename(filename)
	if len(data) == 0 {
		return Paper{}, badRequest("文件为空")
	}
	if len(data) > maxPaperSize {
		return Paper{}, badRequest(fmt.Sprintf("试卷文件不能超过 %d MB", maxPaperSize>>20))
	}
	title, err := extractPaperTitle(filename, data)
	if err != nil {
		return Paper{}, badRequest(err.Error())
	}
	now := nowStr()
	p := Paper{
		ID:        auth.RandomToken(12),
		Title:     title,
		Filename:  filename,
		Size:      int64(len(data)),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := s.db.Exec(`INSERT INTO papers(id, title, filename, size, content, created_at, updated_at) VALUES(?,?,?,?,?,?,?)`,
		p.ID, p.Title, p.Filename, p.Size, data, p.CreatedAt, p.UpdatedAt); err != nil {
		return Paper{}, err
	}
	s.logf("试卷已入库 %s: %s (%s, %d bytes)", p.ID, p.Title, p.Filename, p.Size)
	return p, nil
}

// ListPapers 返回试卷库列表（按最近更新倒序，不含文件内容）。
func (s *Service) ListPapers() ([]Paper, error) {
	rows, err := s.db.Query(`SELECT id, title, filename, size, created_at, updated_at FROM papers ORDER BY updated_at DESC, created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Paper, 0)
	for rows.Next() {
		var p Paper
		if err := rows.Scan(&p.ID, &p.Title, &p.Filename, &p.Size, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPaper 返回试卷元信息与原始文件内容。
func (s *Service) GetPaper(id string) (Paper, []byte, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Paper{}, nil, notFound("试卷不存在")
	}
	var p Paper
	var data []byte
	err := s.db.QueryRow(`SELECT id, title, filename, size, content, created_at, updated_at FROM papers WHERE id=?`, id).
		Scan(&p.ID, &p.Title, &p.Filename, &p.Size, &data, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Paper{}, nil, notFound("试卷不存在或已被删除")
	}
	return p, data, nil
}

// DeletePaper 从试卷库删除一份试卷。
func (s *Service) DeletePaper(id string) error {
	id = strings.TrimSpace(id)
	res, err := s.db.Exec(`DELETE FROM papers WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("试卷不存在或已被删除")
	}
	return nil
}
