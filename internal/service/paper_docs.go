package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/text/encoding/simplifiedchinese"

	"tzpythoncenter/internal/auth"
	"tzpythoncenter/internal/model"
)

const (
	maxPaperSize       = 60 << 20 // 单份试卷文件上限
	maxPaperJSONSize   = 10 << 20 // 试卷 JSON 上限（zip 内或单独 json）
	maxPaperZipEntries = 1000
	maxPaperImageSize  = 5 << 20 // 单张题干图片上限
	maxPaperImageTotal = 50 << 20
	maxPaperImages     = 100
)

var (
	imgTagRe           = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	imgSrcRe           = regexp.MustCompile(`(?is)(\bsrc\s*=\s*)(?:"([^"]*)"|'([^']*)'|([^\s"'=<>]+))`)
	imagePlaceholderRe = regexp.MustCompile(`(?i)^\{\{\s*(?:img|image)\s*:\s*([^}]+?)\s*\}\}$`)
	blankMarkerRe      = regexp.MustCompile(`\{\{\s*(\d+)\s*\}\}`)
	paperImageNameRe   = regexp.MustCompile(`^img_[a-f0-9]{16}\.(png|jpg|gif|webp)$`)
)

var paperImageMimeExt = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/gif":  "gif",
	"image/webp": "webp",
}

var stemPolicy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "div", "span", "strong", "b", "em", "i", "u", "s", "sub", "sup",
		"h1", "h2", "h3", "h4", "ul", "ol", "li", "blockquote", "pre", "code", "hr",
		"table", "thead", "tbody", "tr", "th", "td")
	p.AllowAttrs("href").Matching(regexp.MustCompile(`^https?://`)).OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("src").Matching(regexp.MustCompile(`^/api/admin/papers/[a-zA-Z0-9_-]+/images/img_[a-f0-9]{16}\.(png|jpg|gif|webp)$`)).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	p.AllowAttrs("colspan", "rowspan").Matching(regexp.MustCompile(`^[0-9]{1,2}$`)).OnElements("td", "th")
	p.AllowStyles("font-size").Matching(regexp.MustCompile(`^(1[2-9]|[2-4][0-9]|50)px$`)).OnElements("span")
	return p
}()

// PaperImage 是存储在数据中心试卷库中的题干图片。
type PaperImage struct {
	Name string
	Mime string
	Data []byte
}

func canonicalPaperImageURL(paperID, name string) string {
	return "/api/admin/papers/" + paperID + "/images/" + name
}

func paperImageExt(data []byte) (string, string, error) {
	mime := http.DetectContentType(data)
	ext, ok := paperImageMimeExt[mime]
	if !ok {
		return "", "", errors.New("仅支持 PNG / JPG / GIF / WEBP 图片")
	}
	return mime, ext, nil
}

func decodePaperImageDataURI(s string) ([]byte, error) {
	if len(s) < 5 || !strings.EqualFold(s[:5], "data:") {
		return nil, errors.New("不是 data URI")
	}
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return nil, errors.New("图片 data URI 格式无效")
	}
	meta := s[5:comma]
	semi := strings.LastIndexByte(meta, ';')
	if semi < 0 || !strings.EqualFold(strings.TrimSpace(meta[semi+1:]), "base64") {
		return nil, errors.New("图片 data URI 仅支持 base64 编码")
	}
	b64 := s[comma+1:]
	var sb strings.Builder
	sb.Grow(len(b64))
	for i := 0; i < len(b64); i++ {
		ch := b64[i]
		if ch == ' ' || ch == '\n' || ch == '\r' || ch == '\t' {
			continue
		}
		sb.WriteByte(ch)
	}
	clean := sb.String()
	if len(clean) > (maxPaperImageSize/3+1)*4+16 {
		return nil, errors.New("图片不能超过 5 MB")
	}
	data, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(clean)
		if err != nil {
			return nil, errors.New("图片 base64 数据无效")
		}
	}
	if len(data) == 0 {
		return nil, errors.New("图片内容为空")
	}
	if len(data) > maxPaperImageSize {
		return nil, errors.New("图片不能超过 5 MB")
	}
	return data, nil
}

// UploadPaperImage 校验图片并返回可直接嵌入编辑器的 data URI。
func (s *Service) UploadPaperImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", badRequest("文件为空")
	}
	if len(data) > maxPaperImageSize {
		return "", badRequest("图片不能超过 5 MB")
	}
	mime, _, err := paperImageExt(data)
	if err != nil {
		return "", badRequest(err.Error())
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// sanitizeAndValidatePaper 清洗题干 HTML 并校验题目结构。
func sanitizeAndValidatePaper(p *model.Paper) error {
	if p == nil {
		return errors.New("缺少试卷内容")
	}
	if len(p.Questions) == 0 {
		return errors.New("试卷至少需要 1 道题")
	}
	seen := map[string]bool{}
	for i := range p.Questions {
		q := &p.Questions[i]
		q.ID = strings.TrimSpace(q.ID)
		q.Type = strings.TrimSpace(q.Type)
		q.Stem = strings.TrimSpace(stemPolicy.Sanitize(q.Stem))
		if q.ID == "" {
			return fmt.Errorf("第 %d 题缺少题号", i+1)
		}
		if seen[q.ID] {
			return fmt.Errorf("题号重复：%s", q.ID)
		}
		seen[q.ID] = true
		if q.Scoring != "" && q.Scoring != "full_credit" && q.Scoring != "void" {
			return fmt.Errorf("题目 %s 的计分方式无效", q.ID)
		}
		if q.Score <= 0 {
			return fmt.Errorf("题目 %s 分值必须大于 0", q.ID)
		}
		if q.Stem == "" {
			return fmt.Errorf("题目 %s 题干不能为空", q.ID)
		}
		switch q.Type {
		case "single", "multiple":
			if len(q.Options) < 2 {
				return fmt.Errorf("题目 %s 至少需要 2 个选项", q.ID)
			}
			keys := map[string]bool{}
			for j := range q.Options {
				o := &q.Options[j]
				o.Key = strings.TrimSpace(o.Key)
				o.Text = strings.TrimSpace(o.Text)
				if o.Key == "" || o.Text == "" {
					return fmt.Errorf("题目 %s 选项的编号和内容不能为空", q.ID)
				}
				if keys[o.Key] {
					return fmt.Errorf("题目 %s 选项编号重复：%s", q.ID, o.Key)
				}
				keys[o.Key] = true
			}
			ans := q.Choices()
			if len(ans) == 0 {
				return fmt.Errorf("题目 %s 未设置正确答案", q.ID)
			}
			if q.Type == "single" && len(ans) != 1 {
				return fmt.Errorf("单选题 %s 只能有 1 个正确答案", q.ID)
			}
			for _, a := range ans {
				if !keys[a] {
					return fmt.Errorf("题目 %s 的答案 %s 不在选项中", q.ID, a)
				}
			}
		case "judge":
			if _, err := q.BoolAnswer(); err != nil {
				return fmt.Errorf("题目 %s：%v", q.ID, err)
			}
		case "blank":
			q.CodeTemplate = strings.TrimRight(q.CodeTemplate, "\r\n")
			if q.TimeLimitMS <= 0 {
				q.TimeLimitMS = 2000
			}
			if q.TimeLimitMS < 100 {
				q.TimeLimitMS = 100
			}
			if q.TimeLimitMS > 10000 {
				q.TimeLimitMS = 10000
			}
			if strings.TrimSpace(q.CodeTemplate) == "" {
				return fmt.Errorf("代码填空题 %s 需要填写代码模板", q.ID)
			}
			if len(q.Blanks) == 0 {
				return fmt.Errorf("代码填空题 %s 至少需要 1 个空", q.ID)
			}
			marks := blankMarkerRe.FindAllStringSubmatch(q.CodeTemplate, -1)
			if len(marks) != len(q.Blanks) {
				return fmt.Errorf("代码填空题 %s 代码模板中有 %d 个空（用 {{1}}、{{2}}… 表示），但设置了 %d 个空的答案", q.ID, len(marks), len(q.Blanks))
			}
			usedMark := map[int]bool{}
			for _, m := range marks {
				n, err := strconv.Atoi(m[1])
				if err != nil || n < 1 || n > len(q.Blanks) {
					return fmt.Errorf("代码填空题 %s 代码模板中的空序号 {{%s}} 无效，应为 1 到 %d", q.ID, m[1], len(q.Blanks))
				}
				if usedMark[n] {
					return fmt.Errorf("代码填空题 %s 代码模板中的空 {{%d}} 重复", q.ID, n)
				}
				usedMark[n] = true
			}
			for j := range q.Blanks {
				valid := 0
				for _, a := range q.Blanks[j].Accept {
					if strings.TrimSpace(a) != "" {
						valid++
					}
				}
				if valid == 0 {
					return fmt.Errorf("代码填空题 %s 第 %d 个空未设置可接受答案", q.ID, j+1)
				}
			}
		case "program":
			q.Language = "python"
			if q.TimeLimitMS <= 0 {
				q.TimeLimitMS = 2000
			}
			if q.TimeLimitMS < 100 {
				q.TimeLimitMS = 100
			}
			if q.TimeLimitMS > 10000 {
				q.TimeLimitMS = 10000
			}
			if len(q.TestCases) == 0 {
				return fmt.Errorf("程序题 %s 至少需要 1 个测试用例", q.ID)
			}
			if len(q.TestCases) > 20 {
				return fmt.Errorf("程序题 %s 测试用例最多 20 个", q.ID)
			}
			for i := range q.TestCases {
				if strings.TrimSpace(q.TestCases[i].Input) == "" && strings.TrimSpace(q.TestCases[i].Output) == "" {
					return fmt.Errorf("程序题 %s 第 %d 个测试用例不能为空（输入和期望输出至少填写一项）", q.ID, i+1)
				}
				if len(q.TestCases[i].Input) > 64*1024 || len(q.TestCases[i].Output) > 64*1024 {
					return fmt.Errorf("程序题 %s 第 %d 个测试用例过长（输入和期望输出各不超过 64KB）", q.ID, i+1)
				}
			}
			q.RunInput = ""
			q.Options = nil
		default:
			return fmt.Errorf("题目 %s 类型不支持：%s", q.ID, q.Type)
		}
		q.Images = nil
	}
	p.Images = nil
	return nil
}

// ---------- 上传文件（JSON / ZIP）解析 ----------

type parsedPaper struct {
	Title       string
	DurationMin int
	Paper       model.Paper
	Images      map[string]PaperImage
}

type zipImageFile struct {
	data []byte
	name string
	key  string
}

type paperParseCtx struct {
	paperID    string
	isZip      bool
	jsonDir    string
	named      map[string]string
	zipImages  map[string]*zipImageFile
	zipBase    map[string]string
	zipBaseDup map[string]bool
	cache      map[string]string
	images     map[string]PaperImage
}

func newPaperParseCtx(paperID string) *paperParseCtx {
	return &paperParseCtx{
		paperID:    paperID,
		named:      map[string]string{},
		zipImages:  map[string]*zipImageFile{},
		zipBase:    map[string]string{},
		zipBaseDup: map[string]bool{},
		cache:      map[string]string{},
		images:     map[string]PaperImage{},
	}
}

func paperBaseName(filename string) string {
	base := sanitizePaperFilename(filename)
	ext := path.Ext(base)
	return strings.TrimSpace(strings.TrimSuffix(base, ext))
}

func baseWithoutExt(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	ext := path.Ext(name)
	return strings.TrimSpace(strings.TrimSuffix(name, ext))
}

func isImageExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func decodeZipName(name string) string {
	if utf8.ValidString(name) {
		return name
	}
	if out, err := simplifiedchinese.GBK.NewDecoder().Bytes([]byte(name)); err == nil {
		return string(out)
	}
	return name
}

func normZipPath(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = strings.TrimLeft(name, "/")
	cleaned := path.Clean(name)
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func readZipEntry(f *zip.File, limit int64, msg string) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, errors.New("解压失败")
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, errors.New("解压失败")
	}
	if int64(len(b)) > limit {
		return nil, errors.New(msg)
	}
	return b, nil
}

func (c *paperParseCtx) addImage(data []byte) (string, error) {
	if len(data) > maxPaperImageSize {
		return "", errors.New("图片不能超过 5 MB")
	}
	mime, ext, err := paperImageExt(data)
	if err != nil {
		return "", err
	}
	if len(c.images) >= maxPaperImages {
		return "", fmt.Errorf("试卷图片过多（最多 %d 张）", maxPaperImages)
	}
	name := "img_" + auth.RandomToken(8) + "." + ext
	c.images[name] = PaperImage{Name: name, Mime: mime, Data: data}
	return canonicalPaperImageURL(c.paperID, name), nil
}

func (c *paperParseCtx) resolveNamedValue(val string) (string, error) {
	v := strings.TrimSpace(val)
	if v == "" {
		return "", errors.New("图片数据为空")
	}
	if strings.HasPrefix(strings.ToLower(v), "data:") {
		if u, ok := c.cache[v]; ok {
			return u, nil
		}
		data, err := decodePaperImageDataURI(v)
		if err != nil {
			return "", err
		}
		u, err := c.addImage(data)
		if err != nil {
			return "", err
		}
		c.cache[v] = u
		return u, nil
	}
	if c.isZip {
		img, k, ok := c.lookupZipImage(v)
		if !ok {
			return "", fmt.Errorf("在压缩包内找不到图片文件「%s」", v)
		}
		return c.cacheZipImage(k, img)
	}
	return "", errors.New("需要为 base64 编码的 data:image/... 或压缩包内图片路径")
}

func (c *paperParseCtx) cacheZipImage(key string, img *zipImageFile) (string, error) {
	if u, ok := c.cache["zip:"+key]; ok {
		return u, nil
	}
	u, err := c.addImage(img.data)
	if err != nil {
		return "", fmt.Errorf("图片 %s 无效：%v", img.name, err)
	}
	c.cache["zip:"+key] = u
	return u, nil
}

func (c *paperParseCtx) lookupZipImage(src string) (*zipImageFile, string, bool) {
	try := func(s string) (*zipImageFile, string, bool) {
		p := normZipPath(s)
		if p == "" {
			return nil, "", false
		}
		var candidates []string
		if c.jsonDir != "" {
			candidates = append(candidates, normZipPath(c.jsonDir+"/"+p))
		}
		candidates = append(candidates, p)
		for _, cand := range candidates {
			k := strings.ToLower(cand)
			if img, ok := c.zipImages[k]; ok {
				return img, k, true
			}
		}
		base := strings.ToLower(path.Base(p))
		if k, ok := c.zipBase[base]; ok && !c.zipBaseDup[base] {
			if img, ok := c.zipImages[k]; ok {
				return img, k, true
			}
		}
		return nil, "", false
	}
	if img, k, ok := try(src); ok {
		return img, k, true
	}
	if unescaped, err := url.PathUnescape(src); err == nil && unescaped != src {
		return try(unescaped)
	}
	return nil, "", false
}

func (c *paperParseCtx) resolveImageRef(src string) (string, bool, error) {
	raw := strings.TrimSpace(html.UnescapeString(src))
	if raw == "" {
		return src, false, nil
	}
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		u, err := c.resolveNamedValue(raw)
		if err != nil {
			return "", false, err
		}
		return u, true, nil
	}
	key := raw
	explicit := false
	if m := imagePlaceholderRe.FindStringSubmatch(raw); m != nil {
		key = strings.TrimSpace(m[1])
		explicit = true
	}
	if val, ok := c.named[key]; ok {
		u, err := c.resolveNamedValue(val)
		if err != nil {
			return "", false, fmt.Errorf("图片「%s」无效：%v", key, err)
		}
		return u, true, nil
	}
	if explicit {
		return "", false, fmt.Errorf("图片「%s」未在 images 中定义", key)
	}
	if c.isZip {
		img, k, ok := c.lookupZipImage(raw)
		if ok {
			u, err := c.cacheZipImage(k, img)
			if err != nil {
				return "", false, err
			}
			return u, true, nil
		}
		return "", false, fmt.Errorf("压缩包内找不到图片「%s」（请确认 JSON 中的路径与压缩包内文件路径一致）", raw)
	}
	return "", false, fmt.Errorf("图片「%s」无法识别：请使用 data:image/... 内嵌图片、在 images 中定义名称，或导入包含图片的 .zip 压缩包", raw)
}

func (c *paperParseCtx) rewriteStem(stem, label string) (string, error) {
	if !strings.Contains(strings.ToLower(stem), "<img") {
		return stem, nil
	}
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
		newSrc, changed, err := c.resolveImageRef(tag[vs:ve])
		if err != nil {
			firstErr = fmt.Errorf("%s：%v", label, err)
			return tag
		}
		if !changed {
			return tag
		}
		return tag[:vs] + newSrc + tag[ve:]
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

// parsePaperFile 解析上传的 .json / .zip 试卷文件，提取题目与题干图片。
func parsePaperFile(paperID, filename string, data []byte) (*parsedPaper, error) {
	if len(data) == 0 {
		return nil, errors.New("文件为空")
	}
	if len(data) > maxPaperSize {
		return nil, fmt.Errorf("试卷文件不能超过 %d MB", maxPaperSize>>20)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	lower := strings.ToLower(strings.TrimSpace(filename))
	if strings.HasSuffix(lower, ".zip") || isZipMagic(data) {
		return parsePaperZip(paperID, filename, data)
	}
	if !strings.HasSuffix(lower, ".json") {
		return nil, errors.New("仅支持 .json 或 .zip 格式的试卷文件")
	}
	ctx := newPaperParseCtx(paperID)
	return parsePaperJSON(ctx, baseWithoutExt(filename), data)
}

func isZipMagic(data []byte) bool {
	if len(data) < 4 || data[0] != 'P' || data[1] != 'K' {
		return false
	}
	return (data[2] == 3 && data[3] == 4) || (data[2] == 5 && data[3] == 6) || (data[2] == 7 && data[3] == 8)
}

func parsePaperZip(paperID, filename string, data []byte) (*parsedPaper, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("压缩包无法解析，请使用标准 ZIP 格式")
	}
	ctx := newPaperParseCtx(paperID)
	ctx.isZip = true
	var jsonName string
	var jsonData []byte
	var total int64
	entries := 0
	for _, f := range zr.File {
		entries++
		if entries > maxPaperZipEntries {
			return nil, fmt.Errorf("压缩包内文件数量过多（最多 %d 个）", maxPaperZipEntries)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		norm := normZipPath(decodeZipName(f.Name))
		if norm == "" || strings.HasPrefix(norm, "__MACOSX/") || strings.Contains(norm, "/__MACOSX/") {
			continue
		}
		base := path.Base(norm)
		if strings.HasPrefix(base, "._") || base == ".DS_Store" || strings.EqualFold(base, "Thumbs.db") {
			continue
		}
		ext := strings.ToLower(path.Ext(norm))
		switch {
		case ext == ".json":
			if jsonName != "" {
				return nil, fmt.Errorf("压缩包内只能包含一个 JSON 试卷文件（发现 %s 和 %s）", jsonName, norm)
			}
			b, err := readZipEntry(f, maxPaperJSONSize, "JSON 文件不能超过 10 MB")
			if err != nil {
				return nil, fmt.Errorf("%s：%v", norm, err)
			}
			jsonName, jsonData = norm, b
		case isImageExt(ext):
			if len(ctx.zipImages) >= maxPaperImages {
				return nil, fmt.Errorf("压缩包内图片过多（最多 %d 张）", maxPaperImages)
			}
			b, err := readZipEntry(f, maxPaperImageSize, "图片不能超过 5 MB")
			if err != nil {
				return nil, fmt.Errorf("%s：%v", norm, err)
			}
			total += int64(len(b))
			if total > maxPaperImageTotal {
				return nil, fmt.Errorf("压缩包内图片总大小不能超过 %d MB", maxPaperImageTotal>>20)
			}
			key := strings.ToLower(norm)
			if _, exists := ctx.zipImages[key]; exists {
				return nil, fmt.Errorf("压缩包内存在重复文件：%s", norm)
			}
			ctx.zipImages[key] = &zipImageFile{data: b, name: base, key: key}
			bk := strings.ToLower(base)
			if prev, ok := ctx.zipBase[bk]; ok {
				if prev != key {
					ctx.zipBaseDup[bk] = true
				}
			} else {
				ctx.zipBase[bk] = key
			}
		}
	}
	if jsonName == "" {
		return nil, errors.New("压缩包内未找到 JSON 试卷文件（如 paper.json）")
	}
	if dir := path.Dir(jsonName); dir != "." {
		ctx.jsonDir = dir
	}
	return parsePaperJSON(ctx, baseWithoutExt(filename), jsonData)
}

func parsePaperJSON(ctx *paperParseCtx, fallbackTitle string, data []byte) (*parsedPaper, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var raw struct {
		Title           string            `json:"title"`
		DurationMin     int               `json:"duration_min"`
		MultiplePartial bool              `json:"multiple_partial"`
		Images          map[string]string `json:"images"`
		Paper           json.RawMessage   `json:"paper"`
		Questions       json.RawMessage   `json:"questions"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("试卷 JSON 解析失败：%v", err)
	}
	var paper model.Paper
	trimmed := func(b json.RawMessage) string { return string(bytes.TrimSpace(b)) }
	if len(raw.Paper) > 0 && trimmed(raw.Paper) != "null" {
		if err := json.Unmarshal(raw.Paper, &paper); err != nil {
			return nil, fmt.Errorf("试卷 JSON 解析失败：%v", err)
		}
	} else if len(raw.Questions) > 0 && trimmed(raw.Questions) != "null" {
		if err := json.Unmarshal(raw.Questions, &paper.Questions); err != nil {
			return nil, fmt.Errorf("试卷 JSON 解析失败：%v", err)
		}
		paper.MultiplePartial = raw.MultiplePartial
	} else {
		return nil, errors.New("未找到题目数据（需要 paper.questions 或 questions 数组）")
	}
	addNamed := func(m map[string]string) {
		for k, v := range m {
			if strings.TrimSpace(v) != "" {
				ctx.named[k] = strings.TrimSpace(v)
			}
		}
	}
	addNamed(raw.Images)
	addNamed(paper.Images)
	for i := range paper.Questions {
		addNamed(paper.Questions[i].Images)
	}
	for i := range paper.Questions {
		q := &paper.Questions[i]
		label := fmt.Sprintf("第 %d 题", i+1)
		if strings.TrimSpace(q.ID) != "" {
			label = "题目 " + strings.TrimSpace(q.ID)
		}
		newStem, err := ctx.rewriteStem(q.Stem, label)
		if err != nil {
			return nil, err
		}
		q.Stem = newStem
		q.Images = nil
	}
	paper.Images = nil
	if err := sanitizeAndValidatePaper(&paper); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(raw.Title)
	if title == "" {
		title = fallbackTitle
	}
	if title == "" {
		title = "未命名试卷"
	}
	dur := raw.DurationMin
	if dur <= 0 {
		dur = 60
	}
	if dur > 600 {
		dur = 600
	}
	return &parsedPaper{Title: truncateRunes(title, 120), DurationMin: dur, Paper: paper, Images: ctx.images}, nil
}

// ---------- 导出为可被教师机导入的文件（.json / .zip） ----------

type paperExportDoc struct {
	Title       string      `json:"title"`
	DurationMin int         `json:"duration_min"`
	Paper       model.Paper `json:"paper"`
}

// stripPaperAnswers 返回去掉正确答案与参考答案的试卷副本，用于下发给教师机。
func stripPaperAnswers(p *model.Paper) *model.Paper {
	if p == nil {
		return &model.Paper{}
	}
	out := &model.Paper{MultiplePartial: p.MultiplePartial, Questions: make([]model.Question, len(p.Questions))}
	for i, q := range p.Questions {
		nq := q
		nq.Answer = nil
		nq.TestCases = nil
		nq.RunInput = ""
		nq.Reference = ""
		if len(q.Blanks) > 0 {
			nq.Blanks = make([]model.BlankSpec, len(q.Blanks))
			for j, b := range q.Blanks {
				nq.Blanks[j] = model.BlankSpec{Accept: []string{}, IgnoreCase: b.IgnoreCase, Trim: b.Trim}
			}
		}
		out.Questions[i] = nq
	}
	return out
}

// buildPaperFile 生成试卷导出文件；includeAnswers=false 时移除正确答案（用于公开下载给教师机）。
func buildPaperFile(doc *PaperDoc, images map[string]PaperImage, includeAnswers bool) ([]byte, string, error) {
	prefix := "/api/admin/papers/" + doc.ID + "/images/"
	exported := model.Paper{MultiplePartial: doc.MultiplePartial, Questions: make([]model.Question, 0, len(doc.Questions))}
	referenced := map[string]bool{}
	for _, q := range doc.Questions {
		nq := q
		nq.Stem = strings.ReplaceAll(q.Stem, prefix, "images/")
		for _, p := range regexp.MustCompile(regexp.QuoteMeta(prefix)+`([a-zA-Z0-9_.-]+)`).FindAllStringSubmatch(q.Stem, -1) {
			referenced[p[1]] = true
		}
		q = nq
		nq.Images = nil
		exported.Questions = append(exported.Questions, nq)
	}
	if !includeAnswers {
		exported = *stripPaperAnswers(&exported)
	}
	payload, err := json.MarshalIndent(paperExportDoc{Title: doc.Title, DurationMin: doc.DurationMin, Paper: exported}, "", "  ")
	if err != nil {
		return nil, "", err
	}
	base := paperBaseName(doc.Filename)
	if base == "" {
		base = truncateRunes(doc.Title, 80)
	}
	if len(referenced) == 0 {
		return payload, base + ".json", nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create("paper.json")
	if err != nil {
		return nil, "", err
	}
	if _, err := fw.Write(payload); err != nil {
		return nil, "", err
	}
	for name := range referenced {
		img, ok := images[name]
		if !ok {
			continue
		}
		iw, err := zw.Create("images/" + name)
		if err != nil {
			return nil, "", err
		}
		if _, err := iw.Write(img.Data); err != nil {
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), base + ".zip", nil
}
