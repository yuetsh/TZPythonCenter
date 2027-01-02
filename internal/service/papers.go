package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"tzpythoncenter/internal/auth"
	"tzpythoncenter/internal/model"
)

// Paper 是数据中心试卷库中的一份试卷元信息（不含内容）。
type Paper struct {
	ID              string  `json:"id"`
	Title           string  `json:"title"`
	Filename        string  `json:"filename"`
	Size            int64   `json:"size"`
	DurationMin     int     `json:"duration_min"`
	QuestionCount   int     `json:"question_count"`
	TotalScore      float64 `json:"total_score"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
	Public          bool    `json:"public"`
	AnswersReleased bool    `json:"answers_released"`
	Status          string  `json:"status"`
	PulledAt        string  `json:"pulled_at,omitempty"`
}

const (
	paperStatusDraft     = "draft"
	paperStatusPublished = "published"
)

// PaperDoc 是试卷的结构化内容，用于管理台预览。
type PaperDoc struct {
	Paper
	MultiplePartial bool             `json:"multiple_partial"`
	Questions       []model.Question `json:"questions"`
}

// PaperDocInput 是新建试卷的入参。
type PaperDocInput struct {
	ID              string           `json:"id"`
	Title           string           `json:"title"`
	DurationMin     int              `json:"duration_min"`
	MultiplePartial bool             `json:"multiple_partial"`
	Questions       []model.Question `json:"questions"`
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

func (p *Paper) countQuestions(questions []model.Question) {
	p.QuestionCount = len(questions)
	total := 0.0
	for _, q := range questions {
		total += q.Score
	}
	p.TotalScore = float64(int(total*100+0.5)) / 100
}

func (s *Service) loadPaperImages(paperID string) (map[string]PaperImage, error) {
	rows, err := s.db.Query(`SELECT name, mime, data FROM paper_images WHERE paper_id=?`, paperID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]PaperImage{}
	for rows.Next() {
		var img PaperImage
		if err := rows.Scan(&img.Name, &img.Mime, &img.Data); err != nil {
			return nil, err
		}
		out[img.Name] = img
	}
	return out, rows.Err()
}

// CreatePaper 解析并保存一份上传的试卷（.json / .zip）到试卷库，供教师机拉取。
func (s *Service) CreatePaper(filename string, data []byte) (Paper, error) {
	filename = sanitizePaperFilename(filename)
	id := auth.RandomToken(12)
	parsed, err := parsePaperFile(id, filename, data)
	if err != nil {
		return Paper{}, badRequest(err.Error())
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	doc := &PaperDoc{
		Paper: Paper{
			ID:          id,
			Title:       parsed.Title,
			Filename:    filename,
			DurationMin: parsed.DurationMin,
			CreatedAt:   now,
			UpdatedAt:   now,
			Status:      paperStatusDraft,
		},
		MultiplePartial: parsed.Paper.MultiplePartial,
		Questions:       parsed.Paper.Questions,
	}
	doc.countQuestions(doc.Questions)
	fileData, outName, err := buildPaperFile(doc, parsed.Images, true)
	if err != nil {
		return Paper{}, err
	}
	doc.Filename = outName
	doc.Size = int64(len(fileData))
	paperJSON, err := json.Marshal(parsed.Paper)
	if err != nil {
		return Paper{}, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Paper{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO papers(id, title, filename, size, content, paper_json, duration_min, created_at, updated_at, public, status) VALUES(?,?,?,?,?,?,?,?,?,0,?)`,
		doc.ID, doc.Title, doc.Filename, doc.Size, fileData, string(paperJSON), doc.DurationMin, doc.CreatedAt, doc.UpdatedAt, doc.Status); err != nil {
		return Paper{}, err
	}
	for _, img := range parsed.Images {
		if _, err := tx.Exec(`INSERT INTO paper_images(paper_id, name, mime, data, created_at) VALUES(?,?,?,?,?)`,
			doc.ID, img.Name, img.Mime, img.Data, now); err != nil {
			return Paper{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Paper{}, err
	}
	s.logf("试卷已入库 %s: %s (%s, %d 题, %d bytes)", doc.ID, doc.Title, doc.Filename, doc.QuestionCount, doc.Size)
	return doc.Paper, nil
}

// ListPapers 返回试卷库列表（按最近更新倒序，不含文件内容）。
func (s *Service) ListPapers() ([]Paper, error) {
	rows, err := s.db.Query(`SELECT id, title, filename, size, duration_min, created_at, updated_at, public, answers_released, status, pulled_at, paper_json
		FROM papers ORDER BY updated_at DESC, created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	var list []Paper
	type legacy struct {
		idx int
		id  string
	}
	var legacyIDs []legacy
	for rows.Next() {
		var p Paper
		var paperJSON string
		var public, answersReleased int
		if err := rows.Scan(&p.ID, &p.Title, &p.Filename, &p.Size, &p.DurationMin, &p.CreatedAt, &p.UpdatedAt, &public, &answersReleased, &p.Status, &p.PulledAt, &paperJSON); err != nil {
			rows.Close()
			return nil, err
		}
		p.Public = public == 1
		p.AnswersReleased = answersReleased == 1
		if paperJSON != "" {
			if paper, perr := model.ParsePaper(paperJSON); perr == nil {
				p.countQuestions(paper.Questions)
			}
		} else {
			legacyIDs = append(legacyIDs, legacy{idx: len(list), id: p.ID})
		}
		list = append(list, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, lg := range legacyIDs {
		doc, err := s.ensurePaperDoc(lg.id)
		if err != nil {
			continue
		}
		list[lg.idx] = doc.Paper
	}
	if list == nil {
		list = make([]Paper, 0)
	}
	return list, nil
}

// ListPublicPapers 返回公开（允许教师机拉取）的试卷列表。
func (s *Service) ListPublicPapers() ([]Paper, error) {
	list, err := s.ListPapers()
	if err != nil {
		return nil, err
	}
	out := make([]Paper, 0, len(list))
	for _, p := range list {
		if p.Status == paperStatusPublished && p.Public {
			out = append(out, p)
		}
	}
	return out, nil
}

// SetPaperPublic 切换试卷是否公开（允许教师机拉取）。
func (s *Service) SetPaperPublic(id string, public bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return notFound("试卷不存在或已被删除")
	}
	var status string
	err := s.db.QueryRow(`SELECT status FROM papers WHERE id=?`, id).Scan(&status)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("试卷不存在或已被删除")
		}
		return err
	}
	if status != paperStatusPublished {
		return forbidden("草稿试卷不能设置允许拉取，请先发布")
	}
	val := 0
	if public {
		val = 1
	}
	res, err := s.db.Exec(`UPDATE papers SET public=? WHERE id=?`, val, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("试卷不存在或已被删除")
	}
	s.logf("试卷公开开关 %s: public=%v", id, public)
	return nil
}

// SetPaperAnswersReleased 设置标准答案是否已发布；未发布时教师机不能获取答案。
func (s *Service) SetPaperAnswersReleased(id string, released bool) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return notFound("试卷不存在或已被删除")
	}
	var status string
	err := s.db.QueryRow(`SELECT status FROM papers WHERE id=?`, id).Scan(&status)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("试卷不存在或已被删除")
		}
		return err
	}
	if status != paperStatusPublished {
		return forbidden("草稿试卷不能发布答案，请先发布试卷")
	}
	val := 0
	if released {
		val = 1
	}
	res, err := s.db.Exec(`UPDATE papers SET answers_released=? WHERE id=?`, val, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("试卷不存在或已被删除")
	}
	s.logf("试卷答案发布开关 %s: released=%v", id, released)
	return nil
}

// GetPaperDoc 返回试卷结构化内容；旧版仅保存原始文件的试卷会在此自动转换。
func (s *Service) GetPaperDoc(id string) (*PaperDoc, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, notFound("试卷不存在")
	}
	return s.ensurePaperDoc(id)
}

func (s *Service) ensurePaperDoc(id string) (*PaperDoc, error) {
	var doc PaperDoc
	var paperJSON string
	var content []byte
	var public, answersReleased int
	err := s.db.QueryRow(`SELECT id, title, filename, size, duration_min, created_at, updated_at, public, answers_released, status, pulled_at, paper_json, content FROM papers WHERE id=?`, id).
		Scan(&doc.ID, &doc.Title, &doc.Filename, &doc.Size, &doc.DurationMin, &doc.CreatedAt, &doc.UpdatedAt, &public, &answersReleased, &doc.Status, &doc.PulledAt, &paperJSON, &content)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("试卷不存在或已被删除")
		}
		return nil, err
	}
	doc.Public = public == 1
	doc.AnswersReleased = answersReleased == 1
	if paperJSON == "" {
		// 旧版试卷只保存上传的原始文件，这里解析为结构化文档并写回
		parsed, perr := parsePaperFile(id, doc.Filename, content)
		if perr != nil {
			return nil, badRequest("试卷内容解析失败：" + perr.Error())
		}
		doc.DurationMin = parsed.DurationMin
		doc.MultiplePartial = parsed.Paper.MultiplePartial
		doc.Questions = parsed.Paper.Questions
		doc.countQuestions(doc.Questions)
		fileData, outName, berr := buildPaperFile(&doc, parsed.Images, true)
		if berr != nil {
			return nil, berr
		}
		doc.Filename = outName
		doc.Size = int64(len(fileData))
		marshaled, merr := json.Marshal(parsed.Paper)
		if merr != nil {
			return nil, merr
		}
		tx, txerr := s.db.Begin()
		if txerr != nil {
			return nil, txerr
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`UPDATE papers SET filename=?, size=?, content=?, paper_json=?, duration_min=? WHERE id=?`,
			doc.Filename, doc.Size, fileData, string(marshaled), doc.DurationMin, id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM paper_images WHERE paper_id=?`, id); err != nil {
			return nil, err
		}
		for _, img := range parsed.Images {
			if _, err := tx.Exec(`INSERT INTO paper_images(paper_id, name, mime, data, created_at) VALUES(?,?,?,?,?)`,
				id, img.Name, img.Mime, img.Data, doc.CreatedAt); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return &doc, nil
	}
	paper, err := model.ParsePaper(paperJSON)
	if err != nil {
		return nil, err
	}
	doc.MultiplePartial = paper.MultiplePartial
	doc.Questions = paper.Questions
	doc.countQuestions(doc.Questions)
	if doc.Questions == nil {
		doc.Questions = []model.Question{}
	}
	return &doc, nil
}

// processStemImages 处理题干中的图片引用：data URI 转存为试卷图片，已有图片 URL 保留并校验存在。
func processStemImages(stem, paperID string, existing, newImgs map[string]PaperImage, keep map[string]bool) (string, error) {
	if !strings.Contains(strings.ToLower(stem), "<img") {
		return stem, nil
	}
	prefix := "/api/admin/papers/" + paperID + "/images/"
	var firstErr error
	out := imgTagRe.ReplaceAllStringFunc(stem, func(tag string) string {
		if firstErr != nil {
			return tag
		}
		loc := imgSrcRe.FindStringSubmatchIndex(tag)
		if loc == nil {
			return tag
		}
		var vs, ve int
		switch {
		case loc[4] >= 0:
			vs, ve = loc[4], loc[5]
		case loc[6] >= 0:
			vs, ve = loc[6], loc[7]
		default:
			vs, ve = loc[8], loc[9]
		}
		raw := strings.TrimSpace(html.UnescapeString(tag[vs:ve]))
		if strings.HasPrefix(raw, prefix) {
			name := strings.TrimPrefix(raw, prefix)
			if !paperImageNameRe.MatchString(name) {
				firstErr = errors.New("图片引用无效")
				return tag
			}
			if _, ok := existing[name]; !ok {
				if _, ok := newImgs[name]; !ok {
					firstErr = errors.New("引用的图片不存在，请重新插入图片")
					return tag
				}
			}
			keep[name] = true
			return tag
		}
		if strings.HasPrefix(strings.ToLower(raw), "data:") {
			data, err := decodePaperImageDataURI(raw)
			if err != nil {
				firstErr = err
				return tag
			}
			mime, ext, err := paperImageExt(data)
			if err != nil {
				firstErr = err
				return tag
			}
			if len(newImgs) >= maxPaperImages {
				firstErr = fmt.Errorf("试卷图片过多（最多 %d 张）", maxPaperImages)
				return tag
			}
			name := "img_" + auth.RandomToken(8) + "." + ext
			for {
				if _, ok := existing[name]; !ok {
					if _, ok := newImgs[name]; !ok {
						break
					}
				}
				name = "img_" + auth.RandomToken(8) + "." + ext
			}
			newImgs[name] = PaperImage{Name: name, Mime: mime, Data: data}
			keep[name] = true
			return tag[:vs] + prefix + name + tag[ve:]
		}
		firstErr = fmt.Errorf("不支持的图片引用「%s」", raw)
		return tag
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// SavePaperDoc 新建或编辑草稿试卷。已发布试卷不允许编辑。
func (s *Service) SavePaperDoc(in PaperDocInput) (*PaperDoc, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return nil, badRequest("试卷标题不能为空")
	}
	if len([]rune(in.Title)) > 120 {
		return nil, badRequest("试卷标题不能超过 120 个字")
	}
	if in.DurationMin <= 0 || in.DurationMin > 600 {
		return nil, badRequest("考试时长应在 1–600 分钟之间")
	}
	id := strings.TrimSpace(in.ID)
	isNew := id == ""
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	existingImages := map[string]PaperImage{}
	if isNew {
		id = auth.RandomToken(12)
	} else {
		var status string
		err := s.db.QueryRow(`SELECT created_at, status FROM papers WHERE id=?`, id).Scan(&createdAt, &status)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, notFound("试卷不存在或已被删除")
			}
			return nil, err
		}
		if status != paperStatusDraft {
			return nil, forbidden("已发布试卷不能编辑，请新建试卷")
		}
		existingImages, err = s.loadPaperImages(id)
		if err != nil {
			return nil, err
		}
	}
	newImgs := map[string]PaperImage{}
	keep := map[string]bool{}
	questions := make([]model.Question, len(in.Questions))
	copy(questions, in.Questions)
	for i := range questions {
		q := &questions[i]
		label := fmt.Sprintf("第 %d 题", i+1)
		if strings.TrimSpace(q.ID) != "" {
			label = "题目 " + strings.TrimSpace(q.ID)
		}
		newStem, err := processStemImages(q.Stem, id, existingImages, newImgs, keep)
		if err != nil {
			return nil, badRequest(label + "：" + err.Error())
		}
		q.Stem = newStem
		q.Images = nil
	}
	paper := model.Paper{MultiplePartial: in.MultiplePartial, Questions: questions}
	if err := sanitizeAndValidatePaper(&paper); err != nil {
		return nil, badRequest(err.Error())
	}
	paperJSON, err := json.Marshal(paper)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	doc := &PaperDoc{
		Paper: Paper{
			ID:          id,
			Title:       in.Title,
			Filename:    sanitizePaperFilename(in.Title + ".json"),
			DurationMin: in.DurationMin,
			CreatedAt:   createdAt,
			UpdatedAt:   now,
			Status:      paperStatusDraft,
		},
		MultiplePartial: paper.MultiplePartial,
		Questions:       paper.Questions,
	}
	doc.countQuestions(doc.Questions)
	allImages := map[string]PaperImage{}
	for name := range keep {
		if img, ok := newImgs[name]; ok {
			allImages[name] = img
		} else if img, ok := existingImages[name]; ok {
			allImages[name] = img
		}
	}
	fileData, outName, err := buildPaperFile(doc, allImages, true)
	if err != nil {
		return nil, err
	}
	doc.Filename = outName
	doc.Size = int64(len(fileData))
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if isNew {
		if _, err := tx.Exec(`INSERT INTO papers(id, title, filename, size, content, paper_json, duration_min, created_at, updated_at, public, status) VALUES(?,?,?,?,?,?,?,?,?,0,?)`,
			doc.ID, doc.Title, doc.Filename, doc.Size, fileData, string(paperJSON), doc.DurationMin, doc.CreatedAt, doc.UpdatedAt, doc.Status); err != nil {
			return nil, err
		}
	} else {
		res, err := tx.Exec(`UPDATE papers SET title=?, filename=?, size=?, content=?, paper_json=?, duration_min=?, updated_at=? WHERE id=? AND status=?`,
			doc.Title, doc.Filename, doc.Size, fileData, string(paperJSON), doc.DurationMin, doc.UpdatedAt, doc.ID, paperStatusDraft)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, forbidden("已发布试卷不能编辑，请新建试卷")
		}
	}
	if _, err := tx.Exec(`DELETE FROM paper_images WHERE paper_id=?`, doc.ID); err != nil {
		return nil, err
	}
	for _, img := range allImages {
		if _, err := tx.Exec(`INSERT INTO paper_images(paper_id, name, mime, data, created_at) VALUES(?,?,?,?,?)`,
			doc.ID, img.Name, img.Mime, img.Data, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.logf("试卷草稿已保存 %s: %s (%s, %d 题, %d bytes)", doc.ID, doc.Title, doc.Filename, doc.QuestionCount, doc.Size)
	return doc, nil
}

// GetPaperFile 生成试卷下载文件（无图片为 .json，有图片为含 images/ 的 .zip）。
// includeAnswers=false 用于教师机下载，移除答案和判题数据。
func (s *Service) GetPaperFile(id string, includeAnswers bool) (Paper, []byte, string, error) {
	doc, err := s.GetPaperDoc(id)
	if err != nil {
		return Paper{}, nil, "", err
	}
	if !includeAnswers && (doc.Status != paperStatusPublished || !doc.Public) {
		return Paper{}, nil, "", forbidden("该试卷未开放拉取")
	}
	images, err := s.loadPaperImages(doc.ID)
	if err != nil {
		return Paper{}, nil, "", err
	}
	// 两次读取之间试卷可能被删除或变化。只打包与题干同一版本的图片。
	var stamp string
	if err := s.db.QueryRow("SELECT updated_at FROM papers WHERE id=?", doc.ID).Scan(&stamp); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Paper{}, nil, "", notFound("试卷已删除")
		}
		return Paper{}, nil, "", err
	}
	if stamp != doc.UpdatedAt {
		return Paper{}, nil, "", badRequest("下载期间试卷已更新，请重新拉取")
	}
	data, filename, err := buildPaperFile(doc, images, includeAnswers)
	if err != nil {
		return Paper{}, nil, "", err
	}
	if !includeAnswers {
		if _, err := s.db.Exec(`UPDATE papers SET pulled_at=? WHERE id=? AND pulled_at=''`, time.Now().UTC().Format(time.RFC3339Nano), doc.ID); err != nil {
			return Paper{}, nil, "", err
		}
	}
	p := doc.Paper
	p.Filename = filename
	p.Size = int64(len(data))
	return p, data, filename, nil
}

// PaperAnswerItem 是试卷单题的答案信息，供教师机考后获取用于判分。
type PaperAnswerItem struct {
	RunInput  string            `json:"run_input,omitempty"`
	ID        string            `json:"id"`
	Type      string            `json:"type"`
	Answer    json.RawMessage   `json:"answer,omitempty"`
	Blanks    []model.BlankSpec `json:"blanks,omitempty"`
	Reference string            `json:"reference,omitempty"`
	TestCases []model.TestCase  `json:"test_cases,omitempty"`
}

// PaperAnswers 是一份试卷的答案集合。
type PaperAnswers struct {
	PaperID   string            `json:"paper_id"`
	Questions []PaperAnswerItem `json:"questions"`
}

// PaperAnswers 返回当前试卷各题的正确答案/参考答案（仅限凭上报令牌的教师机在考后获取）。
func (s *Service) PaperAnswers(id string) (*PaperAnswers, error) {
	doc, err := s.GetPaperDoc(id)
	if err != nil {
		return nil, err
	}
	if doc.Status != paperStatusPublished || !doc.AnswersReleased {
		return nil, forbidden("数据中心尚未发布该试卷的答案")
	}
	out := &PaperAnswers{PaperID: doc.ID, Questions: make([]PaperAnswerItem, 0, len(doc.Questions))}
	for _, q := range doc.Questions {
		item := PaperAnswerItem{ID: q.ID, Type: q.Type}
		switch q.Type {
		case "program":
			item.Reference = q.Reference
			item.TestCases = q.TestCases
		case "blank":
			item.Blanks = q.Blanks
			item.RunInput = q.RunInput
		default:
			item.Answer = q.Answer
		}
		out.Questions = append(out.Questions, item)
	}
	return out, nil
}

// GetPaperImage 返回试卷题干图片。
func (s *Service) GetPaperImage(id, name string) (string, []byte, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id == "" || !paperImageNameRe.MatchString(name) {
		return "", nil, notFound("图片不存在")
	}
	var mime string
	var data []byte
	err := s.db.QueryRow(`SELECT mime, data FROM paper_images WHERE paper_id=? AND name=?`, id, name).Scan(&mime, &data)
	if err != nil {
		return "", nil, notFound("图片不存在")
	}
	return mime, data, nil
}

// PublishPaper 发布草稿试卷。发布后内容锁定，默认允许教师机拉取。
func (s *Service) PublishPaper(id string) (*Paper, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, notFound("试卷不存在或已被删除")
	}
	doc, err := s.ensurePaperDoc(id)
	if err != nil {
		return nil, err
	}
	if doc.Status == paperStatusPublished {
		return nil, forbidden("试卷已发布，不能重复发布")
	}
	paper := model.Paper{MultiplePartial: doc.MultiplePartial, Questions: doc.Questions}
	if err := sanitizeAndValidatePaper(&paper); err != nil {
		return nil, badRequest("试卷内容不完整，无法发布：" + err.Error())
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.db.Exec(`UPDATE papers SET status=?, public=1, updated_at=? WHERE id=? AND status=?`,
		paperStatusPublished, now, id, paperStatusDraft)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, notFound("试卷不存在或已被删除")
	}
	doc.Status = paperStatusPublished
	doc.Public = true
	doc.UpdatedAt = now
	s.logf("试卷已发布 %s: %s", doc.ID, doc.Title)
	return &doc.Paper, nil
}

// DeletePaper 删除草稿试卷，或删除已发布但从未被教师机拉取的试卷。
func (s *Service) DeletePaper(id string) error {
	id = strings.TrimSpace(id)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status, pulledAt string
	if err := tx.QueryRow(`SELECT status, pulled_at FROM papers WHERE id=?`, id).Scan(&status, &pulledAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("试卷不存在或已被删除")
		}
		return err
	}
	if status == paperStatusPublished && pulledAt != "" {
		return forbidden("试卷已被教师机拉取，不能删除")
	}
	if _, err := tx.Exec(`DELETE FROM paper_images WHERE paper_id=?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM papers WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return notFound("试卷不存在或已被删除")
	}
	return tx.Commit()
}
