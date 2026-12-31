package service

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// RosterEntry 是名单文件中解析出的一名学生/教师记录，用于管理台展示结构化名单。
type RosterEntry struct {
	RosterID  string `json:"roster_id"`
	School    string `json:"school"`
	ClassName string `json:"class_name"`
	Name      string `json:"name"`
	ExamNo    string `json:"exam_no"`
	RoomID    string `json:"room_id"`
}

// ListRosterEntries 解析名单库中的全部名单文件并返回结构化记录。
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
	sqlStr := `SELECT id, school, kind, filename, content FROM rosters`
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

	needle := strings.ToLower(strings.TrimSpace(q))
	out := make([]RosterEntry, 0)
	for rows.Next() {
		var id, rosterSchool, rosterKind, filename string
		var content []byte
		if err := rows.Scan(&id, &rosterSchool, &rosterKind, &filename, &content); err != nil {
			return nil, err
		}
		entries, perr := parseRosterEntries(filename, content)
		if perr != nil {
			s.logf("名单解析失败，已跳过 [%s] %s: %v", rosterSchool, filename, perr)
			continue
		}
		for _, e := range entries {
			e.RosterID = id
			if e.School == "" {
				e.School = rosterSchool
			}
			if rosterKind == RosterKindTeacher && strings.TrimSpace(e.ExamNo) == "" && strings.TrimSpace(e.Name) != "" {
				e.ExamNo = CenterTeacherExamNo(e.School, e.Name)
			}
			if needle != "" && !entryMatches(e, needle) {
				continue
			}
			out = append(out, e)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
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

// rosterCounts 统计名单库中的学生数、教师数和班级数（按「学校+班级」去重，忽略空班级）。
// 学生名单按文件记录累计；教师名单为全局共享，所有教师记录计入教师数。
func (s *Service) rosterCounts() (classes, students, teachers int, err error) {
	rows, err := s.db.Query(`SELECT id, school, kind, filename, content FROM rosters`)
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()

	classSet := map[string]struct{}{}
	for rows.Next() {
		var id, rosterSchool, kind, filename string
		var content []byte
		if err := rows.Scan(&id, &rosterSchool, &kind, &filename, &content); err != nil {
			return 0, 0, 0, err
		}
		entries, perr := parseRosterEntries(filename, content)
		if perr != nil {
			s.logf("名单解析失败，已跳过 [%s] %s: %v", rosterSchool, filename, perr)
			continue
		}
		if kind == RosterKindTeacher {
			teachers += len(entries)
			continue
		}
		students += len(entries)
		for _, e := range entries {
			cls := strings.TrimSpace(e.ClassName)
			if cls == "" {
				continue
			}
			sch := strings.TrimSpace(e.School)
			if sch == "" {
				sch = strings.TrimSpace(rosterSchool)
			}
			classSet[sch+"\x00"+cls] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, 0, err
	}
	return len(classSet), students, teachers, nil
}

// CenterTeacherExamNo 为教师名单中未提供准考证号的任课老师生成稳定考号：
// 「TA」+ 8 位数字，总长度与学生准考证号一致（10 位），与教师机生成规则一致。
func CenterTeacherExamNo(school, name string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(school) + "\x00" + strings.TrimSpace(name)))
	n := binary.BigEndian.Uint32(sum[:4]) % 100000000
	return fmt.Sprintf("TA%08d", n)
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

func parseRosterEntries(filename string, data []byte) ([]RosterEntry, error) {
	name := strings.ToLower(strings.TrimSpace(filename))
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	switch {
	case strings.HasSuffix(name, ".json") || (len(trimmed) > 0 && trimmed[0] == '['):
		return parseRosterEntriesJSON(data)
	case strings.HasSuffix(name, ".xlsx"):
		records, err := parseXLSXRows(data)
		if err != nil {
			return nil, err
		}
		return parseRosterEntriesRecords(records)
	default:
		return parseRosterEntriesCSV(data)
	}
}

func parseRosterEntriesJSON(data []byte) ([]RosterEntry, error) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})))
	dec.UseNumber()
	var raw []map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	entries := make([]RosterEntry, 0, len(raw))
	for _, m := range raw {
		norm := make(map[string]any, len(m))
		for k, v := range m {
			norm[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(k, "\ufeff")))] = v
		}
		pick := func(keys ...string) string {
			for _, k := range keys {
				if v, ok := norm[k]; ok && v != nil {
					switch t := v.(type) {
					case string:
						if s := strings.TrimSpace(t); s != "" {
							return s
						}
					case json.Number:
						return t.String()
					case bool:
						return fmt.Sprint(t)
					}
				}
			}
			return ""
		}
		e := RosterEntry{
			School:    pick("school", "school_name", "学校", "学校名称"),
			ClassName: pick("class_name", "classname", "class", "班级", "班级名称"),
			Name:      pick("name", "姓名", "学生姓名"),
			ExamNo:    pick("exam_no", "examno", "准考证号", "考号", "学号"),
			RoomID:    pick("room_id", "roomid", "room", "room_name", "机房", "机房名称", "机房id"),
		}
		if e.Name == "" && e.ExamNo == "" && e.School == "" && e.ClassName == "" {
			continue
		}
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return nil, errors.New("JSON 中没有有效数据")
	}
	return entries, nil
}

func parseRosterEntriesCSV(data []byte) ([]RosterEntry, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		out, err := simplifiedchinese.GBK.NewDecoder().Bytes(data)
		if err != nil {
			return nil, errors.New("文件编码无法识别，请使用 UTF-8 或 GBK 编码的 CSV")
		}
		data = bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		if err == io.EOF {
			return nil, errors.New("CSV 中没有有效数据")
		}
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
